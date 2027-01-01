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

// Identity is the caller state needed for policy evaluation. TOTP is whether the caller has two-factor sign-in on,
// NoDelete whether it is an API token without the switch for deletions.
type Identity struct{ SignedIn, Admin, TOTP, NoDelete bool }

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
		allowed = slices.Contains(ws.Permissions, policy.permission)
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

// Principal holds one authenticated identity: a browser session, an API token of its user, or a machine.
type Principal struct {
	User    users.User
	Session auth.Session
	Token   *auth.APIToken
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
	workspace   workspaces.Workspace
	role        string
	permissions []string
}

type requestData struct {
	ip, confirm string
}

// WithRequestData supplies validated HTTP request metadata for authorization and audit.
func WithRequestData(ctx context.Context, ip, confirm string) context.Context {
	return context.WithValue(ctx, requestKey{}, requestData{ip: ip, confirm: confirm})
}

// UserFrom returns the authenticated user associated with ctx, signed in or acting through an API token.
func UserFrom(ctx context.Context) (users.User, bool) {
	p, ok := ctx.Value(principalKey{}).(Principal)
	return p.User, ok && (p.Session.ID != "" || p.Token != nil)
}

// TokenFrom returns the API token of a request, nil for the interface.
func TokenFrom(ctx context.Context) *auth.APIToken {
	p, _ := ctx.Value(principalKey{}).(Principal)
	return p.Token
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

// Allowed reports whether the caller holds a permission key in the workspace of the route: through the membership and,
// for an API token, through the token too.
func Allowed(ctx context.Context, key string) bool {
	w, _ := ctx.Value(workspaceKey{}).(workspaceContext)
	return slices.Contains(w.permissions, key)
}

// MayDelete refuses an API token without the switch for deletions (S26-ACC-5). The router refuses
// every DELETE by Identity.NoDelete; a handler whose request may delete by another method asks here.
func MayDelete(ctx context.Context) error {
	if t := TokenFrom(ctx); t != nil && !t.CanDelete {
		return ErrNoDelete
	}
	return nil
}

// ErrNoDelete answers a deletion by an API token without the switch for them (S26-ACC-5).
var ErrNoDelete error = &Fault{Status: 403, Code: "token_delete", Message: "this API token may not delete"}

// AuthenticateToken resolves the API token of a request (S26-ACC-1). A token never carries the rights of a hub admin.
func (s *Service) AuthenticateToken(r *http.Request, secret string) (*http.Request, Identity, error) {
	token, user, err := s.auth.ResolveAPIToken(r.Context(), secret)
	if errors.Is(err, db.ErrNotFound) {
		return r, Identity{}, unauthenticated()
	}
	if err != nil {
		return r, Identity{}, err
	}
	ctx := context.WithValue(r.Context(), principalKey{}, Principal{User: user, Token: &token})
	return r.WithContext(ctx), Identity{SignedIn: true, TOTP: user.TOTP(), NoDelete: !token.CanDelete}, nil
}

// narrow leaves a membership what the API token of the request allows. What the interface gives to every developer
// without a permission key, acknowledging an incident, asks a token for alerts.manage (S26-ACC-4).
func (ws WorkspaceAccess) narrow(token *auth.APIToken, workspaceID string) WorkspaceAccess {
	if token == nil {
		return ws
	}
	if token.WorkspaceID != workspaceID || !ws.Member {
		return WorkspaceAccess{}
	}
	ws.Owner = false
	ws.Developer = ws.Developer && token.Allows(workspaces.PermAlertsManage)
	ws.Permissions = slices.DeleteFunc(slices.Clone(ws.Permissions), func(key string) bool { return !token.Allows(key) })
	return ws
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
	ws = ws.narrow(TokenFrom(ctx), workspace.ID)
	return r.WithContext(context.WithValue(ctx, workspaceKey{}, workspaceContext{
		workspace: workspace, role: role, permissions: ws.Permissions,
	})), ws, nil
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
