package api_test

import (
	"context"
	"math"
	"net/http"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/app"
	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
)

// probe keeps the hub's services for assertions no route answers.
type probe struct{ app *app.App }

func (*probe) Name() string { return "window_probe" }

func (p *probe) Register(a *app.App, _ *httpx.Router) error {
	p.app = a
	return nil
}
func (*probe) Start(context.Context) error { return nil }
func (*probe) Stop(context.Context) error  { return nil }

func TestS20_ALR_2_WhatARunCovers(t *testing.T) {
	t.Parallel()
	p := new(probe)
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithModules(p))
	f := h.Seed()
	s := scenario{t, h, f, "/api/watchet/w/" + f.W.Slug}
	s.permit("servers.manage", "heartbeats.manage", "groups.manage", "maintenance.manage")
	group := s.id("/groups", map[string]any{"name": "Client"})
	heartbeat := s.id("/heartbeats", map[string]any{"name": "Nightly"})
	var created struct{ Server struct{ ID string } }
	s.do(f.Dev, http.MethodPost, "/servers", map[string]any{"name": "Web"}, 201, "").Decode(&created)
	server := created.Server.ID

	// The certificate of shop.test belongs to two sites, the one of mail.test to none, only to the group.
	for _, id := range []string{"shop", "blog"} {
		h.Exec(t, `INSERT INTO sites (id, workspace_id, name, url, check_ssl, paused, created, updated)
			VALUES (?, ?, ?, 'https://shop.test/'||?, 1, 1, 1, 1)`, id, f.W.ID, id, id)
	}
	for id, group := range map[string]any{"shared": nil, "mail": group} {
		h.Exec(t, `INSERT INTO ssl_targets (id, workspace_id, host, enabled, auto_created, group_id, created, updated)
			VALUES (?, ?, ?||'.test', 0, ?, ?, 1, 1)`, id, f.W.ID, id, group == nil, group)
	}
	h.Exec(t, "INSERT INTO ssl_target_sites (ssl_target_id, site_id) VALUES ('shared','shop'),('shared','blog')")
	h.Exec(t, `INSERT INTO backup_repos (id, workspace_id, server_id, server_name, location, created_ms, updated)
		VALUES ('repo', ?, ?, 'Web', 'restic/'||?, 1, 1)`, f.W.ID, server, server)
	h.Exec(t, "INSERT INTO backup_sources (id, server_id, name, type, created, updated) VALUES ('source', ?, 'db', 'sqlite', 1, 1)", server)
	h.Exec(t, "INSERT INTO backup_jobs (id, source_id, schedule_from_ms, created, updated) VALUES ('job', 'source', 1, 1, 1)")

	sources := map[string]alerting.Event{
		"site":        {SourceType: "site", SourceID: "shop", Kind: "site_down"},
		"certificate": {SourceType: "ssl", SourceID: "shared", Kind: "ssl_expiry"},
		"lone host":   {SourceType: "ssl", SourceID: "mail", Kind: "ssl_expiry"},
		"server":      {SourceType: "server", SourceID: server, Kind: "server_offline"},
		"backup job":  {SourceType: "backup_job", SourceID: "job", Kind: "backup_failed"},
		"repository":  {SourceType: "backup_repo", SourceID: "repo", Kind: "backup_check_failed"},
		"heartbeat":   {SourceType: "heartbeat", SourceID: heartbeat, Kind: "heartbeat_down"},
		"errors":      {SourceType: "error_project", SourceID: "project", Kind: "error_new_issue"},
		"mandatory":   {SourceType: "backup_repo", SourceID: "repo", Kind: "backup_mass_delete"},
	}
	for _, tc := range []struct {
		name    string
		items   []object
		covered []string
	}{
		{"one of two sites", []object{{Type: "site", ID: "shop"}}, []string{"site"}},
		{"both sites", []object{{Type: "site", ID: "shop"}, {Type: "site", ID: "blog"}}, []string{"site", "certificate"}},
		{"server", []object{{Type: "server", ID: server}}, []string{"server", "backup job", "repository"}},
		{"heartbeat", []object{{Type: "heartbeat", ID: heartbeat}}, []string{"heartbeat"}},
		{"group", []object{{Type: "group", ID: group}}, []string{"lone host"}},
		{"workspace", nil, []string{"site", "certificate", "lone host", "server", "backup job", "repository", "heartbeat", "errors"}},
	} {
		s.id("/maintenance/start", map[string]any{
			"name": tc.name, "duration_min": 5, "all": tc.items == nil, "items": tc.items,
		})
		want := make(map[string]bool, len(tc.covered))
		for _, name := range tc.covered {
			want[name] = true
		}
		for name, event := range sources {
			event.WorkspaceID = f.W.ID
			got, err := p.app.Alerting.Covered(t.Context(), p.app.DB.Reader(), event, h.Clock().Now())
			if err != nil || got != want[name] {
				t.Errorf("a window of %s covers %s: %v, %v; want %v", tc.name, name, got, err, want[name])
			}
		}
		h.Clock().Advance(6 * time.Minute)
	}
}

func TestS20_RET_1_PruneAndPurge(t *testing.T) {
	t.Parallel()
	s := newScenario(t)
	now := s.h.Clock().Now()
	insertRun := func(id, window string, end time.Time) {
		s.h.Exec(t, `INSERT INTO maintenance_runs (id, workspace_id, window_id, name, all_objects, start_ms, end_ms)
			VALUES (?, ?, ?, 'W', 1, ?, ?)`, id, s.f.W.ID, window, end.Add(-time.Hour).UnixMilli(), end.UnixMilli())
	}
	insertWindow := func(id string, next any) {
		s.h.Exec(t, `INSERT INTO maintenance_windows (id, workspace_id, name, repeat, start_local, time_zone, duration_min, all_objects, next_start_ms, created, updated)
			VALUES (?, ?, 'W', 'daily', '2025-01-01T03:00', 'UTC', 60, 1, ?, 0, 0)`, id, s.f.W.ID, next)
	}
	insertWindow("over", nil)
	insertWindow("going", nil)
	insertWindow("ahead", now.AddDate(1, 0, 0).UnixMilli())
	insertRun("old", "over", now.AddDate(0, 0, -366))
	insertRun("recent", "over", now.AddDate(0, 0, -300))
	insertRun("running", "going", now.Add(24*time.Hour))

	hourly := func() {
		t.Helper()
		s.h.AwaitHourlyMetrics(t)
		s.job("maintenance_hourly")
	}
	ids := func(table string) string {
		out := ""
		for _, row := range s.h.Read(t, "SELECT id FROM "+table+" ORDER BY id") {
			out += row["id"].(string) + " "
		}
		return out
	}
	hourly()
	if got := ids("maintenance_runs") + "| " + ids("maintenance_windows"); got != "recent running | ahead going " {
		t.Fatalf("after the prune: %s", got)
	}
	s.h.Exec(t, "UPDATE workspaces SET status='deleted', purge_at=? WHERE id=?", now.UnixMilli(), s.f.W.ID)
	hourly()
	if got := ids("maintenance_runs") + "| " + ids("maintenance_windows"); got != "| " {
		t.Fatalf("after the purge: %s", got)
	}
}

func TestS20_RUN_2_WorkspaceRunCoversNewObjects(t *testing.T) {
	t.Parallel()
	p := new(probe)
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithModules(p))
	f := h.Seed()
	s := scenario{t, h, f, "/api/watchet/w/" + f.W.Slug}
	s.permit("heartbeats.manage", "maintenance.manage")
	s.id("/maintenance/start", map[string]any{"name": "Deploy", "duration_min": 30, "all": true})
	created := s.id("/heartbeats", map[string]any{"name": "Nightly"})
	event := alerting.Event{WorkspaceID: f.W.ID, SourceType: "heartbeat", SourceID: created, Kind: "heartbeat_down"}
	if got, err := p.app.Alerting.Covered(t.Context(), p.app.DB.Reader(), event, h.Clock().Now()); err != nil || !got {
		t.Fatalf("covered = %v, %v", got, err)
	}
}

func TestS20_UP_1_S20_UP_2_DowntimeInsideAWindowLeavesUptime(t *testing.T) {
	t.Parallel()
	s := newScenario(t)
	now := s.h.Clock().Now()
	ms := func(d time.Duration) int64 { return now.Add(d).UnixMilli() }
	heartbeat := s.id("/heartbeats", map[string]any{"name": "Nightly"})
	s.h.Exec(t, `INSERT INTO sites (id, workspace_id, name, url, check_ssl, interval_s, created, updated)
		VALUES ('shop', ?, 'Shop', 'http://shop.test/', 0, 86400, ?, 1)`, s.f.W.ID, ms(-30*time.Minute))
	s.h.Exec(t, "INSERT INTO site_state (site_id, status, status_since_ms) VALUES ('shop', 'down', ?)", ms(0))
	s.h.Exec(t, "INSERT INTO site_checks (site_id, ts_ms, trigger, interval_s, ok, latency_ms) VALUES ('shop', ?, 0, 86400, 1, 5)", ms(-30*time.Minute))
	s.h.Exec(t, "INSERT INTO site_status_log (site_id, ts_ms, status) VALUES ('shop', ?, 'up'), ('shop', ?, 'down')", ms(-30*time.Minute), ms(0))
	s.h.Exec(t, "DELETE FROM heartbeat_status_log")
	s.h.Exec(t, "INSERT INTO heartbeat_status_log (heartbeat_id, ts_ms, status) VALUES (?1, ?2, 'up'), (?1, ?3, 'down')", heartbeat, ms(-30*time.Minute), ms(0))
	window := s.id("/maintenance/start", map[string]any{
		"name": "Deploy", "duration_min": 60, "items": []object{{Type: "site", ID: "shop"}, {Type: "heartbeat", ID: heartbeat}},
	})
	s.h.Clock().Advance(10 * time.Minute)
	s.do(s.f.Dev, http.MethodPost, "/maintenance/runs/"+s.list().Running[0].ID+"/end", nil, 200, "")
	s.h.Clock().Advance(10 * time.Minute)

	near := func(got, want float64) bool { return math.Abs(got-want) < 0.01 }
	site := func() (pct float64, maintenance int64) {
		t.Helper()
		var v struct {
			Pct  map[string]*float64 `json:"uptime_pct"`
			Days []struct {
				MaintenanceS int64 `json:"maintenance_s"`
			} `json:"days"`
		}
		s.do(s.f.Obs, http.MethodGet, "/sites/shop/uptime", nil, 200, "").Decode(&v)
		for _, day := range v.Days {
			maintenance += day.MaintenanceS
		}
		if v.Pct["h24"] == nil {
			t.Fatal("no uptime of the site")
		}
		return *v.Pct["h24"], maintenance
	}
	// Up for 30 minutes, then down for 10 inside the window and 10 after it: 30 of 40 minutes count as up.
	if pct, maintenance := site(); !near(pct, 0.75) || !near(float64(maintenance)/600, 1) {
		t.Errorf("site: uptime %v, %d s of maintenance", pct, maintenance)
	}
	var v struct{ Uptime map[string]*float64 }
	s.do(s.f.Obs, http.MethodGet, "/heartbeats/"+heartbeat, nil, 200, "").Decode(&v)
	if got := v.Uptime["24h"]; got == nil || !near(*got/100, 0.75) {
		t.Errorf("heartbeat: uptime %v", v.Uptime)
	}

	// The rollup keeps the figure once the window and its run are gone. One hour: the first rollup of a new hub takes
	// only the last full hour.
	s.h.Clock().Advance(time.Hour)
	s.h.AwaitHourlyMetrics(t)
	s.job("maintenance_hourly")
	s.do(s.f.Dev, http.MethodDelete, "/maintenance/"+window, nil, 204, "")
	s.h.Exec(t, "DELETE FROM maintenance_runs")
	stored := s.h.Read(t, "SELECT sum(maint_s) AS s FROM site_checks_1h")[0]["s"].(int64)
	if _, maintenance := site(); !near(float64(stored)/600, 1) || maintenance != stored {
		t.Errorf("%d s of maintenance stored, %d s shown", stored, maintenance)
	}
}
