package poller

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/notbaab/psdash/internal/config"
	"github.com/notbaab/psdash/internal/pocketsmith"
	"github.com/notbaab/psdash/internal/store"
)

const testUserID = 900001

var testNow = time.Date(2026, 8, 18, 12, 0, 0, 0, time.UTC)

func readFixtureBytes(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return data
}

func newFixtureServer(t *testing.T, accountsStatus int) *httptest.Server {
	t.Helper()
	me := readFixtureBytes(t, "me.json")
	accounts := readFixtureBytes(t, "accounts.json")
	budget := readFixtureBytes(t, "budget.json")
	summary := readFixtureBytes(t, "budget_summary.json")
	txs := readFixtureBytes(t, "transactions.json")

	mux := http.NewServeMux()
	mux.HandleFunc("/me", func(w http.ResponseWriter, r *http.Request) {
		w.Write(me)
	})
	mux.HandleFunc(fmt.Sprintf("/users/%d/accounts", testUserID), func(w http.ResponseWriter, r *http.Request) {
		if accountsStatus != http.StatusOK {
			w.WriteHeader(accountsStatus)
			return
		}
		w.Write(accounts)
	})
	mux.HandleFunc(fmt.Sprintf("/users/%d/budget", testUserID), func(w http.ResponseWriter, r *http.Request) {
		w.Write(budget)
	})
	mux.HandleFunc(fmt.Sprintf("/users/%d/budget_summary", testUserID), func(w http.ResponseWriter, r *http.Request) {
		w.Write(summary)
	})
	mux.HandleFunc("/accounts/{id}/transactions", func(w http.ResponseWriter, r *http.Request) {
		w.Write(txs)
	})

	return httptest.NewServer(mux)
}

func newFailAllServer(t *testing.T, status int) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
	}))
}

func newTestPoller(t *testing.T, base string, key string) (*Poller, *store.Store) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatalf("store.Open() error = %v", err)
	}
	t.Cleanup(func() { st.Close() })

	cfg := &config.Config{
		RefreshInterval: time.Minute,
		Location:        time.UTC,
	}

	client := pocketsmith.New(key, base)
	client.SetRetryPolicy(3, time.Millisecond)
	p := New(cfg, client, st)
	p.now = func() time.Time { return testNow }
	return p, st
}

func countRows(t *testing.T, st *store.Store, table string) int {
	t.Helper()
	var n int
	if err := st.DB().QueryRow(fmt.Sprintf("SELECT COUNT(*) FROM %s", table)).Scan(&n); err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return n
}

func TestPollOnceFailureWritesOnlyPollRow(t *testing.T) {
	server := newFixtureServer(t, http.StatusInternalServerError)
	defer server.Close()

	p, st := newTestPoller(t, server.URL, "test-key")
	ctx := context.Background()

	before := countRows(t, st, "balance_samples")
	p.pollOnce(ctx, "ticker")
	after := countRows(t, st, "balance_samples")
	if after != before {
		t.Errorf("balance_samples count changed: before %d, after %d", before, after)
	}

	polls := countRows(t, st, "polls")
	if polls != 1 {
		t.Fatalf("polls count = %d, want 1", polls)
	}

	var ok int
	if err := st.DB().QueryRow(`SELECT ok FROM polls ORDER BY id DESC LIMIT 1`).Scan(&ok); err != nil {
		t.Fatalf("query polls.ok: %v", err)
	}
	if ok != 0 {
		t.Errorf("polls.ok = %d, want 0", ok)
	}
}

func TestPollOnceSuccessWritesEverything(t *testing.T) {
	server := newFixtureServer(t, http.StatusOK)
	defer server.Close()

	p, st := newTestPoller(t, server.URL, "test-key")
	ctx := context.Background()

	p.pollOnce(ctx, "startup")

	snap, err := st.LatestSnapshot(ctx)
	if err != nil {
		t.Fatalf("LatestSnapshot() error = %v", err)
	}
	if !snap.HasData {
		t.Fatal("HasData = false, want true")
	}

	if len(snap.Accounts) == 0 {
		t.Fatal("len(snap.Accounts) = 0, want > 0")
	}
	if got, want := len(snap.Accounts), countJSONArrayElements(t, readFixtureBytes(t, "accounts.json")); got != want {
		t.Errorf("len(snap.Accounts) = %d, want %d", got, want)
	}
}

func pollsAfterRunning(t *testing.T, accountsStatus int) int {
	t.Helper()
	server := newFixtureServer(t, accountsStatus)
	defer server.Close()

	p, st := newTestPoller(t, server.URL, "test-key")
	p.cfg.RefreshInterval = time.Hour
	p.retryInterval = 10 * time.Millisecond

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		p.Run(ctx)
		close(done)
	}()
	time.Sleep(500 * time.Millisecond)
	cancel()
	<-done
	return countRows(t, st, "polls")
}

func TestRunRetriesFailedPollsEarly(t *testing.T) {
	if n := pollsAfterRunning(t, http.StatusInternalServerError); n < 2 {
		t.Errorf("polls after a failure = %d, want at least 2", n)
	}
	if n := pollsAfterRunning(t, http.StatusOK); n != 1 {
		t.Errorf("polls after a success = %d, want 1 until the refresh interval", n)
	}
}

func TestNextPollDelay(t *testing.T) {
	tests := []struct {
		refresh time.Duration
		ok      bool
		want    time.Duration
	}{
		{12 * time.Hour, true, 12 * time.Hour},
		{12 * time.Hour, false, time.Hour},
		{30 * time.Minute, false, 30 * time.Minute},
	}
	for _, tt := range tests {
		p := New(&config.Config{RefreshInterval: tt.refresh}, nil, nil)
		if got := p.nextPollDelay(tt.ok); got != tt.want {
			t.Errorf("nextPollDelay(%v) with refresh %v = %v, want %v", tt.ok, tt.refresh, got, tt.want)
		}
	}
}

func countJSONArrayElements(t *testing.T, data []byte) int {
	t.Helper()
	var raw []struct{}
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	return len(raw)
}

func TestTriggerThrottle(t *testing.T) {
	p := New(&config.Config{}, nil, nil)
	if !p.Trigger() {
		t.Fatal("first Trigger() = false, want true")
	}
	if p.Trigger() {
		t.Fatal("second Trigger() = true, want false")
	}
}

func TestErrorNeverContainsKey(t *testing.T) {
	server := newFailAllServer(t, http.StatusUnauthorized)
	defer server.Close()

	key := "super-secret-test-key-value"
	p, st := newTestPoller(t, server.URL, key)
	ctx := context.Background()

	p.pollOnce(ctx, "startup")

	var errText string
	if err := st.DB().QueryRow(`SELECT error FROM polls ORDER BY id DESC LIMIT 1`).Scan(&errText); err != nil {
		t.Fatalf("query polls.error: %v", err)
	}
	if strings.Contains(errText, key) {
		t.Errorf("polls.error contains the developer key: %q", errText)
	}
}
