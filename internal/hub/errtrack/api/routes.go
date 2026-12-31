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
	ws.Handle("GET /projects", access.Member, a.listProjects)
	ws.Handle("POST /projects", projects, a.createProject)
	ws.Handle("GET /projects/{id}", access.Member, a.getProject)
	ws.Handle("GET /projects/histogram", access.Member, a.projectHistograms)
	ws.Handle("PATCH /projects/{id}", projects, a.patchProject)
	ws.Handle("DELETE /projects/{id}", projects, a.deleteProject, httpx.Confirm(remove))
	ws.Handle("POST /projects/{id}/rotate-key", projects, a.rotateKey, httpx.Confirm(rotate))
	ws.Handle("POST /projects/{id}/test-event", projects, a.testEvent)
	ws.Handle("GET /issues", access.Member, a.listIssues, httpx.Deadline(5*time.Second))
	ws.Handle("GET /releases", access.Member, a.listReleases)
	ws.Handle("GET /issues/{id}", access.Member, a.getIssue)
	ws.Handle("PATCH /issues/{id}", triageIssues, a.patchIssue)
	ws.Handle("DELETE /issues/{id}", triageIssues, a.deleteIssue)
	ws.Handle("POST /issues/bulk", triageIssues, a.bulk)
	ws.Handle("GET /issues/{id}/events", access.Member, a.listEvents)
	ws.Handle("GET /issues/{id}/events/{eventId}", access.Member, a.getEvent)
	ws.Handle("GET /issues/{id}/histogram", access.Member, a.histogram)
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
