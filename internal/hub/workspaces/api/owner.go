package api

import (
	"context"
	"net/http"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/users"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

type ownerBody struct {
	UserID string `json:"user_id"`
}

func (b ownerBody) Validate() httpx.FieldErrors {
	if b.UserID == "" {
		return httpx.FieldErrors{"user_id": {Code: "required", Message: "user_id is required"}}
	}
	return nil
}

type ownerMeta struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// transfer moves ownership to an existing member, the old owner staying a developer with every key.
func transfer(ctx context.Context, tx *db.Tx, workspaceID, target string) (string, error) {
	member, err := workspaces.MemberByID(ctx, tx, workspaceID, target)
	if err != nil {
		return "", err
	}
	if member.Role == workspaces.RoleOwner {
		return "", fault(409, "already_owner", "account already owns the workspace")
	}
	return workspaces.TransferOwner(ctx, tx, workspaceID, target)
}

// transferOwner lets the owner hand the workspace to any member, an observer included (S6-OWN-3, D-15).
func (a *Routes) transferOwner(w http.ResponseWriter, r *http.Request) error {
	b, err := httpx.Decode[ownerBody](r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	ws, _, _ := access.WorkspaceFrom(ctx)
	var result workspaces.ListedMember
	err = a.DB.Write(ctx, func(tx *db.Tx) error {
		if err := a.Access.Require(ctx, tx, "owner.transfer", ws.ID); err != nil {
			return err
		}
		if err := a.Access.RequireConfirm(ctx, tx, "owner.transfer", ws.ID+":"+b.UserID); err != nil {
			return err
		}
		user, _, err := access.RequireSession(ctx, tx)
		if err != nil {
			return err
		}
		if b.UserID == user.ID {
			return fault(403, "self_action", "cannot change your own membership")
		}
		if _, err := transfer(ctx, tx, ws.ID, b.UserID); err != nil {
			return err
		}
		if err := a.Workspaces.RunMemberChange(ctx, tx, workspaces.MemberEvent{
			Kind: "owner_transfer", WorkspaceID: ws.ID, UserID: b.UserID, ActorID: user.ID, Role: workspaces.RoleOwner,
		}); err != nil {
			return err
		}
		result, err = workspaces.ReadMember(ctx, tx, ws.ID, b.UserID)
		if err != nil {
			return err
		}
		return access.Audit(ctx, tx, access.Entry{
			Action: "member.owner_transfer", WorkspaceID: &ws.ID, TargetType: "user",
			TargetID: b.UserID, Meta: ownerMeta{user.ID, b.UserID},
		})
	})
	if err != nil {
		return found(err)
	}
	return httpx.JSON(w, 200, result)
}

// adminTransferOwner lets a hub admin hand a workspace to an existing member who is not a hub admin, with the
// mandatory workspace_owner_changed notice (S6-ADM-3, D-11).
func (a *Routes) adminTransferOwner(w http.ResponseWriter, r *http.Request) error {
	b, err := httpx.Decode[ownerBody](r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	id := r.PathValue("id")
	var result workspaces.ListedMember
	err = a.DB.Write(ctx, func(tx *db.Tx) error {
		if err := a.Access.Require(ctx, tx, "workspace.owner", ""); err != nil {
			return err
		}
		if err := a.Access.RequireConfirm(ctx, tx, "workspace.owner", id); err != nil {
			return err
		}
		ws, err := workspaces.ByID(ctx, tx, id)
		if err != nil {
			return err
		}
		if ws.Status == workspaces.Deleted {
			return fault(409, "workspace_deleted", "workspace is deleted")
		}
		target, err := users.ByID(ctx, tx, b.UserID)
		if err != nil {
			return err
		}
		if target.IsAdmin {
			return fault(403, "target_admin", "a hub admin cannot be made a workspace owner")
		}
		previous, err := transfer(ctx, tx, id, b.UserID)
		if err != nil {
			return err
		}
		admin, _ := access.UserFrom(ctx)
		if err := a.Workspaces.RunMemberChange(ctx, tx, workspaces.MemberEvent{
			Kind: "admin_owner_transfer", WorkspaceID: id, UserID: b.UserID, ActorID: admin.ID, Role: workspaces.RoleOwner,
		}); err != nil {
			return err
		}
		result, err = workspaces.ReadMember(ctx, tx, id, b.UserID)
		if err != nil {
			return err
		}
		return access.Audit(ctx, tx, access.Entry{
			Action: "workspace.owner_transfer", WorkspaceID: &id, TargetType: "user",
			TargetID: b.UserID, Meta: ownerMeta{previous, b.UserID},
		})
	})
	if err != nil {
		return found(err)
	}
	return httpx.JSON(w, 200, result)
}
