package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// CreateToken stores a new PAT record. tokenHash is the sha256 hex of the
// full secret, which is only ever shown to the user once.
func (s *Store) CreateToken(ctx context.Context, userID int64, name, tokenHash string) (*Token, error) {
	now := time.Now().UTC().Format(time.RFC3339)
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO tokens (user_id, name, token_hash, created_at) VALUES (?, ?, ?, ?)`,
		userID, strings.TrimSpace(name), tokenHash, now)
	if err != nil {
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	return &Token{ID: id, UserID: userID, Name: strings.TrimSpace(name), CreatedAt: now}, nil
}

// ListTokens returns a user's tokens, newest first.
func (s *Store) ListTokens(ctx context.Context, userID int64) ([]*Token, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, name, created_at, last_used_at FROM tokens WHERE user_id = ? ORDER BY id DESC`,
		userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Token
	for rows.Next() {
		t := &Token{UserID: userID}
		var lastUsed sql.NullString
		if err := rows.Scan(&t.ID, &t.Name, &t.CreatedAt, &lastUsed); err != nil {
			return nil, err
		}
		if lastUsed.Valid {
			v := lastUsed.String
			t.LastUsedAt = &v
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// RevokeToken deletes one of the user's tokens; it reports whether a row was
// removed (missing/foreign rows count as not removed).
func (s *Store) RevokeToken(ctx context.Context, userID, tokenID int64) (bool, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM tokens WHERE id = ? AND user_id = ?`, tokenID, userID)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// TokenByHash looks a token up by its sha256 hex hash; nil if absent.
func (s *Store) TokenByHash(ctx context.Context, tokenHash string) (*Token, error) {
	t := &Token{}
	err := s.db.QueryRowContext(ctx,
		`SELECT id, user_id, name, created_at FROM tokens WHERE token_hash = ?`, tokenHash,
	).Scan(&t.ID, &t.UserID, &t.Name, &t.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return t, nil
}

// TouchToken records the current time as the token's last use. Writes are
// debounced: last_used_at is only bumped when it is unset or older than
// 5 minutes, so every API read does not grow the WAL (see docs/followup.md).
func (s *Store) TouchToken(ctx context.Context, tokenID int64) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE tokens SET last_used_at = ?
		 WHERE id = ? AND (last_used_at IS NULL OR last_used_at < ?)`,
		time.Now().UTC().Format(time.RFC3339), tokenID,
		time.Now().UTC().Add(-5*time.Minute).Format(time.RFC3339))
	return err
}
