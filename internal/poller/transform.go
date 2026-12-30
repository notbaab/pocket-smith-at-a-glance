package poller

import (
	"database/sql"
	"strings"

	"github.com/notbaab/psdash/internal/money"
	"github.com/notbaab/psdash/internal/pocketsmith"
	"github.com/notbaab/psdash/internal/store"
)

func transformAccounts(accts []pocketsmith.Account, base string, mtd, ytd map[int64]int64) ([]store.AccountRow, []store.BalanceRow) {
	accountRows := make([]store.AccountRow, 0, len(accts))
	balanceRows := make([]store.BalanceRow, 0, len(accts))

	for _, a := range accts {
		accountRows = append(accountRows, store.AccountRow{
			ID:       a.ID,
			Title:    a.Title,
			Type:     a.Type,
			Currency: strings.ToUpper(a.CurrencyCode),
		})

		rate := 1.0
		if a.CurrentBalanceExchangeRate != nil && !strings.EqualFold(a.CurrencyCode, base) {
			rate = *a.CurrentBalanceExchangeRate
		}

		var mtdDelta sql.NullInt64
		if v, ok := mtd[a.ID]; ok {
			mtdDelta = sql.NullInt64{Int64: v, Valid: true}
		}
		var ytdDelta sql.NullInt64
		if v, ok := ytd[a.ID]; ok {
			ytdDelta = sql.NullInt64{Int64: v, Valid: true}
		}

		balanceRows = append(balanceRows, store.BalanceRow{
			AccountID:     a.ID,
			Balance:       money.FromFloat(a.CurrentBalance, a.CurrencyCode).Minor,
			BalanceInBase: money.FromFloat(a.CurrentBalanceInBaseCurrency, base).Minor,
			ExchangeRate:  rate,
			BalanceDate:   a.CurrentBalanceDate,
			MTDDelta:      mtdDelta,
			YTDDelta:      ytdDelta,
		})
	}

	return accountRows, balanceRows
}

func transformTransactionAccounts(accts []pocketsmith.Account) []store.TransactionAccountRow {
	var rows []store.TransactionAccountRow
	for _, a := range accts {
		for _, ta := range a.TransactionAccounts {
			rows = append(rows, store.TransactionAccountRow{
				ID:          ta.ID,
				AccountID:   a.ID,
				Name:        ta.Name,
				Type:        ta.Type,
				Currency:    strings.ToUpper(ta.CurrencyCode),
				Balance:     money.FromFloat(ta.CurrentBalance, ta.CurrencyCode).Minor,
				BalanceDate: ta.CurrentBalanceDate,
			})
		}
	}
	return rows
}

func transformBudget(pkgs []pocketsmith.BudgetPackage, base string) ([]store.CategoryRow, []store.BudgetRow) {
	var categories []store.CategoryRow
	var budgets []store.BudgetRow

	for _, pkg := range pkgs {
		if pkg.Category == nil {
			continue
		}
		categories = append(categories, store.CategoryRow{
			ID:         pkg.Category.ID,
			Title:      pkg.Category.Title,
			IsTransfer: pkg.Category.IsTransfer,
		})
		if row, ok := transformBudgetSide(pkg.Category.ID, "income", pkg.Income, base); ok {
			budgets = append(budgets, row)
		}
		if row, ok := transformBudgetSide(pkg.Category.ID, "expense", pkg.Expense, base); ok {
			budgets = append(budgets, row)
		}
	}

	return categories, budgets
}

func transformBudgetSide(categoryID int64, kind string, side *pocketsmith.BudgetSide, base string) (store.BudgetRow, bool) {
	if side == nil {
		return store.BudgetRow{}, false
	}
	p, ok := currentPeriod(side.Periods)
	if !ok || p.StartDate == "" || p.EndDate == "" {
		return store.BudgetRow{}, false
	}
	return store.BudgetRow{
		CategoryID:  categoryID,
		Kind:        kind,
		Actual:      money.FromFloat(p.ActualAmount, base).Abs().Minor,
		Forecast:    money.FromFloat(p.ForecastAmount, base).Abs().Minor,
		PeriodStart: p.StartDate,
		PeriodEnd:   p.EndDate,
	}, true
}

func transformSummary(s *pocketsmith.BudgetSummary, base string) *store.SummaryRow {
	if s == nil {
		return nil
	}

	row := &store.SummaryRow{}

	if s.Income != nil {
		if p, ok := currentPeriod(s.Income.Periods); ok && p.StartDate != "" && p.EndDate != "" {
			row.IncomeActual = money.FromFloat(p.ActualAmount, base).Abs().Minor
			row.IncomeForecast = money.FromFloat(p.ForecastAmount, base).Abs().Minor
			row.PeriodStart = p.StartDate
			row.PeriodEnd = p.EndDate
		}
	}

	if s.Expense != nil {
		if p, ok := currentPeriod(s.Expense.Periods); ok && p.StartDate != "" && p.EndDate != "" {
			row.ExpenseActual = money.FromFloat(p.ActualAmount, base).Abs().Minor
			row.ExpenseForecast = money.FromFloat(p.ForecastAmount, base).Abs().Minor
			if row.PeriodStart == "" {
				row.PeriodStart = p.StartDate
				row.PeriodEnd = p.EndDate
			}
		}
	}

	return row
}

func currentPeriod(periods []pocketsmith.BudgetPeriod) (pocketsmith.BudgetPeriod, bool) {
	for _, p := range periods {
		if p.Current {
			return p, true
		}
	}
	return pocketsmith.BudgetPeriod{}, false
}

// transactionRows converts API transactions to cache rows, fixing the amount to
// minor units of the account currency at sync time.
func transactionRows(txs []pocketsmith.Transaction, currency string) []store.TransactionRow {
	rows := make([]store.TransactionRow, 0, len(txs))
	for _, t := range txs {
		rows = append(rows, store.TransactionRow{
			ID:        t.ID,
			Date:      t.Date,
			Amount:    money.FromFloat(t.Amount, currency).Minor,
			UpdatedAt: t.UpdatedAt,
			TransactionAccountID: sql.NullInt64{
				Int64: t.TransactionAccount.ID,
				Valid: t.TransactionAccount.ID != 0,
			},
		})
	}
	return rows
}
