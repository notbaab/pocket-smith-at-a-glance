package statement

import "time"

const (
	historyLength        = 6
	paymentToleranceDays = 5
	minRepeatedMisses    = 3
)

type Transaction struct {
	Date   time.Time
	Amount int64
}

type Statement struct {
	ClosedOn time.Time
	DueOn    time.Time
	Estimate int64
	Paid     int64
}

func (s Statement) IsPaid() bool { return s.Paid > 0 }

func (s Statement) Outstanding() int64 {
	if s.IsPaid() {
		return 0
	}
	return max(s.Estimate, 0)
}

type Result struct {
	Current    Statement
	Accruing   int64
	Correction int64
	Past       []Statement
}

func Estimate(today time.Time, balance int64, closingDay, dueDay int, txs []Transaction, since time.Time) Result {
	owed := -balance

	closedOn := lastClosing(today, closingDay)
	statements := []Statement{build(closedOn, dueDay, owed, txs)}
	for len(statements) <= historyLength {
		closedOn = OnDay(closedOn.Year(), closedOn.Month()-1, closingDay)
		if closedOn.Before(since) {
			break
		}
		statements = append(statements, build(closedOn, dueDay, owed, txs))
	}

	correction := repeatedMiss(statements)
	for i := range statements {
		statements[i].Estimate -= correction
	}

	current := statements[0]
	return Result{
		Current:    current,
		Accruing:   owed - correction - current.Outstanding(),
		Correction: correction,
		Past:       statements[1:],
	}
}

func build(closedOn time.Time, dueDay int, owed int64, txs []Transaction) Statement {
	s := Statement{ClosedOn: closedOn, DueOn: nextDue(closedOn, dueDay), Estimate: owed}
	for _, tx := range txs {
		if tx.Date.After(closedOn) {
			s.Estimate += tx.Amount
		}
	}
	s.Paid = findPayment(s, txs)
	return s
}

func findPayment(s Statement, txs []Transaction) int64 {
	from := s.DueOn.AddDate(0, 0, -paymentToleranceDays)
	to := s.DueOn.AddDate(0, 0, paymentToleranceDays)
	var paid int64
	if s.Estimate <= 0 {
		return paid
	}
	for _, tx := range txs {
		nearDue := tx.Date.After(s.ClosedOn) && !tx.Date.Before(from) && !tx.Date.After(to)
		if nearDue && tx.Amount*2 >= s.Estimate {
			paid = max(paid, tx.Amount)
		}
	}
	return paid
}

func repeatedMiss(statements []Statement) int64 {
	counts := make(map[int64]int)
	for _, s := range statements {
		if s.IsPaid() {
			counts[s.Estimate-s.Paid]++
		}
	}
	var usual int64
	for miss, n := range counts {
		if n >= minRepeatedMisses && n > counts[usual] {
			usual = miss
		}
	}
	return usual
}

func lastClosing(today time.Time, closingDay int) time.Time {
	closing := OnDay(today.Year(), today.Month(), closingDay)
	if closing.Before(today) {
		return closing
	}
	return OnDay(today.Year(), today.Month()-1, closingDay)
}

func nextDue(closedOn time.Time, dueDay int) time.Time {
	due := OnDay(closedOn.Year(), closedOn.Month(), dueDay)
	if due.After(closedOn) {
		return due
	}
	return OnDay(closedOn.Year(), closedOn.Month()+1, dueDay)
}

func OnDay(year int, month time.Month, day int) time.Time {
	first := time.Date(year, month, 1, 0, 0, 0, 0, time.UTC)
	lastDay := first.AddDate(0, 1, -1).Day()
	return first.AddDate(0, 0, min(day, lastDay)-1)
}
