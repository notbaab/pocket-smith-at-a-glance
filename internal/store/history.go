package store

import (
	"context"
	"time"
)

type BalanceSample struct {
	FetchedAt time.Time
	Balance   int64
}

func (s *Store) BalanceSamples(ctx context.Context, since time.Time) (map[int64][]BalanceSample, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT bs.account_id, p.finished_at, bs.balance
		FROM balance_samples bs
		JOIN polls p ON p.id = bs.poll_id
		WHERE p.ok = 1 AND p.finished_at >= ?
		ORDER BY bs.poll_id
	`, since.UTC().Format(time.RFC3339))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	samples := make(map[int64][]BalanceSample)
	for rows.Next() {
		var accountID int64
		var fetchedAt string
		var b BalanceSample
		if err := rows.Scan(&accountID, &fetchedAt, &b.Balance); err != nil {
			return nil, err
		}
		if b.FetchedAt, err = time.Parse(time.RFC3339, fetchedAt); err != nil {
			return nil, err
		}
		samples[accountID] = append(samples[accountID], b)
	}
	return samples, rows.Err()
}
