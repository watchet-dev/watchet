// Package users stores hub user accounts.
package users

import (
	"context"
	"database/sql"
	"errors"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

// NewUser contains the fields needed to create an account.
type NewUser struct {
	ID, Email, PasswordHash, Name, TZ, Lang string
	IsAdmin                                 bool
}

// User is a stored account, including its password hash for authentication.
type User struct {
	NewUser
	Disabled         bool
	Created, Updated int64
}

// Create inserts a new user.
func Create(ctx context.Context, tx *db.Tx, u NewUser) error {
	now := tx.Now().UnixMilli()
	_, err := tx.ExecContext(ctx, `
		INSERT INTO users (id, email, password_hash, name, tz, lang, is_admin, created, updated)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		u.ID, u.Email, u.PasswordHash, u.Name, u.TZ, u.Lang, u.IsAdmin, now, now)
	return err
}

const selectUser = "SELECT id, email, password_hash, name, tz, lang, is_admin, disabled, created, updated FROM users"

// ByID finds a user by ID.
func ByID(ctx context.Context, q db.Querier, id string) (User, error) {
	return scan(q.QueryRowContext(ctx, selectUser+" WHERE id = ?", id))
}

// ByEmail finds a user by normalized email.
func ByEmail(ctx context.Context, q db.Querier, email string) (User, error) {
	return scan(q.QueryRowContext(ctx, selectUser+" WHERE email = ?", email))
}

func scan(row *sql.Row) (User, error) {
	var u User
	err := row.Scan(&u.ID, &u.Email, &u.PasswordHash, &u.Name, &u.TZ, &u.Lang, &u.IsAdmin, &u.Disabled, &u.Created, &u.Updated)
	if errors.Is(err, sql.ErrNoRows) {
		err = db.ErrNotFound
	}
	return u, err
}

// SetProfile changes the editable profile fields.
func SetProfile(ctx context.Context, tx *db.Tx, id, name, tz, lang string) error {
	return changed(tx.QueryRowContext(ctx, `
		UPDATE users SET name = ?, tz = ?, lang = ?, updated = ? WHERE id = ? RETURNING id`,
		name, tz, lang, tx.Now().UnixMilli(), id))
}

// SetPassword stores a password hash supplied by the auth service.
func SetPassword(ctx context.Context, tx *db.Tx, id, hash string) error {
	return changed(tx.QueryRowContext(ctx, `
		UPDATE users SET password_hash = ?, updated = ? WHERE id = ? RETURNING id`, hash, tx.Now().UnixMilli(), id))
}

// SetDisabled updates the account's disabled flag.
func SetDisabled(ctx context.Context, tx *db.Tx, id string, disabled bool) error {
	return changed(tx.QueryRowContext(ctx, `
		UPDATE users SET disabled = ?, updated = ? WHERE id = ? RETURNING id`, disabled, tx.Now().UnixMilli(), id))
}

// SetAdmin updates the account's hub administrator flag.
func SetAdmin(ctx context.Context, tx *db.Tx, id string, admin bool) error {
	return changed(tx.QueryRowContext(ctx, `
		UPDATE users SET is_admin = ?, updated = ? WHERE id = ? RETURNING id`, admin, tx.Now().UnixMilli(), id))
}

func changed(row *sql.Row) error {
	err := row.Scan(new(string))
	if errors.Is(err, sql.ErrNoRows) {
		return db.ErrNotFound
	}
	return err
}

// Empty reports whether initial account setup is still required.
func Empty(ctx context.Context, q db.Querier) (bool, error) {
	var empty bool
	err := q.QueryRowContext(ctx, "SELECT NOT EXISTS(SELECT 1 FROM users)").Scan(&empty)
	return empty, err
}
