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
	Deleted Status = "deleted"
)

// Workspace describes a workspace in storage.
type Workspace struct {
	ID, Name, Slug   string
	Status           Status
	PurgeAt          *int64
	Created, Updated int64
}

// Create inserts an active workspace.
func Create(ctx context.Context, tx *db.Tx, id, name, slug string) error {
	now := tx.Now().UnixMilli()
	_, err := tx.ExecContext(ctx, "INSERT INTO workspaces (id, name, slug, created, updated) VALUES (?, ?, ?, ?, ?)", id, name, slug, now, now)
	return err
}

const selectWorkspace = "SELECT id, name, slug, status, purge_at, created, updated FROM workspaces"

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
	err := row.Scan(&w.ID, &w.Name, &w.Slug, &w.Status, &w.PurgeAt, &w.Created, &w.Updated)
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

func rowError(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return db.ErrNotFound
	}
	return err
}
