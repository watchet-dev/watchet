package api

import (
	"context"
	"errors"
	"math"
	"net/http"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/auth"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/ratelimit"
	"github.com/watchet-dev/watchet/internal/hub/users"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

type hubInviteBody struct {
	Email string `json:"email"`
}

func (b hubInviteBody) Validate() httpx.FieldErrors {
	if _, ok := auth.NormalizeEmail(b.Email); !ok {
		return httpx.FieldErrors{"email": {Code: "invalid", Message: "expected an email address"}}
	}
	return nil
}

type inviteBody struct {
	hubInviteBody
	roleBody
}

func (b inviteBody) Validate() httpx.FieldErrors {
	f := b.roleBody.Validate()
	for name, item := range b.hubInviteBody.Validate() {
		if f == nil {
			f = make(httpx.FieldErrors)
		}
		f[name] = item
	}
	return f
}

type inviteMeta struct {
	Email string `json:"email"`
	Role  string `json:"role"`
}

type inviteContext struct {
	id           *string
	target       string
	actionPrefix string
}

func inviteScope(ctx context.Context) inviteContext {
	ws, _, ok := access.WorkspaceFrom(ctx)
	if ok {
		return inviteContext{&ws.ID, ws.ID, "invite."}
	}
	return inviteContext{nil, "hub", "hub_invite."}
}

func scopedInvite(ctx context.Context, q db.Querier, scope *string, id string) (workspaces.Invite, error) {
	if scope == nil {
		return workspaces.HubInviteByID(ctx, q, id)
	}
	return workspaces.InviteByID(ctx, q, *scope, id)
}

func revoke(ctx context.Context, tx *db.Tx, scope *string, id string) error {
	if scope == nil {
		return workspaces.RevokeHubInvite(ctx, tx, id)
	}
	return workspaces.RevokeInvite(ctx, tx, *scope, id)
}

func charge(l *ratelimit.Limiter, key string) error {
	if ok, wait := l.Allow(key); !ok {
		return auth.RateLimited{RetryAfter: wait}
	}
	return nil
}

func (a *Routes) createInvite(w http.ResponseWriter, r *http.Request) error {
	b, err := httpx.Decode[inviteBody](r)
	if err != nil {
		return err
	}
	return a.issueInvite(w, r, b.Email, b.Role)
}

func (a *Routes) createHubInvite(w http.ResponseWriter, r *http.Request) error {
	b, err := httpx.Decode[hubInviteBody](r)
	if err != nil {
		return err
	}
	return a.issueInvite(w, r, b.Email, "admin")
}

func (a *Routes) issueInvite(w http.ResponseWriter, r *http.Request, email, role string) error {
	ctx := r.Context()
	scope := inviteScope(ctx)
	user, _ := access.UserFrom(ctx)
	if err := charge(a.inviteLimit, user.ID); err != nil {
		return err
	}
	email, _ = auth.NormalizeEmail(email)
	token, hash := auth.NewToken("wti_")
	id := db.NewID(a.Clock)
	var item workspaces.InviteItem
	err := a.DB.Write(ctx, func(tx *db.Tx) error {
		if err := a.Access.Require(ctx, tx, scope.actionPrefix+"create", scope.target); err != nil {
			return err
		}
		if err := a.Access.RequireConfirm(ctx, tx, scope.actionPrefix+"create", scope.target); err != nil {
			return err
		}
		if scope.id != nil {
			if err := checkInviteMember(ctx, tx, *scope.id, email); err != nil {
				return err
			}
		}
		existing, expires, err := workspaces.OpenInvite(ctx, tx, scope.id, email)
		switch {
		case err == nil:
			if expires > tx.Now().UnixMilli() {
				return fault(409, "invite_exists", "an open invitation already exists")
			}
			if err := revoke(ctx, tx, scope.id, existing); err != nil {
				return err
			}
		case !errors.Is(err, db.ErrNotFound):
			return err
		}
		current, err := users.ByID(ctx, tx, user.ID)
		if err != nil {
			return err
		}
		if err := workspaces.CreateInvite(ctx, tx, workspaces.NewInvite{ID: id, Email: email, Role: role, CreatedBy: user.ID, WorkspaceID: scope.id, TokenHash: hash}); err != nil {
			return err
		}
		i, err := scopedInvite(ctx, tx, scope.id, id)
		if err != nil {
			return err
		}
		item = workspaces.InviteItem{ID: id, Email: email, Role: role, CreatedMS: i.CreatedMS, ExpiresMS: i.ExpiresMS, CreatedBy: workspaces.Inviter{ID: user.ID, Name: current.Name}}
		return access.Audit(ctx, tx, access.Entry{Action: "invite.create", WorkspaceID: scope.id, TargetType: "invite", TargetID: id, Meta: inviteMeta{email, role}})
	})
	if err != nil {
		return found(err)
	}
	public, _ := a.Origins()
	return httpx.JSON(w, 201, struct {
		Invite  workspaces.InviteItem `json:"invite"`
		Link    string                `json:"link"`
		Expires int64                 `json:"expires_ms"`
	}{item, public + "/invite#" + token, item.ExpiresMS})
}

func checkInviteMember(ctx context.Context, q db.Querier, workspaceID, email string) error {
	user, err := users.ByEmail(ctx, q, email)
	if errors.Is(err, db.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = workspaces.MemberByID(ctx, q, workspaceID, user.ID)
	if err == nil {
		return fault(409, "already_member", "account is already a member")
	}
	if errors.Is(err, db.ErrNotFound) {
		return nil
	}
	return err
}

func (a *Routes) listInvites(w http.ResponseWriter, r *http.Request) error {
	page, err := httpx.ParsePage(r)
	if err != nil {
		return err
	}
	before := int64(math.MaxInt64)
	var id string
	if page.HasCursor() {
		if err := page.DecodeCursor(&before, &id); err != nil {
			return err
		}
	}
	ctx := r.Context()
	rows, err := workspaces.ListInvites(ctx, a.DB.Reader(), inviteScope(ctx).id, a.Clock.Now().UnixMilli(), before, id, page.Limit+1)
	if err != nil {
		return err
	}
	return httpx.WritePage(w, page, rows, func(i workspaces.InviteItem) []any { return []any{i.CreatedMS, i.ID} })
}

func (a *Routes) revokeInvite(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	scope := inviteScope(ctx)
	id := r.PathValue("id")
	err := a.DB.Write(ctx, func(tx *db.Tx) error {
		if err := a.Access.Require(ctx, tx, scope.actionPrefix+"revoke", scope.target); err != nil {
			return err
		}
		i, err := scopedInvite(ctx, tx, scope.id, id)
		if err != nil {
			return err
		}
		if err := revoke(ctx, tx, scope.id, id); err != nil {
			return err
		}
		return access.Audit(ctx, tx, access.Entry{Action: "invite.revoke", WorkspaceID: scope.id, TargetType: "invite", TargetID: id, Meta: inviteMeta{i.Email, i.Role}})
	})
	if err != nil {
		return found(err)
	}
	w.WriteHeader(204)
	return nil
}
