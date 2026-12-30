package coverage

import (
	"context"
	"time"

	"github.com/notbaab/psdash/internal/config"
	"github.com/notbaab/psdash/internal/money"
	"github.com/notbaab/psdash/internal/statement"
	"github.com/notbaab/psdash/internal/store"
)

type AccountCoverage struct {
	Account  string
	Currency string
	Coverage
}

func Load(ctx context.Context, st *store.Store, cfg *config.Config, now time.Time) (AccountCoverage, error) {
	accounts, err := st.LatestTransactionAccounts(ctx)
	if err != nil {
		return AccountCoverage{}, err
	}
	account, err := statement.FindAccount(accounts, cfg.Expenses.Account)
	if err != nil {
		return AccountCoverage{}, err
	}
	txs, _, err := statement.LoadTransactions(ctx, st, account)
	if err != nil {
		return AccountCoverage{}, err
	}
	estimates, err := statement.Load(ctx, st, cfg.Cards, now)
	if err != nil {
		return AccountCoverage{}, err
	}
	entered, err := st.StatementAmounts(ctx)
	if err != nil {
		return AccountCoverage{}, err
	}

	in := Input{
		Today:        statement.DateOf(now),
		Balance:      account.Balance,
		Transactions: txs,
		Entered: func(card string, dueOn time.Time) (int64, bool) {
			amount, ok := entered[store.StatementKey{Card: card, DueOn: dueOn.Format(time.DateOnly)}]
			return amount, ok
		},
	}
	results := make(map[string]statement.Result, len(estimates))
	for _, e := range estimates {
		results[e.Name] = e.Result
	}
	for _, c := range cfg.Cards {
		in.Cards = append(in.Cards, Card{
			Name:         c.Name,
			DueDay:       c.DueDay,
			Manual:       c.Manual,
			FromExpenses: c.FromExpenses,
			Statement:    results[c.Name],
		})
	}
	for _, b := range cfg.Expenses.Bills {
		in.Bills = append(in.Bills, Bill{
			Name:   b.Name,
			Amount: money.FromFloat(b.Amount, account.Currency).Minor,
			Day:    b.Day,
		})
	}

	return AccountCoverage{Account: account.Name, Currency: account.Currency, Coverage: Calculate(in)}, nil
}
