// Package api serves hub user administration.
package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/auth"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/users"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

// Routes serves the user administration API.
type Routes struct {
	DB         *db.DB
	Access     *access.Service
	Auth       *auth.Service
	Workspaces *workspaces.Service
}

// Register mounts the user administration endpoints.
func (a Routes) Register(r *httpx.Router) {
	r.Handle("GET /api/watchet/users", access.Admin, a.list)
	r.Handle("PATCH /api/watchet/users/{id}", access.Admin, a.patch)
}

func (a Routes) list(w http.ResponseWriter, r *http.Request) error {
	page, err := httpx.ParsePage(r)
	if err != nil {
		return err
	}
	var email string
	if page.HasCursor() {
		if err := page.DecodeCursor(&email); err != nil {
			return err
		}
	}
	rows, err := users.AdminList(r.Context(), a.DB.Reader(), email, page.Limit+1)
	if err != nil {
		return err
	}
	return httpx.WritePage(w, page, rows, func(u users.AdminUser) []any { return []any{u.Email} })
}

type patchBody struct {
	Disabled *bool `json:"disabled"`
	IsAdmin  *bool `json:"is_admin"`
}

func (patchBody) Validate() httpx.FieldErrors { return nil }

func (a Routes) patch(w http.ResponseWriter, r *http.Request) error {
	body, err := httpx.Decode[patchBody](r)
	if err != nil {
		return err
	}
	if (body.Disabled == nil) == (body.IsAdmin == nil) {
		return &httpx.Error{Status: 400, Code: "bad_request", Message: "expected exactly one of disabled or is_admin"}
	}
	action := "user.admin"
	if body.Disabled != nil {
		action = "user.status"
	}
	id := r.PathValue("id")
	ctx := r.Context()
	var result users.AdminUser
	err = a.DB.Write(ctx, func(tx *db.Tx) error {
		if err := a.Access.Require(ctx, tx, action, ""); err != nil {
			return err
		}
		if err := a.Access.RequireConfirm(ctx, tx, action, id); err != nil {
			return err
		}
		user, _ := access.UserFrom(ctx)
		if user.ID == id {
			return &httpx.Error{Status: 403, Code: "self_action", Message: "cannot change your own account status or role"}
		}
		target, err := users.ByID(ctx, tx, id)
		if err != nil {
			return err
		}
		if target.IsAdmin && !target.Disabled && (body.IsAdmin != nil && !*body.IsAdmin || body.Disabled != nil && *body.Disabled) {
			n, err := users.CountEnabledAdmins(ctx, tx)
			if err != nil {
				return err
			}
			if n <= 1 {
				return &httpx.Error{Status: 409, Code: "last_admin", Message: "hub needs an enabled administrator"}
			}
		}
		entry, err := a.change(ctx, tx, id, body)
		if err != nil {
			return err
		}
		result, err = users.AdminByID(ctx, tx, id)
		if err != nil {
			return err
		}
		return access.Audit(ctx, tx, entry)
	})
	if errors.Is(err, db.ErrNotFound) {
		return &httpx.Error{Status: 404, Code: "not_found", Message: "not found"}
	}
	if err != nil {
		return err
	}
	return httpx.JSON(w, 200, result)
}

func (a Routes) change(ctx context.Context, tx *db.Tx, id string, b patchBody) (access.Entry, error) {
	entry := access.Entry{TargetType: "user", TargetID: id}
	if b.IsAdmin != nil {
		entry.Action = "user.admin_revoke"
		if *b.IsAdmin {
			entry.Action = "user.admin_grant"
		}
		return entry, users.SetAdmin(ctx, tx, id, *b.IsAdmin)
	}
	if err := users.SetDisabled(ctx, tx, id, *b.Disabled); err != nil {
		return entry, err
	}
	if !*b.Disabled {
		entry.Action = "user.enable"
		return entry, nil
	}
	entry.Action = "user.disable"
	// Disabling an owner raises the mandatory notice in each workspace they own (D-10).
	owned, err := workspaces.OwnedWorkspaces(ctx, tx, id)
	if err != nil {
		return entry, err
	}
	admin, _ := access.UserFrom(ctx)
	for _, ws := range owned {
		if err := a.Workspaces.RunMemberChange(ctx, tx, workspaces.MemberEvent{
			Kind: "owner_disabled", WorkspaceID: ws, UserID: id, ActorID: admin.ID, Role: workspaces.RoleOwner,
		}); err != nil {
			return entry, err
		}
	}
	n, err := a.Auth.RevokeAll(ctx, tx, id, "")
	entry.Meta = struct {
		SessionsRevoked int64 `json:"sessions_revoked"`
	}{n}
	return entry, err
}
