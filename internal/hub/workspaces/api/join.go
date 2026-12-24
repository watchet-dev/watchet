package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/account"
	"github.com/watchet-dev/watchet/internal/hub/auth"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/ratelimit"
	"github.com/watchet-dev/watchet/internal/hub/users"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

type tokenBody struct {
	Token string `json:"token"`
}

func (tokenBody) Validate() httpx.FieldErrors { return nil }

type joinBody struct {
	tokenBody
	Name     *string `json:"name"`
	Password *string `json:"password"`
	TZ       *string `json:"tz"`
	Lang     *string `json:"lang"`
	// WorkspaceName and WorkspaceSlug name the workspace a new-workspace invite creates.
	WorkspaceName *string `json:"workspace_name"`
	WorkspaceSlug *string `json:"workspace_slug"`
	signedIn      bool
}

func (b *joinBody) Validate() httpx.FieldErrors {
	f := make(httpx.FieldErrors)
	if b.signedIn {
		for name, value := range map[string]*string{"name": b.Name, "password": b.Password} {
			if value != nil {
				f[name] = httpx.FieldError{Code: "not_allowed", Message: "field is unavailable when signed in"}
			}
		}
	} else {
		f.Add("name", httpx.NameError(optional(b.Name, "")))
		f.Add("password", httpx.PasswordError(optional(b.Password, "")))
	}
	if b.Lang != nil {
		f.Add("lang", httpx.LanguageError(*b.Lang))
	}
	if b.TZ != nil {
		f.Add("tz", httpx.TimeZoneError(*b.TZ))
	}
	if b.WorkspaceName != nil {
		f.Add("workspace_name", httpx.NameError(*b.WorkspaceName))
	}
	if b.WorkspaceSlug != nil {
		f.Add("workspace_slug", httpx.SlugError(*b.WorkspaceSlug))
	}
	return f
}

func optional(value *string, fallback string) string {
	if value == nil {
		return fallback
	}
	return *value
}

type joinWorkspace struct {
	Name string `json:"name"`
	Slug string `json:"slug"`
}

type joinView struct {
	Kind      string         `json:"kind"`
	Workspace *joinWorkspace `json:"workspace"`
	Role      string         `json:"role"`
	// Permissions are the keys a workspace invite grants.
	Permissions []string `json:"permissions"`
	Email       string   `json:"email"`
	Inviter     struct {
		Name string `json:"name"`
	} `json:"inviter"`
	ExpiresMS int64 `json:"expires_ms"`
}

func invalidInvite() error { return fault(410, "invite_invalid", "invitation is no longer valid") }

func isInvalidInvite(err error) bool {
	var e *httpx.Error
	return errors.As(err, &e) && e.Code == "invite_invalid"
}

// resolveInvite returns an invite that can be accepted now, with what it grants.
func (a *Routes) resolveInvite(ctx context.Context, q db.Querier, hash [32]byte, now int64) (workspaces.Invite, joinView, error) {
	i, err := workspaces.InviteByHash(ctx, q, hash)
	if err != nil {
		return i, joinView{}, err
	}
	switch i.Kind {
	case workspaces.InviteWorkspace, workspaces.InviteNewWorkspace, workspaces.InviteOwnership:
	default:
		return i, joinView{}, invalidInvite()
	}
	if !i.Open(now) {
		return i, joinView{}, invalidInvite()
	}
	inviter, err := users.ByID(ctx, q, i.CreatedBy)
	if err != nil {
		return i, joinView{}, err
	}
	if inviter.Disabled {
		return i, joinView{}, invalidInvite()
	}
	view := joinView{Kind: i.Kind, Role: i.Role, Permissions: i.Permissions, Email: i.Email, ExpiresMS: i.ExpiresMS}
	view.Inviter.Name = inviter.Name
	if i.Kind == workspaces.InviteNewWorkspace {
		if !inviter.IsAdmin {
			return i, joinView{}, invalidInvite()
		}
		return i, view, nil
	}
	ws, err := workspaces.ByID(ctx, q, *i.WorkspaceID)
	if err != nil {
		return i, joinView{}, err
	}
	if ws.Status != workspaces.Active {
		return i, joinView{}, invalidInvite()
	}
	if i.Kind == workspaces.InviteOwnership {
		if !inviter.IsAdmin {
			return i, joinView{}, invalidInvite()
		}
	} else {
		// The inviter must still be a member who may invite and still hold every key the invite grants (S6-INV-2).
		m, err := workspaces.MemberByID(ctx, q, ws.ID, inviter.ID)
		if errors.Is(err, db.ErrNotFound) || err == nil && (!m.Can(workspaces.PermInvitesManage) || !grantable(m.Effective(), nil, i.Permissions)) {
			return i, joinView{}, invalidInvite()
		}
		if err != nil {
			return i, joinView{}, err
		}
	}
	view.Workspace = &joinWorkspace{ws.Name, ws.Slug}
	return i, view, nil
}

// enterJoin admits a request with an invite's token before its body is read (S0-AUTH-28).
func (a *Routes) enterJoin(w http.ResponseWriter, r *http.Request, limit *ratelimit.Limiter) (func(), error) {
	ip := httpx.ClientIP(r.Context())
	err := charge(limit, ratelimit.IPKey(ip))
	if key, ok := ratelimit.NetKey(ip); ok && err == nil {
		err = charge(a.joinNet, key)
	}
	if err == nil {
		leave, ok := a.joins.Enter(ip)
		if ok {
			return leave, nil
		}
		err = auth.RateLimited{RetryAfter: time.Second}
	}
	httpx.DropBody(w, a.Clock.Now())
	return nil, err
}

func (a *Routes) joinView(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	leave, err := a.enterJoin(w, r, a.viewLimit)
	if err != nil {
		return err
	}
	defer leave()
	body, err := httpx.Decode[tokenBody](r)
	if err != nil {
		return err
	}
	_, view, err := a.resolveInvite(ctx, a.DB.Reader(), auth.TokenHash(body.Token), a.Clock.Now().UnixMilli())
	if err != nil {
		return found(err)
	}
	return httpx.JSON(w, 200, view)
}

func (a *Routes) joinAccept(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	ip := httpx.ClientIP(ctx)
	leave, err := a.enterJoin(w, r, a.acceptLimit)
	if err != nil {
		return err
	}
	defer leave()
	_, signedIn := access.UserFrom(ctx)
	body := joinBody{signedIn: signedIn}
	if err := httpx.DecodeInto(r, &body); err != nil {
		return err
	}
	hash := auth.TokenHash(body.Token)
	var passwordHash string
	if !signedIn {
		if _, _, err := a.resolveInvite(ctx, a.DB.Reader(), hash, a.Clock.Now().UnixMilli()); err != nil {
			return found(err)
		}
		var err error
		passwordHash, err = a.Auth.HashPassword(ctx, optional(body.Password, ""))
		if err != nil {
			return err
		}
	}
	public, machine := a.Origins()
	var view account.Me
	var session auth.Session
	var token string
	err = a.DB.Write(ctx, func(tx *db.Tx) error {
		i, _, err := a.resolveInvite(ctx, tx, hash, tx.Now().UnixMilli())
		if signedIn && isInvalidInvite(err) {
			// A retry after a lost response finds its invite accepted by this account: answer as the first call
			// did, with no second workspace or membership (S6-INV-5).
			return a.replayAccept(ctx, tx, hash, &view, public, machine)
		}
		if err != nil {
			return err
		}
		user, err := a.joinUser(ctx, tx, i, body, passwordHash)
		if err != nil {
			return err
		}
		created, err := a.applyInvite(ctx, tx, i, user, body)
		if err != nil {
			return err
		}
		user, err = users.ByID(ctx, tx, user.ID)
		if err != nil {
			return err
		}
		if current, ok := access.SessionFrom(ctx); signedIn && ok {
			session = current // keep the caller's session; a second one would only linger until expiry
		} else if session, token, err = a.Auth.NewSession(ctx, tx, user.ID, ip, r.UserAgent()); err != nil {
			return err
		}
		view, err = account.ReadMe(ctx, tx, user, session, public, machine)
		if err != nil {
			return err
		}
		workspaceID := i.WorkspaceID
		if created != "" {
			workspaceID = &created
		}
		return access.Audit(ctx, tx, access.Entry{
			Actor: user.ID, Action: "invite.accept", WorkspaceID: workspaceID, TargetType: "invite", TargetID: i.ID,
			Meta: struct {
				inviteMeta
				CreatedBy  string `json:"created_by"`
				NewAccount bool   `json:"new_account"`
			}{inviteMeta{i.Kind, i.Email, i.Role, i.Permissions}, i.CreatedBy, !signedIn},
		})
	})
	if err != nil {
		return found(err)
	}
	status := http.StatusCreated
	if signedIn {
		status = http.StatusOK
	}
	if token != "" {
		auth.WriteCookie(w, strings.HasPrefix(public, "https://"), token, time.UnixMilli(session.ExpiresMS).Sub(a.Clock.Now()))
	}
	return httpx.JSON(w, status, view)
}

func (a *Routes) replayAccept(ctx context.Context, tx *db.Tx, hash [32]byte, view *account.Me, public, machine string) error {
	user, session, err := access.RequireSession(ctx, tx)
	if err != nil {
		return err
	}
	i, err := workspaces.InviteByHash(ctx, tx, hash)
	if err != nil {
		return err
	}
	if i.AcceptedBy == nil || *i.AcceptedBy != user.ID {
		return invalidInvite()
	}
	*view, err = account.ReadMe(ctx, tx, user, session, public, machine)
	return err
}

func (a *Routes) joinUser(ctx context.Context, tx *db.Tx, i workspaces.Invite, b joinBody, passwordHash string) (users.User, error) {
	if b.signedIn {
		u, _, err := access.RequireSession(ctx, tx)
		if err != nil {
			return u, err
		}
		if u.Email != i.Email {
			return u, fault(403, "invite_email_mismatch", "invitation email differs from the account")
		}
		return u, nil
	}
	if _, err := users.ByEmail(ctx, tx, i.Email); !errors.Is(err, db.ErrNotFound) {
		if err == nil {
			return users.User{}, fault(409, "account_exists", "sign in to accept the invitation")
		}
		return users.User{}, err
	}
	u := users.NewUser{
		ID: db.NewID(a.Clock), Email: i.Email, Name: strings.TrimSpace(optional(b.Name, "")), PasswordHash: passwordHash,
		Lang: optional(b.Lang, "en"), TZ: optional(b.TZ, "UTC"),
	}
	return users.User{NewUser: u}, users.Create(ctx, tx, u)
}

// applyInvite grants what the invite carries. No branch writes users.is_admin (S6-INV-6). It returns the ID of
// the workspace a new-workspace invite created.
func (a *Routes) applyInvite(ctx context.Context, tx *db.Tx, i workspaces.Invite, u users.User, b joinBody) (string, error) {
	switch i.Kind {
	case workspaces.InviteNewWorkspace:
		return a.acceptNewWorkspace(ctx, tx, i, u, b)
	case workspaces.InviteOwnership:
		return "", a.acceptOwnership(ctx, tx, i, u)
	}
	ws := *i.WorkspaceID
	if _, err := workspaces.MemberByID(ctx, tx, ws, u.ID); !errors.Is(err, db.ErrNotFound) {
		if err == nil {
			return "", fault(409, "already_member", "account is already a member")
		}
		return "", err
	}
	if err := workspaces.AddMemberWith(ctx, tx, ws, u.ID, i.Role, i.Permissions); err != nil {
		return "", err
	}
	if err := workspaces.AcceptInvite(ctx, tx, i.WorkspaceID, i.ID, u.ID, nil); err != nil {
		return "", err
	}
	return "", a.Workspaces.RunMemberChange(ctx, tx, workspaces.MemberEvent{
		Kind: "invite_accept", WorkspaceID: ws, UserID: u.ID, ActorID: u.ID, Role: i.Role, Permissions: i.Permissions,
	})
}

// acceptNewWorkspace creates the workspace through the shared create path and makes the invitee its owner
// (S6-INV-3). A taken slug fails the whole accept, so nothing is created.
func (a *Routes) acceptNewWorkspace(ctx context.Context, tx *db.Tx, i workspaces.Invite, u users.User, b joinBody) (string, error) {
	if b.WorkspaceName == nil {
		return "", &httpx.Error{
			Status: 400, Code: "validation", Message: "invalid request",
			Fields: httpx.FieldErrors{"workspace_name": {Code: "required", Message: "workspace name is required"}},
		}
	}
	id := db.NewID(a.Clock)
	meta, err := a.createWorkspace(ctx, tx, id, createBody{nameBody{*b.WorkspaceName}, b.WorkspaceSlug}, u.ID)
	var taken *httpx.Error
	if errors.As(err, &taken) && taken.Code == "slug_taken" {
		taken.Fields = httpx.FieldErrors{"workspace_slug": {Code: "taken", Message: "workspace slug is taken"}}
	}
	if err != nil {
		return "", err
	}
	if err := access.Audit(ctx, tx, access.Entry{
		Actor: u.ID, Action: "workspace.create", WorkspaceID: &id, TargetType: "workspace", TargetID: id, Meta: meta,
	}); err != nil {
		return "", err
	}
	if err := workspaces.AcceptInvite(ctx, tx, nil, i.ID, u.ID, &id); err != nil {
		return "", err
	}
	return id, nil
}

// acceptOwnership makes the invitee the owner; the previous owner stays as a developer with every key. The
// create-time conditions are checked again, and the members get the mandatory notice (S6-ADM-4).
func (a *Routes) acceptOwnership(ctx context.Context, tx *db.Tx, i workspaces.Invite, u users.User) error {
	ws := *i.WorkspaceID
	if err := checkOwnershipInvite(ctx, tx, ws, u.Email); err != nil {
		return err
	}
	if _, err := workspaces.MemberByID(ctx, tx, ws, u.ID); errors.Is(err, db.ErrNotFound) {
		if err := workspaces.AddMember(ctx, tx, ws, u.ID, workspaces.RoleObserver); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	if _, err := workspaces.TransferOwner(ctx, tx, ws, u.ID); err != nil {
		return err
	}
	if err := workspaces.AcceptInvite(ctx, tx, i.WorkspaceID, i.ID, u.ID, nil); err != nil {
		return err
	}
	return a.Workspaces.RunMemberChange(ctx, tx, workspaces.MemberEvent{
		Kind: "ownership_accept", WorkspaceID: ws, UserID: u.ID, ActorID: i.CreatedBy, Role: workspaces.RoleOwner, Email: i.Email,
	})
}
