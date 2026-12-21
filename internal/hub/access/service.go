package access

import (
	"context"
	"crypto/subtle"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/watchet-dev/watchet/internal/hub/auth"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/users"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

// Fault is a fixed policy failure that the HTTP router can render.
type Fault struct {
	Status        int
	Code, Message string
}

func (e *Fault) Error() string { return e.Message }

func unauthenticated() *Fault {
	return &Fault{Status: 401, Code: "unauthenticated", Message: "authentication required"}
}

func notFound() *Fault {
	return &Fault{Status: 404, Code: "not_found", Message: "not found"}
}

// Identity is the caller state needed for policy evaluation. TOTP is whether the caller has two-factor sign-in on.
type Identity struct{ SignedIn, Admin, TOTP bool }

// WorkspaceAccess is the caller's access to the requested workspace. Developer is true for the owner too;
// Permissions holds the caller's effective keys.
type WorkspaceAccess struct {
	Found, Member, Developer, Owner bool
	Status                          string
	Permissions                     []string
	// TOTPRequired: the workspace refuses callers without two-factor sign-in (S18-WS-2).
	TOTPRequired bool
}

// Evaluate applies the same browser policy at dispatch and in a transaction.
func Evaluate(policy Policy, identity Identity, ws WorkspaceAccess, scoped, write bool) error {
	if !identity.SignedIn && (policy != Public || scoped) {
		return unauthenticated()
	}
	if scoped && (!ws.Found || !identity.Admin && (!ws.Member || ws.Status == "deleted")) {
		return notFound()
	}
	if scoped && ws.TOTPRequired && !identity.TOTP {
		return &Fault{Status: 403, Code: "totp_required", Message: "this workspace requires two-factor sign-in"}
	}
	var allowed bool
	switch {
	case policy.permission != "":
		if !ws.Member {
			return &Fault{Status: 403, Code: "not_member", Message: "workspace membership required"}
		}
		allowed = slices.ContainsFunc(policy.keys(), func(key string) bool { return slices.Contains(ws.Permissions, key) })
	default:
		allowed = allowedByRole(policy, identity, ws)
	}
	if !allowed {
		if !ws.Member && (policy == Member || policy == Developer || policy == Owner) {
			return &Fault{Status: 403, Code: "not_member", Message: "workspace membership required"}
		}
		return &Fault{Status: 403, Code: "forbidden", Message: "access denied"}
	}
	if scoped && write {
		switch {
		case ws.Status == "deleted":
			return &Fault{Status: 409, Code: "workspace_deleted", Message: "workspace is deleted"}
		case ws.Status == "suspended" && !identity.Admin:
			return &Fault{Status: 409, Code: "workspace_suspended", Message: "workspace is suspended"}
		}
	}
	return nil
}

func allowedByRole(policy Policy, identity Identity, ws WorkspaceAccess) bool {
	switch policy {
	case Public, Session:
		return true
	case Admin:
		return identity.Admin
	case MemberOrAdmin:
		return ws.Member || identity.Admin
	case DeveloperOrAdmin:
		return ws.Developer || identity.Admin
	case Member:
		return ws.Member
	case Developer:
		return ws.Developer
	case Owner:
		return ws.Owner
	}
	return false
}

// Service owns the hub's authorization rules and registered authenticators.
type Service struct {
	db       *db.DB
	auth     *auth.Service
	actions  map[string]Action
	machines map[string]MachineAuth
	frozen   bool
}

// New constructs a service with the Stage 0 action rules.
func New(d *db.DB, a *auth.Service) *Service {
	return &Service{db: d, auth: a, actions: stageActions(), machines: make(map[string]MachineAuth)}
}

// Freeze closes both registries after module registration.
func (s *Service) Freeze() { s.frozen = true }

// Principal holds one authenticated browser or machine identity.
type Principal struct {
	User    users.User
	Session auth.Session
	Machine string
	Agent   *Agent
}

type Agent struct {
	WorkspaceID string
	ServerID    string
	TokenGen    int64
}

// AgentFrom returns the authenticated server identity for a machine request.
func AgentFrom(ctx context.Context) (Agent, bool) {
	p, _ := ctx.Value(principalKey{}).(Principal)
	if p.Agent == nil {
		return Agent{}, false
	}
	return *p.Agent, true
}

type (
	principalKey struct{}
	workspaceKey struct{}
	requestKey   struct{}
)

type workspaceContext struct {
	workspace workspaces.Workspace
	role      string
}

type requestData struct {
	ip, confirm string
}

// WithRequestData supplies validated HTTP request metadata for authorization and audit.
func WithRequestData(ctx context.Context, ip, confirm string) context.Context {
	return context.WithValue(ctx, requestKey{}, requestData{ip: ip, confirm: confirm})
}

// UserFrom returns the authenticated user associated with ctx.
func UserFrom(ctx context.Context) (users.User, bool) {
	p, ok := ctx.Value(principalKey{}).(Principal)
	return p.User, ok && p.Session.ID != ""
}

// SessionFrom returns the authenticated browser session.
func SessionFrom(ctx context.Context) (auth.Session, bool) {
	p, ok := ctx.Value(principalKey{}).(Principal)
	return p.Session, ok && p.Session.ID != ""
}

// WorkspaceFrom returns the workspace resolved during routing and the caller's role.
func WorkspaceFrom(ctx context.Context) (workspaces.Workspace, string, bool) {
	w, ok := ctx.Value(workspaceKey{}).(workspaceContext)
	return w.workspace, w.role, ok
}

// Authenticate resolves a browser session, leaving requests with invalid cookies anonymous.
func (s *Service) Authenticate(r *http.Request, secure bool) (*http.Request, Identity, error) {
	raw := auth.ReadCookie(r, secure)
	if raw == "" {
		return r, Identity{}, nil
	}
	session, user, err := s.auth.Resolve(r.Context(), raw)
	if errors.Is(err, db.ErrNotFound) {
		return r, Identity{}, nil
	}
	if err != nil {
		return r, Identity{}, err
	}
	ctx := context.WithValue(r.Context(), principalKey{}, Principal{User: user, Session: session})
	return r.WithContext(ctx), Identity{SignedIn: true, Admin: user.IsAdmin, TOTP: user.TOTP()}, nil
}

// ResolveWorkspace loads a workspace by immutable slug and resolves the caller's role.
func (s *Service) ResolveWorkspace(r *http.Request, slug string) (*http.Request, WorkspaceAccess, error) {
	ctx := r.Context()
	q := s.db.Reader()
	workspace, err := workspaces.BySlug(ctx, q, slug)
	if errors.Is(err, db.ErrNotFound) {
		return r, WorkspaceAccess{}, nil
	}
	if err != nil {
		return r, WorkspaceAccess{}, err
	}
	user, _ := UserFrom(ctx)
	ws, role, err := checkMembership(ctx, q, workspace, user.ID)
	if err != nil {
		return r, WorkspaceAccess{}, err
	}
	return r.WithContext(context.WithValue(ctx, workspaceKey{}, workspaceContext{workspace: workspace, role: role})), ws, nil
}

func checkMembership(ctx context.Context, q db.Querier, w workspaces.Workspace, userID string) (WorkspaceAccess, string, error) {
	ws := WorkspaceAccess{Found: true, Status: string(w.Status), TOTPRequired: w.TOTPRequired}
	member, err := workspaces.MemberByID(ctx, q, w.ID, userID)
	if errors.Is(err, db.ErrNotFound) {
		return ws, "", nil
	}
	ws.Member = err == nil
	ws.Owner = ws.Member && member.Role == workspaces.RoleOwner
	ws.Developer = ws.Owner || ws.Member && member.Role == workspaces.RoleDeveloper
	ws.Permissions = member.Effective()
	return ws, member.Role, err
}

// MachineAuth authenticates one machine credential kind.
type MachineAuth func(*http.Request) (Principal, func(), error)

// RegisterMachineAuth registers one credential kind before the hub starts.
func (s *Service) RegisterMachineAuth(kind string, fn MachineAuth) error {
	if s.frozen || kind == "" || fn == nil || s.machines[kind] != nil {
		return errors.New("invalid machine authenticator registration")
	}
	s.machines[kind] = fn
	return nil
}

// AuthenticateMachine invokes the authenticator declared by a machine route.
func (s *Service) AuthenticateMachine(r *http.Request, kind string) (*http.Request, func(), error) {
	fn := s.machines[kind]
	if fn == nil {
		return r, nil, unauthenticated()
	}
	principal, cleanup, err := fn(r)
	if err != nil {
		return r, cleanup, err
	}
	return r.WithContext(context.WithValue(r.Context(), principalKey{}, principal)), cleanup, nil
}

// MetricsAuth implements the metrics bearer policy.
func MetricsAuth(token string) MachineAuth {
	return func(r *http.Request) (Principal, func(), error) {
		if token == "" {
			return Principal{}, nil, notFound()
		}
		scheme, credential, ok := strings.Cut(r.Header.Get("Authorization"), " ")
		if !ok || !strings.EqualFold(scheme, "Bearer") || subtle.ConstantTimeCompare([]byte(credential), []byte(token)) != 1 {
			return Principal{}, nil, unauthenticated()
		}
		return Principal{Machine: "metrics"}, nil, nil
	}
}
