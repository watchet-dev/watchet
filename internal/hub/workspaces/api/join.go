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
	signedIn bool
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
	Email     string         `json:"email"`
	Inviter   struct {
		Name string `json:"name"`
	} `json:"inviter"`
	ExpiresMS int64 `json:"expires_ms"`
}

func invalidInvite() error { return fault(410, "invite_invalid", "invitation is no longer valid") }

func (a *Routes) resolveInvite(ctx context.Context, q db.Querier, hash [32]byte, now int64) (workspaces.Invite, joinView, error) {
	id, scope, err := workspaces.InviteScopeByHash(ctx, q, hash)
	if err != nil {
		return workspaces.Invite{}, joinView{}, err
	}
	i, err := scopedInvite(ctx, q, scope, id)
	if err != nil {
		return i, joinView{}, err
	}
	if i.ExpiresMS <= now || i.AcceptedMS != nil || i.RevokedMS != nil {
		return i, joinView{}, invalidInvite()
	}
	inviter, err := users.ByID(ctx, q, i.CreatedBy)
	if err != nil {
		return i, joinView{}, err
	}
	if inviter.Disabled {
		return i, joinView{}, invalidInvite()
	}
	view := joinView{Kind: "admin", Role: i.Role, Email: i.Email, ExpiresMS: i.ExpiresMS}
	view.Inviter.Name = inviter.Name
	if scope == nil {
		if !inviter.IsAdmin {
			return i, joinView{}, invalidInvite()
		}
		return i, view, nil
	}
	ws, err := workspaces.ByID(ctx, q, *scope)
	if err != nil {
		return i, joinView{}, err
	}
	if ws.Status != workspaces.Active {
		return i, joinView{}, invalidInvite()
	}
	if !inviter.IsAdmin {
		m, err := workspaces.MemberByID(ctx, q, ws.ID, inviter.ID)
		if errors.Is(err, db.ErrNotFound) || err == nil && m.Role != "developer" {
			return i, joinView{}, invalidInvite()
		}
		if err != nil {
			return i, joinView{}, err
		}
	}
	view.Kind = "workspace"
	view.Workspace = &joinWorkspace{ws.Name, ws.Slug}
	return i, view, nil
}

func (a *Routes) joinView(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	if err := charge(a.viewLimit, ratelimit.IPKey(httpx.ClientIP(ctx))); err != nil {
		return err
	}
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
	if err := charge(a.acceptLimit, ratelimit.IPKey(ip)); err != nil {
		return err
	}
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
	err := a.DB.Write(ctx, func(tx *db.Tx) error {
		i, _, err := a.resolveInvite(ctx, tx, hash, tx.Now().UnixMilli())
		if err != nil {
			return err
		}
		user, err := a.joinUser(ctx, tx, i, body, passwordHash)
		if err != nil {
			return err
		}
		if err := a.applyInvite(ctx, tx, i, user); err != nil {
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
		return access.Audit(ctx, tx, access.Entry{
			Actor: user.ID, Action: "invite.accept", WorkspaceID: i.WorkspaceID, TargetType: "invite", TargetID: i.ID,
			Meta: struct {
				inviteMeta
				CreatedBy  string `json:"created_by"`
				NewAccount bool   `json:"new_account"`
			}{inviteMeta{i.Email, i.Role}, i.CreatedBy, !signedIn},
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

func (a *Routes) applyInvite(ctx context.Context, tx *db.Tx, i workspaces.Invite, u users.User) error {
	if i.WorkspaceID == nil {
		if u.IsAdmin {
			return fault(409, "already_member", "account is already an administrator")
		}
		if err := users.SetAdmin(ctx, tx, u.ID, true); err != nil {
			return err
		}
		return workspaces.AcceptHubInvite(ctx, tx, i.ID, u.ID)
	}
	ws := *i.WorkspaceID
	if _, err := workspaces.MemberByID(ctx, tx, ws, u.ID); !errors.Is(err, db.ErrNotFound) {
		if err == nil {
			return fault(409, "already_member", "account is already a member")
		}
		return err
	}
	if err := workspaces.AddMember(ctx, tx, ws, u.ID, i.Role); err != nil {
		return err
	}
	if err := workspaces.AcceptInvite(ctx, tx, ws, i.ID, u.ID); err != nil {
		return err
	}
	return a.Workspaces.RunMemberChange(ctx, tx, workspaces.MemberEvent{Kind: "invite_accept", WorkspaceID: ws, UserID: u.ID, ActorID: u.ID, Role: i.Role})
}
