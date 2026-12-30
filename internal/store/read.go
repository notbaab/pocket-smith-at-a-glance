package store

import (
	"context"
	"database/sql"
	"time"
)

type Snapshot struct {
	PollID       int64
	FetchedAt    time.Time
	BaseCurrency string
	Accounts     []AccountBalance
	Budgets      []BudgetSample
	Summary      *SummaryRow
	HasData      bool
}

type AccountBalance struct {
	AccountID       int64
	Title           string
	Currency        string
	Balance         int64
	BalanceInBase   int64
	ExchangeRate    float64
	BalanceDate     string
	MTDDelta        sql.NullInt64
	YTDDelta        sql.NullInt64
	MTDDeltaBalance sql.NullInt64
	YTDDeltaBalance sql.NullInt64
	Hidden          bool
	Goal            sql.NullInt64
	DeltaSource     string
}

type BudgetSample struct {
	CategoryID  int64
	Category    string
	IsTransfer  bool
	Kind        string
	Actual      int64
	Forecast    int64
	PeriodStart string
	PeriodEnd   string
}

type Health struct {
	LastPollAt          time.Time
	LastOK              bool
	LastSuccessAt       time.Time
	ConsecutiveFailures int
	LastError           string
	HasPolls            bool
}

func (s *Store) LatestSnapshot(ctx context.Context) (*Snapshot, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var pollID int64
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(id), 0) FROM polls WHERE ok = 1`).Scan(&pollID); err != nil {
		return nil, err
	}
	if pollID == 0 {
		return &Snapshot{HasData: false}, nil
	}

	var finishedAtStr string
	if err := tx.QueryRowContext(ctx, `SELECT finished_at FROM polls WHERE id = ?`, pollID).Scan(&finishedAtStr); err != nil {
		return nil, err
	}
	fetchedAt, err := time.Parse(time.RFC3339, finishedAtStr)
	if err != nil {
		return nil, err
	}

	var baseCurrency string
	if err := tx.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = 'base_currency'`).Scan(&baseCurrency); err != nil && err != sql.ErrNoRows {
		return nil, err
	}

	accounts, err := readAccountBalances(ctx, tx, pollID)
	if err != nil {
		return nil, err
	}

	budgets, err := readBudgetSamples(ctx, tx, pollID)
	if err != nil {
		return nil, err
	}

	summary, err := readSummary(ctx, tx, pollID)
	if err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}

	return &Snapshot{
		PollID:       pollID,
		FetchedAt:    fetchedAt,
		BaseCurrency: baseCurrency,
		Accounts:     accounts,
		Budgets:      budgets,
		Summary:      summary,
		HasData:      true,
	}, nil
}

func readAccountBalances(ctx context.Context, tx *sql.Tx, pollID int64) ([]AccountBalance, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT bs.account_id, a.title, a.currency, bs.balance, bs.balance_in_base, bs.exchange_rate, bs.balance_date,
		       bs.mtd_delta, bs.ytd_delta, bs.mtd_delta_balance, bs.ytd_delta_balance,
		       COALESCE(ap.hidden, 0), ap.goal, COALESCE(ap.delta_source, 'transactions')
		FROM balance_samples bs
		JOIN accounts a ON a.id = bs.account_id
		LEFT JOIN account_prefs ap ON ap.account_id = bs.account_id
		WHERE bs.poll_id = ?
		ORDER BY CASE WHEN ap.sort_order IS NULL THEN 1 ELSE 0 END, ap.sort_order, a.id
	`, pollID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var accounts []AccountBalance
	for rows.Next() {
		var ab AccountBalance
		var hidden int
		if err := rows.Scan(&ab.AccountID, &ab.Title, &ab.Currency, &ab.Balance, &ab.BalanceInBase,
			&ab.ExchangeRate, &ab.BalanceDate, &ab.MTDDelta, &ab.YTDDelta, &ab.MTDDeltaBalance, &ab.YTDDeltaBalance,
			&hidden, &ab.Goal, &ab.DeltaSource); err != nil {
			return nil, err
		}
		ab.Hidden = hidden != 0
		accounts = append(accounts, ab)
	}
	return accounts, rows.Err()
}

func readBudgetSamples(ctx context.Context, tx *sql.Tx, pollID int64) ([]BudgetSample, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT bs.category_id, c.title, c.is_transfer, bs.kind, bs.actual, bs.forecast, bs.period_start, bs.period_end
		FROM budget_samples bs
		JOIN categories c ON c.id = bs.category_id
		WHERE bs.poll_id = ?
		ORDER BY c.id, bs.kind
	`, pollID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var budgets []BudgetSample
	for rows.Next() {
		var b BudgetSample
		var isTransfer int
		if err := rows.Scan(&b.CategoryID, &b.Category, &isTransfer, &b.Kind, &b.Actual, &b.Forecast,
			&b.PeriodStart, &b.PeriodEnd); err != nil {
			return nil, err
		}
		b.IsTransfer = isTransfer != 0
		budgets = append(budgets, b)
	}
	return budgets, rows.Err()
}

func readSummary(ctx context.Context, tx *sql.Tx, pollID int64) (*SummaryRow, error) {
	var sr SummaryRow
	err := tx.QueryRowContext(ctx, `
		SELECT income_actual, income_forecast, expense_actual, expense_forecast, period_start, period_end
		FROM summary_samples WHERE poll_id = ?
	`, pollID).Scan(&sr.IncomeActual, &sr.IncomeForecast, &sr.ExpenseActual, &sr.ExpenseForecast,
		&sr.PeriodStart, &sr.PeriodEnd)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &sr, nil
}

func (s *Store) Health(ctx context.Context) (Health, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return Health{}, err
	}
	defer tx.Rollback()

	var h Health
	var finishedAt string
	var ok int
	var errText sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT finished_at, ok, error FROM polls ORDER BY id DESC LIMIT 1`).
		Scan(&finishedAt, &ok, &errText)
	if err == sql.ErrNoRows {
		return Health{}, nil
	}
	if err != nil {
		return Health{}, err
	}
	h.HasPolls = true
	h.LastOK = ok == 1
	if errText.Valid {
		h.LastError = errText.String
	}
	h.LastPollAt, err = time.Parse(time.RFC3339, finishedAt)
	if err != nil {
		return Health{}, err
	}

	var lastSuccess sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT finished_at FROM polls WHERE ok = 1 ORDER BY id DESC LIMIT 1`).Scan(&lastSuccess)
	if err != nil && err != sql.ErrNoRows {
		return Health{}, err
	}
	if lastSuccess.Valid {
		h.LastSuccessAt, err = time.Parse(time.RFC3339, lastSuccess.String)
		if err != nil {
			return Health{}, err
		}
	}

	err = tx.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM polls
		WHERE id > COALESCE((SELECT MAX(id) FROM polls WHERE ok = 1), 0)
	`).Scan(&h.ConsecutiveFailures)
	if err != nil {
		return Health{}, err
	}

	if err := tx.Commit(); err != nil {
		return Health{}, err
	}
	return h, nil
}

func (s *Store) GetMeta(ctx context.Context, key string) (string, bool, error) {
	var value string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = ?`, key).Scan(&value)
	if err == sql.ErrNoRows {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return value, true, nil
}

func (s *Store) LatestTransactionAccounts(ctx context.Context) ([]TransactionAccountRow, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT ta.id, ta.account_id, ta.name, COALESCE(ta.type, ''), ta.currency, b.balance, b.balance_date
		FROM transaction_account_balances b
		JOIN transaction_accounts ta ON ta.id = b.transaction_account_id
		WHERE b.poll_id = (SELECT MAX(id) FROM polls WHERE ok = 1)
		ORDER BY ta.id
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var accounts []TransactionAccountRow
	for rows.Next() {
		var a TransactionAccountRow
		if err := rows.Scan(&a.ID, &a.AccountID, &a.Name, &a.Type, &a.Currency, &a.Balance, &a.BalanceDate); err != nil {
			return nil, err
		}
		accounts = append(accounts, a)
	}
	return accounts, rows.Err()
}
