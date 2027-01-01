// Package api serves the routes of status pages (Stage 21).
package api

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/status"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

const manageAction = "status.manage"

// manage guards every change of a page or an incident message (S21-API-1).
var manage = access.Permitted(workspaces.PermStatusManage)

// Routes holds the services of the status page routes.
type Routes struct {
	DB     *db.DB
	Access *access.Service
	Status *status.Service
}

// Register installs the actions and routes.
func (a Routes) Register(r *httpx.Router) error {
	for _, action := range []access.Action{
		{Name: "status.list", Policy: access.Member, Workspace: true},
		{Name: manageAction, Policy: manage, Workspace: true, Write: true},
	} {
		if err := a.Access.RegisterAction(action); err != nil {
			return err
		}
	}
	r.Handle("GET /api/watchet/status/{code}", access.Public, a.public, httpx.Shared())
	ws := r.Workspace("/api/watchet/w/{ws}")
	ws.Handle("GET /status-pages", access.Member, a.list,
		httpx.Open("List status pages"))
	ws.Handle("POST /status-pages", manage, a.create,
		httpx.Open("Create a status page"))
	ws.Handle("PATCH /status-pages/{id}", manage, a.update,
		httpx.Open("Change a status page"))
	ws.Handle("DELETE /status-pages/{id}", manage, a.remove,
		httpx.Open("Delete a status page"))
	ws.Handle("GET /incidents/{id}/messages", access.Member, a.messages,
		httpx.Open("List the public messages of an incident"))
	ws.Handle("POST /incidents/{id}/messages", manage, a.addMessage,
		httpx.Open("Add a public message to an incident"))
	ws.Handle("DELETE /incidents/{id}/messages/{message}", manage, a.removeMessage,
		httpx.Open("Delete a public message of an incident"))
	return nil
}

// public answers a visitor from memory (S21-PUB-1, S21-PUB-3, S21-PUB-4).
func (a Routes) public(w http.ResponseWriter, r *http.Request) error {
	code, headers := r.PathValue("code"), w.Header()
	if !a.Status.Indexed(code) {
		headers.Set("X-Robots-Tag", "noindex")
	}
	snapshot, err := a.Status.Snapshot(r.Context(), code)
	if err != nil {
		return found(err)
	}
	body, etag := snapshot.Body, snapshot.ETag
	if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		body, etag = snapshot.Gzip, strings.TrimSuffix(etag, `"`)+`-gz"`
		headers.Set("Content-Encoding", "gzip")
	}
	headers.Set("Vary", "Accept-Encoding")
	headers.Set("Content-Type", "application/json; charset=utf-8")
	headers.Set("ETag", etag)
	r.Header.Del("Range")
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(body))
	return nil
}

func (a Routes) list(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	ws, _, _ := access.WorkspaceFrom(ctx)
	view, err := a.Status.List(ctx, a.DB.Reader(), ws.ID)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, view)
}

func (a Routes) create(w http.ResponseWriter, r *http.Request) error {
	in, err := httpx.Decode[status.Input](r)
	if err != nil {
		return err
	}
	return a.page(w, r, http.StatusCreated, func(ctx context.Context, tx *db.Tx, ws, actor string) (string, error) {
		return a.Status.Create(ctx, tx, ws, actor, in)
	})
}

func (a Routes) update(w http.ResponseWriter, r *http.Request) error {
	in, err := httpx.Decode[status.Input](r)
	if err != nil {
		return err
	}
	id := r.PathValue("id")
	return a.page(w, r, http.StatusOK, func(ctx context.Context, tx *db.Tx, ws, actor string) (string, error) {
		return id, a.Status.Update(ctx, tx, ws, actor, id, in)
	})
}

// page runs a change and answers with the page it left.
func (a Routes) page(w http.ResponseWriter, r *http.Request, code int,
	fn func(ctx context.Context, tx *db.Tx, ws, actor string) (string, error),
) error {
	var out status.Page
	err := a.write(r, func(ctx context.Context, tx *db.Tx, ws, actor string) error {
		id, err := fn(ctx, tx, ws, actor)
		if err != nil {
			return err
		}
		out, err = a.Status.Get(ctx, tx, ws, id)
		return err
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, code, out)
}

func (a Routes) remove(w http.ResponseWriter, r *http.Request) error {
	err := a.write(r, func(ctx context.Context, tx *db.Tx, ws, actor string) error {
		return a.Status.Delete(ctx, tx, ws, actor, r.PathValue("id"))
	})
	if err == nil {
		w.WriteHeader(http.StatusNoContent)
	}
	return err
}

type messageList struct {
	Items []status.Message `json:"items"`
}

func (a Routes) messages(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	ws, _, _ := access.WorkspaceFrom(ctx)
	items, err := a.Status.Messages(ctx, a.DB.Reader(), ws.ID, r.PathValue("id"))
	if err != nil {
		return found(err)
	}
	return httpx.JSON(w, http.StatusOK, messageList{items})
}

func (a Routes) addMessage(w http.ResponseWriter, r *http.Request) error {
	in, err := httpx.Decode[status.MessageInput](r)
	if err != nil {
		return err
	}
	return a.changeMessages(w, r, http.StatusCreated, func(ctx context.Context, tx *db.Tx, ws, actor, incident string) error {
		return a.Status.AddMessage(ctx, tx, ws, actor, incident, in)
	})
}

func (a Routes) removeMessage(w http.ResponseWriter, r *http.Request) error {
	return a.changeMessages(w, r, http.StatusOK, func(ctx context.Context, tx *db.Tx, ws, actor, incident string) error {
		return a.Status.DeleteMessage(ctx, tx, ws, actor, incident, r.PathValue("message"))
	})
}

// changeMessages runs a change and answers with the messages it left.
func (a Routes) changeMessages(w http.ResponseWriter, r *http.Request, code int,
	fn func(ctx context.Context, tx *db.Tx, ws, actor, incident string) error,
) error {
	var out messageList
	err := a.write(r, func(ctx context.Context, tx *db.Tx, ws, actor string) error {
		incident := r.PathValue("id")
		if err := fn(ctx, tx, ws, actor, incident); err != nil {
			return err
		}
		var err error
		out.Items, err = a.Status.Messages(ctx, tx, ws, incident)
		return err
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, code, out)
}

func (a Routes) write(r *http.Request, fn func(ctx context.Context, tx *db.Tx, ws, actor string) error) error {
	ctx := r.Context()
	ws, _, _ := access.WorkspaceFrom(ctx)
	user, _ := access.UserFrom(ctx)
	return found(a.DB.Write(ctx, func(tx *db.Tx) error {
		if err := a.Access.Require(ctx, tx, manageAction, ws.ID); err != nil {
			return err
		}
		return fn(ctx, tx, ws.ID, user.ID)
	}))
}

func found(err error) error {
	if errors.Is(err, db.ErrNotFound) {
		return &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "not found"}
	}
	return err
}
