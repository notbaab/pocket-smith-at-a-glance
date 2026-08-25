package poller

import (
	"encoding/json"
	"os"
	"testing"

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
	_, balances := transformAccounts(accts, "usd", nil, nil)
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

func TestTransformAccountsMTDOnlyWhenPresentInMap(t *testing.T) {
	accts := []pocketsmith.Account{
		{ID: 1, Title: "Savings", CurrencyCode: "usd"},
		{ID: 2, Title: "Checking", CurrencyCode: "usd"},
	}
	mtd := map[int64]int64{1: 500}

	_, balances := transformAccounts(accts, "usd", mtd, nil)
	validCount := 0
	for _, b := range balances {
		if b.MTDDelta.Valid {
			validCount++
			if b.AccountID != 1 {
				t.Errorf("MTDDelta.Valid on account %d not present in mtd map", b.AccountID)
			}
		}
	}
	if validCount != 1 {
		t.Errorf("validCount = %d, want 1", validCount)
	}
}

func TestTransactionRows(t *testing.T) {
	txs := []pocketsmith.Transaction{
		{ID: 1, Date: "2026-01-15", Amount: -12.34, UpdatedAt: "2026-01-15T00:00:00Z"},
		{ID: 2, Date: "2026-08-15", Amount: 100.00, UpdatedAt: "2026-08-15T00:00:00Z"},
	}
	rows := transactionRows(txs, "NZD")
	if len(rows) != 2 {
		t.Fatalf("len(rows) = %d, want 2", len(rows))
	}
	if rows[0].Amount != -1234 {
		t.Errorf("rows[0].Amount = %d, want -1234", rows[0].Amount)
	}
	if rows[1].Amount != 10000 {
		t.Errorf("rows[1].Amount = %d, want 10000", rows[1].Amount)
	}
	if rows[0].ID != 1 || rows[0].Date != "2026-01-15" || rows[0].UpdatedAt != "2026-01-15T00:00:00Z" {
		t.Errorf("rows[0] = %+v, want id/date/updated_at carried through", rows[0])
	}
}

func TestTransformAccountsYTDPopulated(t *testing.T) {
	accts := []pocketsmith.Account{
		{ID: 1, Title: "Savings", CurrencyCode: "usd"},
		{ID: 2, Title: "Checking", CurrencyCode: "usd"},
	}
	mtd := map[int64]int64{1: 500}
	ytd := map[int64]int64{1: 5000}

	_, balances := transformAccounts(accts, "usd", mtd, ytd)
	for _, b := range balances {
		switch b.AccountID {
		case 1:
			if !b.YTDDelta.Valid || b.YTDDelta.Int64 != 5000 {
				t.Errorf("account 1 YTDDelta = %+v, want valid 5000", b.YTDDelta)
			}
		case 2:
			if b.YTDDelta.Valid {
				t.Errorf("account 2 YTDDelta = %+v, want invalid", b.YTDDelta)
			}
		}
	}
}

func TestTransformNonBaseCurrency(t *testing.T) {
	accts := []pocketsmith.Account{
		{ID: 1, Title: "US Savings", CurrencyCode: "usd", CurrentBalance: 100, CurrentBalanceInBaseCurrency: 150},
	}
	rows, balances := transformAccounts(accts, "nzd", nil, nil)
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
