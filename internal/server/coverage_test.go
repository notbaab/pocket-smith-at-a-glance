package server

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/notbaab/psdash/internal/config"
	"github.com/notbaab/psdash/internal/store"
)

func newCoverageServer(t *testing.T) (*Server, *store.Store) {
	t.Helper()
	srv, st := newTestServer(t)
	srv.cfg.Expenses = config.Expenses{Account: "Expenses", Bills: []config.Bill{{Name: "Daycare", Amount: 2000, Day: 27}}}
	srv.cfg.Cards = []config.Card{{Name: "Card C", DueDay: 15, Manual: true, FromExpenses: true}}

	ctx := context.Background()
	now := time.Now().UTC()
	date := now.Format(time.DateOnly)
	if err := st.ReplaceTransactionWindow(ctx, 1, date, date, []store.TransactionRow{
		{ID: 1, Date: date, Amount: -100, UpdatedAt: "a", TransactionAccountID: sql.NullInt64{Int64: 11, Valid: true}},
	}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := st.RecordPoll(ctx, store.PollResult{
		StartedAt: now, FinishedAt: now, Trigger: "startup", UserID: 1, BaseCurrency: "USD",
		Accounts:            []store.AccountRow{{ID: 1, Title: "Cash", Type: "bank", Currency: "USD"}},
		TransactionAccounts: []store.TransactionAccountRow{{ID: 11, AccountID: 1, Name: "Expenses", Type: "bank", Currency: "USD", Balance: 500000, BalanceDate: date}},
	}); err != nil {
		t.Fatal(err)
	}
	return srv, st
}

func getIndex(t *testing.T, srv *Server) string {
	t.Helper()
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "</html>") {
		t.Fatalf("index status = %d, body: %s", rec.Code, rec.Body.String())
	}
	return rec.Body.String()
}

func postStatement(srv *Server, card, dueOn, amount string) int {
	form := url.Values{"card": {card}, "due_on": {dueOn}, "amount": {amount}, "currency": {"USD"}}
	req := httptest.NewRequest(http.MethodPost, "/cards/statement", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, req)
	return rec.Code
}

func TestCoverageSectionAndEnteringAStatement(t *testing.T) {
	srv, _ := newCoverageServer(t)

	body := getIndex(t, srv)
	for _, want := range []string{"Can Expenses cover", "Daycare", "Needs an amount", "Some amounts are still missing", "3,000.00 USD"} {
		if !strings.Contains(body, want) {
			t.Errorf("body missing %q", want)
		}
	}

	_, after, _ := strings.Cut(body, `name="due_on" value="`)
	dueOn, _, _ := strings.Cut(after, `"`)
	if code := postStatement(srv, "Card C", dueOn, "$1,250.50"); code != http.StatusSeeOther {
		t.Fatalf("save status = %d, want %d", code, http.StatusSeeOther)
	}
	body = getIndex(t, srv)
	for _, want := range []string{"Entered by you", "1,250.50 USD", "1,749.50 USD"} {
		if !strings.Contains(body, want) {
			t.Errorf("after saving, body missing %q", want)
		}
	}

	if code := postStatement(srv, "Card C", dueOn, ""); code != http.StatusSeeOther {
		t.Fatalf("clear status = %d, want %d", code, http.StatusSeeOther)
	}
	if !strings.Contains(getIndex(t, srv), "Needs an amount") {
		t.Error("clearing the amount did not take effect")
	}
}

func TestStatementAmountValidation(t *testing.T) {
	srv, _ := newCoverageServer(t)
	tests := []struct{ name, card, dueOn, amount string }{
		{"unknown card", "Nope", "2027-01-15", "10"},
		{"bad date", "Card C", "soon", "10"},
		{"not a number", "Card C", "2027-01-15", "lots"},
		{"negative", "Card C", "2027-01-15", "-5"},
		{"NaN", "Card C", "2027-01-15", "NaN"},
		{"infinite", "Card C", "2027-01-15", "Inf"},
	}
	for _, tt := range tests {
		if code := postStatement(srv, tt.card, tt.dueOn, tt.amount); code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want %d", tt.name, code, http.StatusBadRequest)
		}
	}
}

func TestCoverageProblemsDoNotBreakThePage(t *testing.T) {
	srv, _ := newCoverageServer(t)
	srv.cfg.Expenses.Account = "Renamed"
	body := getIndex(t, srv)
	if !strings.Contains(body, "matches 0 PocketSmith accounts") || !strings.Contains(body, "Savings accounts") {
		t.Errorf("want the error inside an otherwise working page, body: %s", body)
	}

	srv.cfg.Expenses = config.Expenses{}
	if strings.Contains(getIndex(t, srv), "cover what") {
		t.Error("coverage section rendered without an expenses account")
	}
}
