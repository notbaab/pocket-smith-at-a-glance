package view

import (
	"database/sql"
	"testing"
	"time"

	"github.com/notbaab/psdash/internal/config"
	"github.com/notbaab/psdash/internal/store"
)

func TestBuildSortsOverBudgetFirst(t *testing.T) {
	snap := &store.Snapshot{
		BaseCurrency: "NZD",
		FetchedAt:    time.Now(),
		Budgets: []store.BudgetSample{
			{CategoryID: 1, Category: "A", Kind: "expense", Actual: 5000, Forecast: 10000, PeriodStart: "2026-08-01", PeriodEnd: "2026-08-31"},
			{CategoryID: 2, Category: "B", Kind: "expense", Actual: 12000, Forecast: 10000, PeriodStart: "2026-08-01", PeriodEnd: "2026-08-31"},
			{CategoryID: 3, Category: "C", Kind: "expense", Actual: 9000, Forecast: 10000, PeriodStart: "2026-08-01", PeriodEnd: "2026-08-31"},
		},
	}
	cfg := &config.Config{Location: time.UTC, RefreshInterval: 30 * time.Minute}

	page := Build(snap, store.Health{LastOK: true}, cfg)
	if len(page.Budgets) != 3 {
		t.Fatalf("len(Budgets) = %d, want 3", len(page.Budgets))
	}
	got := []string{page.Budgets[0].Category, page.Budgets[1].Category, page.Budgets[2].Category}
	want := []string{"B", "C", "A"}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("order = %v, want %v", got, want)
			break
		}
	}
	if page.Budgets[0].Status != "over" {
		t.Errorf("Budgets[0].Status = %q, want over", page.Budgets[0].Status)
	}
}

func TestBuildClampsBars(t *testing.T) {
	snap := &store.Snapshot{
		BaseCurrency: "NZD",
		FetchedAt:    time.Now(),
		Accounts: []store.AccountBalance{
			{AccountID: 1, Title: "Emergency Fund", Currency: "NZD", Balance: 200000, BalanceInBase: 200000,
				ExchangeRate: 1.0, BalanceDate: "2026-08-01", Goal: sql.NullInt64{Int64: 100000, Valid: true}},
		},
		Budgets: []store.BudgetSample{
			{CategoryID: 1, Category: "Groceries", Kind: "expense", Actual: 50000, Forecast: 10000, PeriodStart: "2026-08-01", PeriodEnd: "2026-08-31"},
		},
	}
	cfg := &config.Config{
		Location:        time.UTC,
		RefreshInterval: 30 * time.Minute,
	}

	page := Build(snap, store.Health{LastOK: true}, cfg)

	if page.Budgets[0].PctUsed != 500 {
		t.Errorf("PctUsed = %v, want 500", page.Budgets[0].PctUsed)
	}
	if page.Budgets[0].BarPct != 100 {
		t.Errorf("BarPct = %v, want 100", page.Budgets[0].BarPct)
	}

	if page.Savings[0].GoalPct != 200 {
		t.Errorf("GoalPct = %v, want 200", page.Savings[0].GoalPct)
	}
	if page.Savings[0].GoalBarPct != 100 {
		t.Errorf("GoalBarPct = %v, want 100", page.Savings[0].GoalBarPct)
	}
}

func TestBuildHidesFiltered(t *testing.T) {
	snap := &store.Snapshot{
		BaseCurrency: "NZD",
		FetchedAt:    time.Now(),
		Budgets: []store.BudgetSample{
			{CategoryID: 1, Category: "Groceries", Kind: "expense", Actual: 100, Forecast: 200, PeriodStart: "2026-08-01", PeriodEnd: "2026-08-31"},
			{CategoryID: 2, Category: "Hidden By ID", Kind: "expense", Actual: 100, Forecast: 200, PeriodStart: "2026-08-01", PeriodEnd: "2026-08-31"},
			{CategoryID: 3, Category: "Transfer", Kind: "expense", IsTransfer: true, Actual: 100, Forecast: 200, PeriodStart: "2026-08-01", PeriodEnd: "2026-08-31"},
			{CategoryID: 4, Category: "No Budget Set", Kind: "expense", Actual: 100, Forecast: 0, PeriodStart: "2026-08-01", PeriodEnd: "2026-08-31"},
		},
	}
	cfg := &config.Config{
		Location:        time.UTC,
		RefreshInterval: 30 * time.Minute,
		Budgets: config.Budgets{
			HideCategories:   []int64{2},
			HideTransfers:    true,
			HideZeroForecast: true,
		},
	}

	page := Build(snap, store.Health{LastOK: true}, cfg)
	if len(page.Budgets) != 1 {
		t.Fatalf("len(Budgets) = %d, want 1", len(page.Budgets))
	}
	if page.Budgets[0].Category != "Groceries" {
		t.Errorf("Budgets[0].Category = %q, want Groceries", page.Budgets[0].Category)
	}
}

func TestBuildConvertsForeignDelta(t *testing.T) {
	snap := &store.Snapshot{
		BaseCurrency: "NZD",
		FetchedAt:    time.Now(),
		Accounts: []store.AccountBalance{
			{AccountID: 1, Title: "NZD Savings", Currency: "NZD", Balance: 100000, BalanceInBase: 100000,
				ExchangeRate: 1.0, BalanceDate: "2026-08-01", MTDDelta: sql.NullInt64{Int64: 5000, Valid: true}},
			{AccountID: 2, Title: "USD Savings", Currency: "USD", Balance: 50000, BalanceInBase: 75000,
				ExchangeRate: 1.5, BalanceDate: "2026-08-01", MTDDelta: sql.NullInt64{Int64: 10000, Valid: true}},
		},
	}
	cfg := &config.Config{
		Location:        time.UTC,
		RefreshInterval: 30 * time.Minute,
	}

	page := Build(snap, store.Health{LastOK: true}, cfg)
	want := int64(5000 + 15000)
	if page.SavingsDelta.Minor != want {
		t.Errorf("SavingsDelta.Minor = %d, want %d", page.SavingsDelta.Minor, want)
	}
	if page.SavingsDelta.Currency != "NZD" {
		t.Errorf("SavingsDelta.Currency = %q, want NZD", page.SavingsDelta.Currency)
	}
}

func TestBuildSplitsHiddenAccounts(t *testing.T) {
	snap := &store.Snapshot{
		BaseCurrency: "NZD",
		FetchedAt:    time.Now(),
		Accounts: []store.AccountBalance{
			{AccountID: 1, Title: "Everyday", Currency: "NZD", Balance: 100000, BalanceInBase: 100000, ExchangeRate: 1.0, BalanceDate: "2026-08-01"},
			{AccountID: 2, Title: "Credit Card", Currency: "NZD", Balance: -50000, BalanceInBase: -50000, ExchangeRate: 1.0, BalanceDate: "2026-08-01", Hidden: true},
		},
	}
	cfg := &config.Config{Location: time.UTC, RefreshInterval: 30 * time.Minute}

	page := Build(snap, store.Health{LastOK: true}, cfg)
	if len(page.Savings) != 1 || page.Savings[0].ID != 1 {
		t.Errorf("Savings = %+v, want just account 1", page.Savings)
	}
	if len(page.Hidden) != 1 || page.Hidden[0].ID != 2 {
		t.Errorf("Hidden = %+v, want just account 2", page.Hidden)
	}
	if page.SavingsTotal.Minor != 100000 {
		t.Errorf("SavingsTotal.Minor = %d, want 100000 (hidden account excluded)", page.SavingsTotal.Minor)
	}
}

func TestBuildYearDelta(t *testing.T) {
	snap := &store.Snapshot{
		BaseCurrency: "NZD",
		FetchedAt:    time.Now(),
		Accounts: []store.AccountBalance{
			{AccountID: 1, Title: "NZD Savings", Currency: "NZD", Balance: 100000, BalanceInBase: 100000,
				ExchangeRate: 1.0, BalanceDate: "2026-08-01", YTDDelta: sql.NullInt64{Int64: 20000, Valid: true}},
			{AccountID: 2, Title: "USD Savings", Currency: "USD", Balance: 50000, BalanceInBase: 75000,
				ExchangeRate: 1.5, BalanceDate: "2026-08-01", YTDDelta: sql.NullInt64{Int64: 10000, Valid: true}},
		},
	}
	cfg := &config.Config{Location: time.UTC, RefreshInterval: 30 * time.Minute}

	page := Build(snap, store.Health{LastOK: true}, cfg)
	want := int64(20000 + 15000)
	if page.SavingsYearDelta.Minor != want {
		t.Errorf("SavingsYearDelta.Minor = %d, want %d", page.SavingsYearDelta.Minor, want)
	}
	if page.Savings[0].YearDelta.Minor != 20000 {
		t.Errorf("Savings[0].YearDelta.Minor = %d, want 20000", page.Savings[0].YearDelta.Minor)
	}
}

func TestBuildUsesSelectedDeltaSource(t *testing.T) {
	snap := &store.Snapshot{
		BaseCurrency: "NZD",
		FetchedAt:    time.Now(),
		Accounts: []store.AccountBalance{
			{AccountID: 1, Title: "Checking", Currency: "NZD", Balance: 100000, BalanceInBase: 100000,
				ExchangeRate: 1.0, BalanceDate: "2026-08-01", DeltaSource: "transactions",
				MTDDelta: sql.NullInt64{Int64: 5000, Valid: true}, YTDDelta: sql.NullInt64{Int64: 20000, Valid: true},
				MTDDeltaBalance: sql.NullInt64{Int64: 9999, Valid: true}, YTDDeltaBalance: sql.NullInt64{Int64: 8888, Valid: true}},
			{AccountID: 2, Title: "Investment", Currency: "NZD", Balance: 200000, BalanceInBase: 200000,
				ExchangeRate: 1.0, BalanceDate: "2026-08-01", DeltaSource: "balances",
				MTDDelta: sql.NullInt64{}, YTDDelta: sql.NullInt64{},
				MTDDeltaBalance: sql.NullInt64{Int64: 3000, Valid: true}, YTDDeltaBalance: sql.NullInt64{Int64: 15000, Valid: true}},
		},
	}
	cfg := &config.Config{Location: time.UTC, RefreshInterval: 30 * time.Minute}

	page := Build(snap, store.Health{LastOK: true}, cfg)

	var checking, investment *AccountRow
	for i := range page.Savings {
		switch page.Savings[i].ID {
		case 1:
			checking = &page.Savings[i]
		case 2:
			investment = &page.Savings[i]
		}
	}
	if checking == nil || investment == nil {
		t.Fatalf("expected accounts 1 and 2, got %+v", page.Savings)
	}

	if !checking.HasMonthDelta || checking.MonthDelta.Minor != 5000 {
		t.Errorf("checking MonthDelta = %+v (has=%v), want 5000", checking.MonthDelta, checking.HasMonthDelta)
	}
	if !checking.HasYearDelta || checking.YearDelta.Minor != 20000 {
		t.Errorf("checking YearDelta = %+v (has=%v), want 20000", checking.YearDelta, checking.HasYearDelta)
	}

	if !investment.HasMonthDelta || investment.MonthDelta.Minor != 3000 {
		t.Errorf("investment MonthDelta = %+v (has=%v), want 3000", investment.MonthDelta, investment.HasMonthDelta)
	}
	if !investment.HasYearDelta || investment.YearDelta.Minor != 15000 {
		t.Errorf("investment YearDelta = %+v (has=%v), want 15000", investment.YearDelta, investment.HasYearDelta)
	}

	wantDelta := int64(5000 + 3000)
	if page.SavingsDelta.Minor != wantDelta {
		t.Errorf("SavingsDelta.Minor = %d, want %d", page.SavingsDelta.Minor, wantDelta)
	}
	wantYearDelta := int64(20000 + 15000)
	if page.SavingsYearDelta.Minor != wantYearDelta {
		t.Errorf("SavingsYearDelta.Minor = %d, want %d", page.SavingsYearDelta.Minor, wantYearDelta)
	}
}

func TestBuildHasDeltaFlagsWhenMissing(t *testing.T) {
	snap := &store.Snapshot{
		BaseCurrency: "NZD",
		FetchedAt:    time.Now(),
		Accounts: []store.AccountBalance{
			{AccountID: 1, Title: "Investment", Currency: "NZD", Balance: 100000, BalanceInBase: 100000,
				ExchangeRate: 1.0, BalanceDate: "2026-08-01", DeltaSource: "balances"},
		},
	}
	cfg := &config.Config{Location: time.UTC, RefreshInterval: 30 * time.Minute}

	page := Build(snap, store.Health{LastOK: true}, cfg)
	if len(page.Savings) != 1 {
		t.Fatalf("len(Savings) = %d, want 1", len(page.Savings))
	}
	if page.Savings[0].HasMonthDelta {
		t.Error("HasMonthDelta = true, want false when no balance-diff reference exists yet")
	}
	if page.Savings[0].HasYearDelta {
		t.Error("HasYearDelta = true, want false when no balance-diff reference exists yet")
	}
}

func TestBuildIncomeStatusAlwaysIncome(t *testing.T) {
	snap := &store.Snapshot{
		BaseCurrency: "NZD",
		FetchedAt:    time.Now(),
		Budgets: []store.BudgetSample{
			{CategoryID: 1, Category: "Salary", Kind: "income", Actual: 15000, Forecast: 10000, PeriodStart: "2026-08-01", PeriodEnd: "2026-08-31"},
			{CategoryID: 2, Category: "Side gig", Kind: "income", Actual: 1000, Forecast: 10000, PeriodStart: "2026-08-01", PeriodEnd: "2026-08-31"},
			{CategoryID: 3, Category: "Rent", Kind: "expense", Actual: 15000, Forecast: 10000, PeriodStart: "2026-08-01", PeriodEnd: "2026-08-31"},
		},
	}
	cfg := &config.Config{Location: time.UTC, RefreshInterval: 30 * time.Minute}

	page := Build(snap, store.Health{LastOK: true}, cfg)
	for _, b := range page.Budgets {
		if b.Kind != "income" {
			continue
		}
		if b.Status != "income" {
			t.Errorf("%s Status = %q, want income (PctUsed=%v)", b.Category, b.Status, b.PctUsed)
		}
	}

	var rent *BudgetRow
	for i := range page.Budgets {
		if page.Budgets[i].Category == "Rent" {
			rent = &page.Budgets[i]
		}
	}
	if rent == nil || rent.Status != "over" {
		t.Errorf("Rent Status = %+v, want over", rent)
	}
}

func TestBuildStaleFlag(t *testing.T) {
	tests := []struct {
		name      string
		fetchedAt time.Time
		want      bool
	}{
		{"fresh", time.Now(), false},
		{"stale", time.Now().Add(-90 * time.Minute), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			snap := &store.Snapshot{BaseCurrency: "NZD", FetchedAt: tt.fetchedAt}
			cfg := &config.Config{Location: time.UTC, RefreshInterval: 30 * time.Minute}
			page := Build(snap, store.Health{LastOK: true}, cfg)
			if page.Stale != tt.want {
				t.Errorf("Stale = %v, want %v", page.Stale, tt.want)
			}
		})
	}
}
