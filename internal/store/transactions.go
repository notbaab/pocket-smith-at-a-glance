package store

import (
	"context"
	"database/sql"
	"time"
)

// TransactionRow is one cached transaction, in minor units of the account currency.
type TransactionRow struct {
	ID                   int64
	Date                 string
	Amount               int64
	UpdatedAt            string
	TransactionAccountID sql.NullInt64
}

// SyncState describes what the transaction cache holds for one account.
type SyncState struct {
	Exists      bool
	WindowStart string
	WindowEnd   string
	Watermark   string
}

func (s SyncState) NeedsFullSync(windowStart string) bool {
	return !s.Exists || s.Watermark == "" || windowStart < s.WindowStart
}

func (s *Store) TransactionSyncState(ctx context.Context, accountID int64) (SyncState, error) {
	var st SyncState
	err := s.db.QueryRowContext(ctx, `
		SELECT window_start, window_end, watermark
		FROM transaction_sync WHERE account_id = ?
	`, accountID).Scan(&st.WindowStart, &st.WindowEnd, &st.Watermark)
	if err == sql.ErrNoRows {
		return SyncState{}, nil
	}
	if err != nil {
		return SyncState{}, err
	}
	st.Exists = true
	return st, nil
}

// ReplaceTransactionWindow rebuilds the cache for one account: every cached
// transaction in [start, end] is dropped and replaced by rows. This is the only
// path that removes transactions deleted upstream.
func (s *Store) ReplaceTransactionWindow(ctx context.Context, accountID int64, start, end string, rows []TransactionRow, now time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, `
		DELETE FROM transactions WHERE account_id = ? AND date >= ? AND date <= ?
	`, accountID, start, end); err != nil {
		return err
	}
	watermark, err := insertTransactions(ctx, tx, accountID, rows)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO transaction_sync (account_id, window_start, window_end, watermark, full_sync_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(account_id) DO UPDATE SET
		  window_start = excluded.window_start,
		  window_end   = excluded.window_end,
		  watermark    = excluded.watermark,
		  full_sync_at = excluded.full_sync_at
	`, accountID, start, end, watermark, now.UTC().Format(time.RFC3339)); err != nil {
		return err
	}
	return tx.Commit()
}

// ApplyTransactionUpdates upserts the transactions an updated_since sync
// returned and advances the watermark. Upserting by transaction ID is what makes
// an edited transaction replace its old amount instead of adding to it.
func (s *Store) ApplyTransactionUpdates(ctx context.Context, accountID int64, end string, rows []TransactionRow) error {
	if len(rows) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	watermark, err := insertTransactions(ctx, tx, accountID, rows)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE transaction_sync
		SET watermark = MAX(watermark, ?), window_end = MAX(window_end, ?)
		WHERE account_id = ?
	`, watermark, end, accountID); err != nil {
		return err
	}
	return tx.Commit()
}

func insertTransactions(ctx context.Context, tx *sql.Tx, accountID int64, rows []TransactionRow) (string, error) {
	var watermark string
	for _, r := range rows {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO transactions (id, account_id, transaction_account_id, date, amount, updated_at)
			VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET
			  account_id = excluded.account_id,
			  transaction_account_id = excluded.transaction_account_id,
			  date       = excluded.date,
			  amount     = excluded.amount,
			  updated_at = excluded.updated_at
		`, r.ID, accountID, r.TransactionAccountID, r.Date, r.Amount, r.UpdatedAt); err != nil {
			return "", err
		}
		if r.UpdatedAt > watermark {
			watermark = r.UpdatedAt
		}
	}
	return watermark, nil
}

// SumTransactions totals the cached transactions for an account over
// [start, end] inclusive, in minor units of the account currency.
func (s *Store) SumTransactions(ctx context.Context, accountID int64, start, end string) (int64, error) {
	var total int64
	err := s.db.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(amount), 0) FROM transactions
		WHERE account_id = ? AND date >= ? AND date <= ?
	`, accountID, start, end).Scan(&total)
	return total, err
}

func (s *Store) CountTransactions(ctx context.Context, accountID int64, start, end string) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM transactions
		WHERE account_id = ? AND date >= ? AND date <= ?
	`, accountID, start, end).Scan(&n)
	return n, err
}

// AccountDeltaSources returns each account's configured delta source, keyed by
// account ID. Accounts with no preference row are absent; the caller applies the
// 'transactions' default.
func (s *Store) AccountDeltaSources(ctx context.Context) (map[int64]string, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT account_id, delta_source FROM account_prefs WHERE delta_source IS NOT NULL
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	sources := make(map[int64]string)
	for rows.Next() {
		var id int64
		var source string
		if err := rows.Scan(&id, &source); err != nil {
			return nil, err
		}
		sources[id] = source
	}
	return sources, rows.Err()
}

func (s *Store) TransactionAccountTransactions(ctx context.Context, transactionAccountID int64) ([]TransactionRow, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, date, amount, updated_at, transaction_account_id FROM transactions
		WHERE transaction_account_id = ? ORDER BY date, id
	`, transactionAccountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var txs []TransactionRow
	for rows.Next() {
		var t TransactionRow
		if err := rows.Scan(&t.ID, &t.Date, &t.Amount, &t.UpdatedAt, &t.TransactionAccountID); err != nil {
			return nil, err
		}
		txs = append(txs, t)
	}
	return txs, rows.Err()
}
