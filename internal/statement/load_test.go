package statement

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/notbaab/psdash/internal/config"
	"github.com/notbaab/psdash/internal/store"
)

func newCardStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })

	ctx := context.Background()
	now := day("2026-12-30")
	card := func(id int64) sql.NullInt64 { return sql.NullInt64{Int64: id, Valid: true} }
	if err := st.ReplaceTransactionWindow(ctx, 1, "2026-12-01", "2026-12-30", []store.TransactionRow{
		{ID: 1, Date: "2026-12-02", Amount: -10000, UpdatedAt: "a", TransactionAccountID: card(11)},
		{ID: 2, Date: "2026-12-05", Amount: -2000, UpdatedAt: "b", TransactionAccountID: card(11)},
		{ID: 3, Date: "2026-12-05", Amount: -99999, UpdatedAt: "c", TransactionAccountID: card(12)},
	}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := st.RecordPoll(ctx, store.PollResult{
		StartedAt: now, FinishedAt: now, Trigger: "startup", UserID: 1, BaseCurrency: "USD",
		Accounts: []store.AccountRow{{ID: 1, Title: "Credit Cards", Type: "credits", Currency: "USD"}},
		TransactionAccounts: []store.TransactionAccountRow{
			{ID: 11, AccountID: 1, Name: "Card A", Type: "credits", Currency: "USD", Balance: -12000, BalanceDate: "2026-12-30"},
			{ID: 12, AccountID: 1, Name: "Card B", Type: "credits", Currency: "USD", Balance: -99999, BalanceDate: "2026-12-30"},
			{ID: 13, AccountID: 1, Name: "Card B", Type: "credits", Currency: "USD", BalanceDate: "2026-12-30"},
		},
	}); err != nil {
		t.Fatal(err)
	}
	return st
}

func TestLoadUsesOnlyTheCardsOwnTransactions(t *testing.T) {
	got, err := Load(context.Background(), newCardStore(t), []config.Card{{Name: "Card A", ClosingDay: 3, DueDay: 1}}, day("2026-12-30"))
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if len(got) != 1 || got[0].Current.Estimate != 10000 || got[0].Accruing != 2000 {
		t.Errorf("Load() = %+v, want one card with estimate 10000 and 2000 since closing", got)
	}
}

func TestLoadRejectsUnknownAndAmbiguousCards(t *testing.T) {
	st := newCardStore(t)
	for _, name := range []string{"Missing", "Card B"} {
		if _, err := Load(context.Background(), st, []config.Card{{Name: name, ClosingDay: 3, DueDay: 1}}, day("2026-12-30")); err == nil {
			t.Errorf("Load() with card %q, want error", name)
		}
	}
}
