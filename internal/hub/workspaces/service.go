package workspaces

import (
	"context"
	"errors"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

type (
	createHook = func(context.Context, *db.Tx, Workspace) error
	statusHook = func(context.Context, *db.Tx, Workspace, Status, Status) error
	memberHook = func(context.Context, *db.Tx, MemberEvent) error
	counter    = func(context.Context, db.Querier, string) (int64, error)
)

// MemberEvent identifies a transactional membership or ownership change. Kinds: self_add, remove, role_change,
// invite_accept, create, owner_transfer, admin_owner_transfer, ownership_invite, ownership_accept, owner_disabled.
// Email names the invitee of an ownership invite. ActorID is a user ID or ActorCLI. DisableChannels on a remove asks to
// turn off the notification channels the member added.
type MemberEvent struct {
	Kind, WorkspaceID, UserID, ActorID, Role, PreviousRole, Email string
	Permissions, PreviousPermissions                              []string
	DisableChannels                                               bool
}

// Service owns the workspace extension points for one hub.
type Service struct {
	frozen   bool
	creates  []createHook
	statuses []statusHook
	members  []memberHook
	counters map[string]counter
}

// NewService registers the built-in counters.
func NewService() *Service {
	return &Service{counters: map[string]counter{"members": countMembers, "invites_open": countOpenInvites}}
}

// Freeze closes registration before modules start.
func (s *Service) Freeze() { s.frozen = true }

var errRegistration = errors.New("invalid workspace registration")

// OnCreate registers a transactional workspace creation hook.
func (s *Service) OnCreate(fn createHook) error {
	if s.frozen || fn == nil {
		return errRegistration
	}
	s.creates = append(s.creates, fn)
	return nil
}

// OnStatusChange registers a transactional status hook.
func (s *Service) OnStatusChange(fn statusHook) error {
	if s.frozen || fn == nil {
		return errRegistration
	}
	s.statuses = append(s.statuses, fn)
	return nil
}

// OnMemberChange registers a transactional membership hook.
func (s *Service) OnMemberChange(fn memberHook) error {
	if s.frozen || fn == nil {
		return errRegistration
	}
	s.members = append(s.members, fn)
	return nil
}

// RegisterCounter adds a named count to administrator workspace responses.
func (s *Service) RegisterCounter(name string, fn counter) error {
	if s.frozen || name == "" || fn == nil || s.counters[name] != nil {
		return errRegistration
	}
	s.counters[name] = fn
	return nil
}

// RunCreate runs the registered creation hooks in order.
func (s *Service) RunCreate(ctx context.Context, tx *db.Tx, w Workspace) error {
	for _, fn := range s.creates {
		if err := fn(hookContext(ctx, tx), tx, w); err != nil {
			return err
		}
	}
	return nil
}

// RunStatusChange runs the registered status hooks in order.
func (s *Service) RunStatusChange(ctx context.Context, tx *db.Tx, w Workspace, from Status) error {
	for _, fn := range s.statuses {
		if err := fn(hookContext(ctx, tx), tx, w, from, w.Status); err != nil {
			return err
		}
	}
	return nil
}

// RunMemberChange runs the registered membership hooks in order.
func (s *Service) RunMemberChange(ctx context.Context, tx *db.Tx, event MemberEvent) error {
	for _, fn := range s.members {
		if err := fn(hookContext(ctx, tx), tx, event); err != nil {
			return err
		}
	}
	return nil
}

// ActorCLI is the ActorID of a change made with the watchet command line.
const ActorCLI = "cli"

// RunOwnerDisabled raises owner_disabled in each workspace the user owns: disabling an owner is a mandatory notice
// there (S6-ADM-5, D-10).
func (s *Service) RunOwnerDisabled(ctx context.Context, tx *db.Tx, userID, actorID string) error {
	owned, err := OwnedWorkspaces(ctx, tx, userID)
	if err != nil {
		return err
	}
	for _, ws := range owned {
		if err := s.RunMemberChange(ctx, tx, MemberEvent{
			Kind: "owner_disabled", WorkspaceID: ws, UserID: userID, ActorID: actorID, Role: RoleOwner,
		}); err != nil {
			return err
		}
	}
	return nil
}

// Counts loads the registered counters for one workspace.
func (s *Service) Counts(ctx context.Context, q db.Querier, id string) (map[string]int64, error) {
	counts := make(map[string]int64, len(s.counters))
	for name, fn := range s.counters {
		n, err := fn(ctx, q, id)
		if err != nil {
			return nil, err
		}
		counts[name] = n
	}
	return counts, nil
}

//nolint:contextcheck // Tx.Context derives from the supplied request context and marks nested writes.
func hookContext(_ context.Context, tx *db.Tx) context.Context { return tx.Context() }
