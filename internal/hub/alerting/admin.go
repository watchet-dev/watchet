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
		URL: "/w/" + ws.Slug + "/members", At: tx.Now(),
	})
}
