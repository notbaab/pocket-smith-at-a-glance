package view

import (
	"math"
	"sort"
	"strings"
	"time"

	"github.com/notbaab/psdash/internal/config"
	"github.com/notbaab/psdash/internal/money"
	"github.com/notbaab/psdash/internal/store"
)

type Page struct {
	FetchedAt        time.Time
	Stale            bool
	BaseCurrency     string
	SavingsTotal     money.Money
	SavingsDelta     money.Money
	SavingsYearDelta money.Money
	Savings          []AccountRow
	Hidden           []AccountRow
	Coverage         *Coverage
	Summary          SummaryRow
	ShowBudgets      bool
	Budgets          []BudgetRow
	LastError        string
}

type AccountRow struct {
	ID            int
	Label         string
	Balance       money.Money
	MonthDelta    money.Money
	HasMonthDelta bool
	YearDelta     money.Money
	HasYearDelta  bool
	DeltaSource   string
	BalanceDate   time.Time
	GoalTarget    money.Money
	GoalPct       float64
	GoalBarPct    float64
	History       *History
}

type SummaryRow struct {
	IncomeActual    money.Money
	IncomeForecast  money.Money
	ExpenseActual   money.Money
	ExpenseForecast money.Money
	PeriodStart     time.Time
	PeriodEnd       time.Time
}

type BudgetRow struct {
	CategoryID  int
	Category    string
	Kind        string
	Actual      money.Money
	Forecast    money.Money
	Remaining   money.Money
	PctUsed     float64
	BarPct      float64
	Status      string
	PeriodStart time.Time
	PeriodEnd   time.Time
}

func Build(snap *store.Snapshot, h store.Health, cfg *config.Config) Page {
	page := Page{
		FetchedAt:    snap.FetchedAt.In(cfg.Location),
		Stale:        time.Since(snap.FetchedAt) > 2*cfg.RefreshInterval,
		BaseCurrency: snap.BaseCurrency,
		ShowBudgets:  !cfg.Budgets.Hide,
	}
	if !h.LastOK {
		page.LastError = h.LastError
	}

	savingsTotal := money.New(0, snap.BaseCurrency)
	savingsDelta := money.New(0, snap.BaseCurrency)
	savingsYearDelta := money.New(0, snap.BaseCurrency)

	for _, ab := range snap.Accounts {
		var goalTarget money.Money
		if ab.Goal.Valid {
			goalTarget = money.New(ab.Goal.Int64, ab.Currency)
		}

		var goalPct float64
		if goalTarget.Minor != 0 {
			goalPct = float64(ab.Balance) / float64(goalTarget.Minor) * 100
		}

		mtd, ytd := ab.MTDDelta, ab.YTDDelta
		if ab.DeltaSource == "balances" {
			mtd, ytd = ab.MTDDeltaBalance, ab.YTDDeltaBalance
		}

		monthDelta := money.New(0, ab.Currency)
		if mtd.Valid {
			monthDelta = money.New(mtd.Int64, ab.Currency)
		}
		yearDelta := money.New(0, ab.Currency)
		if ytd.Valid {
			yearDelta = money.New(ytd.Int64, ab.Currency)
		}

		row := AccountRow{
			ID:            int(ab.AccountID),
			Label:         ab.Title,
			Balance:       money.New(ab.Balance, ab.Currency),
			MonthDelta:    monthDelta,
			HasMonthDelta: mtd.Valid,
			YearDelta:     yearDelta,
			HasYearDelta:  ytd.Valid,
			DeltaSource:   ab.DeltaSource,
			BalanceDate:   parseDate(ab.BalanceDate),
			GoalTarget:    goalTarget,
			GoalPct:       goalPct,
			GoalBarPct:    clamp(goalPct, 0, 100),
		}

		if ab.Hidden {
			page.Hidden = append(page.Hidden, row)
			continue
		}
		page.Savings = append(page.Savings, row)

		savingsTotal = savingsTotal.Add(money.New(ab.BalanceInBase, snap.BaseCurrency))

		if mtd.Valid {
			amount := deltaInBaseCurrency(mtd.Int64, ab.Currency, snap.BaseCurrency, ab.ExchangeRate)
			savingsDelta = savingsDelta.Add(money.New(amount, snap.BaseCurrency))
		}
		if ytd.Valid {
			amount := deltaInBaseCurrency(ytd.Int64, ab.Currency, snap.BaseCurrency, ab.ExchangeRate)
			savingsYearDelta = savingsYearDelta.Add(money.New(amount, snap.BaseCurrency))
		}
	}
	page.SavingsTotal = savingsTotal
	page.SavingsDelta = savingsDelta
	page.SavingsYearDelta = savingsYearDelta

	summary := SummaryRow{
		IncomeActual:    money.New(0, snap.BaseCurrency),
		IncomeForecast:  money.New(0, snap.BaseCurrency),
		ExpenseActual:   money.New(0, snap.BaseCurrency),
		ExpenseForecast: money.New(0, snap.BaseCurrency),
	}
	if snap.Summary != nil {
		summary.IncomeActual = money.New(snap.Summary.IncomeActual, snap.BaseCurrency)
		summary.IncomeForecast = money.New(snap.Summary.IncomeForecast, snap.BaseCurrency)
		summary.ExpenseActual = money.New(snap.Summary.ExpenseActual, snap.BaseCurrency)
		summary.ExpenseForecast = money.New(snap.Summary.ExpenseForecast, snap.BaseCurrency)
		summary.PeriodStart = parseDate(snap.Summary.PeriodStart)
		summary.PeriodEnd = parseDate(snap.Summary.PeriodEnd)
	}
	page.Summary = summary

	hideCategories := make(map[int64]bool, len(cfg.Budgets.HideCategories))
	for _, id := range cfg.Budgets.HideCategories {
		hideCategories[id] = true
	}

	for _, b := range snap.Budgets {
		if hideCategories[b.CategoryID] {
			continue
		}
		if cfg.Budgets.HideTransfers && b.IsTransfer {
			continue
		}
		if cfg.Budgets.HideZeroForecast && b.Forecast == 0 {
			continue
		}

		actual := money.New(b.Actual, snap.BaseCurrency)
		forecast := money.New(b.Forecast, snap.BaseCurrency)

		var pctUsed float64
		if forecast.Minor != 0 {
			pctUsed = float64(actual.Minor) / float64(forecast.Minor) * 100
		}

		status := "ok"
		switch {
		case pctUsed >= 100:
			status = "over"
		case pctUsed >= 80:
			status = "warn"
		}
		if b.Kind == "income" {
			status = "income"
		}

		page.Budgets = append(page.Budgets, BudgetRow{
			CategoryID:  int(b.CategoryID),
			Category:    b.Category,
			Kind:        b.Kind,
			Actual:      actual,
			Forecast:    forecast,
			Remaining:   forecast.Sub(actual),
			PctUsed:     pctUsed,
			BarPct:      clamp(pctUsed, 0, 100),
			Status:      status,
			PeriodStart: parseDate(b.PeriodStart),
			PeriodEnd:   parseDate(b.PeriodEnd),
		})
	}

	sort.SliceStable(page.Budgets, func(i, j int) bool {
		oi := page.Budgets[i].Status == "over"
		oj := page.Budgets[j].Status == "over"
		if oi != oj {
			return oi
		}
		if page.Budgets[i].PctUsed != page.Budgets[j].PctUsed {
			return page.Budgets[i].PctUsed > page.Budgets[j].PctUsed
		}
		return page.Budgets[i].Category < page.Budgets[j].Category
	})

	return page
}

func deltaInBaseCurrency(delta int64, currency, base string, rate float64) int64 {
	if strings.EqualFold(currency, base) {
		return delta
	}
	return int64(math.Round(float64(delta) * rate))
}

func parseDate(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return time.Time{}
	}
	return t
}

func clamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
