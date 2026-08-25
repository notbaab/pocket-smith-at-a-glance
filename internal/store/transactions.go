package store

import (
	"context"
	"database/sql"
	"time"
)

// TransactionRow is one cached transaction, in minor units of the account currency.
type TransactionRow struct {
	ID        int64
	Date      string
	Amount    int64
	UpdatedAt string
}

// SyncState describes what the transaction cache holds for one account.
type SyncState struct {
	Exists      bool
	WindowStart string
	WindowEnd   string
	Watermark   string
	FullSyncAt  time.Time
}

// NeedsFullSync reports whether the cached window can be extended incrementally
// or has to be rebuilt. A rebuild is needed when nothing is cached, when the
// requested window starts earlier than the cached one (a year rollover), when we
// have no watermark to sync from, or when the last full sync is older than maxAge
// — the periodic rebuild is what removes transactions deleted upstream, which an
// updated_since sync never reports.
func (s SyncState) NeedsFullSync(windowStart string, maxAge time.Duration, now time.Time) bool {
	if !s.Exists || s.Watermark == "" {
		return true
	}
	if s.WindowStart != windowStart {
		return true
	}
	return now.Sub(s.FullSyncAt) >= maxAge
}

func (s *Store) TransactionSyncState(ctx context.Context, accountID int64) (SyncState, error) {
	var st SyncState
	var fullSyncAt string
	err := s.db.QueryRowContext(ctx, `
		SELECT window_start, window_end, watermark, full_sync_at
		FROM transaction_sync WHERE account_id = ?
	`, accountID).Scan(&st.WindowStart, &st.WindowEnd, &st.Watermark, &fullSyncAt)
	if err == sql.ErrNoRows {
		return SyncState{}, nil
	}
	if err != nil {
		return SyncState{}, err
	}
	st.Exists = true
	// A malformed timestamp leaves FullSyncAt zero, which forces a full sync.
	if t, perr := time.Parse(time.RFC3339, fullSyncAt); perr == nil {
		st.FullSyncAt = t
	}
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
	// Only ever move the watermark forward, and leave full_sync_at alone so the
	// periodic rebuild still comes due.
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
			INSERT INTO transactions (id, account_id, date, amount, updated_at)
			VALUES (?, ?, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET
			  account_id = excluded.account_id,
			  date       = excluded.date,
			  amount     = excluded.amount,
			  updated_at = excluded.updated_at
		`, r.ID, accountID, r.Date, r.Amount, r.UpdatedAt); err != nil {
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
