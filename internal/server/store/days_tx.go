package store

import (
	"context"
	"fmt"
	"time"
)

// ApplyDays upserts every day in one transaction and returns the number of
// rows applied. Days must be pre-validated (ISO date, known status).
func (s *Store) ApplyDays(ctx context.Context, userID int64, days []Day) (int, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback() // no-op after commit

	now := time.Now().UTC().Format(time.RFC3339)
	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO days (user_id, date, status, updated_at) VALUES (?, ?, ?, ?)
		ON CONFLICT(user_id, date) DO UPDATE SET status = excluded.status, updated_at = excluded.updated_at`)
	if err != nil {
		return 0, err
	}
	defer stmt.Close()
	for _, d := range days {
		if _, err := stmt.ExecContext(ctx, userID, d.Date, d.Status, now); err != nil {
			return 0, fmt.Errorf("apply %s: %w", d.Date, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return len(days), nil
}
