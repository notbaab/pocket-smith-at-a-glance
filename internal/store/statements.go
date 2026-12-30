package store

import (
	"context"
	"database/sql"
	"time"
)

type StatementKey struct {
	Card  string
	DueOn string
}

func (s *Store) SetStatementAmount(ctx context.Context, key StatementKey, amount sql.NullInt64) error {
	if !amount.Valid {
		_, err := s.db.ExecContext(ctx, `DELETE FROM statement_amounts WHERE card = ? AND due_on = ?`, key.Card, key.DueOn)
		return err
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO statement_amounts (card, due_on, amount, updated_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(card, due_on) DO UPDATE SET amount = excluded.amount, updated_at = excluded.updated_at
	`, key.Card, key.DueOn, amount.Int64, time.Now().UTC().Format(time.RFC3339))
	return err
}

func (s *Store) StatementAmounts(ctx context.Context) (map[StatementKey]int64, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT card, due_on, amount FROM statement_amounts`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	amounts := make(map[StatementKey]int64)
	for rows.Next() {
		var key StatementKey
		var amount int64
		if err := rows.Scan(&key.Card, &key.DueOn, &amount); err != nil {
			return nil, err
		}
		amounts[key] = amount
	}
	return amounts, rows.Err()
}
