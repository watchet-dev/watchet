package api

import (
	"cmp"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/watchet-dev/watchet/internal/hub/backups"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
)

func listFilter(r *http.Request, allowServer, allowStatus bool, order string) (httpx.Page, backups.ListFilter, error) {
	page, err := httpx.ParsePage(r)
	if err != nil {
		return page, backups.ListFilter{}, err
	}
	params := r.URL.Query()
	f := backups.ListFilter{Limit: page.Limit + 1}
	for key, values := range params {
		switch key {
		case "server":
			if !allowServer || len(values) != 1 || values[0] == "" {
				return page, f, badRequest()
			}
			f.Server = values[0]
		case "status":
			if !allowStatus || len(values) != 1 || !slices.Contains([]string{"all", "enabled", "disabled", "failed", "missed"}, values[0]) {
				return page, f, badRequest()
			}
			f.Status = values[0]
		case "cursor", "limit":
		default:
			return page, f, badRequest()
		}
	}
	if !page.HasCursor() {
		return page, f, nil
	}
	switch order {
	case "source":
		err = page.DecodeCursor(&f.AfterServer, &f.AfterSource, &f.AfterID)
	case "repo":
		err = page.DecodeCursor(&f.AfterServer, &f.AfterID)
	default:
		err = page.DecodeCursor(&f.BeforeMS, &f.AfterID)
	}
	if err != nil || f.AfterID == "" {
		return page, f, badRequest()
	}
	return page, f, nil
}

func writePage[T any](w http.ResponseWriter, page httpx.Page, rows []T, err error, key func(T) []any) error {
	if err != nil {
		return respond(w, http.StatusOK, nil, err)
	}
	return httpx.WritePage(w, page, rows, key)
}

// maxBatchIDs caps the ids of one batch read (owner, 2026-12-12).
const maxBatchIDs = 50

func (a *Routes) recentRuns(w http.ResponseWriter, r *http.Request) error {
	params := r.URL.Query()
	ids := strings.Split(params.Get("job_ids"), ",")
	limit, err := strconv.Atoi(cmp.Or(params.Get("limit"), "14"))
	if err != nil || limit < 1 || limit > 50 || len(ids) > maxBatchIDs || slices.Contains(ids, "") {
		return badRequest()
	}
	for key, values := range params {
		if key != "job_ids" && key != "limit" || len(values) != 1 {
			return badRequest()
		}
	}
	ctx := r.Context()
	runs, err := a.Backups.RecentRuns(ctx, workspace(ctx), ids, limit)
	return respond(w, http.StatusOK, runs, err)
}

func (a *Routes) sources(w http.ResponseWriter, r *http.Request) error {
	page, f, err := listFilter(r, true, false, "source")
	if err != nil {
		return err
	}
	ctx := r.Context()
	rows, err := a.Backups.ListSources(ctx, workspace(ctx), f)
	return writePage(w, page, rows, err, func(v backups.SourceView) []any { return []any{v.ServerName, v.Name, v.ID} })
}

func (a *Routes) jobs(w http.ResponseWriter, r *http.Request) error {
	page, f, err := listFilter(r, true, true, "source")
	if err != nil {
		return err
	}
	ctx := r.Context()
	rows, err := a.Backups.ListJobs(ctx, workspace(ctx), f)
	return writePage(w, page, rows, err, func(v backups.JobView) []any { return []any{v.ServerName, v.Source.Name, v.ID} })
}

func (a *Routes) job(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	value, err := a.Backups.JobView(ctx, a.DB.Reader(), workspace(ctx), r.PathValue("id"))
	return respond(w, http.StatusOK, value, err)
}

func (a *Routes) runs(w http.ResponseWriter, r *http.Request) error {
	page, f, err := listFilter(r, false, false, "time")
	if err != nil {
		return err
	}
	ctx := r.Context()
	rows, err := a.Backups.ListRuns(ctx, workspace(ctx), r.PathValue("id"), f)
	return writePage(w, page, rows, err, func(v backups.Run) []any { return []any{v.CreatedMS, v.ID} })
}

func (a *Routes) repos(w http.ResponseWriter, r *http.Request) error {
	page, f, err := listFilter(r, true, false, "repo")
	if err != nil {
		return err
	}
	ctx := r.Context()
	rows, err := a.Backups.ListRepos(ctx, workspace(ctx), f)
	return writePage(w, page, rows, err, func(v backups.RepoView) []any { return []any{v.ServerName, v.ID} })
}

func (a *Routes) jobSnapshots(w http.ResponseWriter, r *http.Request) error {
	return a.snapshots(w, r, r.PathValue("id"), "")
}

func (a *Routes) repoSnapshots(w http.ResponseWriter, r *http.Request) error {
	return a.snapshots(w, r, "", r.PathValue("id"))
}

func (a *Routes) snapshots(w http.ResponseWriter, r *http.Request, job, repo string) error {
	page, f, err := listFilter(r, false, false, "time")
	if err != nil {
		return err
	}
	ctx := r.Context()
	rows, err := a.Backups.ListSnapshots(ctx, workspace(ctx), job, repo, f)
	return writePage(w, page, rows, err, func(v backups.Snapshot) []any { return []any{v.TimeMS, v.SnapshotID} })
}

func (a *Routes) workspaceStorage(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	value, err := a.Backups.WorkspaceUsage(ctx, workspace(ctx))
	return respond(w, http.StatusOK, value, err)
}

// hubStorage is the hub's backup storage: the disk, the hub bucket and the move (S14-API-6).
func (a *Routes) hubStorage(w http.ResponseWriter, r *http.Request) error {
	usage, err := a.Backups.HubUsage()
	if err != nil {
		return err
	}
	move, err := a.Backups.MoveStatus(r.Context())
	value := struct {
		backups.HubUsage
		HubBucket *backups.HubBucketStatus `json:"hub_bucket"`
		Move      *backups.MoveStatus      `json:"move"`
	}{usage, a.Backups.HubBucketStatus(), move}
	return respond(w, http.StatusOK, value, err)
}
