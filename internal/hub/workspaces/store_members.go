package workspaces

import (
	"context"
	"errors"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

// Member is a user's membership in one workspace.
type Member struct {
	WorkspaceID, UserID, Role string
	Created, Updated          int64
}

// MemberByID returns a member in the supplied workspace.
func MemberByID(ctx context.Context, q db.Querier, workspaceID, userID string) (Member, error) {
	var m Member
	err := q.QueryRowContext(ctx, `
		SELECT workspace_id, user_id, role, created, updated FROM workspace_members
		WHERE workspace_id = ? AND user_id = ?`, workspaceID, userID).
		Scan(&m.WorkspaceID, &m.UserID, &m.Role, &m.Created, &m.Updated)
	return m, rowError(err)
}

// AddMember creates a membership in the supplied workspace.
func AddMember(ctx context.Context, tx *db.Tx, workspaceID, userID, role string) error {
	now := tx.Now().UnixMilli()
	_, err := tx.ExecContext(ctx, `
		INSERT INTO workspace_members (workspace_id, user_id, role, created, updated)
		VALUES (?, ?, ?, ?, ?)`, workspaceID, userID, role, now, now)
	return err
}

// SetMemberRole changes the role in the supplied workspace.
func SetMemberRole(ctx context.Context, tx *db.Tx, workspaceID, userID, role string) error {
	return rowError(tx.QueryRowContext(ctx, `
		UPDATE workspace_members SET role = ?, updated = ?
		WHERE workspace_id = ? AND user_id = ? RETURNING user_id`,
		role, tx.Now().UnixMilli(), workspaceID, userID).Scan(new(string)))
}

// RemoveMember removes a membership from the supplied workspace.
func RemoveMember(ctx context.Context, tx *db.Tx, workspaceID, userID string) error {
	return rowError(tx.QueryRowContext(ctx, `
		DELETE FROM workspace_members WHERE workspace_id = ? AND user_id = ? RETURNING user_id`,
		workspaceID, userID).Scan(new(string)))
}

// Memberships returns a user's visible workspace memberships in name order.
func Memberships(ctx context.Context, q db.Querier, userID string) (items []Membership, err error) {
	rows, err := q.QueryContext(ctx, `
		SELECT w.id, w.slug, w.name, w.status, m.role
		FROM workspace_members m JOIN workspaces w ON w.id = m.workspace_id
		WHERE m.user_id = ? AND w.status <> 'deleted'
		ORDER BY w.name, w.id`, userID)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var item Membership
		if err := rows.Scan(&item.ID, &item.Slug, &item.Name, &item.Status, &item.Role); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// Membership identifies a workspace and the user's role in it.
type Membership struct {
	ID, Slug, Name, Role string
	Status               Status
}
