package view

import (
	"slices"
	"testing"
	"time"

	"github.com/notbaab/psdash/internal/money"
)

func labels(ticks []Tick) []string {
	var out []string
	for _, t := range ticks {
		out = append(out, t.Label)
	}
	return out
}

func TestBalanceTicksAreRoundNumbersInsideTheRange(t *testing.T) {
	tests := []struct {
		name      string
		low, high int64
		currency  string
		want      []string
	}{
		{"whole units", 44754371, 45667428, "USD", []string{"448,000", "450,000", "452,000", "454,000", "456,000"}},
		{"cents", 1000, 1200, "USD", []string{"10.00", "10.50", "11.00", "11.50", "12.00"}},
		{"across zero", -10000, 10000, "USD", []string{"-100", "-50", "0", "50", "100"}},
		{"no minor units", 1000, 2000, "JPY", []string{"1,000", "1,200", "1,400", "1,600", "1,800", "2,000"}},
		{"unchanged", 500, 500, "USD", nil},
	}
	for _, tt := range tests {
		h := &History{Low: money.New(tt.low, tt.currency), High: money.New(tt.high, tt.currency)}
		ticks := h.BalanceTicks()
		if got := labels(ticks); !slices.Equal(got, tt.want) {
			t.Errorf("%s: labels = %v, want %v", tt.name, got, tt.want)
		}
		for _, tick := range ticks {
			if tick.Position < 0 || tick.Position > 100 {
				t.Errorf("%s: %q at %v%%, want it inside the plot", tt.name, tick.Label, tick.Position)
			}
		}
	}
}

func TestDateTicksThinOutAsHistoryGrows(t *testing.T) {
	date := func(s string) time.Time {
		d, err := time.Parse(time.DateOnly, s)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	tests := []struct {
		name, from, to string
		want           []string
	}{
		{"within a month", "2026-08-02", "2026-08-20", nil},
		{"months", "2026-08-17", "2026-12-30", []string{"Sep", "Oct", "Nov", "Dec"}},
		{"over new year", "2026-08-17", "2027-08-16", []string{"Sep", "Nov", "2027", "Mar", "May", "Jul"}},
		{"years", "2026-08-17", "2030-02-01", []string{"2027", "2028", "2029", "2030"}},
		{"decades", "2026-08-17", "2040-02-01", []string{"2028", "2031", "2034", "2037", "2040"}},
	}
	for _, tt := range tests {
		h := &History{StartsOn: date(tt.from), EndsOn: date(tt.to)}
		if got := labels(h.DateTicks()); !slices.Equal(got, tt.want) {
			t.Errorf("%s: labels = %v, want %v", tt.name, got, tt.want)
		}
	}
}
