package coverage

import (
	"testing"
	"time"

	"github.com/notbaab/psdash/internal/statement"
)

func day(s string) time.Time {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	return t
}

func debit(date string, amount int64) statement.Transaction {
	return statement.Transaction{Date: day(date), Amount: -amount}
}

func nothingEntered(string, time.Time) (int64, bool) { return 0, false }

func entered(card, dueOn string, amount int64) func(string, time.Time) (int64, bool) {
	return func(c string, d time.Time) (int64, bool) {
		return amount, c == card && d.Equal(day(dueOn))
	}
}

func trackedCard(current statement.Statement, past ...statement.Statement) Card {
	return Card{Name: "Reserve", DueDay: 1, FromExpenses: true,
		Statement: statement.Result{Current: current, Past: past, Accruing: 700}}
}

func find(t *testing.T, items []Item, name string) Item {
	t.Helper()
	for _, item := range items {
		if item.Name == name {
			return item
		}
	}
	t.Fatalf("no item %q in %+v", name, items)
	return Item{}
}

func TestCalculateAddsUpEverythingFromExpenses(t *testing.T) {
	c := Calculate(Input{
		Today:   day("2026-12-30"),
		Balance: 1337648,
		Transactions: []statement.Transaction{
			debit("2026-12-28", 227430),
		},
		Cards: []Card{
			trackedCard(statement.Statement{DueOn: day("2027-01-01"), Estimate: 239044}),
			{Name: "Costco", DueDay: 22, Statement: statement.Result{Current: statement.Statement{DueOn: day("2027-01-22"), Estimate: 50000}}},
		},
		Bills:   []Bill{{Name: "Daycare", Amount: 227430, Day: 27}},
		Entered: nothingEntered,
	})

	if want := int64(239044 + 227430); c.Needed != want {
		t.Errorf("Needed = %d, want %d", c.Needed, want)
	}
	if want := int64(1337648 - 239044 - 227430); c.Left != want {
		t.Errorf("Left = %d, want %d", c.Left, want)
	}
	if got := find(t, c.Expenses, "Daycare").DueOn; !got.Equal(day("2027-01-27")) {
		t.Errorf("daycare due %v, want 2027-01-27 because December is already paid", got)
	}
	if len(c.Elsewhere) != 1 || c.Elsewhere[0].Name != "Costco" {
		t.Errorf("Elsewhere = %+v, want only Costco", c.Elsewhere)
	}
	if c.Incomplete {
		t.Error("Incomplete = true, want false")
	}
}

func TestTrackedCardStatus(t *testing.T) {
	due := day("2027-01-01")
	unpaid := statement.Statement{DueOn: due, Estimate: 239044}
	paid := statement.Statement{DueOn: due, Estimate: 239044, Paid: 230000}

	tests := []struct {
		name    string
		today   string
		current statement.Statement
		debits  []statement.Transaction
		entered func(string, time.Time) (int64, bool)
		status  Status
		amount  int64
		owed    int64
	}{
		{"estimate", "2026-12-30", unpaid, nil, nothingEntered, StatusEstimate, 239044, 239044},
		{"entered", "2026-12-30", unpaid, nil, entered("Reserve", "2027-01-01", 230000), StatusEntered, 230000, 230000},
		{"entered for another month", "2026-12-30", unpaid, nil, entered("Reserve", "2026-12-01", 1), StatusEstimate, 239044, 239044},
		{"card paid but not withdrawn", "2027-01-02", paid, nil, nothingEntered, StatusClearing, 230000, 230000},
		{"card paid and withdrawn", "2027-01-04", paid, []statement.Transaction{debit("2027-01-03", 230000)}, nothingEntered, StatusPaid, 230000, 0},
		{"withdrawal never found", "2027-01-20", paid, nil, nothingEntered, StatusPaid, 230000, 0},
		{"withdrawn before the card shows it", "2027-01-02", unpaid, []statement.Transaction{debit("2027-01-02", 239044)}, nothingEntered, StatusPaid, 239044, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := Calculate(Input{Today: day(tt.today), Transactions: tt.debits, Cards: []Card{trackedCard(tt.current)}, Entered: tt.entered})
			got := find(t, c.Expenses, "Reserve")
			if got.Status != tt.status || got.Amount != tt.amount || got.Owed != tt.owed {
				t.Errorf("got %s amount %d owed %d, want %s amount %d owed %d", got.Status, got.Amount, got.Owed, tt.status, tt.amount, tt.owed)
			}
		})
	}
}

func TestPreviousPaymentStillClearsAfterTheNextClosing(t *testing.T) {
	card := trackedCard(
		statement.Statement{ClosedOn: day("2027-01-03"), DueOn: day("2027-02-01"), Estimate: 5000},
		statement.Statement{ClosedOn: day("2026-12-03"), DueOn: day("2027-01-01"), Paid: 230000},
	)
	in := Input{Today: day("2027-01-04"), Cards: []Card{card}, Entered: nothingEntered}
	if c := Calculate(in); c.Needed != 235000 || len(c.Expenses) != 2 {
		t.Errorf("Needed = %d with %d items, want 235000 with 2", c.Needed, len(c.Expenses))
	}

	in.Transactions = []statement.Transaction{debit("2027-01-04", 230000)}
	if c := Calculate(in); c.Needed != 5000 || len(c.Expenses) != 1 {
		t.Errorf("Needed = %d with %d items once withdrawn, want 5000 with 1", c.Needed, len(c.Expenses))
	}
}

func TestManualCard(t *testing.T) {
	card := Card{Name: "Apple", DueDay: 31, Manual: true, FromExpenses: true}
	calculate := func(today string, in func(string, time.Time) (int64, bool)) Coverage {
		return Calculate(Input{Today: day(today), Cards: []Card{card}, Entered: in})
	}

	missing := calculate("2026-12-30", nothingEntered)
	if got := find(t, missing.Expenses, "Apple"); got.Status != StatusMissing || !missing.Incomplete {
		t.Errorf("status %s incomplete %v, want missing and incomplete", got.Status, missing.Incomplete)
	}

	amount := entered("Apple", "2026-12-31", 15400)
	if c := calculate("2026-12-30", amount); c.Needed != 15400 || c.Incomplete {
		t.Errorf("Needed = %d incomplete %v, want 15400 and complete", c.Needed, c.Incomplete)
	}
	if c := calculate("2027-01-02", amount); c.Needed != 15400 || !c.Incomplete {
		t.Errorf("Needed = %d incomplete %v, want last month still clearing and January missing", c.Needed, c.Incomplete)
	}
	if c := calculate("2027-01-20", amount); c.Needed != 0 {
		t.Errorf("Needed = %d, want 0 long after the due date", c.Needed)
	}
}

func TestBillDueDate(t *testing.T) {
	bill := Bill{Name: "Daycare", Amount: 227430, Day: 27}
	tests := []struct {
		name   string
		today  string
		debits []statement.Transaction
		want   string
	}{
		{"upcoming", "2026-12-20", nil, "2026-12-27"},
		{"late but not withdrawn", "2026-12-29", nil, "2026-12-27"},
		{"withdrawn", "2026-12-29", []statement.Transaction{debit("2026-12-28", 227430)}, "2027-01-27"},
		{"withdrawn at a slightly different amount", "2026-12-29", []statement.Transaction{debit("2026-12-28", 237430)}, "2027-01-27"},
		{"unrelated withdrawal", "2026-12-29", []statement.Transaction{debit("2026-12-28", 10000)}, "2026-12-27"},
		{"never found", "2027-01-10", nil, "2027-01-27"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := Calculate(Input{Today: day(tt.today), Transactions: tt.debits, Bills: []Bill{bill}, Entered: nothingEntered})
			if got := c.Expenses[0]; !got.DueOn.Equal(day(tt.want)) || c.Needed != bill.Amount {
				t.Errorf("due %s needed %d, want %s and %d", got.DueOn.Format(time.DateOnly), c.Needed, tt.want, bill.Amount)
			}
		})
	}
}
