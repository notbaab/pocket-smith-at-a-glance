package store

import (
	"context"
	"database/sql"
	"strconv"
	"time"
)

func (s *Store) RecordPoll(ctx context.Context, r PollResult) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	ok := 1
	var errText sql.NullString
	if r.Err != nil {
		ok = 0
		errText = sql.NullString{String: r.Err.Error(), Valid: true}
	}

	res, err := tx.ExecContext(ctx,
		`INSERT INTO polls (started_at, finished_at, ok, error, "trigger") VALUES (?, ?, ?, ?, ?)`,
		r.StartedAt.UTC().Format(time.RFC3339), r.FinishedAt.UTC().Format(time.RFC3339), ok, errText, r.Trigger)
	if err != nil {
		return 0, err
	}
	pollID, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}

	if r.Err != nil {
		if err := tx.Commit(); err != nil {
			return 0, err
		}
		return pollID, nil
	}

	if r.UserID != 0 {
		if err := s.SetMeta(ctx, tx, "user_id", strconv.FormatInt(r.UserID, 10)); err != nil {
			return 0, err
		}
	}
	if r.BaseCurrency != "" {
		if err := s.SetMeta(ctx, tx, "base_currency", r.BaseCurrency); err != nil {
			return 0, err
		}
	}

	now := time.Now().UTC().Format(time.RFC3339)

	for _, a := range r.Accounts {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO accounts (id, title, type, currency, first_seen, last_seen)
			VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET
			  title = excluded.title,
			  type = excluded.type,
			  currency = excluded.currency,
			  last_seen = excluded.last_seen
		`, a.ID, a.Title, a.Type, a.Currency, now, now); err != nil {
			return 0, err
		}
	}

	for _, ta := range r.TransactionAccounts {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO transaction_accounts (id, account_id, name, type, currency, first_seen, last_seen)
			VALUES (?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET
			  account_id = excluded.account_id,
			  name = excluded.name,
			  type = excluded.type,
			  currency = excluded.currency,
			  last_seen = excluded.last_seen
		`, ta.ID, ta.AccountID, ta.Name, ta.Type, ta.Currency, now, now); err != nil {
			return 0, err
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO transaction_account_balances (poll_id, transaction_account_id, balance, balance_date)
			VALUES (?, ?, ?, ?)
		`, pollID, ta.ID, ta.Balance, ta.BalanceDate); err != nil {
			return 0, err
		}
	}

	for _, c := range r.Categories {
		isTransfer := 0
		if c.IsTransfer {
			isTransfer = 1
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO categories (id, title, is_transfer, first_seen, last_seen)
			VALUES (?, ?, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET
			  title = excluded.title,
			  is_transfer = excluded.is_transfer,
			  last_seen = excluded.last_seen
		`, c.ID, c.Title, isTransfer, now, now); err != nil {
			return 0, err
		}
	}

	for _, b := range r.Balances {
		mtdDeltaBalance, err := referenceBalanceDelta(ctx, tx, b.AccountID, r.PrevMonth, b.Balance)
		if err != nil {
			return 0, err
		}
		ytdDeltaBalance, err := referenceBalanceDelta(ctx, tx, b.AccountID, r.YearStartMonth, b.Balance)
		if err != nil {
			return 0, err
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO balance_samples (poll_id, account_id, balance, balance_in_base, exchange_rate, balance_date, mtd_delta, ytd_delta, mtd_delta_balance, ytd_delta_balance)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, pollID, b.AccountID, b.Balance, b.BalanceInBase, b.ExchangeRate, b.BalanceDate, b.MTDDelta, b.YTDDelta, mtdDeltaBalance, ytdDeltaBalance); err != nil {
			return 0, err
		}
	}

	for _, b := range r.Budgets {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO budget_samples (poll_id, category_id, kind, actual, forecast, period_start, period_end)
			VALUES (?, ?, ?, ?, ?, ?, ?)
		`, pollID, b.CategoryID, b.Kind, b.Actual, b.Forecast, b.PeriodStart, b.PeriodEnd); err != nil {
			return 0, err
		}
	}

	if r.Summary != nil {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO summary_samples (poll_id, income_actual, income_forecast, expense_actual, expense_forecast, period_start, period_end)
			VALUES (?, ?, ?, ?, ?, ?, ?)
		`, pollID, r.Summary.IncomeActual, r.Summary.IncomeForecast, r.Summary.ExpenseActual, r.Summary.ExpenseForecast,
			r.Summary.PeriodStart, r.Summary.PeriodEnd); err != nil {
			return 0, err
		}
	}

	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return pollID, nil
}

func referenceBalanceDelta(ctx context.Context, tx *sql.Tx, accountID int64, month string, currentBalance int64) (sql.NullInt64, error) {
	if month == "" {
		return sql.NullInt64{}, nil
	}
	var reference int64
	err := tx.QueryRowContext(ctx, `
		SELECT balance FROM month_end_balances WHERE account_id = ? AND month = ?
	`, accountID, month).Scan(&reference)
	if err == sql.ErrNoRows {
		return sql.NullInt64{}, nil
	}
	if err != nil {
		return sql.NullInt64{}, err
	}
	return sql.NullInt64{Int64: currentBalance - reference, Valid: true}, nil
}

func (s *Store) SetMeta(ctx context.Context, tx *sql.Tx, key, value string) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO meta (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value
	`, key, value)
	return err
}

func (s *Store) RecordMonthEnd(ctx context.Context, month string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var existing int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM month_end_balances WHERE month = ?`, month).Scan(&existing); err != nil {
		return err
	}
	if existing > 0 {
		return tx.Commit()
	}

	var lastPollID sql.NullInt64
	if err := tx.QueryRowContext(ctx, `
		SELECT MAX(id) FROM polls WHERE ok = 1 AND substr(started_at, 1, 7) = ?
	`, month).Scan(&lastPollID); err != nil {
		return err
	}
	if !lastPollID.Valid {
		return tx.Commit()
	}

	rows, err := tx.QueryContext(ctx, `
		SELECT account_id, balance, balance_in_base, exchange_rate
		FROM balance_samples WHERE poll_id = ?
	`, lastPollID.Int64)
	if err != nil {
		return err
	}

	type monthEndBalance struct {
		accountID     int64
		balance       int64
		balanceInBase int64
		exchangeRate  float64
	}
	var balances []monthEndBalance
	for rows.Next() {
		var b monthEndBalance
		if err := rows.Scan(&b.accountID, &b.balance, &b.balanceInBase, &b.exchangeRate); err != nil {
			rows.Close()
			return err
		}
		balances = append(balances, b)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()

	now := time.Now().UTC().Format(time.RFC3339)
	for _, b := range balances {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO month_end_balances (month, account_id, balance, balance_in_base, exchange_rate, recorded_at)
			VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT(month, account_id) DO UPDATE SET
			  balance = excluded.balance,
			  balance_in_base = excluded.balance_in_base,
			  exchange_rate = excluded.exchange_rate,
			  recorded_at = excluded.recorded_at
		`, month, b.accountID, b.balance, b.balanceInBase, b.exchangeRate, now); err != nil {
			return err
		}
	}

	return tx.Commit()
}
