package coverage

import (
	"slices"
	"time"

	"github.com/notbaab/psdash/internal/statement"
)

const (
	debitEarlyDays = 5
	debitLateDays  = 7
)

type Status string

const (
	StatusEstimate  Status = "estimate"
	StatusEntered   Status = "entered"
	StatusMissing   Status = "missing"
	StatusClearing  Status = "clearing"
	StatusPaid      Status = "paid"
	StatusScheduled Status = "scheduled"
)

type Card struct {
	Name         string
	DueDay       int
	Manual       bool
	FromExpenses bool
	Statement    statement.Result
}

type Bill struct {
	Name   string
	Amount int64
	Day    int
}

type Input struct {
	Today        time.Time
	Balance      int64
	Transactions []statement.Transaction
	Cards        []Card
	Bills        []Bill
	Entered      func(card string, dueOn time.Time) (int64, bool)
}

type Item struct {
	Name      string
	DueOn     time.Time
	Amount    int64
	Owed      int64
	Status    Status
	Tracked   bool
	Accruing  int64
	Editable  bool
	IsEntered bool
}

type Coverage struct {
	Balance    int64
	Needed     int64
	Left       int64
	Incomplete bool
	Expenses   []Item
	Elsewhere  []Item
}

func Calculate(in Input) Coverage {
	c := Coverage{Balance: in.Balance}
	for _, card := range in.Cards {
		if card.FromExpenses {
			c.Expenses = append(c.Expenses, in.stillClearing(card)...)
			c.Expenses = append(c.Expenses, in.settle(in.cardItem(card)))
		} else {
			c.Elsewhere = append(c.Elsewhere, in.cardItem(card))
		}
	}
	for _, bill := range in.Bills {
		c.Expenses = append(c.Expenses, in.billItem(bill))
	}

	byDueDate := func(a, b Item) int { return a.DueOn.Compare(b.DueOn) }
	slices.SortStableFunc(c.Expenses, byDueDate)
	slices.SortStableFunc(c.Elsewhere, byDueDate)

	for _, item := range c.Expenses {
		c.Needed += item.Owed
		if item.Status == StatusMissing {
			c.Incomplete = true
		}
	}
	c.Left = c.Balance - c.Needed
	return c
}

func (in Input) cardItem(card Card) Item {
	item := Item{Name: card.Name, Editable: true}
	if card.Manual {
		item.DueOn = nextOccurrence(in.Today, card.DueDay)
		item.Status = StatusMissing
	} else {
		current := card.Statement.Current
		item.DueOn = current.DueOn
		item.Status = StatusEstimate
		item.Amount = max(current.Estimate, 0)
		item.Tracked = true
		item.Accruing = card.Statement.Accruing
	}

	if amount, ok := in.Entered(card.Name, item.DueOn); ok {
		item.Amount = amount
		item.Status = StatusEntered
		item.IsEntered = true
	}
	if item.Tracked && card.Statement.Current.IsPaid() {
		item.Amount = card.Statement.Current.Paid
		item.Status = StatusPaid
		item.Editable = false
	}
	if item.Status != StatusPaid {
		item.Owed = item.Amount
	}
	return item
}

func (in Input) settle(item Item) Item {
	if item.Status == StatusMissing {
		return item
	}
	if in.hasDebit(item.DueOn, item.Amount, 0) {
		item.Status = StatusPaid
		item.Owed = 0
		item.Editable = false
		return item
	}
	if item.Status == StatusPaid && in.mayStillClear(item.DueOn) {
		item.Status = StatusClearing
		item.Owed = item.Amount
	}
	return item
}

func (in Input) stillClearing(card Card) []Item {
	var item Item
	if card.Manual {
		dueOn := previousOccurrence(in.Today, card.DueDay)
		amount, ok := in.Entered(card.Name, dueOn)
		if !ok {
			return nil
		}
		item = Item{DueOn: dueOn, Amount: amount}
	} else {
		if len(card.Statement.Past) == 0 || !card.Statement.Past[0].IsPaid() {
			return nil
		}
		previous := card.Statement.Past[0]
		item = Item{DueOn: previous.DueOn, Amount: previous.Paid}
	}

	if item.Amount == 0 || !in.mayStillClear(item.DueOn) || in.hasDebit(item.DueOn, item.Amount, 0) {
		return nil
	}
	item.Name = card.Name
	item.Owed = item.Amount
	item.Status = StatusClearing
	return []Item{item}
}

func (in Input) billItem(bill Bill) Item {
	dueOn := nextOccurrence(in.Today.AddDate(0, 0, -debitLateDays), bill.Day)
	for in.hasDebit(dueOn, bill.Amount, bill.Amount/10) {
		dueOn = nextOccurrence(dueOn.AddDate(0, 0, 1), bill.Day)
	}
	return Item{Name: bill.Name, DueOn: dueOn, Amount: bill.Amount, Owed: bill.Amount, Status: StatusScheduled}
}

func (in Input) hasDebit(dueOn time.Time, amount, tolerance int64) bool {
	from := dueOn.AddDate(0, 0, -debitEarlyDays)
	to := dueOn.AddDate(0, 0, debitLateDays)
	return slices.ContainsFunc(in.Transactions, func(tx statement.Transaction) bool {
		difference := -tx.Amount - amount
		return tx.Amount < 0 && max(difference, -difference) <= tolerance &&
			!tx.Date.Before(from) && !tx.Date.After(to)
	})
}

func (in Input) mayStillClear(dueOn time.Time) bool {
	return !in.Today.After(dueOn.AddDate(0, 0, debitLateDays))
}

func nextOccurrence(from time.Time, day int) time.Time {
	d := statement.OnDay(from.Year(), from.Month(), day)
	if d.Before(from) {
		return statement.OnDay(from.Year(), from.Month()+1, day)
	}
	return d
}

func previousOccurrence(today time.Time, day int) time.Time {
	next := nextOccurrence(today, day)
	return statement.OnDay(next.Year(), next.Month()-1, day)
}
