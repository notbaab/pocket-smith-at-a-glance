package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func newTxStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func TestSumTransactionsWindows(t *testing.T) {
	st := newTxStore(t)
	ctx := context.Background()

	rows := []TransactionRow{
		{ID: 1, Date: "2026-01-15", Amount: 10000, UpdatedAt: "2026-01-15T00:00:00Z"},
		{ID: 2, Date: "2026-07-31", Amount: -2000, UpdatedAt: "2026-07-31T00:00:00Z"},
		{ID: 3, Date: "2026-08-01", Amount: 5000, UpdatedAt: "2026-08-01T00:00:00Z"},
		{ID: 4, Date: "2026-08-15", Amount: -1234, UpdatedAt: "2026-08-15T00:00:00Z"},
	}
	if err := st.ReplaceTransactionWindow(ctx, 42, "2026-01-01", "2026-08-18", rows, time.Now()); err != nil {
		t.Fatalf("ReplaceTransactionWindow() error = %v", err)
	}

	ytd, err := st.SumTransactions(ctx, 42, "2026-01-01", "2026-08-18")
	if err != nil {
		t.Fatalf("SumTransactions() error = %v", err)
	}
	if ytd != 11766 {
		t.Errorf("YTD sum = %d, want 11766", ytd)
	}

	mtd, err := st.SumTransactions(ctx, 42, "2026-08-01", "2026-08-18")
	if err != nil {
		t.Fatalf("SumTransactions() error = %v", err)
	}
	if mtd != 3766 {
		t.Errorf("MTD sum = %d, want 3766", mtd)
	}
}

func TestSumTransactionsIsPerAccount(t *testing.T) {
	st := newTxStore(t)
	ctx := context.Background()

	if err := st.ReplaceTransactionWindow(ctx, 1, "2026-01-01", "2026-12-31",
		[]TransactionRow{{ID: 1, Date: "2026-03-01", Amount: 100, UpdatedAt: "2026-03-01T00:00:00Z"}}, time.Now()); err != nil {
		t.Fatalf("ReplaceTransactionWindow(1) error = %v", err)
	}
	if err := st.ReplaceTransactionWindow(ctx, 2, "2026-01-01", "2026-12-31",
		[]TransactionRow{{ID: 2, Date: "2026-03-01", Amount: 900, UpdatedAt: "2026-03-01T00:00:00Z"}}, time.Now()); err != nil {
		t.Fatalf("ReplaceTransactionWindow(2) error = %v", err)
	}

	got, err := st.SumTransactions(ctx, 1, "2026-01-01", "2026-12-31")
	if err != nil {
		t.Fatalf("SumTransactions() error = %v", err)
	}
	if got != 100 {
		t.Errorf("sum for account 1 = %d, want 100", got)
	}
}

func TestSumTransactionsEmptyIsZero(t *testing.T) {
	st := newTxStore(t)
	got, err := st.SumTransactions(context.Background(), 99, "2026-01-01", "2026-12-31")
	if err != nil {
		t.Fatalf("SumTransactions() error = %v", err)
	}
	if got != 0 {
		t.Errorf("sum = %d, want 0", got)
	}
}

func TestReplaceTransactionWindowDropsMissingRows(t *testing.T) {
	st := newTxStore(t)
	ctx := context.Background()
	now := time.Now()

	first := []TransactionRow{
		{ID: 1, Date: "2026-02-01", Amount: 100, UpdatedAt: "2026-02-01T00:00:00Z"},
		{ID: 2, Date: "2026-02-02", Amount: 200, UpdatedAt: "2026-02-02T00:00:00Z"},
	}
	if err := st.ReplaceTransactionWindow(ctx, 1, "2026-01-01", "2026-12-31", first, now); err != nil {
		t.Fatalf("ReplaceTransactionWindow() error = %v", err)
	}
	// Transaction 2 is gone upstream.
	if err := st.ReplaceTransactionWindow(ctx, 1, "2026-01-01", "2026-12-31", first[:1], now); err != nil {
		t.Fatalf("ReplaceTransactionWindow() error = %v", err)
	}

	got, err := st.SumTransactions(ctx, 1, "2026-01-01", "2026-12-31")
	if err != nil {
		t.Fatalf("SumTransactions() error = %v", err)
	}
	if got != 100 {
		t.Errorf("sum = %d, want 100 (the removed transaction must be dropped)", got)
	}
}

func TestReplaceTransactionWindowLeavesOtherWindows(t *testing.T) {
	st := newTxStore(t)
	ctx := context.Background()
	now := time.Now()

	// A transaction from last year, outside the window being rebuilt.
	if err := st.ReplaceTransactionWindow(ctx, 1, "2025-01-01", "2025-12-31",
		[]TransactionRow{{ID: 9, Date: "2025-06-01", Amount: 700, UpdatedAt: "2025-06-01T00:00:00Z"}}, now); err != nil {
		t.Fatalf("ReplaceTransactionWindow(2025) error = %v", err)
	}
	if err := st.ReplaceTransactionWindow(ctx, 1, "2026-01-01", "2026-12-31",
		[]TransactionRow{{ID: 1, Date: "2026-02-01", Amount: 100, UpdatedAt: "2026-02-01T00:00:00Z"}}, now); err != nil {
		t.Fatalf("ReplaceTransactionWindow(2026) error = %v", err)
	}

	got, err := st.SumTransactions(ctx, 1, "2025-01-01", "2025-12-31")
	if err != nil {
		t.Fatalf("SumTransactions() error = %v", err)
	}
	if got != 700 {
		t.Errorf("2025 sum = %d, want 700 (rebuilding 2026 must not touch it)", got)
	}
}

func TestApplyTransactionUpdatesAdvancesWatermark(t *testing.T) {
	st := newTxStore(t)
	ctx := context.Background()

	if err := st.ReplaceTransactionWindow(ctx, 1, "2026-01-01", "2026-08-18",
		[]TransactionRow{{ID: 1, Date: "2026-08-01", Amount: 100, UpdatedAt: "2026-08-01T00:00:00Z"}}, time.Now()); err != nil {
		t.Fatalf("ReplaceTransactionWindow() error = %v", err)
	}
	if err := st.ApplyTransactionUpdates(ctx, 1, "2026-08-19",
		[]TransactionRow{{ID: 2, Date: "2026-08-19", Amount: 50, UpdatedAt: "2026-08-19T00:00:00Z"}}); err != nil {
		t.Fatalf("ApplyTransactionUpdates() error = %v", err)
	}

	state, err := st.TransactionSyncState(ctx, 1)
	if err != nil {
		t.Fatalf("TransactionSyncState() error = %v", err)
	}
	if state.Watermark != "2026-08-19T00:00:00Z" {
		t.Errorf("Watermark = %q, want 2026-08-19T00:00:00Z", state.Watermark)
	}
	if state.WindowEnd != "2026-08-19" {
		t.Errorf("WindowEnd = %q, want 2026-08-19", state.WindowEnd)
	}
}

func TestApplyTransactionUpdatesNeverRewindsWatermark(t *testing.T) {
	st := newTxStore(t)
	ctx := context.Background()

	if err := st.ReplaceTransactionWindow(ctx, 1, "2026-01-01", "2026-08-18",
		[]TransactionRow{{ID: 1, Date: "2026-08-10", Amount: 100, UpdatedAt: "2026-08-10T00:00:00Z"}}, time.Now()); err != nil {
		t.Fatalf("ReplaceTransactionWindow() error = %v", err)
	}
	// An older edit arriving late must not pull the watermark back.
	if err := st.ApplyTransactionUpdates(ctx, 1, "2026-08-18",
		[]TransactionRow{{ID: 2, Date: "2026-08-02", Amount: 50, UpdatedAt: "2026-08-05T00:00:00Z"}}); err != nil {
		t.Fatalf("ApplyTransactionUpdates() error = %v", err)
	}

	state, err := st.TransactionSyncState(ctx, 1)
	if err != nil {
		t.Fatalf("TransactionSyncState() error = %v", err)
	}
	if state.Watermark != "2026-08-10T00:00:00Z" {
		t.Errorf("Watermark = %q, want it held at 2026-08-10T00:00:00Z", state.Watermark)
	}
}

func TestTransactionSyncStateMissing(t *testing.T) {
	st := newTxStore(t)
	state, err := st.TransactionSyncState(context.Background(), 404)
	if err != nil {
		t.Fatalf("TransactionSyncState() error = %v", err)
	}
	if state.Exists {
		t.Error("Exists = true for an unsynced account, want false")
	}
	if !state.NeedsFullSync("2026-01-01", 24*time.Hour, time.Now()) {
		t.Error("NeedsFullSync() = false for an unsynced account, want true")
	}
}

func TestNeedsFullSync(t *testing.T) {
	now := time.Date(2026, 8, 18, 12, 0, 0, 0, time.UTC)
	synced := SyncState{
		Exists:      true,
		WindowStart: "2026-01-01",
		Watermark:   "2026-08-18T00:00:00Z",
		FullSyncAt:  now.Add(-time.Hour),
	}

	tests := []struct {
		name        string
		state       SyncState
		windowStart string
		want        bool
	}{
		{"fresh full sync", synced, "2026-01-01", false},
		{"stale full sync", func() SyncState {
			s := synced
			s.FullSyncAt = now.Add(-25 * time.Hour)
			return s
		}(), "2026-01-01", true},
		{"window start moved", synced, "2027-01-01", true},
		{"no watermark", func() SyncState {
			s := synced
			s.Watermark = ""
			return s
		}(), "2026-01-01", true},
		{"never synced", SyncState{}, "2026-01-01", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.state.NeedsFullSync(tt.windowStart, 24*time.Hour, now); got != tt.want {
				t.Errorf("NeedsFullSync() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestAccountDeltaSources(t *testing.T) {
	st := newTxStore(t)
	ctx := context.Background()

	if _, err := st.DB().Exec(`INSERT INTO accounts (id, title, type, currency, first_seen, last_seen)
		VALUES (1, 'A', 'bank', 'NZD', '2026-01-01', '2026-01-01'), (2, 'B', 'bank', 'NZD', '2026-01-01', '2026-01-01')`); err != nil {
		t.Fatalf("seed accounts: %v", err)
	}
	if err := st.SetAccountDeltaSource(ctx, 2, "balances"); err != nil {
		t.Fatalf("SetAccountDeltaSource() error = %v", err)
	}

	sources, err := st.AccountDeltaSources(ctx)
	if err != nil {
		t.Fatalf("AccountDeltaSources() error = %v", err)
	}
	if sources[2] != "balances" {
		t.Errorf("sources[2] = %q, want balances", sources[2])
	}
	if got, ok := sources[1]; ok && got == "balances" {
		t.Errorf("sources[1] = %q, want the transactions default", got)
	}
}
