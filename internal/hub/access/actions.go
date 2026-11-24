package access

import (
	"context"
	"errors"

	"github.com/watchet-dev/watchet/internal/hub/auth"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/users"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

// Action describes the policy and confirmation needed for one named operation.
type Action struct {
	Name                      string
	Policy                    Policy
	Workspace, Write, Confirm bool
}

func stageActions() map[string]Action {
	actions := make(map[string]Action)
	add := func(policy Policy, workspace, write, confirm bool, names ...string) {
		for _, name := range names {
			actions[name] = Action{Name: name, Policy: policy, Workspace: workspace, Write: write, Confirm: confirm}
		}
	}
	add(Admin, false, false, false, "settings.read", "hub_invite.list", "audit.hub", "users.list", "selfbackup.list", "system.read")
	add(Admin, false, true, false, "settings.update", "workspace.create", "workspace.rename", "hub_invite.revoke", "selfbackup.create")
	add(Admin, false, true, true, "settings.urls", "workspace.suspend", "workspace.resume", "workspace.delete", "workspace.restore", "hub_invite.create", "user.status", "user.admin")
	add(Session, false, false, false, "workspace.list")
	add(MemberOrAdmin, true, false, false, "member.list", "audit.workspace")
	add(DeveloperOrAdmin, true, false, false, "invite.list")
	add(DeveloperOrAdmin, true, true, false, "invite.revoke")
	add(DeveloperOrAdmin, true, true, true, "member.update", "member.remove", "invite.create")
	add(Admin, true, true, true, "member.self")
	return actions
}

// RegisterAction adds a named rule during module registration.
func (s *Service) RegisterAction(a Action) error {
	if s.frozen || a.Name == "" || s.actions[a.Name].Name != "" {
		return errors.New("invalid action registration")
	}
	switch a.Policy {
	case Member, Developer, MemberOrAdmin, DeveloperOrAdmin:
		if !a.Workspace {
			return errors.New("workspace role requires workspace scope")
		}
	case Admin, Session:
		if a.Workspace {
			return errors.New("workspace action requires a workspace role")
		}
	default:
		return errors.New("invalid action policy")
	}
	s.actions[a.Name] = a
	return nil
}

// NeedsConfirm reports whether an action accepts a confirmation token.
func (s *Service) NeedsConfirm(action string) bool { return s.actions[action].Confirm }

// Can reports whether the current browser identity can perform the named operation.
func (s *Service) Can(identity Identity, action string, workspace WorkspaceAccess) bool {
	a, ok := s.actions[action]
	return ok && Evaluate(a.Policy, identity, workspace, a.Workspace, a.Write) == nil
}

// RequireSession rechecks the authenticated account and session inside a write.
func RequireSession(ctx context.Context, tx *db.Tx) (users.User, auth.Session, error) {
	session, ok := SessionFrom(ctx)
	if !ok {
		return users.User{}, auth.Session{}, unauthenticated()
	}
	user, err := users.ByID(ctx, tx, session.UserID)
	if errors.Is(err, db.ErrNotFound) || err == nil && user.Disabled {
		return users.User{}, auth.Session{}, unauthenticated()
	}
	if err != nil {
		return users.User{}, auth.Session{}, err
	}
	current, err := auth.SessionByID(ctx, tx, user.ID, session.ID)
	now := tx.Now().UnixMilli()
	if errors.Is(err, db.ErrNotFound) || err == nil && (current.RevokedMS != nil || current.IdleExpiresMS <= now || current.ExpiresMS <= now) {
		return users.User{}, auth.Session{}, unauthenticated()
	}
	return user, current, err
}

// Require checks the named action against current rows in the write transaction.
func (s *Service) Require(ctx context.Context, tx *db.Tx, action, workspaceID string) error {
	a, ok := s.actions[action]
	if !ok {
		return errors.New("unregistered access action")
	}
	user, _, err := RequireSession(ctx, tx)
	if err != nil {
		return err
	}
	var ws WorkspaceAccess
	if a.Workspace {
		workspace, err := workspaces.ByID(ctx, tx, workspaceID)
		if errors.Is(err, db.ErrNotFound) {
			return notFound()
		}
		if err != nil {
			return err
		}
		ws, _, err = checkMembership(ctx, tx, workspace, user.ID)
		if err != nil {
			return err
		}
	}
	return Evaluate(a.Policy, Identity{SignedIn: true, Admin: user.IsAdmin}, ws, a.Workspace, a.Write)
}

// RequireConfirm burns the supplied token independently of transaction commit.
func (s *Service) RequireConfirm(ctx context.Context, tx *db.Tx, action, target string) error {
	data, _ := ctx.Value(requestKey{}).(requestData)
	session, _ := SessionFrom(ctx)
	err := s.auth.ConsumeConfirm(data.confirm, auth.Confirmation{SessionID: session.ID, UserID: session.UserID, Action: action, Target: target})
	switch {
	case errors.Is(err, auth.ErrConfirmRequired):
		return &Fault{Status: 403, Code: "confirm_required", Message: "confirmation required"}
	case errors.Is(err, auth.ErrConfirmInvalid):
		return &Fault{Status: 403, Code: "confirm_invalid", Message: "invalid confirmation"}
	}
	_, _, err = RequireSession(ctx, tx)
	if err != nil {
		var denied *Fault
		if errors.As(err, &denied) && denied.Status == 401 {
			return &Fault{Status: 403, Code: "confirm_invalid", Message: "invalid confirmation"}
		}
	}
	return err
}
