// Package api serves the workspace-scoped server metrics reads.
package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/hostmetrics"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
)

type Routes struct {
	Metrics *hostmetrics.Service
	Clock   clock.Clock
}

func (a Routes) Register(r *httpx.Router) {
	ws := r.Workspace("/api/watchet/w/{ws}")
	ws.Handle("GET /servers/live", access.Member, a.live)
	ws.Handle("GET /servers/sparklines", access.Member, a.sparklines)
	ws.Handle("GET /servers/{id}/latest", access.Member, a.latest)
	ws.Handle("GET /servers/{id}/metrics", access.Member, a.series, httpx.Deadline(5*time.Second))
	ws.Handle("GET /servers/{id}/metrics/disks", access.Member, a.disks, httpx.Deadline(5*time.Second))
	ws.Handle("GET /servers/{id}/metrics/temperatures", access.Member, a.temperatures, httpx.Deadline(5*time.Second))
}

func (a Routes) live(w http.ResponseWriter, r *http.Request) error {
	ws, _, _ := access.WorkspaceFrom(r.Context())
	result, err := a.Metrics.Live(r.Context(), ws.ID)
	return respond(w, result, err)
}

func (a Routes) latest(w http.ResponseWriter, r *http.Request) error {
	ws, _, _ := access.WorkspaceFrom(r.Context())
	result, err := a.Metrics.Latest(r.Context(), ws.ID, r.PathValue("id"))
	return respond(w, result, err)
}

func (a Routes) sparklines(w http.ResponseWriter, r *http.Request) error {
	ws, _, _ := access.WorkspaceFrom(r.Context())
	query := r.URL.Query()
	ids := strings.Split(query.Get("ids"), ",")
	minutes := 60
	if query.Has("minutes") {
		var err error
		minutes, err = strconv.Atoi(query.Get("minutes"))
		if err != nil {
			return respond(w, nil, hostmetrics.ErrQuery)
		}
	}
	result, err := a.Metrics.Sparklines(r.Context(), ws.ID, ids, minutes)
	return respond(w, result, err)
}

func (a Routes) series(w http.ResponseWriter, r *http.Request) error {
	ws, _, _ := access.WorkspaceFrom(r.Context())
	query, err := a.seriesQuery(r)
	if err != nil {
		return respond(w, nil, err)
	}
	result, err := a.Metrics.Series(r.Context(), ws.ID, r.PathValue("id"), query)
	return respond(w, result, err)
}

func (a Routes) disks(w http.ResponseWriter, r *http.Request) error {
	ws, _, _ := access.WorkspaceFrom(r.Context())
	query, err := a.seriesQuery(r)
	if err != nil {
		return respond(w, nil, err)
	}
	result, err := a.Metrics.DiskSeries(r.Context(), ws.ID, r.PathValue("id"), query)
	return respond(w, result, err)
}

func (a Routes) temperatures(w http.ResponseWriter, r *http.Request) error {
	ws, _, _ := access.WorkspaceFrom(r.Context())
	query, err := a.seriesQuery(r)
	if err != nil {
		return respond(w, nil, err)
	}
	result, err := a.Metrics.TempSeries(r.Context(), ws.ID, r.PathValue("id"), query)
	return respond(w, result, err)
}

func (a Routes) seriesQuery(r *http.Request) (hostmetrics.SeriesQuery, error) {
	params := r.URL.Query()
	query := hostmetrics.SeriesQuery{Res: params.Get("res"), To: a.Clock.Now().UnixMilli()}
	var err error
	if params.Has("to") {
		query.To, err = strconv.ParseInt(params.Get("to"), 10, 64)
		if err != nil {
			return query, hostmetrics.ErrQuery
		}
	}
	query.From = query.To - time.Hour.Milliseconds()
	if params.Has("from") {
		query.From, err = strconv.ParseInt(params.Get("from"), 10, 64)
		if err != nil {
			return query, hostmetrics.ErrQuery
		}
	}
	if params.Has("fields") {
		query.Fields = strings.Split(params.Get("fields"), ",")
	}
	return query, nil
}

func respond(w http.ResponseWriter, value any, err error) error {
	switch {
	case err == nil:
		return httpx.JSON(w, http.StatusOK, value)
	case errors.Is(err, hostmetrics.ErrQuery):
		return &httpx.Error{Status: http.StatusBadRequest, Code: "bad_request", Message: "invalid metrics query"}
	case errors.Is(err, db.ErrNotFound):
		return &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "not found"}
	case errors.Is(err, context.DeadlineExceeded):
		return &httpx.Error{Status: http.StatusServiceUnavailable, Code: "busy", Message: "metrics read timed out"}
	default:
		return err
	}
}
