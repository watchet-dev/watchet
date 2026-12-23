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
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

const (
	proposeAction     = "backup.target_propose"
	replaceKeyAction  = "backup.target_key"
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

func (a *Routes) target(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	value, err := a.Backups.WorkspaceTargets(ctx, a.DB.Reader(), workspace(ctx))
	if err != nil {
		return respond(w, http.StatusOK, value, err)
	}
	manager, err := a.managesBackups(ctx)
	if !manager {
		value.HideBucketDetails()
	}
	return respond(w, http.StatusOK, value, err)
}

// managesBackups says whether the caller holds the workspace's backups.manage permission (S14-TGT-10).
func (a *Routes) managesBackups(ctx context.Context) (bool, error) {
	user, _ := access.UserFrom(ctx)
	member, err := workspaces.MemberByID(ctx, a.DB.Reader(), workspace(ctx), user.ID)
	if errors.Is(err, db.ErrNotFound) {
		return false, nil
	}
	return err == nil && member.Can(workspaces.PermBackupsManage), err
}

// proposeTarget probes a bucket before the write that burns the confirm token, which is checked first (S14-API-3).
func (a *Routes) proposeTarget(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	ws := workspace(ctx)
	if err := a.Access.CheckConfirm(ctx, proposeAction, ws); err != nil {
		return err
	}
	var in backups.TargetInput
	if err := httpx.DecodeInto(r, &in); err != nil {
		return err
	}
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
	if err := a.Backups.UseWaitingKey(ctx, a.DB.Reader(), ws, &in); err != nil {
		return err
	}
	var probe backups.Probe
	if in.Kind != "hub" {
		var err error
		if probe, err = a.Backups.ProbeTarget(ctx, ws, in); err != nil {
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
		value, err = a.Backups.ProposeTargetTx(ctx, tx, ws, in, probe)
		return err
	})
	return respond(w, http.StatusCreated, value, err)
}

// replaceTargetKey probes the current bucket with the new key before the write that burns the confirm token, which is
// checked first (S14-API-8).
func (a *Routes) replaceTargetKey(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	ws := workspace(ctx)
	if err := a.Access.CheckConfirm(ctx, replaceKeyAction, ws); err != nil {
		return err
	}
	var key backups.TargetKey
	if err := httpx.DecodeInto(r, &key); err != nil {
		return err
	}
	current, probe, err := a.Backups.KeyChange(ctx, a.DB.Reader(), ws, key)
	if err != nil {
		return respond(w, 0, nil, err)
	}
	user, _ := access.UserFrom(ctx)
	if allowed, retry := a.targetLimit.Allow(user.ID); !allowed {
		return auth.RateLimited{RetryAfter: retry}
	}
	result, err := a.Backups.ProbeTarget(ctx, ws, probe)
	if err != nil {
		return probeFailed(err)
	}
	var value backups.Target
	err = a.DB.Write(ctx, func(tx *db.Tx) error {
		if err := a.Access.Require(ctx, tx, replaceKeyAction, ws); err != nil {
			return err
		}
		if err := a.Access.RequireConfirm(ctx, tx, replaceKeyAction, ws); err != nil {
			return err
		}
		var err error
		value, err = a.Backups.ReplaceTargetKeyTx(ctx, tx, ws, current.ID, key, result.Versioning)
		return err
	})
	return respond(w, http.StatusOK, value, err)
}

// limitedProbe takes one of the caller's 10 tries a minute at storage outside the hub (S14-API-3).
func (a *Routes) limitedProbe(ctx context.Context) error {
	user, _ := access.UserFrom(ctx)
	if allowed, retry := a.targetLimit.Allow(user.ID); !allowed {
		return auth.RateLimited{RetryAfter: retry}
	}
	return nil
}

// targetHostKey reads a server's host key for the user to compare (S19-API-2).
func (a *Routes) targetHostKey(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	var at backups.ServerAddress
	if err := httpx.DecodeInto(r, &at); err != nil {
		return err
	}
	if err := a.limitedProbe(ctx); err != nil {
		return err
	}
	value, err := a.Backups.ReadHostKey(ctx, workspace(ctx), at)
	if err != nil {
		return probeFailed(err)
	}
	return respond(w, http.StatusOK, value, nil)
}

// targetSSHKey returns the public key to install on a server (S19-API-3).
func (a *Routes) targetSSHKey(w http.ResponseWriter, r *http.Request) error {
	return a.write(w, r, manageAction, http.StatusOK, nil, func(ctx context.Context, tx *db.Tx, ws, _ string) (any, error) {
		public, err := a.Backups.SSHKey(ctx, tx, ws)
		return struct {
			PublicKey string `json:"public_key"`
		}{public}, err
	})
}

// replaceTargetLogin probes the current server with another sign-in or host key before the write that burns the
// confirm token, which is checked first (S19-API-4).
func (a *Routes) replaceTargetLogin(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	ws := workspace(ctx)
	if err := a.Access.CheckConfirm(ctx, replaceKeyAction, ws); err != nil {
		return err
	}
	var login backups.TargetLogin
	if err := httpx.DecodeInto(r, &login); err != nil {
		return err
	}
	current, in, err := a.Backups.LoginChange(ctx, a.DB.Reader(), ws, login)
	if err != nil {
		return respond(w, 0, nil, err)
	}
	if err := a.limitedProbe(ctx); err != nil {
		return err
	}
	probe, err := a.Backups.ProbeTarget(ctx, ws, in)
	if err != nil {
		return probeFailed(err)
	}
	var value backups.Target
	err = a.DB.Write(ctx, func(tx *db.Tx) error {
		if err := a.Access.Require(ctx, tx, replaceKeyAction, ws); err != nil {
			return err
		}
		if err := a.Access.RequireConfirm(ctx, tx, replaceKeyAction, ws); err != nil {
			return err
		}
		var err error
		value, err = a.Backups.ReplaceTargetLoginTx(ctx, tx, ws, current.ID, login, in, probe)
		return err
	})
	return respond(w, http.StatusOK, value, err)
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
	id := r.PathValue("id")
	if err := a.Access.CheckConfirm(ctx, approveAction, id); err != nil {
		return err
	}
	target, in, err := a.Backups.TargetSettings(ctx, a.DB.Reader(), id)
	if err != nil {
		return respond(w, 0, nil, err)
	}
	probe := backups.Probe{Versioning: target.Versioning}
	if target.Kind != "hub" {
		if probe, err = a.Backups.ProbeTarget(ctx, target.WorkspaceID, in); err != nil {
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
		value, err = a.Backups.ApproveTargetTx(ctx, tx, id, probe)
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
