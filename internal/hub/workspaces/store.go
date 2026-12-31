// Package workspaces owns workspace records, memberships and invites.
package workspaces

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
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

// purgeDelay is how long a deleted workspace can be restored.
const purgeDelay = 7 * 24 * time.Hour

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
		purge := now.Add(purgeDelay).UnixMilli()
		purgeAt = &purge
	}
	return rowError(tx.QueryRowContext(ctx, `
		UPDATE workspaces SET status = ?, purge_at = ?, updated = ? WHERE id = ? RETURNING id`,
		status, purgeAt, now.UnixMilli(), id).Scan(new(string)))
}

// HoldPurges gives the deleted workspaces of a restored database the full waiting time again and names them in the
// report: one of them may have been restored after the backup was made (S0-BAK-8).
func HoldPurges(ctx context.Context, tx *db.Tx, report io.Writer) error {
	var purges bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM pragma_table_info('workspaces') WHERE name='purged_ms')").Scan(&purges); err != nil || !purges {
		return err
	}
	until := tx.Now().Add(purgeDelay)
	rows, err := tx.QueryContext(ctx, `
		UPDATE workspaces SET purge_at = max(purge_at, ?) WHERE status = 'deleted' AND purged_ms IS NULL
		RETURNING name, slug`, until.UnixMilli())
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var name, slug string
		if err := rows.Scan(&name, &slug); err != nil {
			return err
		}
		if _, err := fmt.Fprintf(report, "Deleted workspace %q (%s) is removed for good on %s unless you restore it.\n",
			name, slug, until.UTC().Format("2006-01-02 15:04 MST")); err != nil {
			return err
		}
	}
	return rows.Err()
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
