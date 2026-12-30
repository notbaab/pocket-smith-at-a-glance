package statement

import (
	"testing"
	"time"
)

func day(s string) time.Time {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	return t
}

func tx(date string, amount int64) Transaction {
	return Transaction{Date: day(date), Amount: amount}
}

func TestEstimateRollsBackToClosing(t *testing.T) {
	txs := []Transaction{
		tx("2026-12-03", -10000),
		tx("2026-12-04", -2500),
		tx("2026-12-20", 500),
	}
	got := Estimate(day("2026-12-30"), -12000, 3, 1, txs, day("2026-12-01"))

	if got.Current.Estimate != 10000 {
		t.Errorf("Estimate = %d, want 10000", got.Current.Estimate)
	}
	if got.Accruing != 2000 {
		t.Errorf("Accruing = %d, want 2000", got.Accruing)
	}
	if !got.Current.ClosedOn.Equal(day("2026-12-03")) || !got.Current.DueOn.Equal(day("2027-01-01")) {
		t.Errorf("closed %v due %v, want 2026-12-03 and 2027-01-01", got.Current.ClosedOn, got.Current.DueOn)
	}
	if got.Current.IsPaid() {
		t.Error("IsPaid() = true before any payment")
	}
}

func TestEstimateRecognisesPayment(t *testing.T) {
	txs := []Transaction{
		tx("2026-12-01", -30000),
		tx("2026-12-10", -700),
		tx("2026-12-21", 30000),
		tx("2026-12-22", 400),
	}
	got := Estimate(day("2026-12-30"), -300, 3, 22, txs, day("2026-12-01"))

	if got.Current.Paid != 30000 {
		t.Errorf("Paid = %d, want 30000", got.Current.Paid)
	}
	if got.Current.Outstanding() != 0 {
		t.Errorf("Outstanding() = %d, want 0", got.Current.Outstanding())
	}
	if got.Accruing != 300 {
		t.Errorf("Accruing = %d, want 300", got.Accruing)
	}
}

func TestSmallRefundNearDueDateIsNotAPayment(t *testing.T) {
	txs := []Transaction{tx("2026-12-01", -30000), tx("2026-12-22", 400)}
	got := Estimate(day("2026-12-30"), -29600, 3, 22, txs, day("2026-12-01"))
	if got.Current.IsPaid() {
		t.Errorf("Paid = %d, want an unpaid statement", got.Current.Paid)
	}
}

func monthlyCharges(misses map[time.Month]int64) (txs []Transaction, balance int64) {
	for m := time.June; m <= time.December; m++ {
		charge := Transaction{Date: OnDay(2026, m, 1), Amount: -100000}
		txs = append(txs, charge)
		balance += charge.Amount
		if m == time.December {
			break
		}
		payment := Transaction{Date: OnDay(2026, m, 22), Amount: 100000 - misses[m]}
		txs = append(txs, payment)
		balance += payment.Amount
	}
	return txs, balance
}

func TestSteadyMissIsCorrected(t *testing.T) {
	txs, balance := monthlyCharges(nil)
	got := Estimate(day("2026-12-10"), balance-24309, 3, 22, txs, day("2026-06-01"))

	if got.Correction != 24309 {
		t.Fatalf("Correction = %d, want 24309", got.Correction)
	}
	if got.Current.Estimate != 100000 {
		t.Errorf("Estimate = %d, want 100000", got.Current.Estimate)
	}
	if len(got.Past) != historyLength {
		t.Fatalf("len(Past) = %d, want %d", len(got.Past), historyLength)
	}
	for _, s := range got.Past {
		if s.Estimate != s.Paid {
			t.Errorf("statement closed %v: estimate %d, paid %d", s.ClosedOn, s.Estimate, s.Paid)
		}
	}
}

func TestRepeatedMiss(t *testing.T) {
	paid := func(misses ...int64) []Statement {
		var out []Statement
		for _, m := range misses {
			out = append(out, Statement{Estimate: 1000 + m, Paid: 1000})
		}
		return out
	}
	tests := []struct {
		name string
		in   []Statement
		want int64
	}{
		{"mostly exact", paid(0, 0, 0, 62, 106, 135), 0},
		{"same miss most months", paid(243, 243, 353, 243, 243, 412), 243},
		{"too few repeats", paid(243, 243, 1, 2, 3, 4), 0},
		{"tied with exact matches", paid(243, 243, 243, 0, 0, 0), 0},
		{"unpaid statements ignored", append(paid(5, 5), Statement{Estimate: 5}), 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := repeatedMiss(tt.in); got != tt.want {
				t.Errorf("repeatedMiss() = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestHistoryStopsAtCachedWindow(t *testing.T) {
	got := Estimate(day("2027-01-05"), 0, 3, 1, nil, day("2026-11-15"))
	if len(got.Past) != 1 {
		t.Errorf("len(Past) = %d, want 1 (only the December closing is covered)", len(got.Past))
	}
}

func TestClosingAndDueDates(t *testing.T) {
	tests := []struct {
		today            string
		closing, due     int
		wantClosed, want string
	}{
		{"2026-12-30", 3, 1, "2026-12-03", "2027-01-01"},
		{"2026-12-30", 3, 22, "2026-12-03", "2026-12-22"},
		{"2027-01-03", 3, 1, "2026-12-03", "2027-01-01"},
		{"2027-01-04", 3, 1, "2027-01-03", "2027-02-01"},
		{"2027-03-01", 31, 25, "2027-02-28", "2027-03-25"},
		{"2027-02-05", 5, 31, "2027-01-05", "2027-01-31"},
	}
	for _, tt := range tests {
		closed := lastClosing(day(tt.today), tt.closing)
		if !closed.Equal(day(tt.wantClosed)) {
			t.Errorf("lastClosing(%s, %d) = %s, want %s", tt.today, tt.closing, closed.Format(time.DateOnly), tt.wantClosed)
		}
		if due := nextDue(closed, tt.due); !due.Equal(day(tt.want)) {
			t.Errorf("nextDue(%s, %d) = %s, want %s", tt.wantClosed, tt.due, due.Format(time.DateOnly), tt.want)
		}
	}
}
