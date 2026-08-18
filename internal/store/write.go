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
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO balance_samples (poll_id, account_id, balance, balance_in_base, exchange_rate, balance_date, mtd_delta, ytd_delta)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		`, pollID, b.AccountID, b.Balance, b.BalanceInBase, b.ExchangeRate, b.BalanceDate, b.MTDDelta, b.YTDDelta); err != nil {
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

func (s *Store) SetMeta(ctx context.Context, tx *sql.Tx, key, value string) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO meta (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value
	`, key, value)
	return err
}

func (s *Store) RecordMonthEnd(ctx context.Context, month string) error {
	return nil
}
