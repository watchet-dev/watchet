package api

import (
	"context"
	"errors"
	"math"
	"net/http"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/auth"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/ratelimit"
	"github.com/watchet-dev/watchet/internal/hub/users"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

type emailBody struct {
	Email string `json:"email"`
}

func (b emailBody) Validate() httpx.FieldErrors {
	if _, ok := auth.NormalizeEmail(b.Email); !ok {
		return httpx.FieldErrors{"email": {Code: "invalid", Message: "expected an email address"}}
	}
	return nil
}

type inviteBody struct {
	emailBody
	roleBody
}

func (b inviteBody) Validate() httpx.FieldErrors {
	f := b.roleBody.Validate()
	for name, item := range b.emailBody.Validate() {
		f[name] = item
	}
	return f
}

type inviteMeta struct {
	Kind        string   `json:"kind"`
	Email       string   `json:"email"`
	Role        string   `json:"role"`
	Permissions []string `json:"permissions,omitempty"`
}

func charge(l *ratelimit.Limiter, key string) error {
	if ok, wait := l.Allow(key); !ok {
		return auth.RateLimited{RetryAfter: wait}
	}
	return nil
}

// issued is what a create handler returns: the invite and its one-time link.
type issued struct {
	Invite  workspaces.InviteItem `json:"invite"`
	Link    string                `json:"link"`
	Expires int64                 `json:"expires_ms"`
}

// newInvite is the shared create path. check runs inside the write after the access checks and returns the
// invite's permissions; notify runs after the invite is stored.
type newInvite struct {
	action, target, kind, role string
	workspaceID                *string
	email                      string
	check                      func(context.Context, *db.Tx, users.User) ([]string, error)
	notify                     func(context.Context, *db.Tx, users.User, string) error
}

func (a *Routes) issue(w http.ResponseWriter, r *http.Request, n newInvite) error {
	ctx := r.Context()
	user, _ := access.UserFrom(ctx)
	if err := charge(a.inviteLimit, user.ID); err != nil {
		return err
	}
	email, _ := auth.NormalizeEmail(n.email)
	token, hash := auth.NewToken("wti_")
	id := db.NewID(a.Clock)
	var item workspaces.InviteItem
	err := a.DB.Write(ctx, func(tx *db.Tx) error {
		if err := a.Access.Require(ctx, tx, n.action, n.target); err != nil {
			return err
		}
		if err := a.Access.RequireConfirm(ctx, tx, n.action, n.target); err != nil {
			return err
		}
		current, err := users.ByID(ctx, tx, user.ID)
		if err != nil {
			return err
		}
		permissions, err := n.check(ctx, tx, current)
		if err != nil {
			return err
		}
		existing, expires, err := workspaces.OpenInvite(ctx, tx, n.workspaceID, email)
		switch {
		case err == nil:
			if expires > tx.Now().UnixMilli() {
				return fault(409, "invite_exists", "an open invitation already exists")
			}
			if err := workspaces.RevokeInvite(ctx, tx, n.workspaceID, existing); err != nil {
				return err
			}
		case !errors.Is(err, db.ErrNotFound):
			return err
		}
		if err := workspaces.CreateInvite(ctx, tx, workspaces.NewInvite{
			ID: id, Kind: n.kind, Email: email, Role: n.role, Permissions: permissions, CreatedBy: user.ID,
			WorkspaceID: n.workspaceID, TokenHash: hash,
		}); err != nil {
			return err
		}
		stored, err := workspaces.InviteByHash(ctx, tx, hash)
		if err != nil {
			return err
		}
		item = workspaces.InviteItem{
			ID: id, Kind: n.kind, Email: email, Role: n.role, Permissions: stored.Permissions, CreatedMS: stored.CreatedMS,
			ExpiresMS: stored.ExpiresMS, CreatedBy: workspaces.Inviter{ID: user.ID, Name: current.Name},
		}
		if n.notify != nil {
			if err := n.notify(ctx, tx, current, email); err != nil {
				return err
			}
		}
		return access.Audit(ctx, tx, access.Entry{
			Action: "invite.create", WorkspaceID: n.workspaceID, TargetType: "invite",
			TargetID: id, Meta: inviteMeta{n.kind, email, n.role, stored.Permissions},
		})
	})
	if err != nil {
		return found(err)
	}
	public, _ := a.Origins()
	return httpx.JSON(w, 201, issued{item, public + "/invite#" + token, item.ExpiresMS})
}

// createInvite issues a workspace invite (S6-INV-2): the inviter grants only keys they hold, and by default every
// key they hold except backup restore.
func (a *Routes) createInvite(w http.ResponseWriter, r *http.Request) error {
	b, err := httpx.Decode[inviteBody](r)
	if err != nil {
		return err
	}
	ws, _, _ := access.WorkspaceFrom(r.Context())
	return a.issue(w, r, newInvite{
		action: "invite.create", target: ws.ID, kind: workspaces.InviteWorkspace, role: b.Role, workspaceID: &ws.ID, email: b.Email,
		check: func(ctx context.Context, tx *db.Tx, user users.User) ([]string, error) {
			email, _ := auth.NormalizeEmail(b.Email)
			if err := checkInviteMember(ctx, tx, ws.ID, email); err != nil {
				return nil, err
			}
			if b.Role != workspaces.RoleDeveloper {
				return nil, nil
			}
			self, err := workspaces.MemberByID(ctx, tx, ws.ID, user.ID)
			if err != nil {
				return nil, err
			}
			if b.Permissions == nil {
				return workspaces.DefaultInvitePermissions(self.Effective()), nil
			}
			keys, _ := workspaces.NormalizePermissions(*b.Permissions)
			if !grantable(self.Effective(), nil, keys) {
				return nil, escalation()
			}
			return keys, nil
		},
	})
}

// createWorkspaceInvite issues a new-workspace invite (S6-INV-3): the invitee names the workspace and owns it.
func (a *Routes) createWorkspaceInvite(w http.ResponseWriter, r *http.Request) error {
	b, err := httpx.Decode[emailBody](r)
	if err != nil {
		return err
	}
	return a.issue(w, r, newInvite{
		action: "workspace_invite.create", target: "hub", kind: workspaces.InviteNewWorkspace, role: workspaces.RoleOwner, email: b.Email,
		check: func(context.Context, *db.Tx, users.User) ([]string, error) { return nil, nil },
	})
}

// createOwnershipInvite issues the emergency ownership invite (S6-ADM-4): only while the workspace has no member
// besides its owner, never to a hub admin, with a mandatory notice.
func (a *Routes) createOwnershipInvite(w http.ResponseWriter, r *http.Request) error {
	b, err := httpx.Decode[emailBody](r)
	if err != nil {
		return err
	}
	id := r.PathValue("id")
	return a.issue(w, r, newInvite{
		action: "ownership_invite.create", target: id, kind: workspaces.InviteOwnership, role: workspaces.RoleOwner,
		workspaceID: &id, email: b.Email,
		check: func(ctx context.Context, tx *db.Tx, _ users.User) ([]string, error) {
			email, _ := auth.NormalizeEmail(b.Email)
			return nil, checkOwnershipInvite(ctx, tx, id, email)
		},
		notify: func(ctx context.Context, tx *db.Tx, admin users.User, email string) error {
			return a.Workspaces.RunMemberChange(ctx, tx, workspaces.MemberEvent{
				Kind: "ownership_invite", WorkspaceID: id, ActorID: admin.ID, Email: email, Role: workspaces.RoleOwner,
			})
		},
	})
}

// checkOwnershipInvite holds at create and at accept: an active workspace whose only member, if any, is the
// owner, and an invitee who is not a hub admin and not already the owner.
func checkOwnershipInvite(ctx context.Context, q db.Querier, workspaceID, email string) error {
	ws, err := workspaces.ByID(ctx, q, workspaceID)
	if err != nil {
		return err
	}
	if ws.Status != workspaces.Active {
		return fault(409, "invalid_state", "workspace is not active")
	}
	owner, err := workspaces.OwnerOf(ctx, q, workspaceID)
	if err != nil && !errors.Is(err, db.ErrNotFound) {
		return err
	}
	members, err := workspaces.CountMembers(ctx, q, workspaceID)
	if err != nil {
		return err
	}
	if owner != "" && members > 1 || owner == "" && members > 0 {
		return fault(409, "workspace_has_members", "the workspace has members besides its owner")
	}
	invitee, err := users.ByEmail(ctx, q, email)
	switch {
	case errors.Is(err, db.ErrNotFound):
		return nil
	case err != nil:
		return err
	case invitee.IsAdmin:
		return fault(403, "target_admin", "a hub admin cannot be made a workspace owner")
	case invitee.ID == owner:
		return fault(409, "already_owner", "account already owns the workspace")
	}
	return nil
}

func checkInviteMember(ctx context.Context, q db.Querier, workspaceID, email string) error {
	user, err := users.ByEmail(ctx, q, email)
	if errors.Is(err, db.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = workspaces.MemberByID(ctx, q, workspaceID, user.ID)
	if err == nil {
		return fault(409, "already_member", "account is already a member")
	}
	if errors.Is(err, db.ErrNotFound) {
		return nil
	}
	return err
}

func (a *Routes) listInvites(w http.ResponseWriter, r *http.Request) error {
	page, err := httpx.ParsePage(r)
	if err != nil {
		return err
	}
	before := int64(math.MaxInt64)
	var id string
	if page.HasCursor() {
		if err := page.DecodeCursor(&before, &id); err != nil {
			return err
		}
	}
	ctx := r.Context()
	now := a.Clock.Now().UnixMilli()
	var rows []workspaces.InviteItem
	if ws, _, ok := access.WorkspaceFrom(ctx); ok {
		rows, err = workspaces.ListInvites(ctx, a.DB.Reader(), ws.ID, now, before, id, page.Limit+1)
	} else {
		rows, err = workspaces.ListHubInvites(ctx, a.DB.Reader(), now, before, id, page.Limit+1)
	}
	if err != nil {
		return err
	}
	return httpx.WritePage(w, page, rows, func(i workspaces.InviteItem) []any { return []any{i.CreatedMS, i.ID} })
}

func (a *Routes) revokeInvite(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	id := r.PathValue("id")
	action, target, scope := "workspace_invite.revoke", "hub", (*string)(nil)
	if ws, _, ok := access.WorkspaceFrom(ctx); ok {
		action, target, scope = "invite.revoke", ws.ID, &ws.ID
	}
	err := a.DB.Write(ctx, func(tx *db.Tx) error {
		if err := a.Access.Require(ctx, tx, action, target); err != nil {
			return err
		}
		var i workspaces.Invite
		var err error
		if scope != nil {
			i, err = workspaces.InviteByID(ctx, tx, *scope, id)
		} else {
			i, err = workspaces.HubInviteByID(ctx, tx, id)
		}
		if err != nil {
			return err
		}
		if err := workspaces.RevokeInvite(ctx, tx, scope, id); err != nil {
			return err
		}
		return access.Audit(ctx, tx, access.Entry{
			Action: "invite.revoke", WorkspaceID: i.WorkspaceID, TargetType: "invite",
			TargetID: id, Meta: inviteMeta{i.Kind, i.Email, i.Role, i.Permissions},
		})
	})
	if err != nil {
		return found(err)
	}
	w.WriteHeader(204)
	return nil
}
