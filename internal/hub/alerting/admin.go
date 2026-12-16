package alerting

import (
	"context"
	"fmt"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/users"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

// AdminJoined is a workspaces.OnMemberChange hook: a hub admin who adds themselves to a workspace or changes
// their own role there raises the mandatory point alert workspace_admin_joined in the same transaction.
func (e *Engine) AdminJoined(ctx context.Context, tx *db.Tx, ev workspaces.MemberEvent) error {
	if ev.Kind != "self_add" {
		return nil
	}
	ws, err := workspaces.ByID(ctx, tx, ev.WorkspaceID)
	if err != nil {
		return err
	}
	admin, err := users.ByID(ctx, tx, ev.UserID)
	if err != nil {
		return err
	}
	reason := fmt.Sprintf("Hub admin %s joined as %s", admin.Name, ev.Role)
	if ev.PreviousRole != "" {
		reason = fmt.Sprintf("Hub admin %s changed their role from %s to %s", admin.Name, ev.PreviousRole, ev.Role)
	}
	return e.Notify(ctx, tx, Event{
		WorkspaceID: ws.ID, SourceType: "workspace", SourceID: ws.ID, SourceName: ws.Name,
		Kind: "workspace_admin_joined", Severity: Info, Reason: reason,
		URL: "/w/" + ws.Slug + "/settings?tab=members", At: tx.Now(),
	})
}

// OwnerChanged is a workspaces.OnMemberChange hook: a hub admin's action on a workspace's ownership raises the
// mandatory point alert workspace_owner_changed in the same transaction (S6-ADM-5).
func (e *Engine) OwnerChanged(ctx context.Context, tx *db.Tx, ev workspaces.MemberEvent) error {
	name := func(id string) (string, error) {
		u, err := users.ByID(ctx, tx, id)
		return u.Name, err
	}
	actor := ""
	if ev.ActorID != workspaces.ActorCLI {
		var err error
		if actor, err = name(ev.ActorID); err != nil {
			return err
		}
	}
	var reason string
	switch ev.Kind {
	case "admin_owner_transfer":
		target, err := name(ev.UserID)
		if err != nil {
			return err
		}
		reason = fmt.Sprintf("Hub admin %s made %s the owner", actor, target)
	case "ownership_invite":
		reason = fmt.Sprintf("Hub admin %s invited %s to become the owner", actor, ev.Email)
	case "ownership_accept":
		target, err := name(ev.UserID)
		if err != nil {
			return err
		}
		reason = fmt.Sprintf("%s accepted the ownership invitation from hub admin %s and is now the owner", target, actor)
	case "owner_disabled":
		target, err := name(ev.UserID)
		if err != nil {
			return err
		}
		reason = fmt.Sprintf("Hub admin %s disabled the account of the owner %s", actor, target)
		if ev.ActorID == workspaces.ActorCLI {
			reason = fmt.Sprintf("The account of the owner %s was disabled from the command line", target)
		}
	default:
		return nil
	}
	ws, err := workspaces.ByID(ctx, tx, ev.WorkspaceID)
	if err != nil {
		return err
	}
	return e.Notify(ctx, tx, Event{
		WorkspaceID: ws.ID, SourceType: "workspace", SourceID: ws.ID, SourceName: ws.Name,
		Kind: "workspace_owner_changed", Severity: Info, Reason: reason,
		URL: "/w/" + ws.Slug + "/settings", At: tx.Now(),
	})
}
