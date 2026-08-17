package poller

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/notbaab/psdash/internal/config"
	"github.com/notbaab/psdash/internal/pocketsmith"
)

func loadFixture(t *testing.T, name string, v any) {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	if err := json.Unmarshal(data, v); err != nil {
		t.Fatalf("unmarshal fixture %s: %v", name, err)
	}
}

func TestTransformBudgetSignsArePositive(t *testing.T) {
	var pkgs []pocketsmith.BudgetPackage
	loadFixture(t, "budget.json", &pkgs)

	_, budgets := transformBudget(pkgs, "USD")
	if len(budgets) == 0 {
		t.Fatal("no budget rows produced from fixture")
	}
	hasExpense := false
	for _, b := range budgets {
		if b.Kind == "expense" {
			hasExpense = true
		}
		if b.Actual < 0 {
			t.Errorf("row %+v has negative Actual", b)
		}
		if b.Forecast < 0 {
			t.Errorf("row %+v has negative Forecast", b)
		}
	}
	if !hasExpense {
		t.Fatal("fixture produced no expense rows; recapture testdata/budget.json")
	}
}

func TestTransformBudgetSkipsNonCurrentPeriods(t *testing.T) {
	pkgs := []pocketsmith.BudgetPackage{
		{
			Category: &pocketsmith.Category{ID: 1, Title: "Rent"},
			Expense: &pocketsmith.BudgetSide{
				Periods: []pocketsmith.BudgetPeriod{
					{StartDate: "2025-01-01", EndDate: "2025-01-31", Current: false, ActualAmount: -100, ForecastAmount: -100},
					{StartDate: "2025-02-01", EndDate: "2025-02-28", Current: false, ActualAmount: -100, ForecastAmount: -100},
				},
			},
		},
	}

	_, budgets := transformBudget(pkgs, "USD")
	if len(budgets) != 0 {
		t.Errorf("len(budgets) = %d, want 0", len(budgets))
	}
}

func TestTransformBudgetHandlesNilSides(t *testing.T) {
	pkgs := []pocketsmith.BudgetPackage{
		{
			Category: &pocketsmith.Category{ID: 1, Title: "Groceries"},
			Income:   nil,
			Expense: &pocketsmith.BudgetSide{
				Periods: []pocketsmith.BudgetPeriod{
					{StartDate: "2025-01-01", EndDate: "2025-01-31", Current: true, ActualAmount: -50, ForecastAmount: -60},
				},
			},
		},
	}

	_, budgets := transformBudget(pkgs, "USD")
	if len(budgets) != 1 {
		t.Fatalf("len(budgets) = %d, want 1", len(budgets))
	}
	if budgets[0].Kind != "expense" {
		t.Errorf("Kind = %q, want expense", budgets[0].Kind)
	}
}

func TestTransformAccountsExchangeRate(t *testing.T) {
	rate := 0.61
	accts := []pocketsmith.Account{
		{ID: 1, Title: "Checking", CurrencyCode: "usd", CurrentBalanceExchangeRate: nil},
		{ID: 2, Title: "Foreign", CurrencyCode: "gbp", CurrentBalanceExchangeRate: &rate},
	}
	cfg := &config.Config{}

	_, balances := transformAccounts(accts, "usd", cfg, nil)
	byID := map[int64]float64{}
	for _, b := range balances {
		byID[b.AccountID] = b.ExchangeRate
	}
	if byID[1] != 1.0 {
		t.Errorf("base-currency account exchange rate = %v, want 1.0", byID[1])
	}
	if byID[2] != 0.61 {
		t.Errorf("foreign account exchange rate = %v, want 0.61", byID[2])
	}
}

func TestTransformAccountsMTDOnlyForConfigured(t *testing.T) {
	accts := []pocketsmith.Account{
		{ID: 1, Title: "Savings", CurrencyCode: "usd"},
		{ID: 2, Title: "Checking", CurrencyCode: "usd"},
	}
	cfg := &config.Config{SavingsAccounts: []config.SavingsAccount{{ID: 1, Label: "Savings"}}}
	mtd := map[int64]int64{1: 500}

	_, balances := transformAccounts(accts, "usd", cfg, mtd)
	validCount := 0
	for _, b := range balances {
		if b.MTDDelta.Valid {
			validCount++
			if b.AccountID != 1 {
				t.Errorf("MTDDelta.Valid on unconfigured account %d", b.AccountID)
			}
		}
	}
	if validCount != 1 {
		t.Errorf("validCount = %d, want 1", validCount)
	}
}

func TestSumTransactions(t *testing.T) {
	txs := []pocketsmith.Transaction{
		{Amount: -12.34},
		{Amount: 100.00},
	}
	got := sumTransactions(txs, "NZD")
	if got != 8766 {
		t.Errorf("sumTransactions() = %d, want 8766", got)
	}
}

func TestTransformNonBaseCurrency(t *testing.T) {
	accts := []pocketsmith.Account{
		{ID: 1, Title: "US Savings", CurrencyCode: "usd", CurrentBalance: 100, CurrentBalanceInBaseCurrency: 150},
	}
	cfg := &config.Config{}

	rows, balances := transformAccounts(accts, "nzd", cfg, nil)
	if rows[0].Currency != "USD" {
		t.Errorf("AccountRow.Currency = %q, want USD", rows[0].Currency)
	}
	if balances[0].Balance != 10000 {
		t.Errorf("Balance = %d, want 10000", balances[0].Balance)
	}
	if balances[0].BalanceInBase != 15000 {
		t.Errorf("BalanceInBase = %d, want 15000", balances[0].BalanceInBase)
	}
}
