// Package users stores hub user accounts.
package users

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

// NewUser contains the fields needed to create an account.
type NewUser struct {
	ID, Email, PasswordHash, Name, TZ, Lang string
	IsAdmin                                 bool
}

// User is a stored account, including its password hash for authentication. TOTPSince is when two-factor sign-in
// was turned on, 0 while it is off.
type User struct {
	NewUser
	Disabled         bool
	Created, Updated int64
	TOTPSince        int64
	Nav              Nav
}

// TOTP reports whether the account has two-factor sign-in on.
func (u User) TOTP() bool { return u.TOTPSince != 0 }

// Create inserts a new user.
func Create(ctx context.Context, tx *db.Tx, u NewUser) error {
	now := tx.Now().UnixMilli()
	_, err := tx.ExecContext(ctx, `
		INSERT INTO users (id, email, password_hash, name, tz, lang, is_admin, created, updated)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		u.ID, u.Email, u.PasswordHash, u.Name, u.TZ, u.Lang, u.IsAdmin, now, now)
	return err
}

const selectUser = "SELECT id, email, password_hash, name, tz, lang, is_admin, disabled, created, updated, ifnull(totp_since, 0), nav FROM users"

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
	err := row.Scan(&u.ID, &u.Email, &u.PasswordHash, &u.Name, &u.TZ, &u.Lang, &u.IsAdmin, &u.Disabled, &u.Created, &u.Updated, &u.TOTPSince, &u.Nav)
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

// SetNav replaces the user's sidebar menu.
func SetNav(ctx context.Context, tx *db.Tx, id string, nav Nav) error {
	body, err := json.Marshal(nav.Lists())
	if err != nil {
		return err
	}
	return changed(tx.QueryRowContext(ctx, `
		UPDATE users SET nav = ?, updated = ? WHERE id = ? RETURNING id`, string(body), tx.Now().UnixMilli(), id))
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

// Empty reports whether no user exists yet (the hub then logs the create-admin hint).
func Empty(ctx context.Context, q db.Querier) (bool, error) {
	var empty bool
	err := q.QueryRowContext(ctx, "SELECT NOT EXISTS(SELECT 1 FROM users)").Scan(&empty)
	return empty, err
}

// AdminUser contains the account fields exposed to a hub administrator.
type AdminUser struct {
	ID          string `json:"id"`
	Email       string `json:"email"`
	Name        string `json:"name"`
	IsAdmin     bool   `json:"is_admin"`
	Disabled    bool   `json:"disabled"`
	Created     int64  `json:"created"`
	LastSeenMS  *int64 `json:"last_seen_ms"`
	Memberships int64  `json:"memberships"`
	TOTP        bool   `json:"totp"`
}

const adminUserQuery = `SELECT u.id,u.email,u.name,u.is_admin,u.disabled,u.created,u.totp_since IS NOT NULL,
 (SELECT max(s.last_seen_ms) FROM sessions s WHERE s.user_id=u.id),
 (SELECT count(*) FROM workspace_members m WHERE m.user_id=u.id)
 FROM users u`

type scanner interface{ Scan(...any) error }

func scanAdminUser(r scanner) (AdminUser, error) {
	var u AdminUser
	err := r.Scan(&u.ID, &u.Email, &u.Name, &u.IsAdmin, &u.Disabled, &u.Created, &u.TOTP, &u.LastSeenMS, &u.Memberships)
	if errors.Is(err, sql.ErrNoRows) {
		err = db.ErrNotFound
	}
	return u, err
}

// AdminByID reads one account's administrator view.
func AdminByID(ctx context.Context, q db.Querier, id string) (AdminUser, error) {
	return scanAdminUser(q.QueryRowContext(ctx, adminUserQuery+" WHERE u.id=?", id))
}

// AdminList returns a page of account records ordered by email.
func AdminList(ctx context.Context, q db.Querier, email string, limit int) (items []AdminUser, err error) {
	rows, err := q.QueryContext(ctx, adminUserQuery+" WHERE u.email>? ORDER BY u.email LIMIT ?", email, limit)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		u, err := scanAdminUser(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, u)
	}
	return items, rows.Err()
}

// CountEnabledAdmins counts the administrators who can still sign in.
func CountEnabledAdmins(ctx context.Context, q db.Querier) (int64, error) {
	var n int64
	err := q.QueryRowContext(ctx, "SELECT count(*) FROM users WHERE is_admin=1 AND disabled=0").Scan(&n)
	return n, err
}
