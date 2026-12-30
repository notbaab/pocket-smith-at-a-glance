package view

import (
	"math"
	"strings"
	"time"

	"github.com/notbaab/psdash/internal/money"
)

const (
	targetBalanceTicks = 5
	maxDateTicks       = 6
)

type Tick struct {
	Position float64
	Label    string
}

func (h *History) BalanceTicks() []Tick {
	low, high := h.Low.Minor, h.High.Minor
	if low == high {
		return nil
	}
	step := roundStep(float64(high-low) / targetBalanceTicks)
	wholeUnits := step%money.FromFloat(1, h.Low.Currency).Minor == 0

	var ticks []Tick
	first := int64(math.Ceil(float64(low)/float64(step))) * step
	for v := first; v <= high; v += step {
		label, _, _ := strings.Cut(money.New(v, h.Low.Currency).String(), " ")
		if wholeUnits {
			label, _, _ = strings.Cut(label, ".")
		}
		ticks = append(ticks, Tick{
			Position: 100 - percentBetween(float64(low), float64(high), float64(v)),
			Label:    label,
		})
	}
	return ticks
}

func roundStep(atLeast float64) int64 {
	for magnitude := int64(1); ; magnitude *= 10 {
		for _, multiple := range []int64{1, 2, 5} {
			if step := multiple * magnitude; float64(step) >= atLeast {
				return step
			}
		}
	}
}

func (h *History) DateTicks() []Tick {
	firstMonth := monthIndex(h.StartsOn) + 1
	lastMonth := monthIndex(h.EndsOn)
	step := monthStep(lastMonth - firstMonth + 1)

	var ticks []Tick
	for m := firstMonth; m <= lastMonth; m++ {
		if m%step != 0 {
			continue
		}
		start := time.Date(m/12, time.Month(m%12+1), 1, 0, 0, 0, 0, time.UTC)
		label := start.Format("Jan")
		if start.Month() == time.January {
			label = start.Format("2006")
		}
		ticks = append(ticks, Tick{
			Position: percentBetween(float64(h.StartsOn.Unix()), float64(h.EndsOn.Unix()), float64(start.Unix())),
			Label:    label,
		})
	}
	return ticks
}

func monthIndex(t time.Time) int { return t.Year()*12 + int(t.Month()) - 1 }

func monthStep(months int) int {
	for _, step := range []int{1, 2, 3, 6, 12} {
		if months <= step*maxDateTicks {
			return step
		}
	}
	years := (months + 12*maxDateTicks - 1) / (12 * maxDateTicks)
	return 12 * years
}
