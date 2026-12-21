// Package workspaces owns workspace records, memberships and invites.
package workspaces

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

// Status is a workspace's lifecycle state.
type Status string

const (
	Active    Status = "active"
	Suspended Status = "suspended"
	Deleted   Status = "deleted"
)

// Workspace describes a workspace in storage.
type Workspace struct {
	ID, Name, Slug   string
	Status           Status
	PurgeAt          *int64
	Created, Updated int64
	// TOTPRequired refuses its routes to callers without two-factor sign-in (S18-WS-2).
	TOTPRequired bool
}

// Create inserts an active workspace.
func Create(ctx context.Context, tx *db.Tx, id, name, slug string) error {
	now := tx.Now().UnixMilli()
	_, err := tx.ExecContext(ctx, "INSERT INTO workspaces (id, name, slug, created, updated) VALUES (?, ?, ?, ?, ?)", id, name, slug, now, now)
	return err
}

const selectWorkspace = "SELECT id, name, slug, status, purge_at, created, updated, totp_required FROM workspaces"

// ByID returns a workspace by ID.
func ByID(ctx context.Context, q db.Querier, id string) (Workspace, error) {
	return scanWorkspace(q.QueryRowContext(ctx, selectWorkspace+" WHERE id = ?", id))
}

// BySlug returns a workspace by its immutable slug.
func BySlug(ctx context.Context, q db.Querier, slug string) (Workspace, error) {
	return scanWorkspace(q.QueryRowContext(ctx, selectWorkspace+" WHERE slug = ?", slug))
}

func scanWorkspace(row *sql.Row) (Workspace, error) {
	var w Workspace
	err := row.Scan(&w.ID, &w.Name, &w.Slug, &w.Status, &w.PurgeAt, &w.Created, &w.Updated, &w.TOTPRequired)
	return w, rowError(err)
}

// Rename updates the display name.
func Rename(ctx context.Context, tx *db.Tx, id, name string) error {
	return rowError(tx.QueryRowContext(ctx, `
		UPDATE workspaces SET name = ?, updated = ? WHERE id = ? RETURNING id`,
		name, tx.Now().UnixMilli(), id).Scan(new(string)))
}

// SetStatus records a lifecycle transition checked by the caller.
func SetStatus(ctx context.Context, tx *db.Tx, id string, status Status) error {
	now := tx.Now()
	var purgeAt *int64
	if status == Deleted {
		purge := now.Add(7 * 24 * time.Hour).UnixMilli()
		purgeAt = &purge
	}
	return rowError(tx.QueryRowContext(ctx, `
		UPDATE workspaces SET status = ?, purge_at = ?, updated = ? WHERE id = ? RETURNING id`,
		status, purgeAt, now.UnixMilli(), id).Scan(new(string)))
}

// SetTOTPRequired sets whether the workspace requires two-factor sign-in from its callers (S18-WS-1).
func SetTOTPRequired(ctx context.Context, tx *db.Tx, id string, required bool) error {
	return rowError(tx.QueryRowContext(ctx, `
		UPDATE workspaces SET totp_required = ?, updated = ? WHERE id = ? RETURNING id`,
		required, tx.Now().UnixMilli(), id).Scan(new(string)))
}

func rowError(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return db.ErrNotFound
	}
	return err
}

// ListedWorkspace combines a workspace with the viewer's optional role.
type ListedWorkspace struct {
	Workspace
	Role *string
}

// List returns the next workspace page visible to the viewer.
func List(ctx context.Context, q db.Querier, userID string, admin bool, status Status, name, id string, limit int) (items []ListedWorkspace, err error) {
	rows, err := q.QueryContext(ctx, `
 SELECT w.id,w.name,w.slug,w.status,w.purge_at,w.created,w.updated,w.totp_required,m.role
 FROM workspaces w LEFT JOIN workspace_members m ON m.workspace_id=w.id AND m.user_id=?
 WHERE (? OR (m.user_id IS NOT NULL AND w.status<>'deleted'))
 AND (?='' OR w.status=?) AND (w.name,w.id)>(?,?)
 ORDER BY w.name,w.id LIMIT ?`, userID, admin, status, status, name, id, limit)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var w ListedWorkspace
		if err := rows.Scan(&w.ID, &w.Name, &w.Slug, &w.Status, &w.PurgeAt, &w.Created, &w.Updated, &w.TOTPRequired, &w.Role); err != nil {
			return nil, err
		}
		items = append(items, w)
	}
	return items, rows.Err()
}

// CountMembers counts every membership of one workspace, the owner included.
func CountMembers(ctx context.Context, q db.Querier, id string) (int64, error) {
	return countMembers(ctx, q, id)
}

func countMembers(ctx context.Context, q db.Querier, id string) (int64, error) {
	var n int64
	err := q.QueryRowContext(ctx, "SELECT count(*) FROM workspace_members WHERE workspace_id = ?", id).Scan(&n)
	return n, err
}

// CountDevelopers counts developers in one workspace; the owner counts as one.
func CountDevelopers(ctx context.Context, q db.Querier, id string) (int64, error) {
	var n int64
	err := q.QueryRowContext(ctx, "SELECT count(*) FROM workspace_members WHERE workspace_id = ? AND role IN ('owner', 'developer')", id).Scan(&n)
	return n, err
}

func countOpenInvites(ctx context.Context, q db.Querier, id string) (int64, error) {
	var n int64
	err := q.QueryRowContext(ctx, `SELECT count(*) FROM invites
 WHERE workspace_id = ? AND revoked_ms IS NULL AND accepted_ms IS NULL`, id).Scan(&n)
	return n, err
}
