// Package api serves workspace-scoped error tracking routes.
package api

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/auth"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/errtrack"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/quota"
	"github.com/watchet-dev/watchet/internal/hub/ratelimit"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
	"github.com/watchet-dev/watchet/internal/installer"
)

var (
	projects     = access.Permitted(workspaces.PermErrorsProjects)
	triageIssues = access.Permitted(workspaces.PermErrorsTriage)
)

const (
	manage = "errors.manage"
	triage = "errors.triage"
	rotate = "errors.rotate_key"
	remove = "errors.delete"
)

// Routes holds the services used by the session API.
type Routes struct {
	DB            *db.DB
	Access        *access.Service
	Errors        *errtrack.Service
	Quota         *quota.Service
	MachineOrigin func() string
	testLimit     *ratelimit.Limiter
}

// Register installs workspace access actions and all session routes.
func (a *Routes) Register(r *httpx.Router, c clock.Clock) error {
	for _, action := range []access.Action{
		{Name: "errors.list", Policy: access.Member, Workspace: true},
		{Name: manage, Policy: access.Permitted(workspaces.PermErrorsProjects), Workspace: true, Write: true},
		{Name: triage, Policy: access.Permitted(workspaces.PermErrorsTriage), Workspace: true, Write: true},
		{Name: rotate, Policy: access.Permitted(workspaces.PermErrorsProjects), Workspace: true, Write: true, Confirm: true},
		{Name: remove, Policy: access.Permitted(workspaces.PermErrorsProjects), Workspace: true, Write: true, Confirm: true},
	} {
		if err := a.Access.RegisterAction(action); err != nil {
			return err
		}
	}
	a.testLimit = ratelimit.New(c, ratelimit.Rule{Name: "errors.test_event", Events: 10, Burst: 10, Per: time.Minute}, 4096)
	ws := r.Workspace("/api/watchet/w/{ws}/errors")
	ws.Handle("GET /projects", access.Member, a.listProjects,
		httpx.Open("List error projects", "limit", "cursor"))
	ws.Handle("POST /projects", projects, a.createProject,
		httpx.Open("Create an error project"))
	ws.Handle("GET /projects/{id}", access.Member, a.getProject,
		httpx.Open("Read an error project"))
	ws.Handle("GET /projects/histogram", access.Member, a.projectHistograms,
		httpx.Open("Errors by hour of several projects", "ids"))
	ws.Handle("PATCH /projects/{id}", projects, a.patchProject,
		httpx.Open("Change an error project, or mute it with muted_until_ms"))
	ws.Handle("DELETE /projects/{id}", projects, a.deleteProject, httpx.Confirm(remove))
	ws.Handle("POST /projects/{id}/rotate-key", projects, a.rotateKey, httpx.Confirm(rotate))
	ws.Handle("POST /projects/{id}/test-event", projects, a.testEvent)
	ws.Handle("GET /issues", access.Member, a.listIssues, httpx.Deadline(5*time.Second),
		httpx.Open("List issues", "project", "status", "level", "environment", "release", "q", "limit", "cursor"))
	ws.Handle("GET /releases", access.Member, a.listReleases,
		httpx.Open("List the releases of the errors", "project", "q"))
	ws.Handle("GET /issues/{id}", access.Member, a.getIssue,
		httpx.Open("Read an issue"))
	ws.Handle("PATCH /issues/{id}", triageIssues, a.patchIssue,
		httpx.Open("Resolve, ignore or reopen an issue"))
	ws.Handle("DELETE /issues/{id}", triageIssues, a.deleteIssue,
		httpx.Open("Delete an issue"))
	ws.Handle("POST /issues/bulk", triageIssues, a.bulk,
		httpx.Open("Resolve, ignore, reopen or delete several issues"))
	ws.Handle("GET /issues/{id}/events", access.Member, a.listEvents,
		httpx.Open("List the events of an issue, newest first", "limit", "cursor"))
	ws.Handle("GET /issues/{id}/events/{eventId}", access.Member, a.getEvent,
		httpx.Open("Read an event with its stack trace and context"))
	ws.Handle("GET /issues/{id}/histogram", access.Member, a.histogram,
		httpx.Open("Events of an issue by hour", "hours"))
	return nil
}

// ReportLimits reports per-user test-event rate rejections.
func (a *Routes) ReportLimits(counts map[string]uint64) {
	a.testLimit.Report(counts)
}

func (a Routes) dsn(p *errtrack.Project) {
	raw := a.MachineOrigin()
	if !installer.ValidOrigin(raw) {
		return
	}
	origin, err := url.Parse(raw)
	if err != nil || strings.Contains(origin.Hostname(), ":") {
		return
	}
	origin.User = url.User(p.PublicKey)
	origin.Path = "/" + strconv.FormatInt(p.IntID, 10)
	dsn := origin.String()
	p.DSN = &dsn
}

func workspace(ctx context.Context) string {
	w, _, _ := access.WorkspaceFrom(ctx)
	return w.ID
}

func respond(w http.ResponseWriter, code int, result any, err error) error {
	if errors.Is(err, db.ErrNotFound) {
		return &httpx.Error{Status: 404, Code: "not_found", Message: "not found"}
	}
	if err != nil {
		return err
	}
	if code == http.StatusNoContent {
		w.WriteHeader(code)
		return nil
	}
	return httpx.JSON(w, code, result)
}

func (a Routes) write(w http.ResponseWriter, r *http.Request, action string, status int,
	fn func(context.Context, *db.Tx, string) (any, error),
) error {
	ctx := r.Context()
	ws := workspace(ctx)
	var out any
	err := a.DB.Write(ctx, func(tx *db.Tx) error {
		if err := a.Access.Require(ctx, tx, action, ws); err != nil {
			return err
		}
		if a.Access.NeedsConfirm(action) {
			if err := a.Access.RequireConfirm(ctx, tx, action, r.PathValue("id")); err != nil {
				return err
			}
		}
		var err error
		out, err = fn(ctx, tx, ws)
		return err
	})
	return respond(w, status, out, err)
}

func (a Routes) testEvent(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	user, _ := access.UserFrom(ctx)
	if ok, wait := a.testLimit.Allow(user.ID); !ok {
		return auth.RateLimited{RetryAfter: wait}
	}
	out, err := a.Errors.TestEvent(ctx, a.Access, workspace(ctx), r.PathValue("id"))
	return respond(w, 200, out, err)
}
