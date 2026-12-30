package statement

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/notbaab/psdash/internal/config"
	"github.com/notbaab/psdash/internal/store"
)

type CardResult struct {
	Name     string
	Currency string
	Result
}

func Load(ctx context.Context, st *store.Store, cards []config.Card, now time.Time) ([]CardResult, error) {
	accounts, err := st.LatestTransactionAccounts(ctx)
	if err != nil {
		return nil, err
	}

	results := make([]CardResult, 0, len(cards))
	for _, card := range cards {
		if card.Manual {
			continue
		}
		account, err := FindAccount(accounts, card.Name)
		if err != nil {
			return nil, err
		}
		txs, since, err := LoadTransactions(ctx, st, account)
		if err != nil {
			return nil, err
		}
		results = append(results, CardResult{
			Name:     account.Name,
			Currency: account.Currency,
			Result:   Estimate(DateOf(now), account.Balance, card.ClosingDay, card.DueDay, txs, since),
		})
	}
	return results, nil
}

func DateOf(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

func FindAccount(accounts []store.TransactionAccountRow, name string) (store.TransactionAccountRow, error) {
	if len(accounts) == 0 {
		return store.TransactionAccountRow{}, errors.New("no individual account balances yet; the next poll will add them")
	}
	var matches []store.TransactionAccountRow
	for _, a := range accounts {
		if a.Name == name {
			matches = append(matches, a)
		}
	}
	if len(matches) != 1 {
		return store.TransactionAccountRow{}, fmt.Errorf("%q matches %d PocketSmith accounts, want exactly 1", name, len(matches))
	}
	return matches[0], nil
}

func LoadTransactions(ctx context.Context, st *store.Store, account store.TransactionAccountRow) ([]Transaction, time.Time, error) {
	sync, err := st.TransactionSyncState(ctx, account.AccountID)
	if err != nil {
		return nil, time.Time{}, err
	}
	if !sync.Exists {
		return nil, time.Time{}, fmt.Errorf("%q has no synced transactions", account.Name)
	}
	since, err := time.Parse(time.DateOnly, sync.WindowStart)
	if err != nil {
		return nil, time.Time{}, err
	}

	rows, err := st.TransactionAccountTransactions(ctx, account.ID)
	if err != nil {
		return nil, time.Time{}, err
	}
	txs := make([]Transaction, 0, len(rows))
	for _, r := range rows {
		date, err := time.Parse(time.DateOnly, r.Date)
		if err != nil {
			return nil, time.Time{}, err
		}
		txs = append(txs, Transaction{Date: date, Amount: r.Amount})
	}
	return txs, since, nil
}
