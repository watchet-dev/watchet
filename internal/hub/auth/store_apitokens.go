package auth

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

const apiSelect = `SELECT id, workspace_id, user_id, name, permissions, can_delete, created_ms, expires_ms, last_used_ms
	FROM api_tokens`

func scanAPIToken(row interface{ Scan(...any) error }) (APIToken, error) {
	var t APIToken
	var permissions string
	err := row.Scan(&t.ID, &t.WorkspaceID, &t.UserID, &t.Name, &permissions, &t.CanDelete, &t.CreatedMS, &t.ExpiresMS, &t.LastUsedMS)
	if errors.Is(err, sql.ErrNoRows) {
		return t, db.ErrNotFound
	}
	if err != nil {
		return t, err
	}
	return t, json.Unmarshal([]byte(permissions), &t.Permissions)
}

func apiTokenByHash(ctx context.Context, q db.Querier, hash [32]byte, now int64) (APIToken, error) {
	return scanAPIToken(q.QueryRowContext(ctx, apiSelect+" WHERE token_hash = ? AND (expires_ms IS NULL OR expires_ms > ?)", hash[:], now))
}

// APITokenByID finds a token that still signs in.
func APITokenByID(ctx context.Context, q db.Querier, id string, now time.Time) (APIToken, error) {
	return scanAPIToken(q.QueryRowContext(ctx, apiSelect+" WHERE id = ? AND (expires_ms IS NULL OR expires_ms > ?)", id, now.UnixMilli()))
}

func insertAPIToken(ctx context.Context, tx *db.Tx, t APIToken, hash [32]byte) error {
	permissions, err := json.Marshal(t.Permissions)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO api_tokens (id, workspace_id, user_id, name, token_hash, permissions, can_delete, created_ms, expires_ms)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		t.ID, t.WorkspaceID, t.UserID, t.Name, hash[:], string(permissions), t.CanDelete, t.CreatedMS, t.ExpiresMS)
	return err
}

func countAPITokens(ctx context.Context, q db.Querier, workspaceID, userID string, now int64) (n int, err error) {
	err = q.QueryRowContext(ctx, `SELECT count(*) FROM api_tokens
		WHERE workspace_id = ? AND user_id = ? AND (expires_ms IS NULL OR expires_ms > ?)`, workspaceID, userID, now).Scan(&n)
	return n, err
}

// ListedAPIToken is a token with the names of its owner and its workspace.
type ListedAPIToken struct {
	APIToken
	UserName, UserEmail, WorkspaceSlug, WorkspaceName string
}

// ListAPITokens returns the tokens of a user or of a workspace, whichever is set, the newest first. Expired ones are
// among them as long as they are kept.
func ListAPITokens(ctx context.Context, q db.Querier, userID, workspaceID string) (items []ListedAPIToken, err error) {
	rows, err := q.QueryContext(ctx, `
		SELECT t.id, t.workspace_id, t.user_id, t.name, t.permissions, t.can_delete, t.created_ms, t.expires_ms, t.last_used_ms,
			u.name, u.email, w.slug, w.name
		FROM api_tokens t JOIN users u ON u.id = t.user_id JOIN workspaces w ON w.id = t.workspace_id
		WHERE (? = '' OR t.user_id = ?) AND (? = '' OR t.workspace_id = ?) AND w.status <> 'deleted'
		ORDER BY t.id DESC`, userID, userID, workspaceID, workspaceID)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	items = []ListedAPIToken{}
	for rows.Next() {
		var l ListedAPIToken
		l.APIToken, err = scanAPIToken(scanMore{rows, []any{&l.UserName, &l.UserEmail, &l.WorkspaceSlug, &l.WorkspaceName}})
		if err != nil {
			return nil, err
		}
		items = append(items, l)
	}
	return items, rows.Err()
}

// scanMore scans the columns of a token and the ones selected after them.
type scanMore struct {
	rows *sql.Rows
	more []any
}

func (s scanMore) Scan(dest ...any) error { return s.rows.Scan(append(dest, s.more...)...) }

// DeleteAPIToken deletes one token of a user, or of a workspace when workspaceID is set, and returns what it was.
func DeleteAPIToken(ctx context.Context, tx *db.Tx, id, userID, workspaceID string) (APIToken, error) {
	return scanAPIToken(tx.QueryRowContext(ctx, `DELETE FROM api_tokens
		WHERE id = ? AND (? = '' OR user_id = ?) AND (? = '' OR workspace_id = ?)
		RETURNING id, workspace_id, user_id, name, permissions, can_delete, created_ms, expires_ms, last_used_ms`,
		id, userID, userID, workspaceID, workspaceID))
}

func touchAPIToken(ctx context.Context, tx *db.Tx, id string, at time.Time) error {
	_, err := tx.ExecContext(ctx, "UPDATE api_tokens SET last_used_ms = ? WHERE id = ? AND ifnull(last_used_ms, 0) < ?",
		at.UnixMilli(), id, at.UnixMilli())
	return err
}

// CollectAPITokens deletes tokens that expired more than 30 days ago.
func CollectAPITokens(ctx context.Context, d *db.DB) error {
	return d.WriteLow(ctx, func(tx *db.Tx) error {
		_, err := tx.ExecContext(ctx, "DELETE FROM api_tokens WHERE expires_ms < ?", tx.Now().Add(-30*24*time.Hour).UnixMilli())
		return err
	})
}
