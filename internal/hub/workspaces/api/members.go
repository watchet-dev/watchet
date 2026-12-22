package api

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/users"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

type roleBody struct {
	Role string `json:"role"`
	// Permissions are the developer's keys; nil keeps the current grants, or gives the defaults to a new developer.
	Permissions *[]string `json:"permissions"`
}

func (b roleBody) Validate() httpx.FieldErrors {
	f := make(httpx.FieldErrors)
	if b.Role != workspaces.RoleDeveloper && b.Role != workspaces.RoleObserver {
		f["role"] = httpx.FieldError{Code: "invalid", Message: "expected developer or observer"}
	}
	if b.Permissions != nil {
		if _, ok := workspaces.NormalizePermissions(*b.Permissions); !ok {
			f["permissions"] = httpx.FieldError{Code: "invalid", Message: "unknown permission"}
		}
	}
	return f
}

func ownerProtected() error {
	return fault(403, "owner_protected", "the workspace owner cannot be changed or removed")
}

func escalation() error {
	return fault(403, "permission_escalation", "you can only grant permissions you hold")
}

// grantable checks the no-escalation rule (S6-PERM-4): every key the actor lacks keeps its current state.
func grantable(actor, current, next []string) bool {
	for _, key := range workspaces.AllPermissions {
		if !slices.Contains(actor, key) && slices.Contains(current, key) != slices.Contains(next, key) {
			return false
		}
	}
	return true
}

func (a *Routes) listMembers(w http.ResponseWriter, r *http.Request) error {
	page, err := httpx.ParsePage(r)
	if err != nil {
		return err
	}
	var name, id string
	if page.HasCursor() {
		if err := page.DecodeCursor(&name, &id); err != nil {
			return err
		}
	}
	ctx := r.Context()
	ws, _, _ := access.WorkspaceFrom(ctx)
	rows, err := workspaces.ListMembers(ctx, a.DB.Reader(), ws.ID, name, id, page.Limit+1)
	if err != nil {
		return err
	}
	// Who has two-factor sign-in on is shown only to those who manage members (S18-WS-4).
	user, _ := access.UserFrom(ctx)
	viewer, err := workspaces.MemberByID(ctx, a.DB.Reader(), ws.ID, user.ID)
	if err != nil && !errors.Is(err, db.ErrNotFound) {
		return err
	}
	if !user.IsAdmin && (err != nil || !viewer.Can(workspaces.PermMembersManage)) {
		for i := range rows {
			rows[i].TOTP = nil
		}
	}
	return httpx.WritePage(w, page, rows, func(m workspaces.ListedMember) []any { return []any{m.User.Name, m.User.ID} })
}

func (a *Routes) changeMember(action string) httpx.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		ctx := r.Context()
		ws, _, _ := access.WorkspaceFrom(ctx)
		id := r.PathValue("userId")
		disableChannels := action == "member.remove" && r.URL.Query().Get("disable_channels") == "true"
		var body roleBody
		if action != "member.remove" {
			var err error
			body, err = httpx.Decode[roleBody](r)
			if err != nil {
				return err
			}
		}
		var result workspaces.ListedMember
		err := a.DB.Write(ctx, func(tx *db.Tx) error {
			if err := a.Access.Require(ctx, tx, action, ws.ID); err != nil {
				return err
			}
			if disableChannels {
				if err := a.Access.Require(ctx, tx, "channel.manage", ws.ID); err != nil {
					return err
				}
			}
			user, _, err := access.RequireSession(ctx, tx)
			if err != nil {
				return err
			}
			target := ws.ID + ":" + id
			if action == "member.self" {
				id = user.ID
				target = ws.ID
			}
			if err := a.Access.RequireConfirm(ctx, tx, action, target); err != nil {
				return err
			}
			if action != "member.self" && id == user.ID {
				return fault(403, "self_action", "cannot change your own membership")
			}
			ev, err := applyMemberChange(ctx, tx, action, ws.ID, id, user, body)
			if err != nil {
				return err
			}
			if action != "member.remove" {
				result, err = workspaces.ReadMember(ctx, tx, ws.ID, id)
				if err != nil {
					return err
				}
			}
			if ev.Kind == "" {
				return nil
			}
			ev.DisableChannels = disableChannels
			if err := a.Workspaces.RunMemberChange(ctx, tx, ev); err != nil {
				return err
			}
			return access.Audit(ctx, tx, access.Entry{Action: "member." + ev.Kind, WorkspaceID: &ws.ID, TargetType: "user", TargetID: id, Meta: memberMeta(ev)})
		})
		if err != nil {
			return found(err)
		}
		if action == "member.remove" {
			w.WriteHeader(204)
			return nil
		}
		return httpx.JSON(w, 200, result)
	}
}

func applyMemberChange(ctx context.Context, tx *db.Tx, action, ws, id string, user users.User, b roleBody) (workspaces.MemberEvent, error) {
	actorID, admin := user.ID, user.IsAdmin
	previous, err := workspaces.MemberByID(ctx, tx, ws, id)
	ev := workspaces.MemberEvent{WorkspaceID: ws, UserID: id, ActorID: actorID, Role: b.Role, PreviousRole: previous.Role}
	if action == "member.self" {
		// A hub admin who joins acts with this membership only; the mandatory notice tells the members (S6-ADM-2).
		ev.Kind = "self_add"
		if errors.Is(err, db.ErrNotFound) {
			return ev, workspaces.AddMember(ctx, tx, ws, id, b.Role)
		}
		if err != nil {
			return ev, err
		}
		if previous.Role == workspaces.RoleOwner {
			return ev, ownerProtected()
		}
		if previous.Role == b.Role {
			return workspaces.MemberEvent{}, nil
		}
		return ev, workspaces.SetMemberRole(ctx, tx, ws, id, b.Role)
	}
	if err != nil {
		return ev, err
	}
	if previous.Role == workspaces.RoleOwner {
		return ev, ownerProtected()
	}
	if !admin && previous.Role == workspaces.RoleDeveloper && b.Role != workspaces.RoleDeveloper {
		n, err := workspaces.CountDevelopers(ctx, tx, ws)
		if err != nil {
			return ev, err
		}
		if n <= 1 {
			return ev, fault(409, "last_developer", "workspace needs a developer")
		}
	}
	if action == "member.remove" {
		ev.Kind = "remove"
		return ev, workspaces.RemoveMember(ctx, tx, ws, id)
	}
	self, err := workspaces.MemberByID(ctx, tx, ws, actorID)
	if err != nil {
		return ev, err
	}
	current := previous.Effective()
	next := []string{}
	if b.Role == workspaces.RoleDeveloper {
		switch {
		case b.Permissions != nil:
			next, _ = workspaces.NormalizePermissions(*b.Permissions)
		case previous.Role == workspaces.RoleDeveloper:
			next = current
		default:
			next = workspaces.DefaultInvitePermissions(self.Effective())
		}
	}
	// Demoting to observer drops every key, so it is checked like any other change of keys (S6-PERM-4).
	if !grantable(self.Effective(), current, next) {
		return ev, escalation()
	}
	if previous.Role == b.Role && slices.Equal(current, next) {
		return workspaces.MemberEvent{}, nil
	}
	ev.Kind = "role_change"
	ev.Permissions, ev.PreviousPermissions = next, current
	return ev, workspaces.SetMemberAccess(ctx, tx, ws, id, b.Role, next)
}

func memberMeta(ev workspaces.MemberEvent) any {
	switch ev.Kind {
	case "self_add":
		return struct {
			Role         string `json:"role"`
			PreviousRole string `json:"previous_role"`
		}{ev.Role, ev.PreviousRole}
	case "remove":
		return struct {
			Role string `json:"role"`
		}{ev.PreviousRole}
	default:
		return struct {
			From            string   `json:"from"`
			To              string   `json:"to"`
			FromPermissions []string `json:"from_permissions"`
			ToPermissions   []string `json:"to_permissions"`
		}{ev.PreviousRole, ev.Role, ev.PreviousPermissions, ev.Permissions}
	}
}
