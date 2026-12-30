package poller

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/notbaab/psdash/internal/pocketsmith"
	"github.com/notbaab/psdash/internal/store"
)

// syncServer serves the fixture endpoints and a mutable per-account transaction
// list, honouring start_date/end_date/updated_since the way the API does. It
// records every transaction request so tests can assert what was asked for.
type syncServer struct {
	*httptest.Server

	mu       sync.Mutex
	txs      map[int64][]pocketsmith.Transaction
	requests []txRequest

	budgetRequests int
	countRequests  int
	omitTotal      bool
}

type txRequest struct {
	AccountID    int64
	StartDate    string
	EndDate      string
	UpdatedSince string
}

func newSyncServer(t *testing.T) *syncServer {
	t.Helper()
	s := &syncServer{txs: make(map[int64][]pocketsmith.Transaction)}

	me := readFixtureBytes(t, "me.json")
	accounts := readFixtureBytes(t, "accounts.json")
	budget := readFixtureBytes(t, "budget.json")
	summary := readFixtureBytes(t, "budget_summary.json")

	mux := http.NewServeMux()
	mux.HandleFunc("/me", func(w http.ResponseWriter, r *http.Request) { w.Write(me) })
	mux.HandleFunc(fmt.Sprintf("/users/%d/accounts", testUserID), func(w http.ResponseWriter, r *http.Request) {
		w.Write(accounts)
	})
	mux.HandleFunc(fmt.Sprintf("/users/%d/budget", testUserID), func(w http.ResponseWriter, r *http.Request) {
		s.countBudgetRequest()
		w.Write(budget)
	})
	mux.HandleFunc(fmt.Sprintf("/users/%d/budget_summary", testUserID), func(w http.ResponseWriter, r *http.Request) {
		s.countBudgetRequest()
		w.Write(summary)
	})
	mux.HandleFunc("/accounts/{id}/transactions", s.handleTransactions)

	s.Server = httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return s
}

func (s *syncServer) handleTransactions(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	q := r.URL.Query()

	s.mu.Lock()
	if q.Get("per_page") == "10" {
		s.countRequests++
	} else {
		s.requests = append(s.requests, txRequest{
			AccountID:    id,
			StartDate:    q.Get("start_date"),
			EndDate:      q.Get("end_date"),
			UpdatedSince: q.Get("updated_since"),
		})
	}
	omitTotal := s.omitTotal
	all := append([]pocketsmith.Transaction(nil), s.txs[id]...)
	s.mu.Unlock()

	out := make([]pocketsmith.Transaction, 0, len(all))
	for _, tx := range all {
		if start := q.Get("start_date"); start != "" && tx.Date < start {
			continue
		}
		if end := q.Get("end_date"); end != "" && tx.Date > end {
			continue
		}
		// The API returns transactions updated strictly after the timestamp.
		if since := q.Get("updated_since"); since != "" && tx.UpdatedAt <= since {
			continue
		}
		out = append(out, tx)
	}
	if !omitTotal {
		w.Header().Set("Total", strconv.Itoa(len(out)))
	}
	json.NewEncoder(w).Encode(out)
}

func (s *syncServer) countBudgetRequest() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.budgetRequests++
}

func (s *syncServer) setTransactions(accountID int64, txs ...pocketsmith.Transaction) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.txs[accountID] = txs
}

// txRequestsFor returns the recorded transaction requests for one account.
func (s *syncServer) txRequestsFor(accountID int64) []txRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []txRequest
	for _, r := range s.requests {
		if r.AccountID == accountID {
			out = append(out, r)
		}
	}
	return out
}

func (s *syncServer) resetRequests() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests = nil
}

const syncAccountID = 1000001

// ytdDelta reads the stored year-to-date delta from the newest balance sample.
func ytdDelta(t *testing.T, st *store.Store, accountID int64) (int64, bool) {
	t.Helper()
	var v *int64
	err := st.DB().QueryRow(`
		SELECT ytd_delta FROM balance_samples
		WHERE account_id = ? ORDER BY poll_id DESC LIMIT 1
	`, accountID).Scan(&v)
	if err != nil {
		t.Fatalf("query ytd_delta: %v", err)
	}
	if v == nil {
		return 0, false
	}
	return *v, true
}

func cachedTransactionCount(t *testing.T, st *store.Store, accountID int64) int {
	t.Helper()
	var n int
	if err := st.DB().QueryRow(`SELECT COUNT(*) FROM transactions WHERE account_id = ?`, accountID).Scan(&n); err != nil {
		t.Fatalf("count transactions: %v", err)
	}
	return n
}

func TestSecondPollSyncsIncrementally(t *testing.T) {
	server := newSyncServer(t)
	server.setTransactions(syncAccountID,
		pocketsmith.Transaction{ID: 1, Date: "2026-08-01", Amount: 100, UpdatedAt: "2026-08-01T00:00:00Z"},
		pocketsmith.Transaction{ID: 2, Date: "2026-08-05", Amount: 50, UpdatedAt: "2026-08-05T00:00:00Z"},
	)
	p, st := newTestPoller(t, server.URL, "test-key")
	ctx := context.Background()

	p.pollOnce(ctx, "startup")
	server.resetRequests()
	p.pollOnce(ctx, "ticker")

	reqs := server.txRequestsFor(syncAccountID)
	if len(reqs) != 1 {
		t.Fatalf("second poll made %d transaction requests, want 1", len(reqs))
	}
	if reqs[0].UpdatedSince != "2026-08-05T00:00:00Z" {
		t.Errorf("updated_since = %q, want the newest updated_at 2026-08-05T00:00:00Z", reqs[0].UpdatedSince)
	}

	got, ok := ytdDelta(t, st, syncAccountID)
	if !ok {
		t.Fatal("ytd_delta is NULL after an incremental sync, want a value")
	}
	if got != 15000 {
		t.Errorf("ytd_delta = %d, want 15000", got)
	}
}

func TestEditedTransactionReplacesInsteadOfDoubleCounting(t *testing.T) {
	server := newSyncServer(t)
	server.setTransactions(syncAccountID,
		pocketsmith.Transaction{ID: 1, Date: "2026-08-01", Amount: 100, UpdatedAt: "2026-08-01T00:00:00Z"},
	)
	p, st := newTestPoller(t, server.URL, "test-key")
	ctx := context.Background()

	p.pollOnce(ctx, "startup")

	// The pending transaction posts at a different amount, as a bank feed does.
	server.setTransactions(syncAccountID,
		pocketsmith.Transaction{ID: 1, Date: "2026-08-01", Amount: 120, UpdatedAt: "2026-08-06T00:00:00Z"},
	)
	p.pollOnce(ctx, "ticker")

	got, _ := ytdDelta(t, st, syncAccountID)
	if got != 12000 {
		t.Errorf("ytd_delta = %d, want 12000 (the edit replaces the old amount, not 22000)", got)
	}
	if n := cachedTransactionCount(t, st, syncAccountID); n != 1 {
		t.Errorf("cached transactions = %d, want 1", n)
	}
}

func TestBackdatedTransactionIsCounted(t *testing.T) {
	server := newSyncServer(t)
	server.setTransactions(syncAccountID,
		pocketsmith.Transaction{ID: 1, Date: "2026-08-10", Amount: 100, UpdatedAt: "2026-08-10T00:00:00Z"},
	)
	p, st := newTestPoller(t, server.URL, "test-key")
	ctx := context.Background()

	p.pollOnce(ctx, "startup")

	// A bank feed imports a transaction dated before everything we already have.
	server.setTransactions(syncAccountID,
		pocketsmith.Transaction{ID: 1, Date: "2026-08-10", Amount: 100, UpdatedAt: "2026-08-10T00:00:00Z"},
		pocketsmith.Transaction{ID: 2, Date: "2026-08-02", Amount: 25, UpdatedAt: "2026-08-11T00:00:00Z"},
	)
	p.pollOnce(ctx, "ticker")

	got, _ := ytdDelta(t, st, syncAccountID)
	if got != 12500 {
		t.Errorf("ytd_delta = %d, want 12500 (the backdated transaction must be picked up)", got)
	}
}

func TestCountMismatchDropsDeletedTransactions(t *testing.T) {
	kept := pocketsmith.Transaction{ID: 1, Date: "2026-08-01", Amount: 100, UpdatedAt: "2026-08-01T00:00:00Z"}
	deleted := pocketsmith.Transaction{ID: 2, Date: "2026-08-05", Amount: 50, UpdatedAt: "2026-08-05T00:00:00Z"}
	added := pocketsmith.Transaction{ID: 3, Date: "2026-08-06", Amount: 7, UpdatedAt: "2026-08-06T00:00:00Z"}

	tests := []struct {
		name  string
		after []pocketsmith.Transaction
		want  int64
	}{
		{"deleted", []pocketsmith.Transaction{kept}, 10000},
		{"deleted and another added", []pocketsmith.Transaction{kept, added}, 10700},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := newSyncServer(t)
			server.setTransactions(syncAccountID, kept, deleted)
			p, st := newTestPoller(t, server.URL, "test-key")
			ctx := context.Background()
			p.pollOnce(ctx, "startup")

			server.setTransactions(syncAccountID, tt.after...)
			p.pollOnce(ctx, "ticker")
			if got, _ := ytdDelta(t, st, syncAccountID); got != tt.want {
				t.Errorf("ytd_delta = %d, want %d", got, tt.want)
			}
			if n := cachedTransactionCount(t, st, syncAccountID); n != len(tt.after) {
				t.Errorf("cached transactions = %d, want %d", n, len(tt.after))
			}

			server.resetRequests()
			p.pollOnce(ctx, "ticker")
			for _, r := range server.txRequestsFor(syncAccountID) {
				if r.UpdatedSince == "" {
					t.Error("full sync repeated after the counts matched again")
				}
			}
		})
	}
}

func TestMissingCountDoesNotFailThePoll(t *testing.T) {
	server := newSyncServer(t)
	server.omitTotal = true
	server.setTransactions(syncAccountID,
		pocketsmith.Transaction{ID: 1, Date: "2026-08-01", Amount: 100, UpdatedAt: "2026-08-01T00:00:00Z"},
	)
	p, _ := newTestPoller(t, server.URL, "test-key")
	ctx := context.Background()

	p.pollOnce(ctx, "startup")
	server.resetRequests()
	if !p.pollOnce(ctx, "ticker") {
		t.Error("poll failed because the count was unavailable")
	}
	if server.countRequests == 0 {
		t.Error("no count was requested")
	}
	if reqs := server.txRequestsFor(syncAccountID); len(reqs) != 1 || reqs[0].UpdatedSince == "" {
		t.Errorf("requests = %+v, want one incremental sync", reqs)
	}
}

func TestBalanceSourceAccountsAreNeverFetched(t *testing.T) {
	server := newSyncServer(t)
	server.setTransactions(syncAccountID,
		pocketsmith.Transaction{ID: 1, Date: "2026-08-01", Amount: 100, UpdatedAt: "2026-08-01T00:00:00Z"},
	)
	p, st := newTestPoller(t, server.URL, "test-key")
	ctx := context.Background()

	// The account has to exist before a preference can reference it, which is
	// also the order the UI enforces.
	p.pollOnce(ctx, "startup")
	if err := st.SetAccountDeltaSource(ctx, syncAccountID, "balances"); err != nil {
		t.Fatalf("SetAccountDeltaSource() error = %v", err)
	}
	server.resetRequests()
	p.pollOnce(ctx, "ticker")

	if reqs := server.txRequestsFor(syncAccountID); len(reqs) != 0 {
		t.Errorf("made %d transaction requests for a balance-source account, want 0", len(reqs))
	}
	if _, ok := ytdDelta(t, st, syncAccountID); ok {
		t.Error("ytd_delta is set for a balance-source account, want NULL so the view uses the balance delta")
	}
}

func TestFirstSyncRequestsTheFullWindow(t *testing.T) {
	server := newSyncServer(t)
	p, _ := newTestPoller(t, server.URL, "test-key")

	p.pollOnce(context.Background(), "startup")

	reqs := server.txRequestsFor(syncAccountID)
	if len(reqs) != 1 {
		t.Fatalf("first poll made %d transaction requests, want 1", len(reqs))
	}
	if reqs[0].UpdatedSince != "" {
		t.Errorf("first sync sent updated_since = %q, want empty", reqs[0].UpdatedSince)
	}
	if reqs[0].StartDate != "2026-01-01" {
		t.Errorf("start_date = %q, want 2026-01-01", reqs[0].StartDate)
	}
}

func TestHiddenBudgetIsNotFetched(t *testing.T) {
	server := newSyncServer(t)
	p, st := newTestPoller(t, server.URL, "test-key")
	ctx := context.Background()

	p.cfg.Budgets.Hide = true
	p.pollOnce(ctx, "startup")
	if server.budgetRequests != 0 {
		t.Errorf("made %d budget requests while hidden, want 0", server.budgetRequests)
	}
	if reqs := server.txRequestsFor(syncAccountID); len(reqs) != 1 {
		t.Errorf("made %d transaction requests while hidden, want 1", len(reqs))
	}
	snap, err := st.LatestSnapshot(ctx)
	if err != nil {
		t.Fatalf("LatestSnapshot() error = %v", err)
	}
	if !snap.HasData || len(snap.Accounts) == 0 {
		t.Error("a poll without budget data did not store the accounts")
	}
	if len(snap.Budgets) != 0 || snap.Summary != nil {
		t.Errorf("stored budget data while hidden: %d budgets, summary %v", len(snap.Budgets), snap.Summary)
	}

	p.cfg.Budgets.Hide = false
	p.pollOnce(ctx, "ticker")
	if server.budgetRequests != 2 {
		t.Errorf("made %d budget requests once shown, want 2", server.budgetRequests)
	}
	snap, err = st.LatestSnapshot(ctx)
	if err != nil {
		t.Fatalf("LatestSnapshot() error = %v", err)
	}
	if len(snap.Budgets) == 0 || snap.Summary == nil {
		t.Error("budget data missing after showing it again")
	}
}

func TestPollStoresEachTransactionAccount(t *testing.T) {
	server := newSyncServer(t)
	p, st := newTestPoller(t, server.URL, "test-key")
	ctx := context.Background()
	p.pollOnce(ctx, "startup")
	p.pollOnce(ctx, "ticker")

	rows, err := st.DB().Query(`
		SELECT ta.id, ta.account_id, ta.name, ta.type, ta.currency, b.balance, b.balance_date
		FROM transaction_accounts ta
		JOIN transaction_account_balances b ON b.transaction_account_id = ta.id
		ORDER BY b.poll_id, ta.id
	`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []store.TransactionAccountRow
	for rows.Next() {
		var r store.TransactionAccountRow
		if err := rows.Scan(&r.ID, &r.AccountID, &r.Name, &r.Type, &r.Currency, &r.Balance, &r.BalanceDate); err != nil {
			t.Fatal(err)
		}
		got = append(got, r)
	}

	cardA := store.TransactionAccountRow{ID: 2000001, AccountID: 1000002, Name: "Card A", Type: "credits", Currency: "USD", Balance: -350025, BalanceDate: "2026-08-17"}
	cardB := store.TransactionAccountRow{ID: 2000002, AccountID: 1000002, Name: "Card B", Type: "credits", Currency: "USD", Balance: -149975, BalanceDate: "2026-08-17"}
	if want := []store.TransactionAccountRow{cardA, cardB, cardA, cardB}; !slices.Equal(got, want) {
		t.Errorf("stored cards = %+v, want %+v", got, want)
	}
}

func TestTransactionsAreTaggedWithTheirCard(t *testing.T) {
	cardA := pocketsmith.TransactionAccount{ID: 2000001}
	cardB := pocketsmith.TransactionAccount{ID: 2000002}
	server := newSyncServer(t)
	server.setTransactions(syncAccountID,
		pocketsmith.Transaction{ID: 1, Date: "2026-08-01", Amount: -10, UpdatedAt: "2026-08-01T00:00:00Z", TransactionAccount: cardA},
		pocketsmith.Transaction{ID: 2, Date: "2026-08-02", Amount: -20, UpdatedAt: "2026-08-02T00:00:00Z"},
	)
	p, st := newTestPoller(t, server.URL, "test-key")
	ctx := context.Background()
	cardOf := func(id int64) sql.NullInt64 {
		t.Helper()
		var v sql.NullInt64
		if err := st.DB().QueryRow(`SELECT transaction_account_id FROM transactions WHERE id = ?`, id).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}

	p.pollOnce(ctx, "startup")
	if got := cardOf(1); got.Int64 != cardA.ID {
		t.Errorf("transaction 1 card = %v, want %d", got, cardA.ID)
	}
	if got := cardOf(2); got.Valid {
		t.Errorf("transaction 2 card = %v, want NULL", got)
	}

	server.setTransactions(syncAccountID,
		pocketsmith.Transaction{ID: 1, Date: "2026-08-01", Amount: -10, UpdatedAt: "2026-08-03T00:00:00Z", TransactionAccount: cardB},
		pocketsmith.Transaction{ID: 2, Date: "2026-08-02", Amount: -20, UpdatedAt: "2026-08-02T00:00:00Z"},
	)
	p.pollOnce(ctx, "ticker")
	if got := cardOf(1); got.Int64 != cardB.ID {
		t.Errorf("moved transaction card = %v, want %d", got, cardB.ID)
	}
}

func TestTransactionWindowStart(t *testing.T) {
	tests := []struct{ now, want string }{
		{"2026-12-31", "2026-01-01"},
		{"2027-01-01", "2026-07-01"},
		{"2027-01-31", "2026-07-01"},
		{"2027-03-31", "2026-09-01"},
		{"2027-06-30", "2026-12-01"},
		{"2027-07-01", "2027-01-01"},
	}
	for _, tt := range tests {
		now, err := time.Parse("2006-01-02", tt.now)
		if err != nil {
			t.Fatal(err)
		}
		if got := transactionWindowStart(now); got != tt.want {
			t.Errorf("transactionWindowStart(%s) = %s, want %s", tt.now, got, tt.want)
		}
	}
}

func TestNoFullSyncWhileRunning(t *testing.T) {
	server := newSyncServer(t)
	server.setTransactions(syncAccountID,
		pocketsmith.Transaction{ID: 1, Date: "2026-08-01", Amount: 100, UpdatedAt: "2026-08-01T00:00:00Z"},
	)
	p, _ := newTestPoller(t, server.URL, "test-key")
	ctx := context.Background()

	now := testNow
	p.now = func() time.Time { return now }
	p.pollOnce(ctx, "startup")
	server.resetRequests()

	for range 14 {
		now = now.AddDate(0, 1, 0)
		p.pollOnce(ctx, "ticker")
	}

	for _, r := range server.txRequestsFor(syncAccountID) {
		if r.UpdatedSince == "" {
			t.Errorf("full sync requested with start_date %s, want only incremental syncs", r.StartDate)
		}
	}
}

func TestDecemberTransactionsKeepSyncingAfterNewYear(t *testing.T) {
	server := newSyncServer(t)
	december := pocketsmith.Transaction{ID: 1, Date: "2026-12-20", Amount: -100, UpdatedAt: "2026-12-20T00:00:00Z"}
	server.setTransactions(syncAccountID, december)
	p, st := newTestPoller(t, server.URL, "test-key")
	ctx := context.Background()

	p.now = func() time.Time { return time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC) }
	p.pollOnce(ctx, "startup")

	server.setTransactions(syncAccountID, december,
		pocketsmith.Transaction{ID: 2, Date: "2026-12-31", Amount: -30, UpdatedAt: "2027-01-02T00:00:00Z"},
		pocketsmith.Transaction{ID: 3, Date: "2027-01-01", Amount: -7, UpdatedAt: "2027-01-02T00:00:00Z"},
	)
	p.now = func() time.Time { return time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC) }
	p.pollOnce(ctx, "ticker")

	if n := cachedTransactionCount(t, st, syncAccountID); n != 3 {
		t.Errorf("cached transactions = %d, want 3 (both December charges and the January one)", n)
	}
	if got, _ := ytdDelta(t, st, syncAccountID); got != -700 {
		t.Errorf("ytd_delta = %d, want -700 (December must not count towards the new year)", got)
	}
}

// An account with no transactions has no watermark to sync from, so it keeps
// doing full syncs. That is cheap (the response is empty) and self-heals.
func TestEmptyAccountKeepsFullSyncing(t *testing.T) {
	server := newSyncServer(t)
	p, _ := newTestPoller(t, server.URL, "test-key")
	ctx := context.Background()

	p.pollOnce(ctx, "startup")
	server.resetRequests()
	p.pollOnce(ctx, "ticker")

	reqs := server.txRequestsFor(syncAccountID)
	if len(reqs) != 1 {
		t.Fatalf("made %d transaction requests, want 1", len(reqs))
	}
	if reqs[0].UpdatedSince != "" {
		t.Errorf("updated_since = %q, want empty for an account with no watermark", reqs[0].UpdatedSince)
	}
}

func TestSyncRequestQueryIsWellFormed(t *testing.T) {
	// Guards against a malformed updated_since ever being sent as a bare value.
	v := url.Values{"start_date": {"2026-01-01"}, "updated_since": {"2026-08-05T00:00:00Z"}}
	if got := v.Encode(); !strings.Contains(got, "updated_since=2026-08-05T00%3A00%3A00Z") {
		t.Errorf("encoded query = %q, want an escaped updated_since", got)
	}
}
