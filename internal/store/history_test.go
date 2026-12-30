package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestBalanceSamplesGroupsByAccountAndSkipsOldAndFailedPolls(t *testing.T) {
	st := newTxStore(t)
	ctx := context.Background()
	record := func(at string, pollErr error, first, second int64) {
		t.Helper()
		when, err := time.Parse(time.RFC3339, at)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := st.RecordPoll(ctx, PollResult{
			StartedAt: when, FinishedAt: when, Trigger: "ticker", Err: pollErr, UserID: 1, BaseCurrency: "USD",
			Accounts: []AccountRow{{ID: 1, Title: "A", Currency: "USD"}, {ID: 2, Title: "B", Currency: "USD"}},
			Balances: []BalanceRow{
				{AccountID: 1, Balance: first, ExchangeRate: 1, BalanceDate: at[:10]},
				{AccountID: 2, Balance: second, ExchangeRate: 1, BalanceDate: at[:10]},
			},
		}); err != nil {
			t.Fatal(err)
		}
	}
	record("2025-01-01T12:00:00Z", nil, 1, 2)
	record("2026-08-01T12:00:00Z", nil, 100, 200)
	record("2026-08-02T12:00:00Z", errors.New("offline"), 0, 0)
	record("2026-08-03T12:00:00Z", nil, 110, 210)

	got, err := st.BalanceSamples(ctx, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("BalanceSamples() error = %v", err)
	}
	for id, want := range map[int64][]int64{1: {100, 110}, 2: {200, 210}} {
		if len(got[id]) != 2 || got[id][0].Balance != want[0] || got[id][1].Balance != want[1] {
			t.Errorf("account %d samples = %+v, want balances %v", id, got[id], want)
		}
	}
}
