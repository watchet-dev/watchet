// Package api serves session routes for database backups.
package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/auth"
	"github.com/watchet-dev/watchet/internal/hub/backups"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/ratelimit"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

const (
	manageAction  = "backups.manage"
	cleanupAction = "backup.allow_large_cleanup"
	resolveAction = "backup.resolve_alerts"
	readAction    = "backup.read_access"
)

type Routes struct {
	DB                                                 *db.DB
	Access                                             *access.Service
	Backups                                            *backups.Service
	TrashDays                                          int
	runLimit, maintenanceLimit, readLimit, targetLimit *ratelimit.Limiter
}

func (a *Routes) Register(r *httpx.Router, c clock.Clock) error {
	for _, rule := range []access.Action{
		{Name: "backups.list", Policy: access.Member, Workspace: true},
		{Name: manageAction, Policy: access.Permitted(workspaces.PermBackupsManage), Workspace: true, Write: true},
		{Name: cleanupAction, Policy: access.Permitted(workspaces.PermBackupsManage), Workspace: true, Write: true, Confirm: true, Code: true},
		{Name: resolveAction, Policy: access.Permitted(workspaces.PermBackupsManage), Workspace: true, Write: true, Confirm: true},
		{Name: readAction, Policy: access.Permitted(workspaces.PermBackupsRestore), Workspace: true, Write: true, Confirm: true, Code: true},
		{Name: proposeAction, Policy: access.Permitted(workspaces.PermBackupsManage), Workspace: true, Write: true, Confirm: true, Code: true},
		{Name: replaceKeyAction, Policy: access.Permitted(workspaces.PermBackupsManage), Workspace: true, Write: true, Confirm: true, Code: true},
		{Name: approveAction, Policy: access.Admin, Write: true, Confirm: true, Code: true},
		{Name: adminCancelAction, Policy: access.Admin, Write: true},
	} {
		if err := a.Access.RegisterAction(rule); err != nil {
			return err
		}
	}
	limiter := func(name string) *ratelimit.Limiter {
		return ratelimit.New(c, ratelimit.Rule{Name: name, Events: 10, Burst: 10, Per: time.Minute}, 4096)
	}
	a.runLimit = limiter("backups.run_now")
	a.maintenanceLimit = limiter("backups.maintain")
	a.readLimit = limiter("backups.read_token")
	a.targetLimit = limiter("backups.target")
	ws := r.Workspace("/api/watchet/w/{ws}/backups")
	ws.Handle("GET /sources", access.Member, a.sources,
		httpx.Open("List databases that can be backed up", "server", "limit", "cursor"))
	ws.Handle("GET /jobs", access.Member, a.jobs,
		httpx.Open("List backup jobs", "server", "status", "limit", "cursor"))
	ws.Handle("GET /jobs/{id}", access.Member, a.job,
		httpx.Open("Read a backup job"))
	ws.Handle("PATCH /jobs/{id}", access.Permitted(workspaces.PermBackupsManage), a.patchJob,
		httpx.Open("Change the schedule or retention of a backup job"),
		httpx.Takes("enabled", "schedule", "timeout_s", "label", "retention"))
	ws.Handle("POST /jobs/{id}/cancel-pending", access.Permitted(workspaces.PermBackupsManage), a.cancelPending,
		httpx.Open("Withdraw a retention change that waits"))
	ws.Handle("GET /jobs/{id}/runs", access.Member, a.runs,
		httpx.Open("List the runs of a backup job, newest first", "limit", "cursor"))
	ws.Handle("GET /runs", access.Member, a.recentRuns,
		httpx.Open("Latest runs of several backup jobs", "job_ids", "limit"))
	ws.Handle("GET /jobs/{id}/snapshots", access.Member, a.jobSnapshots,
		httpx.Open("List the stored dumps of a backup job", "limit", "cursor"))
	ws.Handle("POST /jobs/{id}/run", access.Permitted(workspaces.PermBackupsManage), a.run,
		httpx.Open("Start a backup now; a repeated request_id starts no second one"), httpx.Takes("request_id"))
	ws.Handle("GET /repos", access.Member, a.repos,
		httpx.Open("List backup repositories", "server", "limit", "cursor"))
	ws.Handle("POST /repos/{id}/maintain", access.Permitted(workspaces.PermBackupsManage), a.maintain)
	ws.Handle("POST /repos/{id}/allow-large-cleanup", access.Permitted(workspaces.PermBackupsManage), a.cleanup, httpx.Confirm(cleanupAction))
	ws.Handle("POST /repos/{id}/resolve-alerts", access.Permitted(workspaces.PermBackupsManage), a.resolveAlerts, httpx.Confirm(resolveAction))
	ws.Handle("POST /repos/{id}/read-token", access.Permitted(workspaces.PermBackupsRestore), a.readToken, httpx.Confirm(readAction))
	ws.Handle("GET /repos/{id}/snapshots", access.Member, a.repoSnapshots,
		httpx.Open("List the stored dumps of a repository", "limit", "cursor"))
	ws.Handle("GET /storage", access.Member, a.workspaceStorage,
		httpx.Open("Storage used by backups"))
	// A probe may wait for the disks of a NAS to wake.
	probing := httpx.Deadline(55 * time.Second)
	ws.Handle("GET /target", access.Member, a.target)
	ws.Handle("POST /target", access.Permitted(workspaces.PermBackupsManage), a.proposeTarget, httpx.Confirm(proposeAction), probing)
	ws.Handle("POST /target/key", access.Permitted(workspaces.PermBackupsManage), a.replaceTargetKey, httpx.Confirm(replaceKeyAction), probing)
	ws.Handle("POST /target/login", access.Permitted(workspaces.PermBackupsManage), a.replaceTargetLogin, httpx.Confirm(replaceKeyAction), probing)
	ws.Handle("POST /target/host-key", access.Permitted(workspaces.PermBackupsManage), a.targetHostKey, probing)
	ws.Handle("POST /target/ssh-key", access.Permitted(workspaces.PermBackupsManage), a.targetSSHKey)
	ws.Handle("POST /target/cancel", access.Permitted(workspaces.PermBackupsManage), a.cancelTarget)
	r.Handle("GET /api/watchet/hub/backups/storage", access.Admin, a.hubStorage)
	r.Handle("GET /api/watchet/hub/backups/targets", access.Admin, a.pendingTargets)
	r.Handle("POST /api/watchet/hub/backups/targets/{id}/approve", access.Admin, a.approveTarget, httpx.Confirm(approveAction), probing)
	r.Handle("POST /api/watchet/hub/backups/targets/{id}/cancel", access.Admin, a.adminCancelTarget)
	return nil
}

func (a *Routes) ReportLimits(counts map[string]uint64) {
	for _, limiter := range []*ratelimit.Limiter{a.runLimit, a.maintenanceLimit, a.readLimit, a.targetLimit} {
		limiter.Report(counts)
	}
}

func workspace(ctx context.Context) string {
	w, _, _ := access.WorkspaceFrom(ctx)
	return w.ID
}

func respond(w http.ResponseWriter, status int, value any, err error) error {
	switch {
	case errors.Is(err, db.ErrNotFound):
		return &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "not found"}
	case errors.Is(err, backups.ErrInvalidState):
		return &httpx.Error{Status: http.StatusConflict, Code: "invalid_state", Message: "backup is unavailable in the current state"}
	case errors.Is(err, backups.ErrBackupRunning):
		return &httpx.Error{Status: http.StatusConflict, Code: "backup_running", Message: "backup is already active"}
	case errors.Is(err, backups.ErrHubStorageOff):
		return &httpx.Error{Status: http.StatusConflict, Code: "hub_storage_off", Message: backups.ErrHubStorageOff.Error()}
	case errors.Is(err, backups.ErrProposerLeft):
		return &httpx.Error{Status: http.StatusConflict, Code: "proposer_left", Message: backups.ErrProposerLeft.Error()}
	case errors.Is(err, backups.ErrBadBackup):
		return badRequest()
	case errors.Is(err, backups.ErrAgentOffline):
		return &httpx.Error{Status: http.StatusServiceUnavailable, Code: "agent_offline", Message: "agent offline"}
	case err != nil:
		return err
	default:
		return httpx.JSON(w, status, value)
	}
}

func (a *Routes) write(w http.ResponseWriter, r *http.Request, action string, status int,
	limiter *ratelimit.Limiter, fn func(context.Context, *db.Tx, string, string) (any, error),
) error {
	ctx := r.Context()
	ws, id := workspace(ctx), r.PathValue("id")
	var value any
	err := a.DB.Write(ctx, func(tx *db.Tx) error {
		if err := a.Access.Require(ctx, tx, action, ws); err != nil {
			return err
		}
		if a.Access.NeedsConfirm(action) {
			if err := a.Access.RequireConfirm(ctx, tx, action, id); err != nil {
				return err
			}
		}
		if limiter != nil {
			user, _ := access.UserFrom(ctx)
			if allowed, retry := limiter.Allow(user.ID); !allowed {
				return auth.RateLimited{RetryAfter: retry}
			}
		}
		var err error
		value, err = fn(ctx, tx, ws, id)
		return err
	})
	if err == nil && action == readAction {
		w.Header().Set("Cache-Control", "no-store")
	}
	return respond(w, status, value, err)
}

func (a *Routes) patchJob(w http.ResponseWriter, r *http.Request) error {
	patch, err := decodePatch(r)
	if err != nil {
		return err
	}
	return a.write(w, r, manageAction, http.StatusOK, nil, func(ctx context.Context, tx *db.Tx, ws, id string) (any, error) {
		if _, err := a.Backups.UpdateJobTx(ctx, tx, ws, id, "", patch); err != nil {
			return nil, err
		}
		return a.Backups.JobView(ctx, tx, ws, id)
	})
}

func (a *Routes) cancelPending(w http.ResponseWriter, r *http.Request) error {
	return a.write(w, r, manageAction, http.StatusOK, nil, func(ctx context.Context, tx *db.Tx, ws, id string) (any, error) {
		if _, err := a.Backups.CancelPendingRetentionTx(ctx, tx, ws, id, ""); err != nil {
			return nil, err
		}
		return a.Backups.JobView(ctx, tx, ws, id)
	})
}

func (a *Routes) run(w http.ResponseWriter, r *http.Request) error {
	request, err := decodeRequestID(r)
	if err != nil {
		return err
	}
	return a.write(w, r, manageAction, http.StatusAccepted, a.runLimit, func(ctx context.Context, tx *db.Tx, ws, id string) (any, error) {
		value, err := a.Backups.RunNowAudited(ctx, tx, ws, id, request)
		return struct {
			RunID string `json:"run_id"`
		}{value}, err
	})
}

func (a *Routes) maintain(w http.ResponseWriter, r *http.Request) error {
	request, err := decodeRequestID(r)
	if err != nil {
		return err
	}
	return a.write(w, r, manageAction, http.StatusAccepted, a.maintenanceLimit, func(ctx context.Context, tx *db.Tx, ws, id string) (any, error) {
		value, err := a.Backups.MaintainNowAudited(ctx, tx, ws, id, request)
		return struct {
			CommandID string `json:"command_id"`
		}{value}, err
	})
}

func (a *Routes) cleanup(w http.ResponseWriter, r *http.Request) error {
	return a.write(w, r, cleanupAction, http.StatusOK, nil, func(ctx context.Context, tx *db.Tx, ws, id string) (any, error) {
		return a.Backups.AllowLargeCleanup(ctx, tx, ws, id)
	})
}

func (a *Routes) resolveAlerts(w http.ResponseWriter, r *http.Request) error {
	return a.write(w, r, resolveAction, http.StatusOK, nil, func(ctx context.Context, tx *db.Tx, ws, id string) (any, error) {
		return a.Backups.ResolveMaintenanceAlerts(ctx, tx, ws, id)
	})
}

func (a *Routes) readToken(w http.ResponseWriter, r *http.Request) error {
	asOf, err := decodeOptional[int64](r, "as_of_ms")
	if err != nil {
		return err
	}
	return a.write(w, r, readAction, http.StatusCreated, a.readLimit, func(ctx context.Context, tx *db.Tx, ws, id string) (any, error) {
		return a.Backups.IssueSessionReadToken(ctx, tx, ws, id, asOf, a.TrashDays)
	})
}
