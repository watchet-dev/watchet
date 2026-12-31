// Package api serves the workspace heartbeat routes (Stage 10).
package api

import (
	"context"
	"errors"
	"math"
	"net/http"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/groups"
	"github.com/watchet-dev/watchet/internal/hub/heartbeats"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/quota"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

const (
	manageAction     = "heartbeat.manage"
	regenerateAction = "heartbeat.regenerate"
)

var manage = access.Permitted(workspaces.PermHeartbeatsManage)

// Routes holds the services of the heartbeat routes.
type Routes struct {
	DB         *db.DB
	Access     *access.Service
	Heartbeats *heartbeats.Service
	Quota      *quota.Service
	Clock      clock.Clock
}

// Register installs the heartbeat actions and routes (S10-API-1, S10-API-2).
func (a Routes) Register(r *httpx.Router) error {
	for _, action := range []access.Action{
		{Name: "heartbeat.list", Policy: access.Member, Workspace: true},
		{Name: manageAction, Policy: manage, Workspace: true, Write: true},
		{Name: regenerateAction, Policy: manage, Workspace: true, Write: true, Confirm: true},
	} {
		if err := a.Access.RegisterAction(action); err != nil {
			return err
		}
	}
	ws := r.Workspace("/api/watchet/w/{ws}")
	ws.Handle("GET /heartbeats", access.Member, a.list,
		httpx.Open("List heartbeat monitors", "limit", "cursor"))
	ws.Handle("POST /heartbeats", manage, a.create,
		httpx.Open("Create a heartbeat monitor"), httpx.Takes(append(heartbeats.BodyFields(), "rid")...))
	ws.Handle("POST /heartbeats/bulk", manage, a.bulk,
		httpx.Open("Move, pause, resume, mute, unmute or delete up to 100 heartbeat monitors"))
	ws.Handle("GET /heartbeats/{id}", access.Member, a.get,
		httpx.Open("Read a heartbeat monitor"))
	ws.Handle("PATCH /heartbeats/{id}", manage, a.patch,
		httpx.Open("Change a heartbeat monitor, or mute it with muted_until_ms"), httpx.Takes(heartbeats.BodyFields()...))
	ws.Handle("DELETE /heartbeats/{id}", manage, a.remove,
		httpx.Open("Delete a heartbeat monitor"))
	ws.Handle("POST /heartbeats/{id}/pause", manage, a.pause,
		httpx.Open("Pause a heartbeat monitor"))
	ws.Handle("POST /heartbeats/{id}/resume", manage, a.resume,
		httpx.Open("Resume a heartbeat monitor"))
	ws.Handle("POST /heartbeats/{id}/regenerate", manage, a.regenerate, httpx.Confirm(regenerateAction))
	ws.Handle("GET /heartbeats/{id}/pings", access.Member, a.pings,
		httpx.Open("List the pings of a heartbeat monitor, newest first", "limit", "cursor"))
	return nil
}

// canManage reports whether the caller holds heartbeats.manage, which shows the ping URL (S10-HB-4).
func canManage(ctx context.Context) bool { return access.Allowed(ctx, workspaces.PermHeartbeatsManage) }

func found(err error) error {
	if errors.Is(err, db.ErrNotFound) {
		return &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "not found"}
	}
	return err
}

func badQuery() error {
	return &httpx.Error{Status: 400, Code: "bad_request", Message: "invalid request"}
}

func (a Routes) list(w http.ResponseWriter, r *http.Request) error {
	page, err := httpx.ParsePage(r)
	if err != nil {
		return err
	}
	if page.Limit > 100 {
		return badQuery()
	}
	var afterName, afterID string
	if page.HasCursor() {
		if err := page.DecodeCursor(&afterName, &afterID); err != nil {
			return err
		}
	}
	ctx := r.Context()
	ws, _, _ := access.WorkspaceFrom(ctx)
	items, err := a.Heartbeats.List(ctx, ws.ID, afterName, afterID, page.Limit+1, canManage(ctx))
	if err != nil {
		return err
	}
	return httpx.WritePage(w, page, items, func(v heartbeats.View) []any { return []any{v.Name, v.ID} })
}

func (a Routes) get(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	ws, _, _ := access.WorkspaceFrom(ctx)
	view, err := a.Heartbeats.Get(ctx, a.DB.Reader(), ws.ID, r.PathValue("id"), canManage(ctx))
	if err != nil {
		return found(err)
	}
	return httpx.JSON(w, http.StatusOK, view)
}

func (a Routes) pings(w http.ResponseWriter, r *http.Request) error {
	page, err := httpx.ParsePage(r)
	if err != nil {
		return err
	}
	beforeTS, beforeID := int64(math.MaxInt64), int64(math.MaxInt64)
	if page.HasCursor() {
		if err := page.DecodeCursor(&beforeTS, &beforeID); err != nil {
			return err
		}
	}
	ctx := r.Context()
	ws, _, _ := access.WorkspaceFrom(ctx)
	items, err := a.Heartbeats.Pings(ctx, ws.ID, r.PathValue("id"), beforeTS, beforeID, page.Limit+1)
	if err != nil {
		return found(err)
	}
	return httpx.WritePage(w, page, items, func(p heartbeats.Ping) []any { return []any{p.TSMS, p.ID} })
}

func (a Routes) create(w http.ResponseWriter, r *http.Request) error {
	input, err := httpx.Decode[heartbeats.Fields](r)
	if err != nil {
		return err
	}
	return a.write(w, r, manageAction, http.StatusCreated, func(ctx context.Context, tx *db.Tx, ws, actor string) (string, error) {
		return a.Heartbeats.Create(ctx, tx, a.Quota, ws, actor, input)
	})
}

func (a Routes) patch(w http.ResponseWriter, r *http.Request) error {
	input, err := httpx.Decode[heartbeats.Fields](r)
	if err != nil {
		return err
	}
	return a.write(w, r, manageAction, http.StatusOK, func(ctx context.Context, tx *db.Tx, ws, actor string) (string, error) {
		id := r.PathValue("id")
		return id, a.Heartbeats.Patch(ctx, tx, ws, actor, id, input)
	})
}

func (a Routes) remove(w http.ResponseWriter, r *http.Request) error {
	return a.write(w, r, manageAction, http.StatusNoContent, func(ctx context.Context, tx *db.Tx, ws, actor string) (string, error) {
		return "", a.Heartbeats.Delete(ctx, tx, ws, actor, r.PathValue("id"))
	})
}

func (a Routes) pause(w http.ResponseWriter, r *http.Request) error { return a.setPaused(w, r, true) }

func (a Routes) resume(w http.ResponseWriter, r *http.Request) error { return a.setPaused(w, r, false) }

func (a Routes) setPaused(w http.ResponseWriter, r *http.Request, paused bool) error {
	return a.write(w, r, manageAction, http.StatusOK, func(ctx context.Context, tx *db.Tx, ws, actor string) (string, error) {
		id := r.PathValue("id")
		return id, a.Heartbeats.SetPaused(ctx, tx, ws, actor, id, paused)
	})
}

// bulk applies one action to several heartbeats, each as its single-item route would (S17-BLK-1).
func (a Routes) bulk(w http.ResponseWriter, r *http.Request) error {
	req, err := httpx.Decode[groups.Request](r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	ws, _, _ := access.WorkspaceFrom(ctx)
	user, _ := access.UserFrom(ctx)
	b, err := groups.Check(ctx, a.DB.Reader(), ws.ID, req, a.Clock.Now(),
		groups.Move, groups.Pause, groups.Resume, groups.Mute, groups.Unmute, groups.Delete)
	if err != nil {
		return err
	}
	results, err := groups.Run(ctx, a.DB, b.IDs, func(ctx context.Context, tx *db.Tx, id string) error {
		if err := a.Access.Require(ctx, tx, manageAction, ws.ID); err != nil {
			return err
		}
		return a.Heartbeats.Bulk(ctx, tx, ws.ID, user.ID, id, b)
	})
	if err != nil {
		return err
	}
	return groups.Respond(w, results)
}

func (a Routes) regenerate(w http.ResponseWriter, r *http.Request) error {
	return a.write(w, r, regenerateAction, http.StatusOK, func(ctx context.Context, tx *db.Tx, ws, actor string) (string, error) {
		id := r.PathValue("id")
		return id, a.Heartbeats.Regenerate(ctx, tx, ws, actor, id)
	})
}

// write runs a change in one transaction and answers with the heartbeat it names, read in the same transaction.
func (a Routes) write(w http.ResponseWriter, r *http.Request, action string, status int,
	fn func(context.Context, *db.Tx, string, string) (string, error),
) error {
	ctx := r.Context()
	ws, _, _ := access.WorkspaceFrom(ctx)
	user, _ := access.UserFrom(ctx)
	var out heartbeats.View
	err := a.DB.Write(ctx, func(tx *db.Tx) error {
		if err := a.Access.Require(ctx, tx, action, ws.ID); err != nil {
			return err
		}
		if a.Access.NeedsConfirm(action) {
			if err := a.Access.RequireConfirm(ctx, tx, action, r.PathValue("id")); err != nil {
				return err
			}
		}
		id, err := fn(ctx, tx, ws.ID, user.ID)
		if err != nil || status == http.StatusNoContent {
			return err
		}
		out, err = a.Heartbeats.Get(ctx, tx, ws.ID, id, true)
		return err
	})
	if err != nil {
		return found(err)
	}
	if status == http.StatusNoContent {
		w.WriteHeader(status)
		return nil
	}
	return httpx.JSON(w, status, out)
}
