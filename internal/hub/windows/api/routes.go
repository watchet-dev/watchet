// Package api serves the maintenance window routes (Stage 20).
package api

import (
	"context"
	"errors"
	"math"
	"net/http"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/windows"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

const manageAction = "maintenance.manage"

// manage guards every change of a window or a run (S20-API-2).
var manage = access.Permitted(workspaces.PermMaintenanceManage)

// Routes holds the services of the maintenance routes.
type Routes struct {
	DB      *db.DB
	Access  *access.Service
	Windows *windows.Service
}

// Register installs the maintenance actions and routes.
func (a Routes) Register(r *httpx.Router) error {
	for _, action := range []access.Action{
		{Name: "maintenance.list", Policy: access.Member, Workspace: true},
		{Name: manageAction, Policy: manage, Workspace: true, Write: true},
	} {
		if err := a.Access.RegisterAction(action); err != nil {
			return err
		}
	}
	ws := r.Workspace("/api/watchet/w/{ws}")
	ws.Handle("GET /maintenance", access.Member, a.list,
		httpx.Open("List maintenance windows ahead and running"))
	ws.Handle("GET /maintenance/history", access.Member, a.history,
		httpx.Open("List past maintenance, newest first", "limit", "cursor"))
	ws.Handle("POST /maintenance", manage, a.create,
		httpx.Open("Plan a maintenance window"))
	ws.Handle("POST /maintenance/start", manage, a.start,
		httpx.Open("Start maintenance now for a number of minutes"))
	ws.Handle("PATCH /maintenance/{id}", manage, a.update,
		httpx.Open("Change a maintenance window"))
	ws.Handle("DELETE /maintenance/{id}", manage, a.remove,
		httpx.Open("Delete a maintenance window"))
	ws.Handle("POST /maintenance/runs/{id}/end", manage, a.end,
		httpx.Open("End running maintenance now"))
	return nil
}

func (a Routes) list(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	ws, _, _ := access.WorkspaceFrom(ctx)
	view, err := a.Windows.List(ctx, a.DB.Reader(), ws.ID)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, view)
}

func (a Routes) history(w http.ResponseWriter, r *http.Request) error {
	page, err := httpx.ParsePage(r)
	if err != nil {
		return err
	}
	beforeMS, beforeID := int64(math.MaxInt64), ""
	if page.HasCursor() {
		if err := page.DecodeCursor(&beforeMS, &beforeID); err != nil {
			return err
		}
	}
	ctx := r.Context()
	ws, _, _ := access.WorkspaceFrom(ctx)
	items, err := a.Windows.History(ctx, a.DB.Reader(), ws.ID, beforeMS, beforeID, page.Limit+1)
	if err != nil {
		return err
	}
	return httpx.WritePage(w, page, items, func(run windows.Run) []any { return []any{run.EndMS, run.ID} })
}

func (a Routes) create(w http.ResponseWriter, r *http.Request) error {
	in, err := httpx.Decode[windows.Input](r)
	if err != nil {
		return err
	}
	return a.window(w, r, http.StatusCreated, func(ctx context.Context, tx *db.Tx, ws, actor string) (string, error) {
		return a.Windows.Create(ctx, tx, ws, actor, in)
	})
}

func (a Routes) start(w http.ResponseWriter, r *http.Request) error {
	in, err := httpx.Decode[windows.StartInput](r)
	if err != nil {
		return err
	}
	return a.window(w, r, http.StatusCreated, func(ctx context.Context, tx *db.Tx, ws, actor string) (string, error) {
		return a.Windows.Start(ctx, tx, ws, actor, in)
	})
}

func (a Routes) update(w http.ResponseWriter, r *http.Request) error {
	in, err := httpx.Decode[windows.Input](r)
	if err != nil {
		return err
	}
	id := r.PathValue("id")
	return a.window(w, r, http.StatusOK, func(ctx context.Context, tx *db.Tx, ws, actor string) (string, error) {
		return id, a.Windows.Update(ctx, tx, ws, actor, id, in)
	})
}

// window runs a change and answers with the window it left.
func (a Routes) window(w http.ResponseWriter, r *http.Request, status int,
	fn func(ctx context.Context, tx *db.Tx, ws, actor string) (string, error),
) error {
	var out windows.Window
	err := a.write(r, func(ctx context.Context, tx *db.Tx, ws, actor string) error {
		id, err := fn(ctx, tx, ws, actor)
		if err != nil {
			return err
		}
		out, err = a.Windows.Get(ctx, tx, ws, id)
		return err
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, status, out)
}

func (a Routes) remove(w http.ResponseWriter, r *http.Request) error {
	err := a.write(r, func(ctx context.Context, tx *db.Tx, ws, actor string) error {
		return a.Windows.Delete(ctx, tx, ws, actor, r.PathValue("id"))
	})
	if err == nil {
		w.WriteHeader(http.StatusNoContent)
	}
	return err
}

func (a Routes) end(w http.ResponseWriter, r *http.Request) error {
	var out windows.Run
	err := a.write(r, func(ctx context.Context, tx *db.Tx, ws, actor string) error {
		id := r.PathValue("id")
		if err := a.Windows.End(ctx, tx, ws, actor, id); err != nil {
			return err
		}
		var err error
		out, err = a.Windows.Run(ctx, tx, ws, id)
		return err
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, out)
}

func (a Routes) write(r *http.Request, fn func(ctx context.Context, tx *db.Tx, ws, actor string) error) error {
	ctx := r.Context()
	ws, _, _ := access.WorkspaceFrom(ctx)
	user, _ := access.UserFrom(ctx)
	err := a.DB.Write(ctx, func(tx *db.Tx) error {
		if err := a.Access.Require(ctx, tx, manageAction, ws.ID); err != nil {
			return err
		}
		return fn(ctx, tx, ws.ID, user.ID)
	})
	if errors.Is(err, db.ErrNotFound) {
		return &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "not found"}
	}
	return err
}
