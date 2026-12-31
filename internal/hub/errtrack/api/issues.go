package api

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/errtrack"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
)

func (a Routes) listIssues(w http.ResponseWriter, r *http.Request) error {
	page, err := httpx.ParsePage(r)
	if err != nil {
		return err
	}
	query := r.URL.Query()
	f := errtrack.IssueFilter{
		Project: query.Get("project"), Status: query.Get("status"), Level: query.Get("level"),
		Environment: query.Get("environment"), Release: query.Get("release"), Query: query.Get("q"), Limit: page.Limit + 1,
	}
	if !validQuery(query, "project", "status", "level", "environment", "release", "q") ||
		query.Has("status") && !oneOf("unresolved", "resolved", "ignored", "all")(f.Status) ||
		query.Has("level") && !oneOf(levels...)(f.Level) || len(f.Query) > 100 ||
		len(f.Environment) > 200 || len(f.Release) > 200 {
		return badQuery()
	}
	if f.Status == "" {
		f.Status = "unresolved"
	}
	if page.HasCursor() {
		if err := page.DecodeCursor(&f.BeforeTime, &f.BeforeID); err != nil {
			return err
		}
		if f.BeforeID == "" {
			return badQuery()
		}
	}
	ctx := r.Context()
	rows, err := a.Errors.ListIssues(ctx, workspace(ctx), f)
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return &httpx.Error{Status: 503, Code: "busy", Message: "busy"}
	}
	if err != nil {
		return respond(w, 200, nil, err)
	}
	return httpx.WritePage(w, page, rows, func(i errtrack.Issue) []any { return []any{i.LastSeen, i.ID} })
}

// releaseList is the answer of listReleases.
type releaseList struct {
	Items []errtrack.Release `json:"items"`
}

// listReleases answers without paging: the search narrows the list (S24-REL-4).
func (a Routes) listReleases(w http.ResponseWriter, r *http.Request) error {
	query := r.URL.Query()
	if !validQuery(query, "project", "q") || len(query.Get("q")) > 200 {
		return badQuery()
	}
	ctx := r.Context()
	list, err := a.Errors.ListReleases(ctx, workspace(ctx), query.Get("project"), query.Get("q"), 50)
	return respond(w, 200, releaseList{list}, err)
}

func validQuery(query url.Values, allowed ...string) bool {
	for _, key := range allowed {
		if query.Has(key) && (len(query[key]) != 1 || query.Get(key) == "") {
			return false
		}
	}
	return true
}

func badQuery() error {
	return &httpx.Error{Status: 400, Code: "bad_request", Message: "invalid request"}
}

func (a Routes) getIssue(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	i, err := a.Errors.GetIssue(ctx, workspace(ctx), r.PathValue("id"))
	return respond(w, 200, i, err)
}

func (a Routes) patchIssue(w http.ResponseWriter, r *http.Request) error {
	b, err := httpx.Decode[issueBody](r)
	if err != nil {
		return err
	}
	return a.write(w, r, triage, 200, func(ctx context.Context, tx *db.Tx, ws string) (any, error) {
		i, _, err := a.Errors.ChangeIssue(ctx, tx, ws, r.PathValue("id"), b.changes())
		return i, err
	})
}

func (a Routes) deleteIssue(w http.ResponseWriter, r *http.Request) error {
	return a.write(w, r, triage, 204, func(ctx context.Context, tx *db.Tx, ws string) (any, error) {
		return nil, a.Errors.RemoveIssue(ctx, tx, ws, r.PathValue("id"))
	})
}

func (a Routes) bulk(w http.ResponseWriter, r *http.Request) error {
	b, err := httpx.Decode[bulkBody](r)
	if err != nil {
		return err
	}
	if b.Action == bulkDelete {
		if err := access.MayDelete(r.Context()); err != nil {
			return err
		}
	}
	return a.write(w, r, triage, 200, func(ctx context.Context, tx *db.Tx, ws string) (any, error) {
		updated := 0
		for _, id := range b.IDs {
			changed := true
			var err error
			if b.Action == bulkDelete {
				err = a.Errors.RemoveIssue(ctx, tx, ws, id)
			} else {
				_, changed, err = a.Errors.ChangeIssue(ctx, tx, ws, id, errtrack.IssueChanges{Status: bulkStatuses[b.Action]})
			}
			if err != nil {
				return nil, err
			}
			if changed {
				updated++
			}
		}
		return struct {
			Updated int `json:"updated"`
		}{updated}, nil
	})
}

func (a Routes) listEvents(w http.ResponseWriter, r *http.Request) error {
	page, err := httpx.ParsePage(r)
	if err != nil {
		return err
	}
	var before int64
	var id string
	if page.HasCursor() {
		if err := page.DecodeCursor(&before, &id); err != nil {
			return err
		}
		if id == "" {
			return badQuery()
		}
	}
	ctx := r.Context()
	events, err := a.Errors.ListEvents(ctx, workspace(ctx), r.PathValue("id"), before, id, page.Limit+1)
	if err != nil {
		return respond(w, 200, nil, err)
	}
	return httpx.WritePage(w, page, events, func(e errtrack.EventItem) []any { return []any{e.TS, e.ID} })
}

func (a Routes) getEvent(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	out, err := a.Errors.GetEvent(ctx, workspace(ctx), r.PathValue("id"), r.PathValue("eventId"))
	return respond(w, 200, out, err)
}

func (a Routes) histogram(w http.ResponseWriter, r *http.Request) error {
	hours := 24
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || !validQuery(query, "hours") {
		return badQuery()
	}
	if query.Has("hours") {
		hours, err = strconv.Atoi(query.Get("hours"))
		if err != nil || hours < 1 || hours > 720 {
			return badQuery()
		}
	}
	ctx := r.Context()
	out, err := a.Errors.Histogram(ctx, workspace(ctx), r.PathValue("id"), hours)
	return respond(w, 200, out, err)
}
