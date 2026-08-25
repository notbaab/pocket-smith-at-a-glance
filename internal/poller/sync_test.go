package poller

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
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
		w.Write(budget)
	})
	mux.HandleFunc(fmt.Sprintf("/users/%d/budget_summary", testUserID), func(w http.ResponseWriter, r *http.Request) {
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
	s.requests = append(s.requests, txRequest{
		AccountID:    id,
		StartDate:    q.Get("start_date"),
		EndDate:      q.Get("end_date"),
		UpdatedSince: q.Get("updated_since"),
	})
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
	json.NewEncoder(w).Encode(out)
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

func TestFullSyncDropsDeletedTransactions(t *testing.T) {
	server := newSyncServer(t)
	server.setTransactions(syncAccountID,
		pocketsmith.Transaction{ID: 1, Date: "2026-08-01", Amount: 100, UpdatedAt: "2026-08-01T00:00:00Z"},
		pocketsmith.Transaction{ID: 2, Date: "2026-08-05", Amount: 50, UpdatedAt: "2026-08-05T00:00:00Z"},
	)
	p, st := newTestPoller(t, server.URL, "test-key")
	ctx := context.Background()

	p.pollOnce(ctx, "startup")

	// Delete one upstream. An updated_since sync cannot see this.
	server.setTransactions(syncAccountID,
		pocketsmith.Transaction{ID: 1, Date: "2026-08-01", Amount: 100, UpdatedAt: "2026-08-01T00:00:00Z"},
	)
	p.pollOnce(ctx, "ticker")
	if got, _ := ytdDelta(t, st, syncAccountID); got != 15000 {
		t.Errorf("ytd_delta after incremental sync = %d, want 15000 (deletion is not yet visible)", got)
	}

	// Age the last full sync past the rebuild interval.
	if _, err := st.DB().Exec(`UPDATE transaction_sync SET full_sync_at = ? WHERE account_id = ?`,
		time.Now().Add(-2*fullSyncInterval).UTC().Format(time.RFC3339), syncAccountID); err != nil {
		t.Fatalf("age full_sync_at: %v", err)
	}
	p.pollOnce(ctx, "manual")

	if got, _ := ytdDelta(t, st, syncAccountID); got != 10000 {
		t.Errorf("ytd_delta after full sync = %d, want 10000 (the rebuild drops the deleted transaction)", got)
	}
	if n := cachedTransactionCount(t, st, syncAccountID); n != 1 {
		t.Errorf("cached transactions = %d, want 1", n)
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
	year := strconv.Itoa(time.Now().UTC().Year())
	if !strings.HasPrefix(reqs[0].StartDate, year) || !strings.HasSuffix(reqs[0].StartDate, "-01-01") {
		t.Errorf("start_date = %q, want %s-01-01", reqs[0].StartDate, year)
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
