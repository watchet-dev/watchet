// Package auth owns session storage and authentication.
package auth

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

const (
	sessionIdle     = 14 * 24 * time.Hour
	sessionAbsolute = 30 * 24 * time.Hour
)

// NewSession contains the fields required to create a session.
type NewSession struct {
	ID, UserID    string
	TokenHash     [32]byte
	IP, UserAgent string
}

// Session contains session metadata. Token hashes stay in storage.
type Session struct {
	ID, UserID                                      string
	IP, UserAgent                                   string
	CreatedMS, LastSeenMS, IdleExpiresMS, ExpiresMS int64
	RevokedMS                                       *int64
}

// CreateSession stores the token hash with the Stage 0 session lifetimes.
func CreateSession(ctx context.Context, tx *db.Tx, s NewSession) error {
	now := tx.Now()
	_, err := tx.ExecContext(ctx, `
		INSERT INTO sessions (id, user_id, token_hash, created_ms, last_seen_ms, idle_expires_ms, expires_ms, ip, user_agent)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		s.ID, s.UserID, s.TokenHash[:], now.UnixMilli(), now.UnixMilli(),
		now.Add(sessionIdle).UnixMilli(), now.Add(sessionAbsolute).UnixMilli(), s.IP, s.UserAgent)
	return err
}

const selectSession = "SELECT id, user_id, ip, user_agent, created_ms, last_seen_ms, idle_expires_ms, expires_ms, revoked_ms FROM sessions"

// SessionByHash loads the record associated with a token hash.
func SessionByHash(ctx context.Context, q db.Querier, hash [32]byte) (Session, error) {
	return scanSession(q.QueryRowContext(ctx, selectSession+" WHERE token_hash = ?", hash[:]))
}

// SessionByID finds a session in the supplied user's account.
func SessionByID(ctx context.Context, q db.Querier, userID, id string) (Session, error) {
	return scanSession(q.QueryRowContext(ctx, selectSession+" WHERE user_id = ? AND id = ?", userID, id))
}

func scanSession(row *sql.Row) (Session, error) {
	var s Session
	err := row.Scan(&s.ID, &s.UserID, &s.IP, &s.UserAgent, &s.CreatedMS, &s.LastSeenMS, &s.IdleExpiresMS, &s.ExpiresMS, &s.RevokedMS)
	if errors.Is(err, sql.ErrNoRows) {
		err = db.ErrNotFound
	}
	return s, err
}

// TouchSession records activity while the session is still valid.
func TouchSession(ctx context.Context, tx *db.Tx, userID, id string) error {
	now := tx.Now()
	return sessionChanged(tx.QueryRowContext(ctx, `
		UPDATE sessions SET last_seen_ms = ?, idle_expires_ms = CASE WHEN expires_ms < ? THEN expires_ms ELSE ? END
		WHERE user_id = ? AND id = ? AND revoked_ms IS NULL AND idle_expires_ms > ? AND expires_ms > ?
		RETURNING id`,
		now.UnixMilli(), now.Add(sessionIdle).UnixMilli(), now.Add(sessionIdle).UnixMilli(),
		userID, id, now.UnixMilli(), now.UnixMilli()))
}

// RevokeSession revokes an active session belonging to userID.
func RevokeSession(ctx context.Context, tx *db.Tx, userID, id string) error {
	now := tx.Now().UnixMilli()
	return sessionChanged(tx.QueryRowContext(ctx, `
		UPDATE sessions SET revoked_ms = ?
		WHERE user_id = ? AND id = ? AND revoked_ms IS NULL AND idle_expires_ms > ? AND expires_ms > ?
		RETURNING id`, now, userID, id, now, now))
}

func sessionChanged(row *sql.Row) error {
	err := row.Scan(new(string))
	if errors.Is(err, sql.ErrNoRows) {
		return db.ErrNotFound
	}
	return err
}
