package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

type roleBody struct {
	Role string `json:"role"`
}

func (b roleBody) Validate() httpx.FieldErrors {
	if b.Role == "developer" || b.Role == "observer" {
		return nil
	}
	return httpx.FieldErrors{"role": {Code: "invalid", Message: "expected developer or observer"}}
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
	return httpx.WritePage(w, page, rows, func(m workspaces.ListedMember) []any { return []any{m.User.Name, m.User.ID} })
}

func (a *Routes) changeMember(action string) httpx.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		ctx := r.Context()
		ws, _, _ := access.WorkspaceFrom(ctx)
		id := r.PathValue("userId")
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
			ev, err := applyMemberChange(ctx, tx, action, ws.ID, id, user.ID, body.Role, user.IsAdmin)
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

func applyMemberChange(ctx context.Context, tx *db.Tx, action, ws, id, actor, role string, admin bool) (workspaces.MemberEvent, error) {
	previous, err := workspaces.MemberByID(ctx, tx, ws, id)
	ev := workspaces.MemberEvent{WorkspaceID: ws, UserID: id, ActorID: actor, Role: role, PreviousRole: previous.Role}
	if action == "member.self" {
		ev.Kind = "self_add"
		if errors.Is(err, db.ErrNotFound) {
			return ev, workspaces.AddMember(ctx, tx, ws, id, role)
		}
		if err != nil {
			return ev, err
		}
		if previous.Role == role {
			return workspaces.MemberEvent{}, nil
		}
		return ev, workspaces.SetMemberRole(ctx, tx, ws, id, role)
	}
	if err != nil {
		return ev, err
	}
	if !admin && previous.Role == "developer" && role != "developer" {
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
	ev.Kind = "role_change"
	return ev, workspaces.SetMemberRole(ctx, tx, ws, id, role)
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
		return changeMeta{ev.PreviousRole, ev.Role}
	}
}
