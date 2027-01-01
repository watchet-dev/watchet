// Package api serves the routes of uptime reports and their schedules (Stage 21).
package api

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/auth"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/ratelimit"
	"github.com/watchet-dev/watchet/internal/hub/reports"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

const (
	manageAction = "reports.manage"
	maxDays      = 366
)

// manage guards every change of a schedule (S21-API-1).
var manage = access.Permitted(workspaces.PermStatusManage)

// Routes holds the services of the report routes.
type Routes struct {
	DB      *db.DB
	Clock   clock.Clock
	Access  *access.Service
	Reports *reports.Service

	sendLimit *ratelimit.Limiter
}

// Register installs the actions and routes.
func (a Routes) Register(r *httpx.Router) error {
	for _, action := range []access.Action{
		{Name: "reports.list", Policy: access.Member, Workspace: true},
		{Name: manageAction, Policy: manage, Workspace: true, Write: true},
	} {
		if err := a.Access.RegisterAction(action); err != nil {
			return err
		}
	}
	a.sendLimit = ratelimit.New(a.Clock, ratelimit.Rule{Name: "reports.send", Events: 10, Burst: 10, Per: time.Minute}, 4096)
	ws := r.Workspace("/api/watchet/w/{ws}")
	ws.Handle("GET /reports/sla", access.Member, a.sla,
		httpx.Open("Uptime report of a period", "from", "to", "time_zone", "group", "sites"))
	ws.Handle("GET /reports/sla.csv", access.Member, a.csv,
		httpx.Open("Uptime report of a period as CSV", "from", "to", "time_zone", "group", "sites"))
	ws.Handle("POST /reports/send", manage, a.sendOnce)
	ws.Handle("GET /report-schedules", access.Member, a.list,
		httpx.Open("List report schedules"))
	ws.Handle("POST /report-schedules", manage, a.create)
	ws.Handle("PATCH /report-schedules/{id}", manage, a.update)
	ws.Handle("DELETE /report-schedules/{id}", manage, a.remove)
	ws.Handle("POST /report-schedules/{id}/send", manage, a.send)
	return nil
}

func invalid(field string) *httpx.Error {
	return &httpx.Error{
		Status: http.StatusBadRequest, Code: "validation", Message: "invalid fields",
		Fields: httpx.FieldErrors{field: {Code: "invalid", Message: "expected 1 to 366 days as YYYY-MM-DD in a time zone"}},
	}
}

// daysOf reads the whole days of a report in a time zone.
func daysOf(from, to, zone string) (p reports.Period, err error) {
	if httpx.TimeZoneError(zone) != nil {
		return p, invalid("time_zone")
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return p, invalid("time_zone")
	}
	first, err := time.Parse(time.DateOnly, from)
	if err != nil {
		return p, invalid("from")
	}
	last, err := time.Parse(time.DateOnly, to)
	if err != nil || last.Before(first) || !last.Before(first.AddDate(0, 0, maxDays)) {
		return p, invalid("to")
	}
	return reports.Days(first, last, loc), nil
}

// parse reads the sites and the days of a report from the query.
func parse(query url.Values) (scope reports.Scope, p reports.Period, err error) {
	if p, err = daysOf(query.Get("from"), query.Get("to"), cmp.Or(query.Get("time_zone"), "UTC")); err != nil {
		return scope, p, err
	}
	scope.Scope = reports.All
	if group := query.Get("group"); group != "" {
		scope.Scope, scope.GroupID = reports.Group, &group
	} else if ids := query.Get("sites"); ids != "" {
		scope.Scope, scope.SiteIDs = reports.Chosen, strings.Split(ids, ",")
	}
	errs := httpx.FieldErrors{}
	if scope.Check(errs); len(errs) > 0 {
		return scope, p, &httpx.Error{Status: http.StatusBadRequest, Code: "validation", Message: "invalid fields", Fields: errs}
	}
	return scope, p, nil
}

func (a Routes) build(r *http.Request) (reports.Report, error) {
	scope, period, err := parse(r.URL.Query())
	if err != nil {
		return reports.Report{}, err
	}
	ws, _, _ := access.WorkspaceFrom(r.Context())
	return a.Reports.Build(r.Context(), a.DB.Reader(), ws.ID, scope, period)
}

func (a Routes) sla(w http.ResponseWriter, r *http.Request) error {
	report, err := a.build(r)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, report)
}

func (a Routes) csv(w http.ResponseWriter, r *http.Request) error {
	report, err := a.build(r)
	if err != nil {
		return err
	}
	file, err := report.CSV()
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+report.FileName()+`"`)
	w.Header().Set("Cache-Control", "no-store")
	r.Header.Del("Range")
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(file))
	return nil
}

func (a Routes) list(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	ws, _, _ := access.WorkspaceFrom(ctx)
	items, err := a.Reports.List(ctx, a.DB.Reader(), ws.ID)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, struct {
		Items []reports.Schedule `json:"items"`
	}{items})
}

func (a Routes) create(w http.ResponseWriter, r *http.Request) error {
	in, err := httpx.Decode[reports.Input](r)
	if err != nil {
		return err
	}
	return a.schedule(w, r, http.StatusCreated, func(ctx context.Context, tx *db.Tx, ws, actor string) (string, error) {
		return a.Reports.Create(ctx, tx, ws, actor, in)
	})
}

func (a Routes) update(w http.ResponseWriter, r *http.Request) error {
	in, err := httpx.Decode[reports.Input](r)
	if err != nil {
		return err
	}
	id := r.PathValue("id")
	return a.schedule(w, r, http.StatusOK, func(ctx context.Context, tx *db.Tx, ws, actor string) (string, error) {
		return id, a.Reports.Update(ctx, tx, ws, actor, id, in)
	})
}

// schedule runs a change and answers with the schedule it left.
func (a Routes) schedule(w http.ResponseWriter, r *http.Request, code int,
	fn func(ctx context.Context, tx *db.Tx, ws, actor string) (string, error),
) error {
	var out reports.Schedule
	err := a.write(r, func(ctx context.Context, tx *db.Tx, ws, actor string) error {
		id, err := fn(ctx, tx, ws, actor)
		if err != nil {
			return err
		}
		out, err = a.Reports.Get(ctx, tx, ws, id)
		return err
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, code, out)
}

func (a Routes) remove(w http.ResponseWriter, r *http.Request) error {
	return a.quiet(w, r, func(ctx context.Context, tx *db.Tx, ws, actor string) error {
		return a.Reports.Delete(ctx, tx, ws, actor, r.PathValue("id"))
	})
}

type sendInput struct {
	RID *string `json:"rid"`
}

// Validate checks the request id.
func (i sendInput) Validate() httpx.FieldErrors {
	errs := httpx.FieldErrors{}
	errs.Add("rid", httpx.RIDError(i.RID))
	return errs
}

func (a Routes) send(w http.ResponseWriter, r *http.Request) error {
	in, err := httpx.Decode[sendInput](r)
	if err != nil {
		return err
	}
	return a.deliver(w, r, in.RID, func(ctx context.Context, ws string) (reports.Sending, error) {
		return a.Reports.Prepare(ctx, ws, r.PathValue("id"))
	})
}

func (a Routes) sendOnce(w http.ResponseWriter, r *http.Request) error {
	in, err := httpx.Decode[reports.Once](r)
	if err != nil {
		return err
	}
	period, err := daysOf(in.From, in.To, in.TimeZone)
	if err != nil {
		return err
	}
	return a.deliver(w, r, in.RID, func(ctx context.Context, ws string) (reports.Sending, error) {
		return a.Reports.PrepareOnce(ctx, ws, in, period)
	})
}

// deliver computes a report outside the write and queues it. A workspace may do so ten times a minute (S21-SCH-7).
func (a Routes) deliver(w http.ResponseWriter, r *http.Request, rid *string,
	prepare func(ctx context.Context, ws string) (reports.Sending, error),
) error {
	ws, _, _ := access.WorkspaceFrom(r.Context())
	if allowed, retry := a.sendLimit.Allow(ws.ID); !allowed {
		return auth.RateLimited{RetryAfter: retry}
	}
	sending, err := prepare(r.Context(), ws.ID)
	if err != nil {
		return found(err)
	}
	return a.quiet(w, r, func(ctx context.Context, tx *db.Tx, _, actor string) error {
		return a.Reports.Send(ctx, tx, actor, sending, rid)
	})
}

func (a Routes) quiet(w http.ResponseWriter, r *http.Request, fn func(ctx context.Context, tx *db.Tx, ws, actor string) error) error {
	err := a.write(r, fn)
	if err == nil {
		w.WriteHeader(http.StatusNoContent)
	}
	return err
}

func (a Routes) write(r *http.Request, fn func(ctx context.Context, tx *db.Tx, ws, actor string) error) error {
	ctx := r.Context()
	ws, _, _ := access.WorkspaceFrom(ctx)
	user, _ := access.UserFrom(ctx)
	return found(a.DB.Write(ctx, func(tx *db.Tx) error {
		if err := a.Access.Require(ctx, tx, manageAction, ws.ID); err != nil {
			return err
		}
		return fn(ctx, tx, ws.ID, user.ID)
	}))
}

func found(err error) error {
	if errors.Is(err, db.ErrNotFound) {
		return &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "not found"}
	}
	return err
}
