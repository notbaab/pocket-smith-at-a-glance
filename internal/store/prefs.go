package store

import (
	"context"
	"database/sql"
	"time"
)

func (s *Store) SetAccountHidden(ctx context.Context, accountID int64, hidden bool) error {
	h := 0
	if hidden {
		h = 1
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO account_prefs (account_id, hidden, updated_at)
		VALUES (?, ?, ?)
		ON CONFLICT(account_id) DO UPDATE SET hidden = excluded.hidden, updated_at = excluded.updated_at
	`, accountID, h, time.Now().UTC().Format(time.RFC3339))
	return err
}

func (s *Store) SetAccountDeltaSource(ctx context.Context, accountID int64, source string) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO account_prefs (account_id, delta_source, updated_at)
		VALUES (?, ?, ?)
		ON CONFLICT(account_id) DO UPDATE SET delta_source = excluded.delta_source, updated_at = excluded.updated_at
	`, accountID, source, time.Now().UTC().Format(time.RFC3339))
	return err
}

func (s *Store) SetAccountGoal(ctx context.Context, accountID int64, goal sql.NullInt64) error {
	var g any
	if goal.Valid {
		g = goal.Int64
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO account_prefs (account_id, goal, updated_at)
		VALUES (?, ?, ?)
		ON CONFLICT(account_id) DO UPDATE SET goal = excluded.goal, updated_at = excluded.updated_at
	`, accountID, g, time.Now().UTC().Format(time.RFC3339))
	return err
}
