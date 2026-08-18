package store

import (
	"context"
	"time"
)

func (s *Store) Prune(ctx context.Context, budgetCacheDays int) (int64, error) {
	if budgetCacheDays <= 0 {
		return 0, nil
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	cutoffTS := time.Now().UTC().Add(-time.Duration(budgetCacheDays) * 24 * time.Hour).Format(time.RFC3339)

	var cutoffPollID int64
	if err := tx.QueryRowContext(ctx, `
		SELECT COALESCE(MIN(id), 0) FROM polls
		WHERE ok = 1 AND started_at >= ?
	`, cutoffTS).Scan(&cutoffPollID); err != nil {
		return 0, err
	}

	budgetRes, err := tx.ExecContext(ctx, `
		DELETE FROM budget_samples WHERE poll_id < ?
		  AND poll_id <> (SELECT MAX(id) FROM polls WHERE ok = 1)
	`, cutoffPollID)
	if err != nil {
		return 0, err
	}
	summaryRes, err := tx.ExecContext(ctx, `
		DELETE FROM summary_samples WHERE poll_id < ?
		  AND poll_id <> (SELECT MAX(id) FROM polls WHERE ok = 1)
	`, cutoffPollID)
	if err != nil {
		return 0, err
	}

	budgetN, err := budgetRes.RowsAffected()
	if err != nil {
		return 0, err
	}
	summaryN, err := summaryRes.RowsAffected()
	if err != nil {
		return 0, err
	}
	total := budgetN + summaryN

	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return total, nil
}
