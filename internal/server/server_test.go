package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/notbaab/psdash/internal/config"
	"github.com/notbaab/psdash/internal/pocketsmith"
	"github.com/notbaab/psdash/internal/poller"
	"github.com/notbaab/psdash/internal/store"
)

func newTestServer(t *testing.T) (*Server, *store.Store) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatalf("store.Open() error = %v", err)
	}
	t.Cleanup(func() { st.Close() })

	cfg := &config.Config{
		Listen:          "127.0.0.1:0",
		RefreshInterval: 30 * time.Minute,
		Location:        time.UTC,
	}

	client := pocketsmith.New("test-key")
	p := poller.New(cfg, client, st)

	srv, err := New(cfg, st, p, false)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	return srv, st
}

func recordSamplePoll(t *testing.T, st *store.Store) {
	t.Helper()
	now := time.Now().UTC()
	result := store.PollResult{
		StartedAt:    now,
		FinishedAt:   now,
		Trigger:      "startup",
		UserID:       1,
		BaseCurrency: "NZD",
		Accounts: []store.AccountRow{
			{ID: 1, Title: "Emergency Fund", Type: "bank", Currency: "NZD"},
		},
		Categories: []store.CategoryRow{
			{ID: 10, Title: "Groceries", IsTransfer: false},
		},
		Balances: []store.BalanceRow{
			{AccountID: 1, Balance: 500000, BalanceInBase: 500000, ExchangeRate: 1.0,
				BalanceDate: "2026-08-01", MTDDelta: sql.NullInt64{Int64: 2500, Valid: true}},
		},
		Budgets: []store.BudgetRow{
			{CategoryID: 10, Kind: "expense", Actual: 20000, Forecast: 30000, PeriodStart: "2026-08-01", PeriodEnd: "2026-08-31"},
		},
		Summary: &store.SummaryRow{
			IncomeActual: 500000, IncomeForecast: 500000,
			ExpenseActual: 20000, ExpenseForecast: 30000,
			PeriodStart: "2026-08-01", PeriodEnd: "2026-08-31",
		},
	}
	if _, err := st.RecordPoll(context.Background(), result); err != nil {
		t.Fatalf("RecordPoll() error = %v", err)
	}
}

func TestHandleIndexWaiting(t *testing.T) {
	srv, _ := newTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "Waiting for first sync") {
		t.Errorf("body missing waiting message: %s", rec.Body.String())
	}
}

func TestHandleIndexRendersDashboard(t *testing.T) {
	srv, st := newTestServer(t)
	recordSamplePoll(t, st)

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "Emergency Fund") {
		t.Errorf("body missing account label: %s", body)
	}
	if !strings.Contains(body, "5,000.00 NZD") {
		t.Errorf("body missing savings total: %s", body)
	}
	if strings.Contains(body, "Waiting for first sync") {
		t.Errorf("body still shows waiting state")
	}
}

func TestHandleIndexBudgetsHide(t *testing.T) {
	srv, st := newTestServer(t)
	recordSamplePoll(t, st)
	mux := srv.Routes()

	for _, hide := range []bool{false, true} {
		srv.cfg.Budgets.Hide = hide
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		body := rec.Body.String()

		for _, s := range []string{"Budget summary", "Budget categories", "Groceries"} {
			if got := strings.Contains(body, s); got == hide {
				t.Errorf("hide=%v: body contains %q = %v, want %v", hide, s, got, !hide)
			}
		}
		if !strings.Contains(body, "Emergency Fund") || !strings.Contains(body, "</html>") {
			t.Errorf("hide=%v: rest of the page did not render: %s", hide, body)
		}
	}
}

func TestHandleHideAndShowAccount(t *testing.T) {
	srv, st := newTestServer(t)
	recordSamplePoll(t, st)
	mux := srv.Routes()

	hideReq := httptest.NewRequest(http.MethodPost, "/accounts/1/hide", nil)
	hideRec := httptest.NewRecorder()
	mux.ServeHTTP(hideRec, hideReq)
	if hideRec.Code != http.StatusSeeOther {
		t.Fatalf("hide status = %d, want %d", hideRec.Code, http.StatusSeeOther)
	}

	indexRec := httptest.NewRecorder()
	mux.ServeHTTP(indexRec, httptest.NewRequest(http.MethodGet, "/", nil))
	body := indexRec.Body.String()
	if !strings.Contains(body, "Show hidden accounts") {
		t.Errorf("body missing hidden-accounts disclosure: %s", body)
	}
	if !strings.Contains(body, "0.00 NZD") {
		t.Errorf("body should show zero savings total once the only account is hidden: %s", body)
	}

	showReq := httptest.NewRequest(http.MethodPost, "/accounts/1/show", nil)
	showRec := httptest.NewRecorder()
	mux.ServeHTTP(showRec, showReq)
	if showRec.Code != http.StatusSeeOther {
		t.Fatalf("show status = %d, want %d", showRec.Code, http.StatusSeeOther)
	}

	indexRec2 := httptest.NewRecorder()
	mux.ServeHTTP(indexRec2, httptest.NewRequest(http.MethodGet, "/", nil))
	if !strings.Contains(indexRec2.Body.String(), "5,000.00 NZD") {
		t.Errorf("body should show restored account balance: %s", indexRec2.Body.String())
	}
}

func TestHandleSetGoal(t *testing.T) {
	srv, st := newTestServer(t)
	recordSamplePoll(t, st)
	mux := srv.Routes()

	form := url.Values{"goal": {"10000"}, "currency": {"NZD"}}
	req := httptest.NewRequest(http.MethodPost, "/accounts/1/goal", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusSeeOther)
	}

	indexRec := httptest.NewRecorder()
	mux.ServeHTTP(indexRec, httptest.NewRequest(http.MethodGet, "/", nil))
	body := indexRec.Body.String()
	if !strings.Contains(body, "50% of 10,000.00 NZD goal") {
		t.Errorf("body missing goal caption: %s", body)
	}
}

func TestHandleSetDeltaSource(t *testing.T) {
	srv, st := newTestServer(t)
	recordSamplePoll(t, st)
	mux := srv.Routes()

	form := url.Values{"source": {"balances"}}
	req := httptest.NewRequest(http.MethodPost, "/accounts/1/delta-source", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusSeeOther)
	}

	indexRec := httptest.NewRecorder()
	mux.ServeHTTP(indexRec, httptest.NewRequest(http.MethodGet, "/", nil))
	body := indexRec.Body.String()
	if !strings.Contains(body, `value="balances" selected`) {
		t.Errorf("body missing selected balances option: %s", body)
	}

	badForm := url.Values{"source": {"nonsense"}}
	badReq := httptest.NewRequest(http.MethodPost, "/accounts/1/delta-source", strings.NewReader(badForm.Encode()))
	badReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	badRec := httptest.NewRecorder()
	mux.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusBadRequest {
		t.Errorf("bad source status = %d, want %d", badRec.Code, http.StatusBadRequest)
	}
}

func TestHandleReorderAccounts(t *testing.T) {
	srv, st := newTestServer(t)
	ctx := context.Background()
	now := time.Now().UTC()
	if _, err := st.RecordPoll(ctx, store.PollResult{
		StartedAt: now, FinishedAt: now, Trigger: "startup", UserID: 1, BaseCurrency: "NZD",
		Accounts: []store.AccountRow{
			{ID: 1, Title: "Checking", Type: "bank", Currency: "NZD"},
			{ID: 2, Title: "Savings", Type: "bank", Currency: "NZD"},
		},
		Balances: []store.BalanceRow{
			{AccountID: 1, Balance: 100000, BalanceInBase: 100000, ExchangeRate: 1.0, BalanceDate: "2026-08-01"},
			{AccountID: 2, Balance: 200000, BalanceInBase: 200000, ExchangeRate: 1.0, BalanceDate: "2026-08-01"},
		},
	}); err != nil {
		t.Fatalf("RecordPoll() error = %v", err)
	}
	mux := srv.Routes()

	form := url.Values{"order": {"2,1"}}
	req := httptest.NewRequest(http.MethodPost, "/accounts/reorder", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNoContent)
	}

	indexRec := httptest.NewRecorder()
	mux.ServeHTTP(indexRec, httptest.NewRequest(http.MethodGet, "/", nil))
	body := indexRec.Body.String()
	savingsPos := strings.Index(body, "data-account-id=\"2\"")
	checkingPos := strings.Index(body, "data-account-id=\"1\"")
	if savingsPos == -1 || checkingPos == -1 || savingsPos > checkingPos {
		t.Errorf("expected account 2 to render before account 1 after reorder, body: %s", body)
	}
}

func TestHandleRefreshRedirects(t *testing.T) {
	srv, _ := newTestServer(t)

	req := httptest.NewRequest(http.MethodPost, "/refresh", nil)
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusSeeOther)
	}
	if loc := rec.Header().Get("Location"); loc != "/" {
		t.Errorf("Location = %q, want /", loc)
	}
}

func TestHandleHealthAlwaysOK(t *testing.T) {
	srv, st := newTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var resp healthResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.OK {
		t.Errorf("OK = true, want false with no polls")
	}

	recordSamplePoll(t, st)

	rec = httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if !resp.OK {
		t.Errorf("OK = false, want true after successful poll")
	}
}

func TestChangesFromOtherWebsitesAreBlocked(t *testing.T) {
	srv, st := newTestServer(t)
	recordSamplePoll(t, st)
	mux := srv.Routes()

	tests := []struct {
		name    string
		method  string
		path    string
		headers map[string]string
		want    int
	}{
		{"another site", http.MethodPost, "/accounts/1/hide", map[string]string{"Origin": "http://evil.example"}, http.StatusForbidden},
		{"another port on the same machine", http.MethodPost, "/accounts/1/hide", map[string]string{"Origin": "http://192.168.1.10:9000"}, http.StatusForbidden},
		{"cross-site fetch metadata", http.MethodPost, "/accounts/1/hide", map[string]string{"Sec-Fetch-Site": "cross-site"}, http.StatusForbidden},
		{"the dashboard itself", http.MethodPost, "/accounts/1/hide", map[string]string{"Origin": "http://192.168.1.10:8080"}, http.StatusSeeOther},
		{"a link from another site", http.MethodGet, "/", map[string]string{"Sec-Fetch-Site": "cross-site"}, http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, "http://192.168.1.10:8080"+tt.path, nil)
			for k, v := range tt.headers {
				req.Header.Set(k, v)
			}
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)
			if rec.Code != tt.want {
				t.Errorf("status = %d, want %d", rec.Code, tt.want)
			}
		})
	}
}
