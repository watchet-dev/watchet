// Package api serves the workspace group routes (Stage 17).
package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/groups"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

const manageAction = "group.manage"

// manage guards creating, renaming and deleting groups (S17-GRP-2).
var manage = access.Permitted(workspaces.PermGroupsManage)

// Routes holds the services of the group routes.
type Routes struct {
	DB     *db.DB
	Access *access.Service
	Groups *groups.Service
}

// Register installs the group actions and routes.
func (a Routes) Register(r *httpx.Router) error {
	for _, action := range []access.Action{
		{Name: "group.list", Policy: access.Member, Workspace: true},
		{Name: manageAction, Policy: manage, Workspace: true, Write: true},
	} {
		if err := a.Access.RegisterAction(action); err != nil {
			return err
		}
	}
	ws := r.Workspace("/api/watchet/w/{ws}")
	ws.Handle("GET /groups", access.Member, a.list,
		httpx.Open("List groups"))
	ws.Handle("POST /groups", manage, a.create,
		httpx.Open("Create a group"))
	ws.Handle("PATCH /groups/{id}", manage, a.rename,
		httpx.Open("Rename a group"))
	ws.Handle("DELETE /groups/{id}", manage, a.remove,
		httpx.Open("Delete a group; its objects stay"))
	return nil
}

type nameBody struct {
	Name string `json:"name"`
}

func (nameBody) Validate() httpx.FieldErrors { return nil }

func (a Routes) list(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	ws, _, _ := access.WorkspaceFrom(ctx)
	items, err := a.Groups.List(ctx, a.DB.Reader(), ws.ID)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, struct {
		Items []groups.Group `json:"items"`
	}{items})
}

func (a Routes) create(w http.ResponseWriter, r *http.Request) error {
	body, err := httpx.Decode[nameBody](r)
	if err != nil {
		return err
	}
	return a.write(w, r, http.StatusCreated, func(ctx context.Context, tx *db.Tx, ws, actor string) (groups.Group, error) {
		return a.Groups.Create(ctx, tx, ws, actor, body.Name)
	})
}

func (a Routes) rename(w http.ResponseWriter, r *http.Request) error {
	body, err := httpx.Decode[nameBody](r)
	if err != nil {
		return err
	}
	return a.write(w, r, http.StatusOK, func(ctx context.Context, tx *db.Tx, ws, actor string) (groups.Group, error) {
		return a.Groups.Rename(ctx, tx, ws, actor, r.PathValue("id"), body.Name)
	})
}

func (a Routes) remove(w http.ResponseWriter, r *http.Request) error {
	return a.write(w, r, http.StatusNoContent, func(ctx context.Context, tx *db.Tx, ws, actor string) (groups.Group, error) {
		return groups.Group{}, a.Groups.Delete(ctx, tx, ws, actor, r.PathValue("id"))
	})
}

func (a Routes) write(w http.ResponseWriter, r *http.Request, status int,
	fn func(context.Context, *db.Tx, string, string) (groups.Group, error),
) error {
	ctx := r.Context()
	ws, _, _ := access.WorkspaceFrom(ctx)
	user, _ := access.UserFrom(ctx)
	var out groups.Group
	err := a.DB.Write(ctx, func(tx *db.Tx) error {
		if err := a.Access.Require(ctx, tx, manageAction, ws.ID); err != nil {
			return err
		}
		var err error
		out, err = fn(ctx, tx, ws.ID, user.ID)
		return err
	})
	if errors.Is(err, db.ErrNotFound) {
		return &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "not found"}
	}
	if err != nil {
		return err
	}
	if status == http.StatusNoContent {
		w.WriteHeader(status)
		return nil
	}
	return httpx.JSON(w, status, out)
}
