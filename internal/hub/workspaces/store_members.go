package workspaces

import (
	"context"
	"errors"
	"slices"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

// Member is a user's membership in one workspace. Permissions holds the stored grants; Effective gives what the
// member may do.
type Member struct {
	WorkspaceID, UserID, Role string
	Permissions               []string
	Created, Updated          int64
}

// Effective returns the keys the member holds.
func (m Member) Effective() []string { return EffectivePermissions(m.Role, m.Permissions) }

// Can reports whether the member holds the permission key.
func (m Member) Can(key string) bool { return slices.Contains(m.Effective(), key) }

// MemberByID returns a member in the supplied workspace.
func MemberByID(ctx context.Context, q db.Querier, workspaceID, userID string) (Member, error) {
	var m Member
	var raw string
	err := q.QueryRowContext(ctx, `
		SELECT workspace_id, user_id, role, permissions, created, updated FROM workspace_members
		WHERE workspace_id = ? AND user_id = ?`, workspaceID, userID).
		Scan(&m.WorkspaceID, &m.UserID, &m.Role, &raw, &m.Created, &m.Updated)
	m.Permissions = decodePermissions(raw)
	return m, rowError(err)
}

// AddMember creates a membership with the role's default grants: a developer holds every key.
func AddMember(ctx context.Context, tx *db.Tx, workspaceID, userID, role string) error {
	return AddMemberWith(ctx, tx, workspaceID, userID, role, AllPermissions)
}

// AddMemberWith creates a membership with explicit grants; they are stored only for a developer.
func AddMemberWith(ctx context.Context, tx *db.Tx, workspaceID, userID, role string, permissions []string) error {
	now := tx.Now().UnixMilli()
	_, err := tx.ExecContext(ctx, `
		INSERT INTO workspace_members (workspace_id, user_id, role, permissions, created, updated)
		VALUES (?, ?, ?, ?, ?, ?)`, workspaceID, userID, role, encodePermissions(role, permissions), now, now)
	return err
}

// SetMemberRole changes the role and gives the role's default grants: a developer gets every key.
func SetMemberRole(ctx context.Context, tx *db.Tx, workspaceID, userID, role string) error {
	return SetMemberAccess(ctx, tx, workspaceID, userID, role, AllPermissions)
}

// SetMemberAccess changes the role and the stored grants of one membership.
func SetMemberAccess(ctx context.Context, tx *db.Tx, workspaceID, userID, role string, permissions []string) error {
	return rowError(tx.QueryRowContext(ctx, `
		UPDATE workspace_members SET role = ?, permissions = ?, updated = ?
		WHERE workspace_id = ? AND user_id = ? RETURNING user_id`,
		role, encodePermissions(role, permissions), tx.Now().UnixMilli(), workspaceID, userID).Scan(new(string)))
}

// TransferOwner makes the target, already a member, the owner. The previous owner, if any, stays as a developer
// with every key. It returns the previous owner's ID, empty for a workspace that had none.
func TransferOwner(ctx context.Context, tx *db.Tx, workspaceID, targetID string) (string, error) {
	previous, err := OwnerOf(ctx, tx, workspaceID)
	if err != nil && !errors.Is(err, db.ErrNotFound) {
		return "", err
	}
	if previous != "" {
		if err := SetMemberAccess(ctx, tx, workspaceID, previous, RoleDeveloper, AllPermissions); err != nil {
			return "", err
		}
	}
	return previous, SetMemberAccess(ctx, tx, workspaceID, targetID, RoleOwner, nil)
}

// OwnerOf returns the owner's user ID, or db.ErrNotFound for a workspace without one.
func OwnerOf(ctx context.Context, q db.Querier, workspaceID string) (string, error) {
	var id string
	err := q.QueryRowContext(ctx, `SELECT user_id FROM workspace_members WHERE workspace_id = ? AND role = 'owner'`,
		workspaceID).Scan(&id)
	return id, rowError(err)
}

// OwnedWorkspaces returns the IDs of the workspaces the user owns.
func OwnedWorkspaces(ctx context.Context, q db.Querier, userID string) (ids []string, err error) {
	rows, err := q.QueryContext(ctx, `SELECT workspace_id FROM workspace_members WHERE user_id = ? AND role = 'owner'
		ORDER BY workspace_id`, userID)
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

// RemoveMember removes a membership from the supplied workspace.
func RemoveMember(ctx context.Context, tx *db.Tx, workspaceID, userID string) error {
	return rowError(tx.QueryRowContext(ctx, `
		DELETE FROM workspace_members WHERE workspace_id = ? AND user_id = ? RETURNING user_id`,
		workspaceID, userID).Scan(new(string)))
}

// Memberships returns a user's visible workspace memberships in name order.
func Memberships(ctx context.Context, q db.Querier, userID string) (items []Membership, err error) {
	rows, err := q.QueryContext(ctx, `
		SELECT w.id, w.slug, w.name, w.status, w.totp_required, m.role, m.permissions
		FROM workspace_members m JOIN workspaces w ON w.id = m.workspace_id
		WHERE m.user_id = ? AND w.status <> 'deleted'
		ORDER BY w.name, w.id`, userID)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var item Membership
		var raw string
		if err := rows.Scan(&item.ID, &item.Slug, &item.Name, &item.Status, &item.TOTPRequired, &item.Role, &raw); err != nil {
			return nil, err
		}
		item.Permissions = EffectivePermissions(item.Role, decodePermissions(raw))
		items = append(items, item)
	}
	return items, rows.Err()
}

// Membership identifies a workspace, the user's role and effective permissions in it.
type Membership struct {
	ID, Slug, Name, Role string
	Permissions          []string
	Status               Status
	TOTPRequired         bool
}

// MemberDetails joins a membership with its public user profile.
type MemberDetails struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

// ListedMember is the API projection of a membership; Permissions are the effective keys.
type ListedMember struct {
	User        MemberDetails `json:"user"`
	Role        string        `json:"role"`
	Permissions []string      `json:"permissions"`
	Created     int64         `json:"created"`
	// TOTP is whether the member has two-factor sign-in on; the API shows it only to callers who manage members
	// (S18-WS-4).
	TOTP *bool `json:"totp,omitempty"`
}

const memberDetailsQuery = `SELECT u.id,u.name,u.email,m.role,m.permissions,m.created,u.totp_since IS NOT NULL
 FROM workspace_members m JOIN users u ON u.id=m.user_id WHERE m.workspace_id=?`

type rowScanner interface{ Scan(dest ...any) error }

func scanListedMember(row rowScanner) (ListedMember, error) {
	var item ListedMember
	var raw string
	var totp bool
	err := row.Scan(&item.User.ID, &item.User.Name, &item.User.Email, &item.Role, &raw, &item.Created, &totp)
	item.TOTP = &totp
	item.Permissions = EffectivePermissions(item.Role, decodePermissions(raw))
	return item, err
}

// ReadMember returns the public projection of a scoped membership.
func ReadMember(ctx context.Context, q db.Querier, workspaceID, userID string) (ListedMember, error) {
	item, err := scanListedMember(q.QueryRowContext(ctx, memberDetailsQuery+" AND m.user_id=?", workspaceID, userID))
	return item, rowError(err)
}

// ListMembers returns a page of public member records.
func ListMembers(ctx context.Context, q db.Querier, workspaceID, name, id string, limit int) (items []ListedMember, err error) {
	rows, err := q.QueryContext(ctx, memberDetailsQuery+" AND (u.name,u.id)>(?,?) ORDER BY u.name,u.id LIMIT ?", workspaceID, name, id, limit)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		item, err := scanListedMember(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}
