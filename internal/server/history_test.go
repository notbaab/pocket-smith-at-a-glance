package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/notbaab/psdash/internal/store"
)

func recordBalance(t *testing.T, st *store.Store, at time.Time, balance int64) {
	t.Helper()
	if _, err := st.RecordPoll(context.Background(), store.PollResult{
		StartedAt: at, FinishedAt: at, Trigger: "ticker", UserID: 1, BaseCurrency: "USD",
		Accounts: []store.AccountRow{{ID: 1, Title: "Rainy Day", Type: "bank", Currency: "USD"}},
		Balances: []store.BalanceRow{{AccountID: 1, Balance: balance, BalanceInBase: balance, ExchangeRate: 1, BalanceDate: at.Format(time.DateOnly)}},
	}); err != nil {
		t.Fatal(err)
	}
}

func getHistory(srv *Server, id string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/accounts/"+id+"/history", nil))
	return rec
}

func TestHistoryGraphAppearsAfterASecondDay(t *testing.T) {
	srv, st := newTestServer(t)
	now := time.Now().UTC()

	recordBalance(t, st, now.AddDate(0, 0, -1), 123400)
	body := getIndex(t, srv)
	for _, unwanted := range []string{`class="history"`, "expand-button"} {
		if strings.Contains(body, unwanted) {
			t.Errorf("body has %q with one day of balances", unwanted)
		}
	}

	recordBalance(t, st, now, 567800)
	body = getIndex(t, srv)
	for _, want := range []string{`class="history"`, "expand-button", "M0.00 100.00L100.00 0.00", "1,234.00 USD", "5,678.00 USD"} {
		if !strings.Contains(body, want) {
			t.Errorf("body missing %q", want)
		}
	}
}

func TestExpandedCardShowsMoreThanTheCardsYear(t *testing.T) {
	srv, st := newTestServer(t)
	now := time.Now().UTC()
	recordBalance(t, st, now.AddDate(-3, 0, 0), 111100)
	recordBalance(t, st, now.AddDate(0, 0, -1), 222200)
	recordBalance(t, st, now, 333300)

	if strings.Contains(getIndex(t, srv), "1,111.00 USD") {
		t.Error("the card shows a balance from three years ago")
	}
	rec := getHistory(srv, "1")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	for _, want := range []string{"Rainy Day", "1,111.00 USD", "3,333.00 USD", "balance-tick", "date-tick", "</article>"} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("expanded card missing %q", want)
		}
	}
}

func TestExpandedCardErrors(t *testing.T) {
	srv, st := newTestServer(t)
	if code := getHistory(srv, "1").Code; code != http.StatusNotFound {
		t.Errorf("before the first sync: status = %d, want 404", code)
	}
	recordBalance(t, st, time.Now().UTC(), 100)
	for id, want := range map[string]int{"1": http.StatusNotFound, "99": http.StatusNotFound, "abc": http.StatusBadRequest} {
		if code := getHistory(srv, id).Code; code != want {
			t.Errorf("account %q: status = %d, want %d", id, code, want)
		}
	}
}
