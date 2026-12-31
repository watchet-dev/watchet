package api

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/errtrack"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
)

func (a Routes) listProjects(w http.ResponseWriter, r *http.Request) error {
	page, err := httpx.ParsePage(r)
	if err != nil {
		return err
	}
	var name, id string
	if page.HasCursor() {
		if err := page.DecodeCursor(&name, &id); err != nil {
			return err
		}
	}
	ctx := r.Context()
	projects, err := a.Errors.ListProjects(ctx, workspace(ctx), name, id, page.Limit+1)
	if err != nil {
		return err
	}
	for i := range projects {
		a.dsn(&projects[i].Project)
	}
	return httpx.WritePage(w, page, projects, func(p errtrack.ProjectDetail) []any { return []any{p.Name, p.ID} })
}

func (a Routes) projectDetail(ctx context.Context, q db.Querier, ws, id string) (errtrack.ProjectDetail, error) {
	p, err := a.Errors.ProjectDetail(ctx, q, ws, id)
	if err == nil {
		a.dsn(&p.Project)
	}
	return p, err
}

func (a Routes) getProject(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	p, err := a.projectDetail(ctx, nil, workspace(ctx), r.PathValue("id"))
	return respond(w, 200, p, err)
}

// maxBatchIDs caps the ids of one batch read, as in the sites routes.
const maxBatchIDs = 50

func (a Routes) projectHistograms(w http.ResponseWriter, r *http.Request) error {
	ids := strings.Split(r.URL.Query().Get("ids"), ",")
	if len(ids) > maxBatchIDs || slices.Contains(ids, "") {
		return badQuery()
	}
	ctx := r.Context()
	out, err := a.Errors.ProjectHistograms(ctx, workspace(ctx), ids)
	return respond(w, 200, out, err)
}

func (a Routes) createProject(w http.ResponseWriter, r *http.Request) error {
	b, err := httpx.Decode[createBody](r)
	if err != nil {
		return err
	}
	x := b.changes()
	return a.write(w, r, manage, 201, func(ctx context.Context, tx *db.Tx, ws string) (any, error) {
		id, err := a.Errors.CreateProject(ctx, tx, a.Quota, ws, x, b.RID)
		if err != nil {
			return nil, err
		}
		return a.projectDetail(ctx, tx, ws, id)
	})
}

func (a Routes) patchProject(w http.ResponseWriter, r *http.Request) error {
	b, err := httpx.Decode[projectBody](r)
	if err != nil {
		return err
	}
	x, id := b.changes(), r.PathValue("id")
	return a.write(w, r, manage, 200, func(ctx context.Context, tx *db.Tx, ws string) (any, error) {
		if err := a.Errors.UpdateProject(ctx, tx, ws, id, x); err != nil {
			return nil, err
		}
		return a.projectDetail(ctx, tx, ws, id)
	})
}

func (a Routes) deleteProject(w http.ResponseWriter, r *http.Request) error {
	return a.write(w, r, remove, 204, func(ctx context.Context, tx *db.Tx, ws string) (any, error) {
		return nil, a.Errors.RemoveProject(ctx, tx, ws, r.PathValue("id"))
	})
}

func (a Routes) rotateKey(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	return a.write(w, r, rotate, 200, func(ctx context.Context, tx *db.Tx, ws string) (any, error) {
		if err := a.Errors.RotateKey(ctx, tx, ws, id); err != nil {
			return nil, err
		}
		return a.projectDetail(ctx, tx, ws, id)
	})
}
