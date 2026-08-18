package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

func TestOpenMigrates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "t.db")

	s1, err := Open(path)
	if err != nil {
		t.Fatalf("first Open() error = %v", err)
	}
	if err := s1.Close(); err != nil {
		t.Fatalf("first Close() error = %v", err)
	}

	s2, err := Open(path)
	if err != nil {
		t.Fatalf("second Open() error = %v", err)
	}
	if err := s2.Close(); err != nil {
		t.Fatalf("second Close() error = %v", err)
	}
}

func openTestStore(t *testing.T) *Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "t.db")
	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func samplePoll(trigger string, checkingBalance int64) PollResult {
	now := time.Now().UTC()
	return PollResult{
		StartedAt:    now,
		FinishedAt:   now,
		Trigger:      trigger,
		UserID:       1,
		BaseCurrency: "NZD",
		Accounts: []AccountRow{
			{ID: 1, Title: "Checking", Type: "transaction", Currency: "NZD"},
			{ID: 2, Title: "Savings USD", Type: "transaction", Currency: "USD"},
		},
		Categories: []CategoryRow{
			{ID: 10, Title: "Groceries", IsTransfer: false},
			{ID: 11, Title: "Salary", IsTransfer: false},
			{ID: 12, Title: "Transfer", IsTransfer: true},
		},
		Balances: []BalanceRow{
			{AccountID: 1, Balance: checkingBalance, BalanceInBase: checkingBalance, ExchangeRate: 1.0,
				BalanceDate: "2026-08-01", MTDDelta: sql.NullInt64{Int64: 500, Valid: true}, YTDDelta: sql.NullInt64{Int64: 5000, Valid: true}},
			{AccountID: 2, Balance: 50000, BalanceInBase: 75000, ExchangeRate: 1.5,
				BalanceDate: "2026-08-01", MTDDelta: sql.NullInt64{}, YTDDelta: sql.NullInt64{}},
		},
		Budgets: []BudgetRow{
			{CategoryID: 10, Kind: "expense", Actual: 20000, Forecast: 30000, PeriodStart: "2026-08-01", PeriodEnd: "2026-08-31"},
			{CategoryID: 11, Kind: "income", Actual: 500000, Forecast: 500000, PeriodStart: "2026-08-01", PeriodEnd: "2026-08-31"},
			{CategoryID: 12, Kind: "expense", Actual: 1000, Forecast: 0, PeriodStart: "2026-08-01", PeriodEnd: "2026-08-31"},
		},
		Summary: &SummaryRow{
			IncomeActual: 500000, IncomeForecast: 500000,
			ExpenseActual: 21000, ExpenseForecast: 30000,
			PeriodStart: "2026-08-01", PeriodEnd: "2026-08-31",
		},
	}
}

func TestRecordPollRoundTrip(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	pollID, err := s.RecordPoll(ctx, samplePoll("startup", 100000))
	if err != nil {
		t.Fatalf("RecordPoll() error = %v", err)
	}

	snap, err := s.LatestSnapshot(ctx)
	if err != nil {
		t.Fatalf("LatestSnapshot() error = %v", err)
	}
	if !snap.HasData {
		t.Fatal("HasData = false, want true")
	}
	if snap.PollID != pollID {
		t.Errorf("PollID = %d, want %d", snap.PollID, pollID)
	}
	if snap.BaseCurrency != "NZD" {
		t.Errorf("BaseCurrency = %q, want NZD", snap.BaseCurrency)
	}
	if len(snap.Accounts) != 2 {
		t.Fatalf("len(Accounts) = %d, want 2", len(snap.Accounts))
	}

	var nzd, usd *AccountBalance
	for i := range snap.Accounts {
		switch snap.Accounts[i].AccountID {
		case 1:
			nzd = &snap.Accounts[i]
		case 2:
			usd = &snap.Accounts[i]
		}
	}
	if nzd == nil || usd == nil {
		t.Fatalf("expected accounts 1 and 2, got %+v", snap.Accounts)
	}
	if nzd.Balance != 100000 || nzd.ExchangeRate != 1.0 {
		t.Errorf("nzd account = %+v", nzd)
	}
	if !nzd.MTDDelta.Valid || nzd.MTDDelta.Int64 != 500 {
		t.Errorf("nzd MTDDelta = %+v, want valid 500", nzd.MTDDelta)
	}
	if !nzd.YTDDelta.Valid || nzd.YTDDelta.Int64 != 5000 {
		t.Errorf("nzd YTDDelta = %+v, want valid 5000", nzd.YTDDelta)
	}
	if usd.ExchangeRate != 1.5 {
		t.Errorf("usd ExchangeRate = %v, want 1.5", usd.ExchangeRate)
	}
	if usd.MTDDelta.Valid {
		t.Errorf("usd MTDDelta.Valid = true, want false")
	}
	if usd.YTDDelta.Valid {
		t.Errorf("usd YTDDelta.Valid = true, want false")
	}

	if len(snap.Budgets) != 3 {
		t.Errorf("len(Budgets) = %d, want 3", len(snap.Budgets))
	}
	if snap.Summary == nil {
		t.Fatal("Summary = nil, want non-nil")
	}
	if snap.Summary.IncomeActual != 500000 || snap.Summary.ExpenseActual != 21000 {
		t.Errorf("Summary = %+v", snap.Summary)
	}
}

func countRows(t *testing.T, s *Store, table string) int {
	t.Helper()
	var n int
	if err := s.db.QueryRow(fmt.Sprintf("SELECT COUNT(*) FROM %s", table)).Scan(&n); err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return n
}

func TestFailedPollWritesOnlyPollRow(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	goodPollID, err := s.RecordPoll(ctx, samplePoll("startup", 100000))
	if err != nil {
		t.Fatalf("RecordPoll() error = %v", err)
	}

	tables := []string{"polls", "accounts", "balance_samples", "categories", "budget_samples", "summary_samples"}
	before := make(map[string]int)
	for _, tbl := range tables {
		before[tbl] = countRows(t, s, tbl)
	}

	failed := PollResult{
		StartedAt:  time.Now().UTC(),
		FinishedAt: time.Now().UTC(),
		Trigger:    "ticker",
		Err:        errors.New("boom"),
	}
	if _, err := s.RecordPoll(ctx, failed); err != nil {
		t.Fatalf("RecordPoll(failed) error = %v", err)
	}

	for _, tbl := range tables {
		after := countRows(t, s, tbl)
		if tbl == "polls" {
			if after != before[tbl]+1 {
				t.Errorf("polls count = %d, want %d", after, before[tbl]+1)
			}
			continue
		}
		if after != before[tbl] {
			t.Errorf("%s count changed: before %d, after %d", tbl, before[tbl], after)
		}
	}

	snap, err := s.LatestSnapshot(ctx)
	if err != nil {
		t.Fatalf("LatestSnapshot() error = %v", err)
	}
	if snap.PollID != goodPollID {
		t.Errorf("PollID = %d, want previous successful poll %d", snap.PollID, goodPollID)
	}
}

func TestTwoPollsBothRetained(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	if _, err := s.RecordPoll(ctx, samplePoll("startup", 100000)); err != nil {
		t.Fatalf("RecordPoll() 1 error = %v", err)
	}
	secondPollID, err := s.RecordPoll(ctx, samplePoll("ticker", 200000))
	if err != nil {
		t.Fatalf("RecordPoll() 2 error = %v", err)
	}

	n := countRows(t, s, "balance_samples")
	if n != 2*2 {
		t.Errorf("balance_samples count = %d, want %d", n, 2*2)
	}

	snap, err := s.LatestSnapshot(ctx)
	if err != nil {
		t.Fatalf("LatestSnapshot() error = %v", err)
	}
	if snap.PollID != secondPollID {
		t.Errorf("PollID = %d, want %d", snap.PollID, secondPollID)
	}
	for _, a := range snap.Accounts {
		if a.AccountID == 1 && a.Balance != 200000 {
			t.Errorf("checking balance = %d, want 200000 (from second poll)", a.Balance)
		}
	}
}

func TestHealthConsecutiveFailures(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	if _, err := s.RecordPoll(ctx, samplePoll("startup", 100000)); err != nil {
		t.Fatalf("RecordPoll() success error = %v", err)
	}
	fail := func() {
		r := PollResult{StartedAt: time.Now().UTC(), FinishedAt: time.Now().UTC(), Trigger: "ticker", Err: errors.New("boom")}
		if _, err := s.RecordPoll(ctx, r); err != nil {
			t.Fatalf("RecordPoll(failed) error = %v", err)
		}
	}
	fail()
	fail()

	h, err := s.Health(ctx)
	if err != nil {
		t.Fatalf("Health() error = %v", err)
	}
	if h.ConsecutiveFailures != 2 {
		t.Errorf("ConsecutiveFailures = %d, want 2", h.ConsecutiveFailures)
	}
	if h.LastOK {
		t.Error("LastOK = true, want false")
	}
	if h.LastError == "" {
		t.Error("LastError is empty, want non-empty")
	}
}

func TestAccountPrefsRoundTrip(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	if _, err := s.RecordPoll(ctx, samplePoll("startup", 100000)); err != nil {
		t.Fatalf("RecordPoll() error = %v", err)
	}

	snap, err := s.LatestSnapshot(ctx)
	if err != nil {
		t.Fatalf("LatestSnapshot() error = %v", err)
	}
	for _, a := range snap.Accounts {
		if a.Hidden {
			t.Errorf("account %d Hidden = true before any prefs set", a.AccountID)
		}
		if a.Goal.Valid {
			t.Errorf("account %d Goal = %+v, want invalid", a.AccountID, a.Goal)
		}
	}

	if err := s.SetAccountHidden(ctx, 2, true); err != nil {
		t.Fatalf("SetAccountHidden() error = %v", err)
	}
	if err := s.SetAccountGoal(ctx, 1, sql.NullInt64{Int64: 150000, Valid: true}); err != nil {
		t.Fatalf("SetAccountGoal() error = %v", err)
	}

	snap, err = s.LatestSnapshot(ctx)
	if err != nil {
		t.Fatalf("LatestSnapshot() error = %v", err)
	}
	var acct1, acct2 *AccountBalance
	for i := range snap.Accounts {
		switch snap.Accounts[i].AccountID {
		case 1:
			acct1 = &snap.Accounts[i]
		case 2:
			acct2 = &snap.Accounts[i]
		}
	}
	if acct1 == nil || acct2 == nil {
		t.Fatalf("expected accounts 1 and 2, got %+v", snap.Accounts)
	}
	if acct1.Hidden {
		t.Error("account 1 Hidden = true, want false")
	}
	if !acct1.Goal.Valid || acct1.Goal.Int64 != 150000 {
		t.Errorf("account 1 Goal = %+v, want valid 150000", acct1.Goal)
	}
	if !acct2.Hidden {
		t.Error("account 2 Hidden = false, want true")
	}
	if acct2.Goal.Valid {
		t.Errorf("account 2 Goal = %+v, want invalid", acct2.Goal)
	}

	if err := s.SetAccountHidden(ctx, 2, false); err != nil {
		t.Fatalf("SetAccountHidden(restore) error = %v", err)
	}
	if err := s.SetAccountGoal(ctx, 1, sql.NullInt64{}); err != nil {
		t.Fatalf("SetAccountGoal(clear) error = %v", err)
	}

	snap, err = s.LatestSnapshot(ctx)
	if err != nil {
		t.Fatalf("LatestSnapshot() error = %v", err)
	}
	for _, a := range snap.Accounts {
		if a.AccountID == 2 && a.Hidden {
			t.Error("account 2 Hidden = true after restore, want false")
		}
		if a.AccountID == 1 && a.Goal.Valid {
			t.Errorf("account 1 Goal = %+v after clear, want invalid", a.Goal)
		}
	}
}

func TestPruneLeavesArchiveIntact(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	var pollIDs []int64
	for i := 0; i < 5; i++ {
		id, err := s.RecordPoll(ctx, samplePoll("ticker", int64(100000+i)))
		if err != nil {
			t.Fatalf("RecordPoll() %d error = %v", i, err)
		}
		pollIDs = append(pollIDs, id)
	}

	old := time.Now().UTC().Add(-10 * 24 * time.Hour).Format(time.RFC3339)
	for _, id := range pollIDs[:3] {
		if _, err := s.db.ExecContext(ctx, `UPDATE polls SET started_at = ? WHERE id = ?`, old, id); err != nil {
			t.Fatalf("backdate poll %d: %v", id, err)
		}
	}

	balancesBefore := countRows(t, s, "balance_samples")
	budgetsBefore := countRows(t, s, "budget_samples")

	if _, err := s.Prune(ctx, 1); err != nil {
		t.Fatalf("Prune() error = %v", err)
	}

	if got := countRows(t, s, "balance_samples"); got != balancesBefore {
		t.Errorf("balance_samples count = %d, want unchanged %d", got, balancesBefore)
	}
	if got := countRows(t, s, "budget_samples"); got >= budgetsBefore {
		t.Errorf("budget_samples count = %d, want dropped below %d", got, budgetsBefore)
	}
}

func TestPruneNeverDeletesLatest(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	var pollIDs []int64
	for i := 0; i < 3; i++ {
		id, err := s.RecordPoll(ctx, samplePoll("ticker", int64(100000+i)))
		if err != nil {
			t.Fatalf("RecordPoll() %d error = %v", i, err)
		}
		pollIDs = append(pollIDs, id)
	}

	old := time.Now().UTC().Add(-100 * 24 * time.Hour).Format(time.RFC3339)
	for _, id := range pollIDs {
		if _, err := s.db.ExecContext(ctx, `UPDATE polls SET started_at = ? WHERE id = ?`, old, id); err != nil {
			t.Fatalf("backdate poll %d: %v", id, err)
		}
	}

	budgetsBefore := countRows(t, s, "budget_samples")
	summaryBefore := countRows(t, s, "summary_samples")

	n, err := s.Prune(ctx, 0)
	if err != nil {
		t.Fatalf("Prune() error = %v", err)
	}
	if n != 0 {
		t.Errorf("Prune() rows = %d, want 0", n)
	}
	if got := countRows(t, s, "budget_samples"); got != budgetsBefore {
		t.Errorf("budget_samples count = %d, want unchanged %d", got, budgetsBefore)
	}
	if got := countRows(t, s, "summary_samples"); got != summaryBefore {
		t.Errorf("summary_samples count = %d, want unchanged %d", got, summaryBefore)
	}

	latestID := pollIDs[len(pollIDs)-1]
	var n2 int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM budget_samples WHERE poll_id = ?`, latestID).Scan(&n2); err != nil {
		t.Fatalf("count latest budget_samples: %v", err)
	}
	if n2 == 0 {
		t.Error("latest poll's budget_samples rows were deleted")
	}
}

func TestRecordMonthEndIdempotent(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	if _, err := s.RecordPoll(ctx, samplePoll("startup", 100000)); err != nil {
		t.Fatalf("RecordPoll() error = %v", err)
	}

	month := time.Now().UTC().Format("2006-01")

	if err := s.RecordMonthEnd(ctx, month); err != nil {
		t.Fatalf("RecordMonthEnd() 1 error = %v", err)
	}
	first := countRows(t, s, "month_end_balances")
	if first != 2 {
		t.Fatalf("month_end_balances count = %d, want 2", first)
	}

	if err := s.RecordMonthEnd(ctx, month); err != nil {
		t.Fatalf("RecordMonthEnd() 2 error = %v", err)
	}
	second := countRows(t, s, "month_end_balances")
	if second != first {
		t.Errorf("month_end_balances count = %d after second call, want unchanged %d", second, first)
	}
}

func TestRecordPollComputesBalanceDiffDeltas(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	if _, err := s.RecordPoll(ctx, samplePoll("startup", 100000)); err != nil {
		t.Fatalf("seed RecordPoll() error = %v", err)
	}

	if _, err := s.db.ExecContext(ctx, `
		INSERT INTO month_end_balances (month, account_id, balance, balance_in_base, exchange_rate, recorded_at)
		VALUES ('2026-07', 1, 80000, 80000, 1.0, '2026-07-31T00:00:00Z'),
		       ('2025-12', 1, 60000, 60000, 1.0, '2025-12-31T00:00:00Z')
	`); err != nil {
		t.Fatalf("seed month_end_balances: %v", err)
	}

	r := samplePoll("ticker", 100000)
	r.PrevMonth = "2026-07"
	r.YearStartMonth = "2025-12"
	pollID, err := s.RecordPoll(ctx, r)
	if err != nil {
		t.Fatalf("RecordPoll() error = %v", err)
	}

	var mtd, ytd sql.NullInt64
	if err := s.db.QueryRow(`
		SELECT mtd_delta_balance, ytd_delta_balance FROM balance_samples WHERE poll_id = ? AND account_id = 1
	`, pollID).Scan(&mtd, &ytd); err != nil {
		t.Fatalf("query balance_samples: %v", err)
	}
	if !mtd.Valid || mtd.Int64 != 20000 {
		t.Errorf("mtd_delta_balance = %+v, want valid 20000", mtd)
	}
	if !ytd.Valid || ytd.Int64 != 40000 {
		t.Errorf("ytd_delta_balance = %+v, want valid 40000", ytd)
	}
}

func TestRecordPollBalanceDiffNullWithoutReference(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	r := samplePoll("startup", 100000)
	r.PrevMonth = "2026-07"
	r.YearStartMonth = "2025-12"
	pollID, err := s.RecordPoll(ctx, r)
	if err != nil {
		t.Fatalf("RecordPoll() error = %v", err)
	}

	var mtd, ytd sql.NullInt64
	if err := s.db.QueryRow(`
		SELECT mtd_delta_balance, ytd_delta_balance FROM balance_samples WHERE poll_id = ? AND account_id = 1
	`, pollID).Scan(&mtd, &ytd); err != nil {
		t.Fatalf("query balance_samples: %v", err)
	}
	if mtd.Valid {
		t.Errorf("mtd_delta_balance = %+v, want invalid", mtd)
	}
	if ytd.Valid {
		t.Errorf("ytd_delta_balance = %+v, want invalid", ytd)
	}
}

func TestSetAccountOrder(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	if _, err := s.RecordPoll(ctx, samplePoll("startup", 100000)); err != nil {
		t.Fatalf("RecordPoll() error = %v", err)
	}

	snap, err := s.LatestSnapshot(ctx)
	if err != nil {
		t.Fatalf("LatestSnapshot() error = %v", err)
	}
	if len(snap.Accounts) != 2 || snap.Accounts[0].AccountID != 1 || snap.Accounts[1].AccountID != 2 {
		t.Fatalf("initial order = %+v, want [1, 2] (natural account id order)", snap.Accounts)
	}

	if err := s.SetAccountOrder(ctx, []int64{2, 1}); err != nil {
		t.Fatalf("SetAccountOrder() error = %v", err)
	}

	snap, err = s.LatestSnapshot(ctx)
	if err != nil {
		t.Fatalf("LatestSnapshot() error = %v", err)
	}
	if len(snap.Accounts) != 2 || snap.Accounts[0].AccountID != 2 || snap.Accounts[1].AccountID != 1 {
		t.Fatalf("reordered = %+v, want [2, 1]", snap.Accounts)
	}
}

func TestPollErrorNeverContainsKey(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	wrapped := fmt.Errorf("request failed: %w", errors.New("boom"))
	r := PollResult{StartedAt: time.Now().UTC(), FinishedAt: time.Now().UTC(), Trigger: "startup", Err: wrapped}
	pollID, err := s.RecordPoll(ctx, r)
	if err != nil {
		t.Fatalf("RecordPoll() error = %v", err)
	}

	var stored sql.NullString
	if err := s.db.QueryRow(`SELECT error FROM polls WHERE id = ?`, pollID).Scan(&stored); err != nil {
		t.Fatalf("query error column: %v", err)
	}
	if !stored.Valid || stored.String != wrapped.Error() {
		t.Errorf("stored error = %+v, want %q", stored, wrapped.Error())
	}
}
