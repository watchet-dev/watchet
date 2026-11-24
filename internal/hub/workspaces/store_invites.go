package workspaces

import (
	"context"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

// NewInvite contains the fields needed to store a new invite.
type NewInvite struct {
	ID, Email, Role, CreatedBy string
	WorkspaceID                *string
	TokenHash                  [32]byte
}

// Invite is a stored invite without its token hash.
type Invite struct {
	ID, Email, Role, CreatedBy string
	WorkspaceID, AcceptedBy    *string
	CreatedMS, ExpiresMS       int64
	AcceptedMS, RevokedMS      *int64
}

// CreateInvite stores a new seven-day invitation.
func CreateInvite(ctx context.Context, tx *db.Tx, invite NewInvite) error {
	now := tx.Now()
	_, err := tx.ExecContext(ctx, `
		INSERT INTO invites (id, workspace_id, email, role, token_hash, created_by, created_ms, expires_ms)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, invite.ID, invite.WorkspaceID, invite.Email, invite.Role,
		invite.TokenHash[:], invite.CreatedBy, now.UnixMilli(), now.Add(7*24*time.Hour).UnixMilli())
	return err
}

// InviteByID finds an invite in the supplied workspace.
func InviteByID(ctx context.Context, q db.Querier, workspaceID, id string) (Invite, error) {
	return findInvite(ctx, q, &workspaceID, id)
}

// HubInviteByID finds an invite issued at hub scope.
func HubInviteByID(ctx context.Context, q db.Querier, id string) (Invite, error) {
	return findInvite(ctx, q, nil, id)
}

func findInvite(ctx context.Context, q db.Querier, workspaceID *string, id string) (Invite, error) {
	var i Invite
	err := q.QueryRowContext(ctx, `
		SELECT id, workspace_id, email, role, created_by, created_ms, expires_ms, accepted_ms, accepted_by, revoked_ms
		FROM invites
		WHERE id = ? AND (workspace_id = ? OR (workspace_id IS NULL AND CAST(? AS TEXT) IS NULL))`,
		id, workspaceID, workspaceID).
		Scan(&i.ID, &i.WorkspaceID, &i.Email, &i.Role, &i.CreatedBy, &i.CreatedMS, &i.ExpiresMS, &i.AcceptedMS, &i.AcceptedBy, &i.RevokedMS)
	return i, rowError(err)
}

// AcceptInvite consumes an open, unexpired invite within its workspace.
func AcceptInvite(ctx context.Context, tx *db.Tx, workspaceID, id, userID string) error {
	return acceptInvite(ctx, tx, &workspaceID, id, userID)
}

// AcceptHubInvite consumes an open, unexpired hub invite.
func AcceptHubInvite(ctx context.Context, tx *db.Tx, id, userID string) error {
	return acceptInvite(ctx, tx, nil, id, userID)
}

func acceptInvite(ctx context.Context, tx *db.Tx, workspaceID *string, id, userID string) error {
	now := tx.Now().UnixMilli()
	return rowError(tx.QueryRowContext(ctx, `
		UPDATE invites SET accepted_ms = ?, accepted_by = ?
		WHERE id = ? AND (workspace_id = ? OR (workspace_id IS NULL AND CAST(? AS TEXT) IS NULL))
		    AND accepted_ms IS NULL AND revoked_ms IS NULL AND expires_ms > ?
		RETURNING id`, now, userID, id, workspaceID, workspaceID, now).Scan(new(string)))
}

// RevokeInvite revokes an open invite in the supplied workspace.
func RevokeInvite(ctx context.Context, tx *db.Tx, workspaceID, id string) error {
	return revokeInvite(ctx, tx, &workspaceID, id)
}

// RevokeHubInvite revokes an open invite issued at hub scope.
func RevokeHubInvite(ctx context.Context, tx *db.Tx, id string) error {
	return revokeInvite(ctx, tx, nil, id)
}

func revokeInvite(ctx context.Context, tx *db.Tx, workspaceID *string, id string) error {
	return rowError(tx.QueryRowContext(ctx, `
		UPDATE invites SET revoked_ms = ?
		WHERE id = ? AND (workspace_id = ? OR (workspace_id IS NULL AND CAST(? AS TEXT) IS NULL))
		    AND accepted_ms IS NULL AND revoked_ms IS NULL
		RETURNING id`, tx.Now().UnixMilli(), id, workspaceID, workspaceID).Scan(new(string)))
}

// InviteScopeByHash resolves the IDs needed for a subsequent scoped invite lookup.
// A nil workspace ID denotes a hub invite.
func InviteScopeByHash(ctx context.Context, q db.Querier, hash [32]byte) (string, *string, error) {
	var id string
	var workspaceID *string
	err := q.QueryRowContext(ctx, "SELECT id, workspace_id FROM invites WHERE token_hash = ?", hash[:]).Scan(&id, &workspaceID)
	return id, workspaceID, rowError(err)
}
