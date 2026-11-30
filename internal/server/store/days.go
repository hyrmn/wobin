package store

import (
	"context"
	"strconv"
	"time"
)

// Day is one stored day entry (ISO date + status slug).
type Day struct {
	Date   string
	Status string
}

// UpsertDay sets the status for a user's date, overwriting any previous one.
func (s *Store) UpsertDay(ctx context.Context, userID int64, date, status string) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO days (user_id, date, status, updated_at) VALUES (?, ?, ?, ?)
		ON CONFLICT(user_id, date) DO UPDATE SET status = excluded.status, updated_at = excluded.updated_at`,
		userID, date, status, time.Now().UTC().Format(time.RFC3339))
	return err
}

// DeleteDay clears a user's date. It reports whether a row was removed.
func (s *Store) DeleteDay(ctx context.Context, userID int64, date string) (bool, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM days WHERE user_id = ? AND date = ?`, userID, date)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// ListDays returns all entries of a user within [from, to] (ISO dates,
// inclusive), ordered by date.
func (s *Store) ListDays(ctx context.Context, userID int64, from, to string) ([]Day, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT date, status FROM days WHERE user_id = ? AND date >= ? AND date <= ? ORDER BY date`,
		userID, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var days []Day
	for rows.Next() {
		var d Day
		if err := rows.Scan(&d.Date, &d.Status); err != nil {
			return nil, err
		}
		days = append(days, d)
	}
	return days, rows.Err()
}

// CountByStatus aggregates entry counts per status within [from, to].
func (s *Store) CountByStatus(ctx context.Context, userID int64, from, to string) (map[string]int, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT status, COUNT(*) FROM days WHERE user_id = ? AND date >= ? AND date <= ? GROUP BY status`,
		userID, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	counts := map[string]int{}
	for rows.Next() {
		var st string
		var n int
		if err := rows.Scan(&st, &n); err != nil {
			return nil, err
		}
		counts[st] = n
	}
	return counts, rows.Err()
}

// YearCounts aggregates per month ("YYYY-MM") and status over one year.
func (s *Store) YearCounts(ctx context.Context, userID int64, year int) (map[string]map[string]int, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT substr(date, 1, 7) AS month, status, COUNT(*)
		FROM days
		WHERE user_id = ? AND date >= ? AND date <= ?
		GROUP BY month, status`,
		userID, fmtYear(year), fmtYearEnd(year))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]map[string]int{}
	for rows.Next() {
		var month, st string
		var n int
		if err := rows.Scan(&month, &st, &n); err != nil {
			return nil, err
		}
		if out[month] == nil {
			out[month] = map[string]int{}
		}
		out[month][st] = n
	}
	return out, rows.Err()
}

func fmtYear(year int) string    { return strconv.Itoa(year) + "-01-01" }
func fmtYearEnd(year int) string { return strconv.Itoa(year) + "-12-31" }
