package pocketsmith

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
	"time"
)

func newRetryClient(t *testing.T, base string) *Client {
	t.Helper()
	c := New("test-key", base)
	c.SetRetryPolicy(3, time.Millisecond)
	return c
}

func TestGetRetriesServerError(t *testing.T) {
	var calls atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) < 3 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		w.Write([]byte(`{"id":7,"base_currency_code":"nzd"}`))
	}))
	defer server.Close()

	me, err := newRetryClient(t, server.URL).Me(context.Background())
	if err != nil {
		t.Fatalf("Me() error = %v", err)
	}
	if me.ID != 7 {
		t.Errorf("Me().ID = %d, want 7", me.ID)
	}
	if got := calls.Load(); got != 3 {
		t.Errorf("requests = %d, want 3", got)
	}
}

func TestGetGivesUpAfterMaxAttempts(t *testing.T) {
	var calls atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()

	if _, err := newRetryClient(t, server.URL).Me(context.Background()); err == nil {
		t.Fatal("Me() error = nil, want error")
	}
	if got := calls.Load(); got != 3 {
		t.Errorf("requests = %d, want 3", got)
	}
}

func TestGetDoesNotRetryClientError(t *testing.T) {
	var calls atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()

	if _, err := newRetryClient(t, server.URL).Me(context.Background()); err == nil {
		t.Fatal("Me() error = nil, want error")
	}
	if got := calls.Load(); got != 1 {
		t.Errorf("requests = %d, want 1", got)
	}
}

func TestGetStopsWhenContextCancelled(t *testing.T) {
	var calls atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()

	c := New("test-key", server.URL)
	c.SetRetryPolicy(3, time.Hour)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	if _, err := c.Me(ctx); err == nil {
		t.Fatal("Me() error = nil, want error")
	}
	if got := calls.Load(); got != 1 {
		t.Errorf("requests = %d, want 1", got)
	}
}

func TestGetPagedRetriesPerPage(t *testing.T) {
	var calls atomic.Int64
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		// First page ok, second attempt fails once, then the last page.
		switch {
		case n == 1:
			w.Header().Set("Link", `<`+server.URL+`/users/1/accounts?page=2>; rel="next"`)
			w.Write([]byte(`[{"id":1}]`))
		case n == 2:
			w.WriteHeader(http.StatusTooManyRequests)
		default:
			w.Write([]byte(`[{"id":2}]`))
		}
	}))
	defer server.Close()

	accounts, err := newRetryClient(t, server.URL).Accounts(context.Background(), 1)
	if err != nil {
		t.Fatalf("Accounts() error = %v", err)
	}
	if len(accounts) != 2 {
		t.Fatalf("len(accounts) = %d, want 2", len(accounts))
	}
	if got := calls.Load(); got != 3 {
		t.Errorf("requests = %d, want 3", got)
	}
}

func pagedTransactions(t *testing.T, total int) *httptest.Server {
	t.Helper()
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		perPage, page := 30, 1
		if v, err := strconv.Atoi(q.Get("per_page")); err == nil {
			perPage = v
		}
		if v, err := strconv.Atoi(q.Get("page")); err == nil {
			page = v
		}
		txs := []Transaction{}
		for id := (page-1)*perPage + 1; id <= min(page*perPage, total); id++ {
			txs = append(txs, Transaction{ID: int64(id)})
		}
		if page*perPage < total {
			q.Set("page", strconv.Itoa(page+1))
			w.Header().Set("Link", `<`+server.URL+r.URL.Path+`?`+q.Encode()+`>; rel="next"`)
		}
		json.NewEncoder(w).Encode(txs)
	}))
	t.Cleanup(server.Close)
	return server
}

func TestTransactionsFetchesEveryPage(t *testing.T) {
	server := pagedTransactions(t, 2500)
	txs, err := newRetryClient(t, server.URL).Transactions(context.Background(), 1, "2026-01-01", "2026-12-31", "")
	if err != nil {
		t.Fatalf("Transactions() error = %v", err)
	}
	if len(txs) != 2500 {
		t.Errorf("len(txs) = %d, want 2500", len(txs))
	}
}

func TestTransactionsErrorsRatherThanTruncating(t *testing.T) {
	server := pagedTransactions(t, maxPages*transactionsPerPage+1)
	txs, err := newRetryClient(t, server.URL).Transactions(context.Background(), 1, "2026-01-01", "2026-12-31", "")
	if err == nil {
		t.Fatalf("Transactions() returned %d transactions and no error, want an error past the page cap", len(txs))
	}
}

func TestRetryAfter(t *testing.T) {
	tests := []struct {
		header string
		want   time.Duration
	}{
		{"", 0},
		{"5", 5 * time.Second},
		{" 2 ", 2 * time.Second},
		{"0", 0},
		{"-1", 0},
		{"9999", 0},
		{"Wed, 21 Oct 2026 07:28:00 GMT", 0},
	}
	for _, tt := range tests {
		if got := retryAfter(tt.header); got != tt.want {
			t.Errorf("retryAfter(%q) = %v, want %v", tt.header, got, tt.want)
		}
	}
}
