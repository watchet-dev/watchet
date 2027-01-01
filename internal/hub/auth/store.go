// Package auth owns session storage and authentication.
package auth

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/users"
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

func scanSession(row interface{ Scan(...any) error }) (Session, error) {
	var s Session
	err := row.Scan(&s.ID, &s.UserID, &s.IP, &s.UserAgent, &s.CreatedMS, &s.LastSeenMS, &s.IdleExpiresMS, &s.ExpiresMS, &s.RevokedMS)
	if errors.Is(err, sql.ErrNoRows) {
		err = db.ErrNotFound
	}
	return s, err
}

// TouchSession records activity while the session is still valid.
func TouchSession(ctx context.Context, tx *db.Tx, userID, id string) error {
	return touchSession(ctx, tx, userID, id, tx.Now())
}

func touchSession(ctx context.Context, tx *db.Tx, userID, id string, at time.Time) error {
	now := tx.Now().UnixMilli()
	idle := at.Add(sessionIdle).UnixMilli()
	return sessionChanged(tx.QueryRowContext(ctx, `
		UPDATE sessions SET last_seen_ms = ?, idle_expires_ms = min(expires_ms, ?)
		WHERE user_id = ? AND id = ? AND revoked_ms IS NULL AND idle_expires_ms > ? AND expires_ms > ?
			AND last_seen_ms <= ?
		RETURNING id`, at.UnixMilli(), idle, userID, id, now, now, at.UnixMilli()))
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

func activeByToken(ctx context.Context, q db.Querier, hash [32]byte, at int64) (Session, users.User, error) {
	var s Session
	var u users.User
	err := q.QueryRowContext(ctx, `
		SELECT s.id, s.user_id, s.ip, s.user_agent, s.created_ms, s.last_seen_ms, s.idle_expires_ms, s.expires_ms,
			u.email, u.password_hash, u.name, u.tz, u.lang, u.is_admin, u.created, u.updated, ifnull(u.totp_since, 0), u.nav
		FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = ? AND s.revoked_ms IS NULL AND s.idle_expires_ms > ? AND s.expires_ms > ? AND u.disabled = 0`,
		hash[:], at, at).Scan(&s.ID, &s.UserID, &s.IP, &s.UserAgent, &s.CreatedMS, &s.LastSeenMS, &s.IdleExpiresMS, &s.ExpiresMS,
		&u.Email, &u.PasswordHash, &u.Name, &u.TZ, &u.Lang, &u.IsAdmin, &u.Created, &u.Updated, &u.TOTPSince, &u.Nav)
	u.ID = s.UserID
	if errors.Is(err, sql.ErrNoRows) {
		err = db.ErrNotFound
	}
	return s, u, err
}

func trimSessions(ctx context.Context, tx *db.Tx, userID, currentID string) (ids []string, err error) {
	now := tx.Now().UnixMilli()
	rows, err := tx.QueryContext(ctx, `
		UPDATE sessions SET revoked_ms = ? WHERE id IN (
			SELECT id FROM sessions WHERE user_id = ? AND id <> ? AND revoked_ms IS NULL
				AND idle_expires_ms > ? AND expires_ms > ?
			ORDER BY last_seen_ms DESC, id DESC LIMIT -1 OFFSET 49
		) RETURNING id`, now, userID, currentID, now, now)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// ActiveSessions returns the caller's active sessions in activity order.
func ActiveSessions(ctx context.Context, q db.Querier, userID string, now time.Time) (items []Session, err error) {
	at := now.UnixMilli()
	rows, err := q.QueryContext(ctx, selectSession+`
		WHERE user_id = ? AND revoked_ms IS NULL AND idle_expires_ms > ? AND expires_ms > ?
		ORDER BY last_seen_ms DESC, id DESC`, userID, at, at)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		s, err := scanSession(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, s)
	}
	return items, rows.Err()
}

func revokeSessions(ctx context.Context, tx *db.Tx, userID, except string) (int64, error) {
	result, err := tx.ExecContext(ctx, `
		UPDATE sessions SET revoked_ms = ? WHERE user_id = ? AND id <> ? AND revoked_ms IS NULL`,
		tx.Now().UnixMilli(), userID, except)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

// CollectSessions deletes sessions whose absolute expiry or revocation is older than 30 days.
func CollectSessions(ctx context.Context, d *db.DB) error {
	for {
		var n int64
		if err := d.WriteLow(ctx, func(tx *db.Tx) error {
			before := tx.Now().Add(-30 * 24 * time.Hour).UnixMilli()
			result, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE id IN (
    SELECT id FROM sessions WHERE expires_ms < ? OR revoked_ms < ? ORDER BY id LIMIT 500)`, before, before)
			if err != nil {
				return err
			}
			n, err = result.RowsAffected()
			return err
		}); err != nil {
			return err
		}
		if n < 500 {
			return nil
		}
	}
}

// ClearSessions invalidates all credentials restored from a snapshot, API tokens included: one revoked since would
// work again (S26-TOK-8).
func ClearSessions(ctx context.Context, tx *db.Tx) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM sessions"); err != nil {
		return err
	}
	// A restored archive keeps the schema it was made with until the hub starts.
	if exists, err := db.HasTable(ctx, tx, "api_tokens"); err != nil || !exists {
		return err
	}
	_, err := tx.ExecContext(ctx, "DELETE FROM api_tokens")
	return err
}

// RevokeUserSessions revokes a user's sessions from an offline or CLI writer.
func RevokeUserSessions(ctx context.Context, tx *db.Tx, userID string) (int64, error) {
	return revokeSessions(ctx, tx, userID, "")
}
