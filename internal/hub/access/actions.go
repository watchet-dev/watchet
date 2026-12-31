package access

import (
	"context"
	"errors"
	"slices"

	"github.com/watchet-dev/watchet/internal/hub/auth"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/users"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

// Action describes the policy and confirmation needed for one named operation. Code: a confirmation by a user with
// two-factor sign-in on also needs an authenticator code (S18-CNF-1).
type Action struct {
	Name                            string
	Policy                          Policy
	Workspace, Write, Confirm, Code bool
}

func stageActions() map[string]Action {
	actions := make(map[string]Action)
	add := func(policy Policy, workspace, write, confirm bool, names ...string) {
		for _, name := range names {
			actions[name] = Action{Name: name, Policy: policy, Workspace: workspace, Write: write, Confirm: confirm}
		}
	}
	add(Admin, false, false, false, "settings.read", "workspace_invite.list", "audit.hub", "users.list", "selfbackup.list", "system.read")
	add(Admin, false, true, false, "settings.update", "workspace.create", "workspace.rename", "workspace_invite.revoke", "selfbackup.create")
	add(Admin, false, true, true, "settings.urls", "settings.netcheck", "settings.retention", "workspace.suspend", "workspace.resume", "workspace.delete", "workspace.restore",
		"workspace_invite.create", "ownership_invite.create", "workspace.owner", "user.status", "user.admin")
	add(Session, false, false, false, "workspace.list")
	add(MemberOrAdmin, true, false, false, "member.list", "audit.workspace")
	add(Permitted(workspaces.PermInvitesManage), true, false, false, "invite.list")
	add(Permitted(workspaces.PermInvitesManage), true, true, false, "invite.revoke")
	add(Permitted(workspaces.PermInvitesManage), true, true, true, "invite.create")
	add(Permitted(workspaces.PermMembersManage), true, true, true, "member.update")
	add(Permitted(workspaces.PermMembersRemove), true, true, true, "member.remove")
	add(Owner, true, true, true, "owner.transfer")
	add(Admin, true, true, true, "member.self")
	add(Owner, true, true, false, "workspace.settings")
	add(Owner, true, true, true, "workspace.totp_off")
	add(Admin, false, true, true, "user.totp_reset")
	add(Member, true, true, true, "token.create")
	add(Owner, true, false, false, "token.list")
	add(Owner, true, true, false, "token.revoke")
	for _, name := range []string{
		"user.admin", "user.status", "workspace.delete", "workspace.owner", "ownership_invite.create", "owner.transfer",
		"user.totp_reset", "member.remove", "member.update", "member.self", "invite.create", "settings.netcheck",
		"settings.urls", "settings.retention", "workspace.totp_off", "workspace_invite.create", "token.create",
	} {
		a := actions[name]
		a.Code = true
		actions[name] = a
	}
	return actions
}

// RegisterAction adds a named rule during module registration.
func (s *Service) RegisterAction(a Action) error {
	if s.frozen || a.Name == "" || s.actions[a.Name].Name != "" {
		return errors.New("invalid action registration")
	}
	switch {
	case a.Policy.permission != "":
		if !a.Workspace || !slices.Contains(workspaces.AllPermissions, a.Policy.permission) {
			return errors.New("permission policy requires workspace scope and a known key")
		}
	case a.Policy == Member, a.Policy == Developer, a.Policy == Owner, a.Policy == MemberOrAdmin, a.Policy == DeveloperOrAdmin:
		if !a.Workspace {
			return errors.New("workspace role requires workspace scope")
		}
	case a.Policy == Admin, a.Policy == Session:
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

// NeedsCode reports whether a confirmation of the action also needs an authenticator code from a user with
// two-factor sign-in on (S18-CNF-1).
func (s *Service) NeedsCode(action string) bool { return s.actions[action].Code }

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
	token, user, err := requireCaller(ctx, tx)
	if err != nil {
		return err
	}
	if token != nil && !a.Workspace {
		return &Fault{Status: 403, Code: "forbidden", Message: "access denied"}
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
		ws = ws.narrow(token, workspace.ID)
	}
	return Evaluate(a.Policy, Identity{SignedIn: true, Admin: user.IsAdmin && token == nil, TOTP: user.TOTP()}, ws, a.Workspace, a.Write)
}

// requireCaller rechecks the caller of a write in its transaction: the browser session, or the API token when the
// request came with one (S26-ACC-3).
func requireCaller(ctx context.Context, tx *db.Tx) (*auth.APIToken, users.User, error) {
	used := TokenFrom(ctx)
	if used == nil {
		user, _, err := RequireSession(ctx, tx)
		return nil, user, err
	}
	token, err := auth.APITokenByID(ctx, tx, used.ID, tx.Now())
	if errors.Is(err, db.ErrNotFound) {
		return nil, users.User{}, unauthenticated()
	}
	if err != nil {
		return nil, users.User{}, err
	}
	user, err := users.ByID(ctx, tx, token.UserID)
	if errors.Is(err, db.ErrNotFound) || err == nil && user.Disabled {
		return nil, users.User{}, unauthenticated()
	}
	return &token, user, err
}

// RequireConfirm burns the supplied token independently of transaction commit. The token must match the account's
// TOTP state read in tx, whatever order the enrolment and the token's issue committed in (S18-CNF-1).
func (s *Service) RequireConfirm(ctx context.Context, tx *db.Tx, action, target string) error {
	data, _ := ctx.Value(requestKey{}).(requestData)
	session, _ := SessionFrom(ctx)
	user, _, sessionErr := RequireSession(ctx, tx)
	err := s.auth.ConsumeConfirm(data.confirm, auth.Confirmation{
		SessionID: session.ID, UserID: session.UserID, Action: action, Target: target, TOTPSince: user.TOTPSince,
	})
	if err := confirmFault(err); err != nil {
		return err
	}
	var denied *Fault
	if errors.As(sessionErr, &denied) && denied.Status == 401 {
		return &Fault{Status: 403, Code: "confirm_invalid", Message: "invalid confirmation"}
	}
	return sessionErr
}

// CheckConfirm checks the supplied token as RequireConfirm does, without burning it, against the TOTP state read when
// the request was authenticated: a route that calls a remote service before its write (a storage probe) checks first,
// and RequireConfirm in the write still burns the token against the state in its transaction.
func (s *Service) CheckConfirm(ctx context.Context, action, target string) error {
	data, _ := ctx.Value(requestKey{}).(requestData)
	p, _ := ctx.Value(principalKey{}).(Principal)
	return confirmFault(s.auth.CheckConfirm(data.confirm, auth.Confirmation{
		SessionID: p.Session.ID, UserID: p.Session.UserID, Action: action, Target: target, TOTPSince: p.User.TOTPSince,
	}))
}

func confirmFault(err error) error {
	switch {
	case errors.Is(err, auth.ErrConfirmRequired):
		return &Fault{Status: 403, Code: "confirm_required", Message: "confirmation required"}
	case errors.Is(err, auth.ErrConfirmInvalid):
		return &Fault{Status: 403, Code: "confirm_invalid", Message: "invalid confirmation"}
	}
	return err
}
