package workspaces

import (
	"context"
	"errors"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

// Invite kinds (S6-INV-1). No kind ever grants hub administration (D-13).
const (
	// InviteWorkspace adds a developer or observer to an existing workspace.
	InviteWorkspace = "workspace"
	// InviteNewWorkspace lets the invitee create a workspace and become its owner.
	InviteNewWorkspace = "new_workspace"
	// InviteOwnership makes the invitee the owner of a workspace whose owner is its only member.
	InviteOwnership = "ownership"
)

// NewInvite contains the fields needed to store a new invite.
type NewInvite struct {
	ID, Kind, Email, Role, CreatedBy string
	Permissions                      []string
	WorkspaceID                      *string
	TokenHash                        [32]byte
}

// Invite is a stored invite without its token hash.
type Invite struct {
	ID, Kind, Email, Role, CreatedBy string
	Permissions                      []string
	WorkspaceID, AcceptedBy          *string
	CreatedMS, ExpiresMS             int64
	AcceptedMS, RevokedMS            *int64
}

// Open reports whether the invite can still be accepted at now.
func (i Invite) Open(now int64) bool {
	return i.ExpiresMS > now && i.AcceptedMS == nil && i.RevokedMS == nil
}

// CreateInvite stores a new seven-day invitation.
func CreateInvite(ctx context.Context, tx *db.Tx, invite NewInvite) error {
	now := tx.Now()
	_, err := tx.ExecContext(ctx, `
		INSERT INTO invites (id, kind, workspace_id, email, role, permissions, token_hash, created_by, created_ms, expires_ms)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, invite.ID, invite.Kind, invite.WorkspaceID, invite.Email, invite.Role,
		encodePermissions(invite.Role, invite.Permissions), invite.TokenHash[:], invite.CreatedBy, now.UnixMilli(),
		now.Add(7*24*time.Hour).UnixMilli())
	return err
}

const inviteColumns = `id, kind, workspace_id, email, role, permissions, created_by, created_ms, expires_ms, accepted_ms,
	accepted_by, revoked_ms`

func scanInvite(row rowScanner) (Invite, error) {
	var i Invite
	var raw string
	err := row.Scan(&i.ID, &i.Kind, &i.WorkspaceID, &i.Email, &i.Role, &raw, &i.CreatedBy, &i.CreatedMS, &i.ExpiresMS,
		&i.AcceptedMS, &i.AcceptedBy, &i.RevokedMS)
	i.Permissions = decodePermissions(raw)
	return i, rowError(err)
}

// InviteByID finds a workspace or ownership invite in the supplied workspace.
func InviteByID(ctx context.Context, q db.Querier, workspaceID, id string) (Invite, error) {
	return scanInvite(q.QueryRowContext(ctx, "SELECT "+inviteColumns+` FROM invites
		WHERE id = ? AND workspace_id = ? AND kind IN ('workspace', 'ownership')`, id, workspaceID))
}

// HubInviteByID finds an invite a hub admin issued: a new-workspace or an ownership invite.
func HubInviteByID(ctx context.Context, q db.Querier, id string) (Invite, error) {
	return scanInvite(q.QueryRowContext(ctx, "SELECT "+inviteColumns+` FROM invites
		WHERE id = ? AND kind IN ('new_workspace', 'ownership')`, id))
}

// InviteByHash finds an invite by its token hash, whatever its state.
func InviteByHash(ctx context.Context, q db.Querier, hash [32]byte) (Invite, error) {
	return scanInvite(q.QueryRowContext(ctx, "SELECT "+inviteColumns+" FROM invites WHERE token_hash = ?", hash[:]))
}

// AcceptInvite consumes an open, unexpired invite in its scope (nil: a new-workspace invite). A new-workspace
// invite records the workspace it created.
func AcceptInvite(ctx context.Context, tx *db.Tx, scope *string, id, userID string, created *string) error {
	now := tx.Now().UnixMilli()
	return rowError(tx.QueryRowContext(ctx, `
		UPDATE invites SET accepted_ms = ?, accepted_by = ?, workspace_id = coalesce(?, workspace_id)
		WHERE id = ? AND `+inviteScope+` AND kind <> 'hub_admin_legacy'
		    AND accepted_ms IS NULL AND revoked_ms IS NULL AND expires_ms > ?
		RETURNING id`, now, userID, created, id, scope, scope, now).Scan(new(string)))
}

// RevokeInvite revokes an open invite in the supplied workspace, or with a nil scope one a hub admin issued.
func RevokeInvite(ctx context.Context, tx *db.Tx, scope *string, id string) error {
	return rowError(tx.QueryRowContext(ctx, `
		UPDATE invites SET revoked_ms = ?
		WHERE id = ? AND (workspace_id = ? OR CAST(? AS TEXT) IS NULL AND kind IN ('new_workspace', 'ownership'))
		    AND accepted_ms IS NULL AND revoked_ms IS NULL
		RETURNING id`, tx.Now().UnixMilli(), id, scope, scope).Scan(new(string)))
}

const inviteScope = "(workspace_id = ? OR (workspace_id IS NULL AND CAST(? AS TEXT) IS NULL))"

const inviteOpen = "accepted_ms IS NULL AND revoked_ms IS NULL"

// OpenInvite finds the still-open invite for the supplied scope (nil: a new-workspace invite) and email.
func OpenInvite(ctx context.Context, q db.Querier, scope *string, email string) (id string, expires int64, err error) {
	err = q.QueryRowContext(ctx, "SELECT id,expires_ms FROM invites WHERE "+inviteScope+" AND "+inviteOpen+" AND email=?", scope, scope, email).Scan(&id, &expires)
	return id, expires, rowError(err)
}

// InviteItem is the public invitation projection.
type InviteItem struct {
	ID          string         `json:"id"`
	Kind        string         `json:"kind"`
	Email       string         `json:"email"`
	Role        string         `json:"role"`
	Permissions []string       `json:"permissions"`
	Workspace   *InviteSubject `json:"workspace"`
	CreatedMS   int64          `json:"created_ms"`
	ExpiresMS   int64          `json:"expires_ms"`
	CreatedBy   Inviter        `json:"created_by"`
}

// InviteSubject names the workspace of an invite shown at hub scope.
type InviteSubject struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Slug string `json:"slug"`
}

// Inviter identifies an account shown on an invite.
type Inviter struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

const inviteItemQuery = `SELECT i.id,i.kind,i.email,i.role,i.permissions,i.created_ms,i.expires_ms,u.id,u.name,w.id,w.name,w.slug
 FROM invites i JOIN users u ON u.id=i.created_by LEFT JOIN workspaces w ON w.id=i.workspace_id
 WHERE i.accepted_ms IS NULL AND i.revoked_ms IS NULL AND i.expires_ms>? AND (i.created_ms,i.id)<(?,?) AND `

// ListInvites returns the open, unexpired invitations of one workspace.
func ListInvites(ctx context.Context, q db.Querier, workspaceID string, now, before int64, id string, limit int) ([]InviteItem, error) {
	return listInvites(ctx, q, inviteItemQuery+`i.workspace_id=? AND i.kind IN ('workspace','ownership')
 ORDER BY i.created_ms DESC,i.id DESC LIMIT ?`, now, before, id, workspaceID, limit)
}

// ListHubInvites returns the open, unexpired invitations hub admins issued.
func ListHubInvites(ctx context.Context, q db.Querier, now, before int64, id string, limit int) ([]InviteItem, error) {
	return listInvites(ctx, q, inviteItemQuery+`i.kind IN ('new_workspace','ownership')
 ORDER BY i.created_ms DESC,i.id DESC LIMIT ?`, now, before, id, limit)
}

func listInvites(ctx context.Context, q db.Querier, query string, args ...any) (items []InviteItem, err error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var i InviteItem
		var raw string
		var wsID, wsName, wsSlug *string
		if err := rows.Scan(&i.ID, &i.Kind, &i.Email, &i.Role, &raw, &i.CreatedMS, &i.ExpiresMS, &i.CreatedBy.ID,
			&i.CreatedBy.Name, &wsID, &wsName, &wsSlug); err != nil {
			return nil, err
		}
		i.Permissions = decodePermissions(raw)
		if wsID != nil {
			i.Workspace = &InviteSubject{*wsID, *wsName, *wsSlug}
		}
		items = append(items, i)
	}
	return items, rows.Err()
}

// RevokeOpenInvites invalidates outstanding invitation credentials after a restore.
func RevokeOpenInvites(ctx context.Context, tx *db.Tx) error {
	_, err := tx.ExecContext(ctx, "UPDATE invites SET revoked_ms=? WHERE "+inviteOpen, tx.Now().UnixMilli())
	return err
}
