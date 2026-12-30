package store

import (
	"database/sql"
	"fmt"
	"time"

	_ "modernc.org/sqlite"
)

type Store struct {
	db *sql.DB
}

func Open(path string) (*Store, error) {
	dsn := path + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(ON)&_pragma=synchronous(NORMAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(4)

	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("ping %s: %w", path, err)
	}

	if err := Migrate(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate %s: %w", path, err)
	}

	var mode string
	if err := db.QueryRow(`PRAGMA journal_mode`).Scan(&mode); err != nil {
		db.Close()
		return nil, fmt.Errorf("check journal_mode %s: %w", path, err)
	}
	if mode != "wal" {
		db.Close()
		return nil, fmt.Errorf("journal_mode = %q, want wal", mode)
	}

	return &Store{db: db}, nil
}

func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) DB() *sql.DB {
	return s.db
}

type PollResult struct {
	StartedAt           time.Time
	FinishedAt          time.Time
	Trigger             string
	Err                 error
	UserID              int64
	BaseCurrency        string
	PrevMonth           string
	YearStartMonth      string
	Accounts            []AccountRow
	Balances            []BalanceRow
	TransactionAccounts []TransactionAccountRow
	Categories          []CategoryRow
	Budgets             []BudgetRow
	Summary             *SummaryRow
}

type AccountRow struct {
	ID       int64
	Title    string
	Type     string
	Currency string
}

type BalanceRow struct {
	AccountID       int64
	Balance         int64
	BalanceInBase   int64
	ExchangeRate    float64
	BalanceDate     string
	MTDDelta        sql.NullInt64
	YTDDelta        sql.NullInt64
	MTDDeltaBalance sql.NullInt64
	YTDDeltaBalance sql.NullInt64
}

type TransactionAccountRow struct {
	ID          int64
	AccountID   int64
	Name        string
	Type        string
	Currency    string
	Balance     int64
	BalanceDate string
}

type CategoryRow struct {
	ID         int64
	Title      string
	IsTransfer bool
}

type BudgetRow struct {
	CategoryID  int64
	Kind        string
	Actual      int64
	Forecast    int64
	PeriodStart string
	PeriodEnd   string
}

type SummaryRow struct {
	IncomeActual    int64
	IncomeForecast  int64
	ExpenseActual   int64
	ExpenseForecast int64
	PeriodStart     string
	PeriodEnd       string
}
