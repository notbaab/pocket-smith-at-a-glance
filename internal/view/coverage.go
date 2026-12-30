package view

import (
	"time"

	"github.com/notbaab/psdash/internal/coverage"
	"github.com/notbaab/psdash/internal/money"
)

type Coverage struct {
	Error      string
	Account    string
	Currency   string
	Balance    money.Money
	Needed     money.Money
	Left       money.Money
	Incomplete bool
	Expenses   []CoverageRow
	Elsewhere  []CoverageRow
}

type CoverageRow struct {
	Name        string
	DueOn       time.Time
	DueKey      string
	Amount      money.Money
	HasAmount   bool
	Status      string
	StatusLabel string
	Accruing    money.Money
	HasAccruing bool
	Editable    bool
	IsEntered   bool
}

var coverageStatusLabels = map[coverage.Status]string{
	coverage.StatusEstimate:  "Estimate",
	coverage.StatusEntered:   "Entered by you",
	coverage.StatusMissing:   "Needs an amount",
	coverage.StatusClearing:  "Paid, not yet withdrawn",
	coverage.StatusPaid:      "Paid",
	coverage.StatusScheduled: "Fixed bill",
}

func BuildCoverage(c coverage.AccountCoverage) *Coverage {
	return &Coverage{
		Account:    c.Account,
		Currency:   c.Currency,
		Balance:    money.New(c.Balance, c.Currency),
		Needed:     money.New(c.Needed, c.Currency),
		Left:       money.New(c.Left, c.Currency),
		Incomplete: c.Incomplete,
		Expenses:   coverageRows(c.Expenses, c.Currency),
		Elsewhere:  coverageRows(c.Elsewhere, c.Currency),
	}
}

func coverageRows(items []coverage.Item, currency string) []CoverageRow {
	rows := make([]CoverageRow, 0, len(items))
	for _, item := range items {
		rows = append(rows, CoverageRow{
			Name:        item.Name,
			DueOn:       item.DueOn,
			DueKey:      item.DueOn.Format(time.DateOnly),
			Amount:      money.New(item.Amount, currency),
			HasAmount:   item.Status != coverage.StatusMissing,
			Status:      string(item.Status),
			StatusLabel: coverageStatusLabels[item.Status],
			Accruing:    money.New(item.Accruing, currency),
			HasAccruing: item.Tracked,
			Editable:    item.Editable,
			IsEntered:   item.IsEntered,
		})
	}
	return rows
}
