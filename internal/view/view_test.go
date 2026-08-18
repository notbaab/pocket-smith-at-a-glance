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
