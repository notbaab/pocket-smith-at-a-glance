package view

import (
	"testing"
	"time"

	"github.com/notbaab/psdash/internal/store"
)

func sample(t *testing.T, at string, balance int64) store.BalanceSample {
	t.Helper()
	when, err := time.Parse(time.RFC3339, at)
	if err != nil {
		t.Fatal(err)
	}
	return store.BalanceSample{FetchedAt: when, Balance: balance}
}

func TestBuildHistoryKeepsTheLastBalanceOfEachLocalDay(t *testing.T) {
	loc := time.FixedZone("UTC-8", -8*60*60)
	h := BuildHistory([]store.BalanceSample{
		sample(t, "2026-08-01T20:00:00Z", 10000),
		sample(t, "2026-08-02T03:00:00Z", 20000),
		sample(t, "2026-08-02T20:00:00Z", 30000),
		sample(t, "2026-08-03T20:00:00Z", 25000),
	}, "USD", loc)

	want := []HistoryPoint{
		{X: 0, Y: 100, Date: "1 Aug 2026", Balance: "200.00 USD"},
		{X: 50, Y: 0, Date: "2 Aug 2026", Balance: "300.00 USD"},
		{X: 100, Y: 50, Date: "3 Aug 2026", Balance: "250.00 USD"},
	}
	if len(h.Points) != len(want) {
		t.Fatalf("Points = %+v, want %+v", h.Points, want)
	}
	for i := range want {
		if h.Points[i] != want[i] {
			t.Errorf("Points[%d] = %+v, want %+v", i, h.Points[i], want[i])
		}
	}
	if h.Low.String() != "200.00 USD" || h.High.String() != "300.00 USD" {
		t.Errorf("Low, High = %s, %s", h.Low, h.High)
	}
}

func TestBuildHistorySeparatesLongGaps(t *testing.T) {
	h := BuildHistory([]store.BalanceSample{
		sample(t, "2026-08-01T12:00:00Z", 0),
		sample(t, "2026-08-11T12:00:00Z", 100),
		sample(t, "2026-11-09T12:00:00Z", 50),
	}, "USD", time.UTC)

	if want := "M0.00 100.00L10.00 0.00M100.00 50.00"; h.Line != want {
		t.Errorf("Line = %q, want %q", h.Line, want)
	}
	if want := "M10.00 0.00L100.00 50.00"; h.GapLine != want {
		t.Errorf("GapLine = %q, want %q", h.GapLine, want)
	}
}

func TestBuildHistoryUnchangedBalanceIsCentred(t *testing.T) {
	h := BuildHistory([]store.BalanceSample{
		sample(t, "2026-08-01T12:00:00Z", 500),
		sample(t, "2026-08-02T12:00:00Z", 500),
	}, "USD", time.UTC)
	if want := "M0.00 50.00L100.00 50.00"; h.Line != want {
		t.Errorf("Line = %q, want %q", h.Line, want)
	}
}

func TestBuildHistoryNeedsTwoDays(t *testing.T) {
	h := BuildHistory([]store.BalanceSample{
		sample(t, "2026-08-01T10:00:00Z", 1),
		sample(t, "2026-08-01T12:00:00Z", 2),
	}, "USD", time.UTC)
	if h != nil {
		t.Errorf("BuildHistory() = %+v, want nil", h)
	}
}
