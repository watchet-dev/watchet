package api_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/jobs"
)

type view struct {
	ID             string              `json:"id"`
	Name           string              `json:"name"`
	ScheduleKind   string              `json:"schedule_kind"`
	PeriodS        int                 `json:"period_s"`
	Cron           string              `json:"cron"`
	TimeZone       string              `json:"time_zone"`
	GraceS         int                 `json:"grace_s"`
	Status         string              `json:"status"`
	Paused         bool                `json:"paused"`
	MutedUntilMS   *int64              `json:"muted_until_ms"`
	PingURL        *string             `json:"ping_url"`
	LastPingKind   *string             `json:"last_ping_kind"`
	LastDurationMS *int64              `json:"last_duration_ms"`
	NextDueMS      *int64              `json:"next_due_ms"`
	DeadlineMS     *int64              `json:"deadline_ms"`
	Uptime         map[string]*float64 `json:"uptime"`
}

type scenario struct {
	t    *testing.T
	h    *apptest.Hub
	f    apptest.Seed
	base string
}

func newScenario(t *testing.T, opts ...apptest.Option) scenario {
	t.Helper()
	h := apptest.New(t, append([]apptest.Option{apptest.WithAdmin()}, opts...)...)
	t.Cleanup(func() {
		if t.Failed() {
			t.Log(h.Logs())
		}
	})
	f := h.Seed()
	return scenario{t, h, f, "/api/watchet/w/" + f.W.Slug}
}

func want(t *testing.T, r *apptest.Response, status int, code string) {
	t.Helper()
	if r.Status() != status || r.Code() != code {
		t.Fatalf("HTTP %d %s, want %d %s: %s", r.Status(), r.Code(), status, code, r.Body())
	}
}

func (s scenario) create(body map[string]any) view {
	s.t.Helper()
	r := s.f.Dev.Do(http.MethodPost, s.base+"/heartbeats", body)
	want(s.t, r, 201, "")
	var v view
	r.Decode(&v)
	return v
}

func (s scenario) get(id string) view {
	s.t.Helper()
	r := s.f.Dev.Do(http.MethodGet, s.base+"/heartbeats/"+id, nil)
	want(s.t, r, 200, "")
	var v view
	r.Decode(&v)
	return v
}

// path turns a ping URL into its path on the test server.
func path(v view) string {
	_, p, _ := strings.Cut(*v.PingURL, "/ping/")
	return "/ping/" + p
}

type pingOpt func(*http.Request)

func fromIP(ip string) pingOpt { return func(r *http.Request) { r.Header.Set("X-Forwarded-For", ip) } }

func (s scenario) ping(method, target, body string, opts ...pingOpt) (int, string) {
	s.t.Helper()
	req, err := http.NewRequestWithContext(s.t.Context(), method, s.h.URL()+target, strings.NewReader(body))
	if err != nil {
		s.t.Fatal(err)
	}
	for _, opt := range opts {
		opt(req)
	}
	res, err := s.h.HTTPClient().Do(req)
	if err != nil {
		s.t.Fatal(err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		s.t.Fatal(err)
	}
	return res.StatusCode, string(data)
}

func (s scenario) okPing(method, target, body string, opts ...pingOpt) {
	s.t.Helper()
	if status, text := s.ping(method, target, body, opts...); status != 200 || text != "OK\n" && method != http.MethodHead {
		s.t.Fatalf("%s %s: %d %q", method, target, status, text)
	}
}

func (s scenario) count(query string, args ...any) int {
	s.t.Helper()
	return len(s.h.Read(s.t, query, args...))
}

func (s scenario) deadlines() {
	s.t.Helper()
	stop := time.Now().Add(30 * time.Second)
	for {
		err := s.h.RunJob("heartbeat_deadlines")
		if !errors.Is(err, jobs.ErrRunning) || time.Now().After(stop) {
			if err != nil {
				s.t.Fatal(err)
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (s scenario) openIncidents(id string) []map[string]any {
	s.t.Helper()
	return s.h.Read(s.t, `SELECT cause,last_reason,event_count FROM incidents WHERE source_type='heartbeat' AND source_id=? AND state='open'`, id)
}

var minute = map[string]any{"name": "Nightly", "period_s": 60, "grace_s": 60}

func TestS10_HB_1_S10_API_2_Configuration(t *testing.T) {
	s := newScenario(t)
	v := s.create(map[string]any{"name": "  Backup  "})
	if v.Name != "Backup" || v.ScheduleKind != "period" || v.PeriodS != 86400 || v.GraceS != 3600 || v.Status != "new" || v.Cron != "" {
		t.Fatalf("defaults: %+v", v)
	}
	cron := s.create(map[string]any{"name": "Cron", "schedule_kind": "cron", "cron": "30  3 * * *", "time_zone": "Europe/Berlin", "grace_s": 600})
	// The name limit counts characters, as the form and the database do.
	s.create(map[string]any{"name": strings.Repeat("я", 80)})
	if cron.Cron != "30 3 * * *" || cron.PeriodS != 0 || cron.TimeZone != "Europe/Berlin" {
		t.Fatalf("cron: %+v", cron)
	}
	for _, tc := range []struct {
		body  map[string]any
		field string
	}{
		{map[string]any{"name": ""}, "name"},
		{map[string]any{"name": strings.Repeat("я", 81)}, "name"},
		{map[string]any{"name": "x", "period_s": 59}, "period_s"},
		{map[string]any{"name": "x", "grace_s": 2678401}, "grace_s"},
		{map[string]any{"name": "x", "cron": "* * * * *"}, "cron"},
		{map[string]any{"name": "x", "schedule_kind": "cron", "cron": "61 * * * *", "time_zone": "UTC"}, "cron"},
		{map[string]any{"name": "x", "schedule_kind": "cron", "cron": "0 0 30 2 *", "time_zone": "UTC"}, "cron"},
		{map[string]any{"name": "x", "schedule_kind": "cron", "cron": "0 3 * * *", "time_zone": "Mars/Base"}, "time_zone"},
		{map[string]any{"name": "x", "schedule_kind": "cron", "cron": "0 3 * * *", "time_zone": "UTC", "period_s": 60}, "period_s"},
		{map[string]any{"name": "x", "schedule_kind": "weekly"}, "schedule_kind"},
		{map[string]any{"name": "x", "muted_until_ms": 1}, "muted_until_ms"},
	} {
		r := s.f.Dev.Do(http.MethodPost, s.base+"/heartbeats", tc.body)
		want(t, r, 400, "validation")
		if !r.Contains(`"` + tc.field + `"`) {
			t.Errorf("%v: %s", tc.body, r.Body())
		}
	}
	want(t, s.f.Dev.Do(http.MethodPost, s.base+"/heartbeats", map[string]any{"name": "x", "token": "mine"}), 400, "bad_request")
	r := s.f.Dev.Do(http.MethodPatch, s.base+"/heartbeats/"+cron.ID, map[string]any{"schedule_kind": "period", "period_s": 300})
	want(t, r, 200, "")
	var switched view
	r.Decode(&switched)
	if switched.ScheduleKind != "period" || switched.PeriodS != 300 || switched.Cron != "" || switched.TimeZone != "" || switched.GraceS != 600 {
		t.Fatalf("switch to period: %+v", switched)
	}
	want(t, s.f.Obs.Do(http.MethodPatch, s.base+"/heartbeats/"+cron.ID, map[string]any{"name": "y"}), 403, "forbidden")
	want(t, s.f.Other.Do(http.MethodGet, "/api/watchet/w/"+s.f.W2.Slug+"/heartbeats/"+cron.ID, nil), 404, "not_found")
	want(t, s.f.Dev.Do(http.MethodDelete, s.base+"/heartbeats/"+v.ID, nil), 204, "")
	for _, action := range []string{"heartbeat.create", "heartbeat.update", "heartbeat.delete"} {
		if s.count(`SELECT 1 FROM audit_log WHERE action=?`, action) == 0 {
			t.Errorf("no %s audit entry", action)
		}
	}
}

func TestS10_HB_2_S10_HB_3_S10_HB_4_TokenAndURL(t *testing.T) {
	s := newScenario(t)
	v := s.create(minute)
	if v.PingURL == nil || !regexp.MustCompile(`^`+regexp.QuoteMeta(s.h.URL())+`/ping/[a-z2-7]{32}$`).MatchString(*v.PingURL) {
		t.Fatalf("ping URL %v", v.PingURL)
	}
	token := strings.TrimPrefix(path(v), "/ping/")
	if s.count(`SELECT 1 FROM heartbeats WHERE token=? OR token_hash=?`, token, token) != 0 ||
		s.count(`SELECT 1 FROM audit_log WHERE meta LIKE ?`, "%"+token+"%") != 0 {
		t.Fatal("the token is stored or audited in the clear")
	}
	var obs view
	r := s.f.Obs.Do(http.MethodGet, s.base+"/heartbeats/"+v.ID, nil)
	want(t, r, 200, "")
	r.Decode(&obs)
	if obs.PingURL != nil {
		t.Fatal("an observer sees the ping URL")
	}
	r = s.f.Obs.Do(http.MethodGet, s.base+"/heartbeats", nil)
	if r.Contains(token) {
		t.Fatal("the list shows an observer the ping URL")
	}
	old := path(v)
	s.okPing(http.MethodGet, old, "")
	want(t, s.f.Dev.Do(http.MethodPost, s.base+"/heartbeats/"+v.ID+"/regenerate", nil), 403, "confirm_required")
	r = s.f.Dev.Do(http.MethodPost, s.base+"/heartbeats/"+v.ID+"/regenerate", nil, apptest.Confirm("heartbeat.regenerate", v.ID))
	want(t, r, 200, "")
	var fresh view
	r.Decode(&fresh)
	if *fresh.PingURL == *v.PingURL {
		t.Fatal("regenerate kept the URL")
	}
	if status, _ := s.ping(http.MethodGet, old, ""); status != 404 {
		t.Fatalf("old token answered %d", status)
	}
	s.okPing(http.MethodGet, path(fresh), "")
	if s.count(`SELECT 1 FROM audit_log WHERE action='heartbeat.regenerate' AND target_id=?`, v.ID) != 1 {
		t.Fatal("regenerate is not audited")
	}
}

func TestS10_HB_3_PingInFlightDuringRegenerate(t *testing.T) {
	s := newScenario(t)
	v := s.create(minute)
	body, send := io.Pipe()
	answer := make(chan int, 1)
	go func() {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, s.h.URL()+path(v), body)
		if err != nil {
			answer <- 0
			return
		}
		res, err := s.h.HTTPClient().Do(req)
		if err != nil {
			answer <- 0
			return
		}
		_ = res.Body.Close()
		answer <- res.StatusCode
	}()
	// The ping's token is checked when its headers arrive; its body arrives after the regenerate commits.
	if _, err := send.Write([]byte("partial ")); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	want(t, s.f.Dev.Do(http.MethodPost, s.base+"/heartbeats/"+v.ID+"/regenerate", nil,
		apptest.Confirm("heartbeat.regenerate", v.ID)), 200, "")
	_ = send.Close()
	select {
	case status := <-answer:
		if status != 404 {
			t.Fatalf("a ping with the old token answered %d after the regenerate", status)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the ping did not answer")
	}
	if s.count(`SELECT 1 FROM heartbeat_pings`) != 0 {
		t.Fatal("a ping with the old token was recorded")
	}
}

func TestS10_PING_1_S10_PING_4_S10_PING_6_Pings(t *testing.T) {
	s := newScenario(t)
	v := s.create(map[string]any{"name": "Job", "period_s": 3600, "grace_s": 600})
	p := path(v)
	s.okPing(http.MethodHead, p, "")
	s.okPing(http.MethodPost, p+"/start", "ignored body")
	s.h.Clock().Advance(90 * time.Second)
	s.okPing(http.MethodPost, p, "done\x00 in 90 s\n")
	got := s.get(v.ID)
	if got.Status != "up" || got.LastDurationMS == nil || *got.LastDurationMS != 90_000 || *got.LastPingKind != "success" {
		t.Fatalf("after a run: %+v", got)
	}
	if got.NextDueMS == nil || got.Uptime["24h"] == nil || got.Uptime["7d"] == nil || got.Uptime["30d"] == nil {
		t.Fatalf("detail view: %+v", got)
	}
	s.h.Clock().Advance(20 * time.Second)
	s.okPing(http.MethodGet, p+"/fail", "")
	s.h.Clock().Advance(20 * time.Second)
	s.okPing(http.MethodPost, p+"/fail", strings.Repeat("x", 600))
	r := s.f.Obs.Do(http.MethodGet, s.base+"/heartbeats/"+v.ID+"/pings?limit=2", nil)
	want(t, r, 200, "")
	var page struct {
		Items []struct {
			Kind       string `json:"kind"`
			IP         string `json:"ip"`
			Body       string `json:"body"`
			DurationMS *int64 `json:"duration_ms"`
		} `json:"items"`
		Next *string `json:"next_cursor"`
	}
	r.Decode(&page)
	if len(page.Items) != 2 || page.Next == nil || page.Items[0].Kind != "fail" || len(page.Items[0].Body) != 500 || page.Items[0].IP == "" {
		t.Fatalf("first page: %+v", page)
	}
	r = s.f.Obs.Do(http.MethodGet, s.base+"/heartbeats/"+v.ID+"/pings?limit=2&cursor="+*page.Next, nil)
	r.Decode(&page)
	if len(page.Items) != 2 || page.Items[0].Kind != "success" || page.Items[0].Body != "done in 90 s" ||
		*page.Items[0].DurationMS != 90_000 || page.Items[1].Kind != "start" || page.Items[1].Body != "" {
		t.Fatalf("second page: %+v", page)
	}
	if status, _ := s.ping(http.MethodPost, p, strings.Repeat("x", 65<<10)); status != 413 {
		t.Fatalf("oversized body answered %d", status)
	}
	if status, _ := s.ping(http.MethodPut, p, ""); status != 405 {
		t.Fatalf("PUT answered %d", status)
	}
}

func TestS10_PING_2_RefusalsLookAlike(t *testing.T) {
	s := newScenario(t)
	kept, gone := s.create(minute), s.create(minute)
	for _, target := range []string{path(kept) + "/nope", path(kept) + "/fail/extra"} {
		if status, body := s.ping(http.MethodGet, target, ""); status != 404 || !strings.Contains(body, `"not_found"`) {
			t.Fatalf("%s answered %d %s", target, status, body)
		}
	}
	want(t, s.f.Dev.Do(http.MethodDelete, s.base+"/heartbeats/"+gone.ID, nil), 204, "")
	want(t, s.f.Adm.Do(http.MethodPost, "/api/watchet/workspaces/"+s.f.W.ID+"/suspend", nil, apptest.Confirm("workspace.suspend", s.f.W.ID)), 200, "")
	var bodies []string
	for _, target := range []string{path(kept), path(gone), "/ping/" + strings.Repeat("a", 32), "/ping/short", path(kept) + "/fail"} {
		status, body := s.ping(http.MethodGet, target, "")
		if status != 404 {
			t.Fatalf("%s answered %d", target, status)
		}
		bodies = append(bodies, regexp.MustCompile(`"request_id":"[^"]*"`).ReplaceAllString(body, ""))
	}
	for _, body := range bodies[1:] {
		if body != bodies[0] || strings.Contains(body, s.f.W.Slug) {
			t.Fatalf("refusals differ: %q vs %q", body, bodies[0])
		}
	}
	if s.count(`SELECT 1 FROM heartbeat_pings`) != 0 {
		t.Fatal("a refused ping was written")
	}
}

func TestS10_PING_3_RateLimits(t *testing.T) {
	s := newScenario(t)
	v := s.create(minute)
	for i := range 20 {
		s.okPing(http.MethodGet, path(v), "", fromIP(fmt.Sprintf("192.0.2.%d", i+1)))
	}
	status, _ := s.ping(http.MethodGet, path(v), "", fromIP("192.0.2.100"))
	if status != 429 {
		t.Fatalf("21st ping of a token answered %d", status)
	}
	unknown := "/ping/" + strings.Repeat("b", 32)
	for i := range 20 {
		if status, _ := s.ping(http.MethodGet, unknown, "", fromIP(fmt.Sprintf("198.51.100.%d", i+1))); status != 404 {
			t.Fatalf("unknown token answered %d", status)
		}
	}
	if status, _ := s.ping(http.MethodGet, unknown, "", fromIP("198.51.100.100")); status != 429 {
		t.Fatalf("an unknown token is not limited like a known one: %d", status)
	}
	for i := range 120 {
		s.ping(http.MethodGet, fmt.Sprintf("/ping/%032d", i), "", fromIP("203.0.113.7"))
	}
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, s.h.URL()+"/ping/"+strings.Repeat("c", 32), nil)
	req.Header.Set("X-Forwarded-For", "203.0.113.7")
	res, err := s.h.HTTPClient().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != 429 || res.Header.Get("Retry-After") == "" {
		t.Fatalf("121st ping of one address answered %d", res.StatusCode)
	}
	metrics := s.f.Mach.Do(http.MethodGet, "/api/watchet/self/metrics", nil)
	for _, line := range []string{
		`watchet_ratelimit_rejected_total{limiter="heartbeats.ping_ip"} 1`,
		`watchet_ratelimit_rejected_total{limiter="heartbeats.ping_token"} 2`,
	} {
		if !strings.Contains(string(metrics.Body()), line) {
			t.Errorf("metrics lack %s", line)
		}
	}
}

func TestS10_PING_5_RedeliveryChangesNothing(t *testing.T) {
	s := newScenario(t)
	v := s.create(minute)
	p := path(v)
	s.h.Clock().Advance(time.Second)
	for range 3 {
		s.okPing(http.MethodGet, p+"/fail?rid=run-1", "boom")
	}
	s.h.Clock().Advance(time.Minute)
	s.okPing(http.MethodGet, p+"/fail?rid=run-1", "boom")
	if n := s.count(`SELECT 1 FROM heartbeat_pings`); n != 1 {
		t.Fatalf("a run ID recorded %d pings", n)
	}
	incidents := s.h.Read(t, `SELECT id,event_count FROM incidents WHERE source_type='heartbeat'`)
	if len(incidents) != 1 || incidents[0]["event_count"].(int64) != 1 {
		t.Fatalf("redelivered failure: %v", incidents)
	}
	s.okPing(http.MethodGet, p, "")
	s.okPing(http.MethodGet, p, "")
	s.h.Clock().Advance(14 * time.Second)
	s.okPing(http.MethodGet, p, "")
	if n := s.count(`SELECT 1 FROM heartbeat_pings WHERE kind='success'`); n != 1 {
		t.Fatalf("successes within 15 s recorded %d pings", n)
	}
	if n := s.count(`SELECT 1 FROM heartbeat_status_log WHERE heartbeat_id=?`, v.ID); n != 3 {
		t.Fatalf("status log holds %d entries, want new, down, up", n)
	}
	again := s.h.Read(t, `SELECT id FROM incidents WHERE source_type='heartbeat'`)
	if len(again) != 1 || again[0]["id"] != incidents[0]["id"] {
		t.Fatal("a redelivery changed the incident")
	}
	s.h.Clock().Advance(15 * time.Second)
	s.okPing(http.MethodGet, p, "")
	if n := s.count(`SELECT 1 FROM heartbeat_pings WHERE kind='success'`); n != 2 {
		t.Fatalf("a later success recorded %d pings", n)
	}
	want(t, s.f.Dev.Do(http.MethodGet, s.base+"/heartbeats/"+v.ID, nil), 200, "")
	if status, _ := s.ping(http.MethodGet, p+"?rid=bad%20id", ""); status != 400 {
		t.Fatalf("invalid run ID answered %d", status)
	}
}

func TestS10_ST_2_S10_AL_1_MissedRunOpensAndSuccessResolves(t *testing.T) {
	s := newScenario(t)
	v := s.create(minute)
	s.h.Clock().Advance(10 * time.Minute)
	s.deadlines()
	if s.get(v.ID).Status != "new" {
		t.Fatal("a new heartbeat expired")
	}
	s.okPing(http.MethodGet, path(v), "")
	s.h.Clock().Advance(119 * time.Second)
	s.deadlines()
	if got := s.get(v.ID); got.Status != "up" || len(s.openIncidents(v.ID)) != 0 {
		t.Fatalf("expired before period and grace: %+v", got)
	}
	s.h.Clock().Advance(time.Second)
	s.deadlines()
	open := s.openIncidents(v.ID)
	if s.get(v.ID).Status != "down" || len(open) != 1 || !strings.HasPrefix(open[0]["cause"].(string), "missed: no ping by ") {
		t.Fatalf("missed run: %v", open)
	}
	s.deadlines()
	if len(s.openIncidents(v.ID)) != 1 || s.count(`SELECT 1 FROM incidents WHERE source_type='heartbeat'`) != 1 {
		t.Fatal("a second check doubled the incident")
	}
	s.okPing(http.MethodGet, path(v), "")
	if s.get(v.ID).Status != "up" || len(s.openIncidents(v.ID)) != 0 ||
		s.count(`SELECT 1 FROM incidents WHERE source_type='heartbeat' AND state='resolved' AND last_reason='ping received'`) != 1 {
		t.Fatal("success did not resolve the incident")
	}
	s.okPing(http.MethodGet, path(v)+"/start", "")
	s.h.Clock().Advance(61 * time.Second)
	s.deadlines()
	if open := s.openIncidents(v.ID); len(open) != 1 || open[0]["cause"] != "run did not finish" {
		t.Fatalf("unfinished run: %v", open)
	}
}

func TestS10_ST_4_RestartGivesAFullGrace(t *testing.T) {
	s := newScenario(t)
	v := s.create(map[string]any{"name": "Nightly", "period_s": 3600, "grace_s": 600})
	s.okPing(http.MethodGet, path(v), "")
	s.h.RestartAfter(3 * time.Hour)
	s.deadlines()
	if got := s.get(v.ID); got.Status != "up" {
		t.Fatalf("a deadline that fell while the hub was down paged at once: %s", got.Status)
	}
	s.h.Clock().Advance(9 * time.Minute)
	s.deadlines()
	if s.get(v.ID).Status != "up" {
		t.Fatal("expired before a full grace after the start")
	}
	s.h.Clock().Advance(time.Minute)
	s.deadlines()
	if s.get(v.ID).Status != "down" || len(s.openIncidents(v.ID)) != 1 {
		t.Fatal("not expired one grace after the start")
	}
}

func TestS10_ST_4_RestartAddsAtMostAnHour(t *testing.T) {
	s := newScenario(t)
	v := s.create(map[string]any{"name": "Weekly", "period_s": 3600, "grace_s": 86400})
	s.okPing(http.MethodGet, path(v), "")
	s.h.RestartAfter(26 * time.Hour)
	s.h.Clock().Advance(59 * time.Minute)
	s.deadlines()
	if got := s.get(v.ID); got.Status != "up" {
		t.Fatalf("expired within an hour of the start: %s", got.Status)
	}
	s.h.Clock().Advance(time.Minute)
	s.deadlines()
	if got := s.get(v.ID); got.Status != "down" {
		t.Fatalf("a restart postponed the alert by the whole grace: %s", got.Status)
	}
}

func TestS10_ST_2_S10_ST_4_LongGraceBacklogDoesNotHoldBackOthers(t *testing.T) {
	s := newScenario(t)
	short := s.create(map[string]any{"name": "Short", "period_s": 3600, "grace_s": 600})
	long := s.create(map[string]any{"name": "Long", "period_s": 3600, "grace_s": 3600})
	s.okPing(http.MethodGet, path(short), "")
	s.okPing(http.MethodGet, path(long), "")
	s.h.Exec(t, `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<1000)
 INSERT INTO heartbeats (id,workspace_id,name,schedule_kind,period_s,grace_s,token_hash,token,status,status_since_ms,
  anchor_ms,deadline_ms,created,updated)
 SELECT lower(hex(randomblob(8))),h.workspace_id,'Clone '||n.i,'period',h.period_s,h.grace_s,randomblob(32),h.token,
  h.status,h.status_since_ms,h.anchor_ms,(SELECT deadline_ms-60000 FROM heartbeats WHERE id=?),h.created,h.updated
 FROM heartbeats h, n WHERE h.id=?`, short.ID, long.ID)
	s.h.RestartAfter(3 * time.Hour)
	s.h.Clock().Advance(10 * time.Minute)
	s.deadlines()
	if got := s.get(short.ID); got.Status != "down" || len(s.openIncidents(short.ID)) != 1 {
		t.Fatalf("heartbeats inside their restart grace held back an expired one: %s", got.Status)
	}
	if s.get(long.ID).Status != "up" {
		t.Fatal("a heartbeat inside its restart grace expired")
	}
}

func TestS10_ST_5_S10_ST_6_S10_AL_2_PauseSuspendMuteDelete(t *testing.T) {
	s := newScenario(t, apptest.WithTelegram(), apptest.WithFakeNet(true))
	want(t, s.f.Dev.Do(http.MethodPost, s.base+"/channels", map[string]any{
		"name": "Ops", "type": "telegram",
		"config": map[string]any{"bot_token": "123456789:ABCDEFGHIJKLMNOPQRSTUVWXYZheartbeat", "chat_id": -1001},
	}), 201, "")
	v := s.create(minute)
	p := path(v)
	s.okPing(http.MethodGet, p+"/fail", "")
	queued := s.count(`SELECT 1 FROM notifications_log`)
	if queued == 0 {
		t.Fatal("a failure queued no notification")
	}
	want(t, s.f.Dev.Do(http.MethodPost, s.base+"/heartbeats/"+v.ID+"/pause", nil), 200, "")
	want(t, s.f.Dev.Do(http.MethodPost, s.base+"/heartbeats/"+v.ID+"/pause", nil), 200, "")
	if got := s.get(v.ID); got.Status != "paused" || !got.Paused || len(s.openIncidents(v.ID)) != 0 {
		t.Fatalf("pause: %+v", got)
	}
	s.okPing(http.MethodGet, p+"/fail", "")
	if s.get(v.ID).Status != "paused" || len(s.openIncidents(v.ID)) != 0 {
		t.Fatal("a paused heartbeat changed state")
	}
	want(t, s.f.Dev.Do(http.MethodPost, s.base+"/heartbeats/"+v.ID+"/resume", nil, apptest.Confirm("workspace.resume", s.f.W.ID)), 200, "")
	if got := s.get(v.ID); got.Status != "up" || got.DeadlineMS == nil {
		t.Fatalf("resume: %+v", got)
	}
	if s.count(`SELECT 1 FROM audit_log WHERE action IN ('heartbeat.pause','heartbeat.resume')`) != 2 {
		t.Fatal("a repeated pause was audited again")
	}

	want(t, s.f.Adm.Do(http.MethodPost, "/api/watchet/workspaces/"+s.f.W.ID+"/suspend", nil, apptest.Confirm("workspace.suspend", s.f.W.ID)), 200, "")
	s.h.Clock().Advance(10 * time.Minute)
	s.deadlines()
	want(t, s.f.Adm.Do(http.MethodPost, "/api/watchet/workspaces/"+s.f.W.ID+"/resume", nil, apptest.Confirm("workspace.resume", s.f.W.ID)), 200, "")
	s.deadlines()
	if s.get(v.ID).Status != "up" {
		t.Fatal("a suspended workspace's heartbeat expired")
	}
	s.h.Clock().Advance(2 * time.Minute)
	s.deadlines()
	if s.get(v.ID).Status != "down" {
		t.Fatal("a reactivated workspace's heartbeat never expires")
	}

	s.okPing(http.MethodGet, p, "")
	until := s.h.Clock().Now().Add(time.Hour).UnixMilli()
	want(t, s.f.Dev.Do(http.MethodPatch, s.base+"/heartbeats/"+v.ID, map[string]any{"muted_until_ms": until}), 200, "")
	before := s.count(`SELECT 1 FROM notifications_log`)
	s.okPing(http.MethodGet, p+"/fail", "muted")
	if len(s.openIncidents(v.ID)) != 1 || s.count(`SELECT 1 FROM notifications_log`) != before {
		t.Fatal("a muted heartbeat's incident was not recorded silently")
	}
	want(t, s.f.Dev.Do(http.MethodPatch, s.base+"/heartbeats/"+v.ID, map[string]any{"muted_until_ms": nil}), 200, "")
	want(t, s.f.Dev.Do(http.MethodDelete, s.base+"/heartbeats/"+v.ID, nil), 204, "")
	if len(s.openIncidents(v.ID)) != 0 || s.count(`SELECT 1 FROM heartbeat_pings`) != 0 {
		t.Fatal("delete left incidents or pings")
	}
}

func TestS10_API_1_S10_API_3_S10_API_4_ListQuotaSummary(t *testing.T) {
	s := newScenario(t)
	for _, name := range []string{"b", "a", "c"} {
		s.create(map[string]any{"name": name})
	}
	r := s.f.Dev.Do(http.MethodGet, s.base+"/heartbeats?limit=2", nil)
	want(t, r, 200, "")
	var page struct {
		Items []view  `json:"items"`
		Next  *string `json:"next_cursor"`
	}
	r.Decode(&page)
	if len(page.Items) != 2 || page.Items[0].Name != "a" || page.Next == nil || page.Items[0].Uptime == nil {
		t.Fatalf("first page: %+v", page)
	}
	first := page.Items[0]
	r = s.f.Obs.Do(http.MethodGet, s.base+"/heartbeats?limit=2&cursor="+*page.Next, nil)
	r.Decode(&page)
	if len(page.Items) != 1 || page.Items[0].Name != "c" || page.Next != nil {
		t.Fatalf("second page: %+v", page)
	}
	s.h.Exec(t, `UPDATE workspaces SET limit_heartbeats=3 WHERE id=?`, s.f.W.ID)
	want(t, s.f.Dev.Do(http.MethodPost, s.base+"/heartbeats", map[string]any{"name": "d"}), 409, "quota_exceeded")
	r = s.f.Adm.Do(http.MethodGet, "/api/watchet/workspaces/"+s.f.W.ID+"/limits", nil)
	if !r.Contains(`"heartbeats":3`) {
		t.Fatalf("limits: %s", r.Body())
	}
	s.okPing(http.MethodGet, path(first)+"/fail", "")
	r = s.f.Obs.Do(http.MethodGet, s.base+"/dashboard/summary", nil)
	if !r.Contains(`"heartbeats":{"total":3,"up":0,"down":1,"new":2,"paused":0}`) {
		t.Fatalf("summary: %s", r.Body())
	}
}

func TestS10_RET_1_Retention(t *testing.T) {
	s := newScenario(t)
	// AwaitHourlyMetrics moves the clock two minutes: a one-minute heartbeat expired on the way, and its `down`
	// entry was counted only when the deadline job beat the count.
	v := s.create(map[string]any{"name": "Nightly", "period_s": 86400, "grace_s": 3600})
	s.okPing(http.MethodGet, path(v), "")
	steady := s.create(map[string]any{"name": "steady", "period_s": 7 * 86400, "grace_s": 3600})
	s.okPing(http.MethodGet, path(steady), "")
	now := s.h.Clock().Now()
	old := now.AddDate(0, 0, -8).UnixMilli()
	s.h.Exec(t, `INSERT INTO heartbeat_pings (heartbeat_id,ts_ms,kind) VALUES (?,?,'success')`, v.ID, old)
	s.h.Exec(t, `INSERT INTO heartbeat_status_log (heartbeat_id,ts_ms,status) VALUES (?,?,'up'),(?,?,'down')`,
		v.ID, now.AddDate(-2, 0, 0).UnixMilli(), v.ID, now.AddDate(-2, 0, 0).Add(time.Hour).UnixMilli())
	// A heartbeat whose status has not changed for longer than the retention keeps its current entry.
	s.h.Exec(t, `UPDATE heartbeat_status_log SET ts_ms=ts_ms-? WHERE heartbeat_id=?`,
		now.Sub(now.AddDate(-2, 0, 0)).Milliseconds(), steady.ID)
	s.h.AwaitHourlyMetrics(t)
	if err := s.h.RunJob("maintenance_hourly"); err != nil {
		t.Fatal(err)
	}
	if s.count(`SELECT 1 FROM heartbeat_pings WHERE ts_ms=?`, old) != 0 ||
		s.count(`SELECT 1 FROM heartbeat_pings WHERE heartbeat_id=?`, v.ID) != 1 {
		t.Fatal("old pings were kept or new ones pruned")
	}
	// The older of the two old entries goes; the newer one stays as the status the retention window starts with.
	if s.count(`SELECT 1 FROM heartbeat_status_log WHERE heartbeat_id=?`, v.ID) != 2 {
		t.Fatal("old status entries were kept or the ones in use pruned")
	}
	if s.count(`SELECT 1 FROM heartbeat_status_log WHERE heartbeat_id=?`, steady.ID) != 1 {
		t.Fatal("the current status entry of a steady heartbeat was pruned or an older one kept")
	}
	if got := s.get(steady.ID).Uptime["24h"]; got == nil || *got != 100 {
		t.Fatalf("steady uptime = %v, want 100", got)
	}
}

// fillPings gives a heartbeat n older pings and returns the time of the oldest.
func (s scenario) fillPings(id string, n int) int64 {
	s.t.Helper()
	oldest := s.h.Clock().Now().Add(-24 * time.Hour).UnixMilli()
	s.h.Exec(s.t, `WITH RECURSIVE n(i) AS (SELECT 0 UNION ALL SELECT i+1 FROM n WHERE i<?-1)
 INSERT INTO heartbeat_pings (heartbeat_id,ts_ms,kind,rid) SELECT ?,?+i,'success','old-'||i FROM n`, n, id, oldest)
	return oldest
}

func TestS10_ST_7_StatusLogKeepsTheNewest(t *testing.T) {
	s := newScenario(t)
	v := s.create(minute)
	now := s.h.Clock().Now().UnixMilli()
	s.h.Exec(t, `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<10050)
 INSERT INTO heartbeat_status_log (heartbeat_id,ts_ms,status) SELECT ?,?-i*1000,'up' FROM n`, v.ID, now)
	s.okPing(http.MethodGet, path(v)+"/fail", "")
	if n := s.count(`SELECT 1 FROM heartbeat_status_log WHERE heartbeat_id=?`, v.ID); n != 10_000 {
		t.Fatalf("status log holds %d changes", n)
	}
	if n := s.count(`SELECT 1 FROM heartbeat_status_log WHERE heartbeat_id=? AND status='down'`, v.ID); n != 1 {
		t.Fatalf("the newest change is missing from the log (%d)", n)
	}
}

func TestS10_RET_2_PingLogKeepsTheNewest(t *testing.T) {
	s := newScenario(t)
	v := s.create(map[string]any{"name": "Busy"})
	oldest := s.fillPings(v.ID, 10000)
	s.okPing(http.MethodGet, path(v)+"?rid=new", "")
	if n := s.count(`SELECT 1 FROM heartbeat_pings WHERE heartbeat_id=?`, v.ID); n != 10000 {
		t.Fatalf("the log holds %d pings, want 10000", n)
	}
	if s.count(`SELECT 1 FROM heartbeat_pings WHERE ts_ms=?`, oldest) != 0 ||
		s.count(`SELECT 1 FROM heartbeat_pings WHERE rid='new'`) != 1 {
		t.Fatal("the new ping did not replace the oldest one")
	}
}

func TestS10_RET_2_LowDiskStopsTheLogNotTheState(t *testing.T) {
	s := newScenario(t, apptest.WithEnv(map[string]string{"WATCHET_MIN_FREE_MB": "1048576", "WATCHET_BACKUP_MIN_FREE_GB": "2000"}))
	v := s.create(map[string]any{"name": "Nightly"})
	s.fillPings(v.ID, 100)
	s.okPing(http.MethodGet, path(v)+"/fail?rid=one", "")
	s.okPing(http.MethodGet, path(v)+"/fail?rid=one", "")
	if n := s.count(`SELECT 1 FROM heartbeat_pings WHERE heartbeat_id=?`, v.ID); n != 100 {
		t.Fatalf("the log grew to %d pings on a low disk", n)
	}
	if got := s.get(v.ID); got.Status != "down" || len(s.openIncidents(v.ID)) != 1 {
		t.Fatalf("a failure on a low disk was lost: %s", got.Status)
	}
	if s.count(`SELECT 1 FROM heartbeat_pings WHERE rid='one'`) != 1 {
		t.Fatal("the new ping is not in the log")
	}
}
