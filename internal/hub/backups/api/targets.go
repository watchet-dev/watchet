package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/auth"
	"github.com/watchet-dev/watchet/internal/hub/backups"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/quota"
)

const (
	proposeAction     = "backup.target_propose"
	approveAction     = "backup.target_approve"
	adminCancelAction = "backup.target_cancel"
)

// probeFailed is a failed bucket probe (S14-TGT-2): the step, the S3 status and code, never a key.
func probeFailed(err error) error {
	var probe *backups.ProbeError
	if !errors.As(err, &probe) {
		return err
	}
	return &httpx.Error{
		Status: http.StatusUnprocessableEntity, Code: "probe_failed", Message: probe.Error(),
		Fields: httpx.FieldErrors{"step": {Code: probe.Step, Message: probe.Code}},
	}
}

// confirmRequired refuses a request with no confirm token before the probe it would start; the token itself is
// checked and burned in the write.
func confirmRequired(ctx context.Context) error {
	if httpx.ConfirmToken(ctx) == "" {
		return &access.Fault{Status: http.StatusForbidden, Code: "confirm_required", Message: "confirmation required"}
	}
	return nil
}

func (a *Routes) target(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	value, err := a.Backups.WorkspaceTargets(ctx, a.DB.Reader(), workspace(ctx))
	return respond(w, http.StatusOK, value, err)
}

// proposeTarget probes a bucket before the write that burns the confirm token (S14-API-3).
func (a *Routes) proposeTarget(w http.ResponseWriter, r *http.Request) error {
	if err := confirmRequired(r.Context()); err != nil {
		return err
	}
	var in backups.TargetInput
	if err := httpx.DecodeInto(r, &in); err != nil {
		return err
	}
	ctx := r.Context()
	ws := workspace(ctx)
	if in.Kind == "bucket" && !isHTTPS(in.Endpoint) {
		private, err := quota.AllowPrivateTargets(ctx, a.DB.Reader(), ws)
		if err != nil {
			return err
		}
		if !private {
			return &httpx.Error{Status: http.StatusBadRequest, Code: "validation", Message: "invalid fields", Fields: httpx.FieldErrors{
				"endpoint": {Code: "invalid", Message: "http:// needs a workspace that may reach private addresses"},
			}}
		}
	}
	if err := a.Backups.CheckProposal(ctx, a.DB.Reader(), ws, in.Kind); err != nil {
		return respond(w, 0, nil, err)
	}
	user, _ := access.UserFrom(ctx)
	if allowed, retry := a.targetLimit.Allow(user.ID); !allowed {
		return auth.RateLimited{RetryAfter: retry}
	}
	versioning := ""
	if in.Kind == "bucket" {
		var err error
		if versioning, err = a.Backups.ProbeTarget(ctx, ws, in); err != nil {
			return probeFailed(err)
		}
	}
	var value backups.Target
	err := a.DB.Write(ctx, func(tx *db.Tx) error {
		if err := a.Access.Require(ctx, tx, proposeAction, ws); err != nil {
			return err
		}
		if err := a.Access.RequireConfirm(ctx, tx, proposeAction, ws); err != nil {
			return err
		}
		var err error
		value, err = a.Backups.ProposeTargetTx(ctx, tx, ws, in, versioning)
		return err
	})
	return respond(w, http.StatusCreated, value, err)
}

func isHTTPS(endpoint string) bool { return len(endpoint) >= 8 && endpoint[:8] == "https://" }

func (a *Routes) cancelTarget(w http.ResponseWriter, r *http.Request) error {
	return a.write(w, r, manageAction, http.StatusOK, nil, func(ctx context.Context, tx *db.Tx, ws, _ string) (any, error) {
		return a.Backups.CancelTargetTx(ctx, tx, ws, "")
	})
}

func (a *Routes) pendingTargets(w http.ResponseWriter, r *http.Request) error {
	value, err := a.Backups.PendingTargets(r.Context())
	if value == nil {
		value = []backups.PendingTarget{}
	}
	return respond(w, http.StatusOK, value, err)
}

// approveTarget probes the proposed bucket again, then approves it (S14-TGT-3).
func (a *Routes) approveTarget(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	if err := confirmRequired(ctx); err != nil {
		return err
	}
	id := r.PathValue("id")
	target, in, err := a.Backups.TargetSettings(ctx, a.DB.Reader(), id)
	if err != nil {
		return respond(w, 0, nil, err)
	}
	versioning := target.Versioning
	if target.Kind == "bucket" {
		if versioning, err = a.Backups.ProbeTarget(ctx, target.WorkspaceID, in); err != nil {
			return probeFailed(err)
		}
	}
	var value backups.Target
	err = a.DB.Write(ctx, func(tx *db.Tx) error {
		if err := a.Access.Require(ctx, tx, approveAction, ""); err != nil {
			return err
		}
		if err := a.Access.RequireConfirm(ctx, tx, approveAction, id); err != nil {
			return err
		}
		var err error
		value, err = a.Backups.ApproveTargetTx(ctx, tx, id, versioning)
		return err
	})
	return respond(w, http.StatusOK, value, err)
}

func (a *Routes) adminCancelTarget(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	id := r.PathValue("id")
	var value backups.Target
	err := a.DB.Write(ctx, func(tx *db.Tx) error {
		if err := a.Access.Require(ctx, tx, adminCancelAction, ""); err != nil {
			return err
		}
		var err error
		value, err = a.Backups.CancelTargetTx(ctx, tx, "", id)
		return err
	})
	return respond(w, http.StatusOK, value, err)
}
