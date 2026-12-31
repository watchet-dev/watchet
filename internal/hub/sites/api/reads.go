package api

import (
	"context"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/auth"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/ratelimit"
	"github.com/watchet-dev/watchet/internal/hub/sites"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

const (
	checkNowLimit = "sites.check_now"
	draftLimit    = "sites.test"
	sslNowLimit   = "ssl.check_now"
	siteWrite     = "sites.write"
	sslWrite      = "ssl.write"
)

// Register installs the complete Sites route group.
func (a *Routes) Register(r *httpx.Router, c clock.Clock) error {
	a.limits = make(map[string]*ratelimit.Limiter, 5)
	a.clock = c
	for _, name := range []string{checkNowLimit, draftLimit, sslNowLimit} {
		a.limits[name] = ratelimit.New(c, ratelimit.Rule{Name: name, Events: 10, Per: time.Minute}, 4096)
	}
	// Writes are limited per user and workspace, with a burst of one full default quota (S11-LIM-1).
	for _, name := range []string{siteWrite, sslWrite} {
		a.limits[name] = ratelimit.New(c, ratelimit.Rule{Name: name, Events: 10, Per: time.Minute, Burst: 20}, 4096)
	}
	// The write handlers copy the routes when they are registered, so the limiters exist before.
	if err := a.registerWrites(r); err != nil {
		return err
	}
	ws := r.Workspace("/api/watchet/w/{ws}")
	ws.Handle("GET /sites", access.Member, a.listSites,
		httpx.Open("List sites", "q", "status", "sort", "limit", "cursor"))
	ws.Handle("GET /sites/{id}", access.Member, a.getSite,
		httpx.Open("Read a site"))
	ws.Handle("GET /sites/{id}/checks", access.Member, a.checks,
		httpx.Open("List the checks of a site, newest first", "from", "to", "limit", "cursor"))
	ws.Handle("GET /sites/{id}/uptime", access.Member, a.uptime,
		httpx.Open("Uptime of a site by day", "days"))
	ws.Handle("GET /sites/{id}/latency", access.Member, a.latency,
		httpx.Open("Response times of a site", "range"))
	ws.Handle("GET /sites/sparklines", access.Member, a.sparklines)
	ws.Handle("GET /sites/uptime", access.Member, a.uptimeDays,
		httpx.Open("Uptime by day of several sites", "ids", "days"))
	ws.Handle("POST /sites/{id}/check-now", sitesManage, a.checkNow, httpx.Deadline(70*time.Second), httpx.LongWrite(75*time.Second),
		httpx.Open("Check a site now and wait for the result"))
	ws.Handle("POST /sites/test", sitesManage, a.testDraft, httpx.Deadline(70*time.Second), httpx.LongWrite(75*time.Second), httpx.BodyLimit(160<<10))
	ws.Handle("POST /sites/dns-records", sitesManage, a.dnsRecords, httpx.Deadline(70*time.Second), httpx.LongWrite(75*time.Second))
	ws.Handle("GET /ssl", access.Member, a.listTargets,
		httpx.Open("List certificate hosts", "state", "limit", "cursor"))
	ws.Handle("GET /ssl/{id}", access.Member, a.getTarget,
		httpx.Open("Read a certificate host"))
	ws.Handle("POST /ssl/{id}/check-now", sitesManage, a.checkTarget, httpx.Deadline(20*time.Second),
		httpx.Open("Check a certificate now and wait for the result"))
	return nil
}

// ReportLimits adds the sites endpoint rejections to the fixed metrics.
func (a *Routes) ReportLimits(counts map[string]uint64) {
	for _, limiter := range a.limits {
		limiter.Report(counts)
	}
}

func (a Routes) listSites(w http.ResponseWriter, r *http.Request) error {
	page, err := httpx.ParsePage(r)
	if err != nil {
		return err
	}
	query := r.URL.Query()
	f := sites.SiteFilter{Query: strings.ToLower(query.Get("q")), Status: query.Get("status"), Limit: page.Limit}
	order := query.Get("sort")
	f.OrderByStatus = order == "status"
	_, valid := sites.StatusRank(f.Status)
	if page.Limit > 100 || len(query.Get("q")) > 80 || f.Status != "" && !valid || order != "" && order != "name" && !f.OrderByStatus {
		return badQuery()
	}
	if page.HasCursor() {
		if f.OrderByStatus {
			err = page.DecodeCursor(&f.AfterRank, &f.AfterName, &f.AfterID)
		} else {
			err = page.DecodeCursor(&f.AfterName, &f.AfterID)
		}
		if err != nil {
			return err
		}
		if f.AfterID == "" || f.AfterRank < 0 || f.AfterRank > 4 {
			return badQuery()
		}
	}
	ctx := r.Context()
	ws, _, _ := access.WorkspaceFrom(ctx)
	items, err := a.Sites.ListSites(ctx, ws.ID, f)
	if err != nil {
		return err
	}
	return httpx.WritePage(w, page, items, func(s sites.SiteItem) []any {
		if f.OrderByStatus {
			rank, _ := sites.StatusRank(s.Status)
			return []any{rank, s.Name, s.ID}
		}
		return []any{s.Name, s.ID}
	})
}

func (a Routes) getSite(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	ws, _, _ := access.WorkspaceFrom(ctx)
	item, err := a.Sites.GetSite(ctx, ws.ID, r.PathValue("id"), managesSites(ctx))
	if err != nil {
		return found(err)
	}
	return httpx.JSON(w, 200, item)
}

// managesSites reports whether the caller holds sites.manage.
func managesSites(ctx context.Context) bool { return access.Allowed(ctx, workspaces.PermSitesManage) }

func (a Routes) checks(w http.ResponseWriter, r *http.Request) error {
	page, err := httpx.ParsePage(r)
	if err != nil {
		return err
	}
	from, err := millis(r, "from", math.MinInt64)
	if err != nil {
		return err
	}
	to, err := millis(r, "to", math.MaxInt64)
	if err != nil || to < from {
		return badQuery()
	}
	before := int64(math.MaxInt64)
	if page.HasCursor() {
		if err := page.DecodeCursor(&before); err != nil {
			return err
		}
	}
	ctx := r.Context()
	ws, _, _ := access.WorkspaceFrom(ctx)
	rows, err := a.Sites.ListChecks(ctx, ws.ID, r.PathValue("id"), from, to, before, page.Limit+1)
	if err != nil {
		return found(err)
	}
	return httpx.WritePage(w, page, rows, func(row sites.CheckView) []any { return []any{row.TSMS} })
}

func (a Routes) uptime(w http.ResponseWriter, r *http.Request) error {
	days, err := bounded(r, "days", 90, 90)
	if err != nil {
		return err
	}
	ctx := r.Context()
	ws, _, _ := access.WorkspaceFrom(ctx)
	item, err := a.Sites.SiteUptime(ctx, ws.ID, r.PathValue("id"), days)
	if err != nil {
		return found(err)
	}
	return httpx.JSON(w, 200, item)
}

func (a Routes) latency(w http.ResponseWriter, r *http.Request) error {
	name := r.URL.Query().Get("range")
	if !sites.ValidLatencyRange(name) {
		return badQuery()
	}
	ctx := r.Context()
	ws, _, _ := access.WorkspaceFrom(ctx)
	item, err := a.Sites.SiteLatency(ctx, ws.ID, r.PathValue("id"), name)
	if err != nil {
		return found(err)
	}
	return httpx.JSON(w, 200, item)
}

// maxBatchIDs caps the ids of one batch read (owner, 2026-12-12).
const maxBatchIDs = 50

func (a Routes) uptimeDays(w http.ResponseWriter, r *http.Request) error {
	ids := strings.Split(r.URL.Query().Get("ids"), ",")
	if len(ids) > maxBatchIDs || slices.Contains(ids, "") {
		return badQuery()
	}
	days, err := bounded(r, "days", 90, 90)
	if err != nil {
		return err
	}
	ctx := r.Context()
	ws, _, _ := access.WorkspaceFrom(ctx)
	items, err := a.Sites.UptimeDays(ctx, ws.ID, ids, days)
	if err != nil {
		return found(err)
	}
	return httpx.JSON(w, 200, items)
}

func (a Routes) sparklines(w http.ResponseWriter, r *http.Request) error {
	ids := strings.Split(r.URL.Query().Get("ids"), ",")
	if len(ids) > 100 || slices.Contains(ids, "") {
		return badQuery()
	}
	hours, err := bounded(r, "hours", 24, 168)
	if err != nil {
		return err
	}
	ctx := r.Context()
	ws, _, _ := access.WorkspaceFrom(ctx)
	items, err := a.Sites.Sparklines(ctx, ws.ID, ids, hours)
	if err != nil {
		return found(err)
	}
	return httpx.JSON(w, 200, items)
}

func (a Routes) listTargets(w http.ResponseWriter, r *http.Request) error {
	page, err := httpx.ParsePage(r)
	if err != nil {
		return err
	}
	f := sites.TargetFilter{State: r.URL.Query().Get("state"), AfterExpiry: math.MinInt64, Limit: page.Limit}
	if f.State != "" && !slices.Contains(sites.TargetStates(), f.State) {
		return badQuery()
	}
	if page.HasCursor() {
		if err := page.DecodeCursor(&f.AfterExpiry, &f.AfterHost, &f.AfterPort); err != nil {
			return err
		}
		if f.AfterHost == "" || f.AfterPort < 1 || f.AfterPort > 65535 {
			return badQuery()
		}
	}
	ctx := r.Context()
	ws, _, _ := access.WorkspaceFrom(ctx)
	rows, err := a.Sites.ListTargets(ctx, ws.ID, f)
	if err != nil {
		return err
	}
	return httpx.WritePage(w, page, rows, func(v sites.TargetView) []any {
		return []any{sites.TargetExpiryKey(v), v.Host, v.Port}
	})
}

func (a Routes) getTarget(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	ws, _, _ := access.WorkspaceFrom(ctx)
	item, err := a.Sites.GetTarget(ctx, ws.ID, r.PathValue("id"))
	if err != nil {
		return found(err)
	}
	return httpx.JSON(w, 200, item)
}

func (a Routes) checkNow(w http.ResponseWriter, r *http.Request) error {
	if err := a.limit(r, checkNowLimit); err != nil {
		return err
	}
	ctx := r.Context()
	ws, _, _ := access.WorkspaceFrom(ctx)
	result, err := a.Sites.CheckNow(ctx, ws.ID, r.PathValue("id"))
	if err != nil {
		return found(err)
	}
	return httpx.JSON(w, 200, result)
}

func (a Routes) testDraft(w http.ResponseWriter, r *http.Request) error {
	if err := a.limit(r, draftLimit); err != nil {
		return err
	}
	fields, err := httpx.Decode[sites.Fields](r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	ws, _, _ := access.WorkspaceFrom(ctx)
	result, err := a.Sites.TestDraft(ctx, ws.ID, fields)
	if err != nil {
		return found(err)
	}
	return httpx.JSON(w, 200, result)
}

func (a Routes) dnsRecords(w http.ResponseWriter, r *http.Request) error {
	if err := a.limit(r, draftLimit); err != nil {
		return err
	}
	fields, err := httpx.Decode[sites.Fields](r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	ws, _, _ := access.WorkspaceFrom(ctx)
	records, err := a.Sites.DNSRecords(ctx, ws.ID, fields)
	if err != nil {
		return found(err)
	}
	return httpx.JSON(w, 200, records)
}

func (a Routes) checkTarget(w http.ResponseWriter, r *http.Request) error {
	if err := a.limit(r, sslNowLimit); err != nil {
		return err
	}
	ctx := r.Context()
	ws, _, _ := access.WorkspaceFrom(ctx)
	item, err := a.Sites.CheckTarget(ctx, ws.ID, r.PathValue("id"))
	if err != nil {
		return found(err)
	}
	return httpx.JSON(w, 200, item)
}

func (a Routes) limit(r *http.Request, name string) error {
	user, _ := access.UserFrom(r.Context())
	if allowed, wait := a.limits[name].Allow(user.ID); !allowed {
		return auth.RateLimited{RetryAfter: wait}
	}
	return nil
}

// writeLimit counts a create or edit against the user's limit in this workspace (S11-LIM-1).
func (a Routes) writeLimit(r *http.Request, name string) error {
	user, _ := access.UserFrom(r.Context())
	ws, _, _ := access.WorkspaceFrom(r.Context())
	if allowed, wait := a.limits[name].Allow(user.ID + ":" + ws.ID); !allowed {
		return auth.RateLimited{RetryAfter: wait}
	}
	return nil
}

func badQuery() error {
	return &httpx.Error{Status: 400, Code: "bad_request", Message: "invalid query parameters"}
}

func millis(r *http.Request, name string, fallback int64) (int64, error) {
	values := r.URL.Query()[name]
	if len(values) == 0 {
		return fallback, nil
	}
	if len(values) == 1 {
		if value, err := strconv.ParseInt(values[0], 10, 64); err == nil {
			return value, nil
		}
	}
	return 0, badQuery()
}

func bounded(r *http.Request, name string, fallback, upper int) (int, error) {
	value, err := millis(r, name, int64(fallback))
	if err != nil || value < 1 || value > int64(upper) {
		return 0, badQuery()
	}
	return int(value), nil
}
