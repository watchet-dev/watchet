// Package api serves workspace-scoped site and SSL routes.
package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/quota"
	"github.com/watchet-dev/watchet/internal/hub/ratelimit"
	"github.com/watchet-dev/watchet/internal/hub/sites"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

const (
	manageSite = "site.manage"
	manageSSL  = "ssl.manage"
)

// Routes holds the shared services for site endpoints.
type Routes struct {
	DB     *db.DB
	Access *access.Service
	Sites  *sites.Service
	Quota  *quota.Service
	limits map[string]*ratelimit.Limiter
	clock  clock.Clock
}

var sitesManage = access.Permitted(workspaces.PermSitesManage)

// registerWrites declares the workspace actions and mutation routes.
func (a Routes) registerWrites(r *httpx.Router) error {
	for _, action := range []access.Action{
		{Name: "site.list", Policy: access.Member, Workspace: true},
		{Name: "ssl.list", Policy: access.Member, Workspace: true},
		{Name: manageSite, Policy: access.Permitted(workspaces.PermSitesManage), Workspace: true, Write: true},
		{Name: "site.check", Policy: access.Permitted(workspaces.PermSitesManage), Workspace: true, Write: true},
		{Name: manageSSL, Policy: access.Permitted(workspaces.PermSitesManage), Workspace: true, Write: true},
		{Name: "ssl.check", Policy: access.Permitted(workspaces.PermSitesManage), Workspace: true, Write: true},
	} {
		if err := a.Access.RegisterAction(action); err != nil {
			return err
		}
	}
	ws := r.Workspace("/api/watchet/w/{ws}")
	ws.Handle("POST /sites", sitesManage, a.createSite, httpx.BodyLimit(160<<10),
		httpx.Open("Create a site"), httpx.Takes(append(sites.SiteFields(), "rid")...))
	ws.Handle("POST /sites/bulk", sitesManage, a.bulkSites,
		httpx.Open("Move, pause, resume, mute, unmute or delete up to 100 sites"))
	ws.Handle("PATCH /sites/{id}", sitesManage, a.patchSite, httpx.BodyLimit(160<<10),
		httpx.Open("Change a site, or mute it with muted_until_ms"), httpx.Takes(sites.SiteFields()...))
	ws.Handle("DELETE /sites/{id}", sitesManage, a.deleteSite,
		httpx.Open("Delete a site"))
	ws.Handle("POST /sites/{id}/pause", sitesManage, a.pauseSite,
		httpx.Open("Pause a site"))
	ws.Handle("POST /sites/{id}/resume", sitesManage, a.resumeSite,
		httpx.Open("Resume a site"))
	ws.Handle("POST /ssl", sitesManage, a.createTarget,
		httpx.Open("Create a certificate host"), httpx.Takes(sites.TargetFields(true)...))
	ws.Handle("POST /ssl/bulk", sitesManage, a.bulkTargets,
		httpx.Open("Move, pause, resume, mute, unmute or delete up to 100 certificate hosts"))
	ws.Handle("PATCH /ssl/{id}", sitesManage, a.patchTarget,
		httpx.Open("Change a certificate host"), httpx.Takes(sites.TargetFields(false)...))
	ws.Handle("DELETE /ssl/{id}", sitesManage, a.deleteTarget,
		httpx.Open("Delete a certificate host"))
	return nil
}

func (a Routes) createSite(w http.ResponseWriter, r *http.Request) error {
	if err := a.writeLimit(r, siteWrite); err != nil {
		return err
	}
	input, err := httpx.Decode[sites.Fields](r)
	if err != nil {
		return err
	}
	lookup := a.Sites.LookupHost(r.Context(), input)
	return a.write(w, r, manageSite, http.StatusCreated, func(ctx context.Context, tx *db.Tx, ws, actor string) (any, error) {
		site, err := a.Sites.CreateSite(ctx, tx, a.Quota, ws, actor, input, lookup)
		if err != nil {
			return nil, err
		}
		return a.Sites.ViewSite(ctx, tx, ws, site)
	})
}

func (a Routes) patchSite(w http.ResponseWriter, r *http.Request) error {
	if err := a.writeLimit(r, siteWrite); err != nil {
		return err
	}
	input, err := httpx.Decode[sites.Fields](r)
	if err != nil {
		return err
	}
	lookup := a.Sites.LookupHost(r.Context(), input)
	return a.write(w, r, manageSite, http.StatusOK, func(ctx context.Context, tx *db.Tx, ws, actor string) (any, error) {
		site, err := a.Sites.PatchSite(ctx, tx, ws, actor, r.PathValue("id"), input, lookup)
		if err != nil {
			return nil, err
		}
		return a.Sites.ViewSite(ctx, tx, ws, site)
	})
}

func (a Routes) deleteSite(w http.ResponseWriter, r *http.Request) error {
	return a.write(w, r, manageSite, http.StatusNoContent, func(ctx context.Context, tx *db.Tx, ws, actor string) (any, error) {
		return nil, a.Sites.DeleteSite(ctx, tx, ws, actor, r.PathValue("id"))
	})
}

func (a Routes) pauseSite(w http.ResponseWriter, r *http.Request) error {
	return a.setPaused(w, r, true)
}

func (a Routes) resumeSite(w http.ResponseWriter, r *http.Request) error {
	return a.setPaused(w, r, false)
}

func (a Routes) setPaused(w http.ResponseWriter, r *http.Request, pause bool) error {
	return a.write(w, r, manageSite, http.StatusOK, func(ctx context.Context, tx *db.Tx, ws, actor string) (any, error) {
		site, err := a.Sites.PauseSite(ctx, tx, ws, actor, r.PathValue("id"), pause)
		if err != nil {
			return nil, err
		}
		return a.Sites.ViewSite(ctx, tx, ws, site)
	})
}

func (a Routes) createTarget(w http.ResponseWriter, r *http.Request) error {
	if err := a.writeLimit(r, sslWrite); err != nil {
		return err
	}
	input, err := httpx.Decode[sites.Fields](r)
	if err != nil {
		return err
	}
	return a.write(w, r, manageSSL, http.StatusCreated, func(ctx context.Context, tx *db.Tx, ws, actor string) (any, error) {
		target, err := a.Sites.CreateTarget(ctx, tx, a.Quota, ws, actor, input)
		if err != nil {
			return nil, err
		}
		return a.Sites.ViewTarget(ctx, tx, ws, target)
	})
}

func (a Routes) patchTarget(w http.ResponseWriter, r *http.Request) error {
	if err := a.writeLimit(r, sslWrite); err != nil {
		return err
	}
	input, err := httpx.Decode[sites.Fields](r)
	if err != nil {
		return err
	}
	return a.write(w, r, manageSSL, http.StatusOK, func(ctx context.Context, tx *db.Tx, ws, actor string) (any, error) {
		target, err := a.Sites.PatchTarget(ctx, tx, ws, actor, r.PathValue("id"), input)
		if err != nil {
			return nil, err
		}
		return a.Sites.ViewTarget(ctx, tx, ws, target)
	})
}

func (a Routes) deleteTarget(w http.ResponseWriter, r *http.Request) error {
	return a.write(w, r, manageSSL, http.StatusNoContent, func(ctx context.Context, tx *db.Tx, ws, actor string) (any, error) {
		return nil, a.Sites.DeleteTarget(ctx, tx, ws, actor, r.PathValue("id"))
	})
}

func (a Routes) write(w http.ResponseWriter, r *http.Request, action string, status int,
	fn func(context.Context, *db.Tx, string, string) (any, error),
) error {
	ctx := r.Context()
	ws, _, _ := access.WorkspaceFrom(ctx)
	user, _ := access.UserFrom(ctx)
	var out any
	if err := a.DB.Write(ctx, func(tx *db.Tx) error {
		if err := a.Access.Require(ctx, tx, action, ws.ID); err != nil {
			return err
		}
		var err error
		out, err = fn(ctx, tx, ws.ID, user.ID)
		return err
	}); err != nil {
		return found(err)
	}
	if status == http.StatusNoContent {
		w.WriteHeader(status)
		return nil
	}
	return httpx.JSON(w, status, out)
}

func found(err error) error {
	if errors.Is(err, db.ErrNotFound) {
		return &httpx.Error{Status: 404, Code: "not_found", Message: "not found"}
	}
	return err
}
