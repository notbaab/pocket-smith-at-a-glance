package view

import (
	"fmt"
	"strings"
	"time"

	"github.com/notbaab/psdash/internal/money"
	"github.com/notbaab/psdash/internal/store"
)

const longestSolidGap = 14 * 24 * time.Hour

type History struct {
	Points   []HistoryPoint
	Line     string
	GapLine  string
	Low      money.Money
	High     money.Money
	StartsOn time.Time
	EndsOn   time.Time
}

type HistoryPoint struct {
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
	Date    string  `json:"date"`
	Balance string  `json:"balance"`
}

type dailyBalance struct {
	date    time.Time
	balance int64
}

func (h *History) Last() HistoryPoint { return h.Points[len(h.Points)-1] }

func BuildHistory(samples []store.BalanceSample, currency string, loc *time.Location) *History {
	days := lastBalanceOfEachDay(samples, loc)
	if len(days) < 2 {
		return nil
	}

	first, last := days[0], days[len(days)-1]
	low, high := first.balance, first.balance
	for _, d := range days {
		low = min(low, d.balance)
		high = max(high, d.balance)
	}

	h := &History{
		Low:      money.New(low, currency),
		High:     money.New(high, currency),
		StartsOn: first.date,
		EndsOn:   last.date,
	}
	for _, d := range days {
		h.Points = append(h.Points, HistoryPoint{
			X:       percentBetween(float64(first.date.Unix()), float64(last.date.Unix()), float64(d.date.Unix())),
			Y:       100 - percentBetween(float64(low), float64(high), float64(d.balance)),
			Date:    d.date.Format("2 Jan 2006"),
			Balance: money.New(d.balance, currency).String(),
		})
	}
	h.Line, h.GapLine = linePaths(days, h.Points)
	return h
}

func lastBalanceOfEachDay(samples []store.BalanceSample, loc *time.Location) []dailyBalance {
	var days []dailyBalance
	for _, s := range samples {
		year, month, day := s.FetchedAt.In(loc).Date()
		date := time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
		if n := len(days); n > 0 && days[n-1].date.Equal(date) {
			days[n-1].balance = s.Balance
			continue
		}
		days = append(days, dailyBalance{date: date, balance: s.Balance})
	}
	return days
}

func linePaths(days []dailyBalance, points []HistoryPoint) (string, string) {
	var line, gapLine strings.Builder
	fmt.Fprintf(&line, "M%.2f %.2f", points[0].X, points[0].Y)
	for i := 1; i < len(points); i++ {
		from, to := points[i-1], points[i]
		if days[i].date.Sub(days[i-1].date) > longestSolidGap {
			fmt.Fprintf(&gapLine, "M%.2f %.2fL%.2f %.2f", from.X, from.Y, to.X, to.Y)
			fmt.Fprintf(&line, "M%.2f %.2f", to.X, to.Y)
			continue
		}
		fmt.Fprintf(&line, "L%.2f %.2f", to.X, to.Y)
	}
	return line.String(), gapLine.String()
}

func percentBetween(low, high, v float64) float64 {
	if high == low {
		return 50
	}
	return (v - low) / (high - low) * 100
}
