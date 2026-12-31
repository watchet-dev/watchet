package api_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
)

type item struct {
	Kind       string   `json:"kind"`
	ID         string   `json:"id"`
	PublicName string   `json:"public_name"`
	Metrics    []string `json:"metrics"`
	Name       string   `json:"name,omitempty"`
}

type page struct {
	ID            string `json:"id"`
	Code          string `json:"code"`
	Slug          string `json:"slug"`
	Lang          string `json:"lang"`
	Enabled       bool   `json:"enabled"`
	HideIncidents bool   `json:"hide_incidents"`
	Items         []item `json:"items"`
}

type day struct {
	Day          string   `json:"day"`
	Uptime       *float64 `json:"uptime"`
	MaintenanceS int64    `json:"maintenance_s"`
	Events       *int64   `json:"events"`
	Backup       string   `json:"backup"`
}

type block struct {
	Kind        string   `json:"kind"`
	Name        string   `json:"name"`
	State       string   `json:"state"`
	Maintenance bool     `json:"maintenance"`
	Uptime      *float64 `json:"uptime"`
	Days        []day    `json:"days"`
	Load        map[string][]struct {
		TSMS  int64   `json:"ts_ms"`
		Value float64 `json:"value"`
	} `json:"load"`
}

func (b block) on(date string) day {
	i := slices.IndexFunc(b.Days, func(d day) bool { return d.Day == date })
	if i < 0 {
		return day{}
	}
	return b.Days[i]
}

type view struct {
	Slug      string  `json:"slug"`
	Lang      string  `json:"lang"`
	State     string  `json:"state"`
	Blocks    []block `json:"blocks"`
	Incidents []struct {
		Object   string `json:"object"`
		State    string `json:"state"`
		StartMS  int64  `json:"start_ms"`
		EndMS    *int64 `json:"end_ms"`
		Messages []struct {
			AtMS int64  `json:"at_ms"`
			Text string `json:"text"`
		} `json:"messages"`
	} `json:"incidents"`
	Maintenance []struct {
		StartMS int64    `json:"start_ms"`
		EndMS   int64    `json:"end_ms"`
		Text    string   `json:"text"`
		Objects []string `json:"objects"`
	} `json:"maintenance"`
}

type scenario struct {
	t    *testing.T
	h    *apptest.Hub
	f    apptest.Seed
	base string
	now  time.Time
}

const public = "/api/watchet/status/"

func newScenario(t *testing.T) scenario {
	t.Helper()
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithFakeNet(true))
	f := h.Seed()
	h.Exec(t, `UPDATE workspace_members SET permissions='["heartbeats.manage","maintenance.manage","status.manage"]'
		WHERE user_id=(SELECT id FROM users WHERE email='dev@test.local')`)
	return scenario{t, h, f, "/api/watchet/w/" + f.W.Slug, h.Clock().Now()}
}

func (s scenario) do(c *apptest.Client, method, path string, body any, status int, code string) *apptest.Response {
	s.t.Helper()
	if !strings.HasPrefix(path, "/api/") {
		path = s.base + path
	}
	r := c.Do(method, path, body)
	// The code of a good answer is the page's, not an error's.
	if r.Status() != status || status >= 400 && r.Code() != code {
		s.t.Fatalf("%s %s: HTTP %d, want %d %s: %s", method, path, r.Status(), status, code, r.Body())
	}
	return r
}

func (s scenario) save(method, path string, body map[string]any, status int) page {
	s.t.Helper()
	var p page
	s.do(s.f.Dev, method, "/status-pages"+path, body, status, "").Decode(&p)
	return p
}

func (s scenario) refused(method, path, field, code string, body map[string]any) {
	s.t.Helper()
	var v struct {
		Fields map[string]struct{ Code string } `json:"fields"`
	}
	s.do(s.f.Dev, method, "/status-pages"+path, body, 400, "validation").Decode(&v)
	if v.Fields[field].Code != code {
		s.t.Errorf("%v: fields %v, want %s of %s", body, v.Fields, code, field)
	}
}

// at returns the public route of the page with a name.
func (s scenario) at(slug string) string {
	s.t.Helper()
	pages := s.h.Read(s.t, "SELECT code FROM status_pages WHERE slug=?", slug)
	if len(pages) != 1 {
		s.t.Fatalf("%d pages are named %s, want one", len(pages), slug)
	}
	return public + pages[0]["code"].(string)
}

func (s scenario) open(slug string) view {
	s.t.Helper()
	var v view
	s.do(s.h.Anon(), http.MethodGet, s.at(slug), nil, 200, "").Decode(&v)
	return v
}

func (s scenario) ms(ago time.Duration) int64 { return s.now.Add(-ago).UnixMilli() }

// site adds a paused-for-checks site in a state, so nothing but the test changes it.
func (s scenario) site(id, name, state string) item {
	s.t.Helper()
	s.h.Exec(s.t, `INSERT INTO sites (id, workspace_id, name, url, check_ssl, paused, created, updated)
		VALUES (?, ?, ?, 'https://hidden-host.test/'||?, 0, 1, ?, 1)`, id, s.f.W.ID, name, id, s.ms(60*24*time.Hour))
	s.h.Exec(s.t, "INSERT OR REPLACE INTO site_state (site_id, status, status_since_ms, last_error) VALUES (?, ?, 1, 'hidden error')", id, state)
	return item{Kind: "site", ID: id}
}

func (s scenario) incident(id, typ, source, kind string, start, end time.Duration) {
	s.t.Helper()
	var resolved any
	state := "open"
	if end >= 0 {
		state, resolved = "resolved", s.ms(end)
	}
	s.h.Exec(s.t, `INSERT INTO incidents (id, workspace_id, source_type, source_id, source_name, kind, severity, state, dedupe_key, cause,
		last_reason, url, started_ms, resolved_ms, last_seen_ms, created, updated)
		VALUES (?, ?, ?, ?, 'hidden source', ?, 'critical', ?, ?, 'hidden cause', 'hidden reason', '/w/x', ?, ?, 1, 1, 1)`,
		id, s.f.W.ID, typ, source, kind, state, id, s.ms(start), resolved)
}

func body(more ...any) map[string]any {
	out := map[string]any{"title": "Status", "slug": "status", "lang": "en", "time_zone": "UTC"}
	for i := 0; i < len(more); i += 2 {
		out[more[i].(string)] = more[i+1]
	}
	return out
}

func on(slug string, items ...item) map[string]any {
	return body("slug", slug, "enabled", true, "items", items)
}

func TestS21_PG_1_S21_API_2_SettingsOfAPage(t *testing.T) {
	t.Parallel()
	s := newScenario(t)
	for _, tc := range []struct {
		field, code string
		body        map[string]any
	}{
		{"title", "required", body("title", " ")},
		{"title", "too_long", body("title", strings.Repeat("я", 81))},
		{"intro", "too_long", body("intro", strings.Repeat("я", 501))},
		{"slug", "required", body("slug", "")},
		{"slug", "invalid", body("slug", "ab")},
		{"slug", "invalid", body("slug", "-shop")},
		{"slug", "invalid", body("slug", "Shop")},
		{"slug", "invalid", body("slug", strings.Repeat("a", 65))},
		{"lang", "invalid", body("lang", "de")},
		{"time_zone", "invalid", body("time_zone", "Mars/Base")},
		{"rid", "invalid", body("rid", "a b")},
	} {
		s.refused(http.MethodPost, "", tc.field, tc.code, tc.body)
	}
	first := s.save(http.MethodPost, "", body("rid", "once"), 201)
	if !regexp.MustCompile(`^[a-z2-7]{10}$`).MatchString(first.Code) || first.Slug != "status" || first.Enabled {
		t.Fatalf("a new page = %+v, want a code of 10 characters, its name and off", first)
	}
	if again := s.save(http.MethodPost, "", body("rid", "once"), 201); again.ID != first.ID || again.Code != first.Code {
		t.Fatal("a repeated create made a second page or another code")
	}
	if kept := s.save(http.MethodPatch, "/"+first.ID, body("title", "New"), 200); kept.Code != first.Code {
		t.Fatal("an edit that keeps the name changed the code")
	}
	if auto := s.save(http.MethodPatch, "/"+first.ID, body("lang", "auto"), 200); auto.Lang != "auto" {
		t.Fatalf("a page in the visitor's language is saved as %q", auto.Lang)
	}
	// Another workspace has a page of the same name.
	s.h.Exec(t, `INSERT INTO status_pages (id, workspace_id, code, slug, title, lang, time_zone, created, updated)
		VALUES ('other', ?, 'other', 'shop', 'Other', 'en', 'UTC', 1, 1)`, s.f.W2.ID)
	renamed := s.save(http.MethodPatch, "/"+first.ID, body("slug", "shop"), 200)
	if renamed.Slug != "shop" || renamed.Code == first.Code || len(renamed.Code) != 10 {
		t.Fatalf("a renamed page = %+v, want the name shop and a new code", renamed)
	}
	if again := s.save(http.MethodPatch, "/"+first.ID, body("slug", "shop"), 200); again.Code != renamed.Code {
		t.Fatal("a repeated rename changed the code again")
	}
	s.do(s.f.Dev, http.MethodPatch, "/status-pages/other", body(), 404, "not_found")
	s.do(s.f.Dev, http.MethodDelete, "/status-pages/other", nil, 404, "not_found")
}

func TestS21_PG_2_LimitOfPages(t *testing.T) {
	t.Parallel()
	s := newScenario(t)
	limits := "/api/watchet/workspaces/" + s.f.W.ID + "/limits"
	set := func(n, status int, code string) {
		t.Helper()
		r := s.f.Adm.Do(http.MethodPatch, limits, map[string]any{"limits": map[string]int{"status_pages": n}},
			apptest.Confirm("workspace.limits", s.f.W.ID))
		if r.Status() != status || r.Code() != code {
			t.Fatalf("limit %d: HTTP %d %s, want %d %s: %s", n, r.Status(), r.Code(), status, code, r.Body())
		}
		if status == 400 && !r.Contains("out_of_range") {
			t.Errorf("limit %d: %s", n, r.Body())
		}
	}
	s.save(http.MethodPost, "", body(), 201)
	s.do(s.f.Dev, http.MethodPost, "/status-pages", body(), 409, "quota_exceeded")
	set(11, 400, "validation")
	set(10, 200, "")
	var list struct{ Limit int }
	if s.do(s.f.Obs, http.MethodGet, "/status-pages", nil, 200, "").Decode(&list); list.Limit != 10 {
		t.Errorf("the list names the limit %d, want 10", list.Limit)
	}
	for range 9 {
		s.save(http.MethodPost, "", body(), 201)
	}
	s.do(s.f.Dev, http.MethodPost, "/status-pages", body(), 409, "quota_exceeded")
	set(0, 200, "")
	if n := len(s.h.Read(t, "SELECT id FROM status_pages")); n != 10 {
		t.Errorf("a lowered limit left %d pages, want 10", n)
	}
}

func TestS21_PG_3_NoEmptyPublicPage(t *testing.T) {
	t.Parallel()
	s := newScenario(t)
	s.refused(http.MethodPost, "", "items", "required", body("enabled", true))
	p := s.save(http.MethodPost, "", on("shop", s.site("shop", "Shop", "up")), 201)
	s.refused(http.MethodPatch, "/"+p.ID, "items", "required", on("shop"))
	if n := len(s.open("shop").Blocks); n != 1 {
		t.Errorf("the page has %d blocks after a refused edit", n)
	}
}

func TestS21_BLK_1_BlocksOfAPage(t *testing.T) {
	t.Parallel()
	s := newScenario(t)
	a, b := s.site("a", "Alpha", "up"), s.site("b", "Beta", "up")
	s.h.Exec(t, `INSERT INTO sites (id, workspace_id, name, url, check_ssl, created, updated) VALUES ('foreign', ?, 'F', 'https://f.test/', 0, 1, 1)`, s.f.W2.ID)
	many := make([]item, 101)
	for i := range many {
		many[i] = item{Kind: "site", ID: fmt.Sprint(i)}
	}
	for code, items := range map[string][]item{
		"not_found": {a, {Kind: "site", ID: "foreign"}}, "invalid": {a, a}, "too_long": many,
	} {
		s.refused(http.MethodPost, "", "items", code, body("items", items))
	}
	s.refused(http.MethodPost, "", "items", "invalid", body("items", []item{{Kind: "ssl", ID: "a"}}))
	s.refused(http.MethodPost, "", "items", "invalid", body("items", []item{{Kind: "site", ID: "a", Metrics: []string{"cpu"}}}))
	s.refused(http.MethodPost, "", "items", "too_long", body("items", []item{{Kind: "site", ID: "a", PublicName: strings.Repeat("я", 81)}}))
	b.PublicName = " Shop "
	s.save(http.MethodPost, "", on("shop", b, a), 201)
	names := func() (out []string) {
		for _, block := range s.open("shop").Blocks {
			out = append(out, block.Name)
		}
		return out
	}
	// S21-BLK-2: a public name wins over the object's own.
	if got := names(); !slices.Equal(got, []string{"Shop", "Alpha"}) {
		t.Fatalf("blocks = %v", got)
	}
	s.h.Exec(t, "DELETE FROM sites WHERE id='b'")
	s.h.Clock().Advance(61 * time.Second)
	if got := names(); !slices.Equal(got, []string{"Alpha"}) {
		t.Errorf("blocks without the deleted site = %v", got)
	}
	var list struct{ Items []page }
	s.do(s.f.Obs, http.MethodGet, "/status-pages", nil, 200, "").Decode(&list)
	if len(list.Items) != 1 || len(list.Items[0].Items) != 1 || list.Items[0].Items[0].Name != "Alpha" {
		t.Errorf("the team's list = %+v", list.Items)
	}
}

func TestS21_BLK_2_PublicName(t *testing.T) {
	t.Parallel()
	s := newScenario(t)
	site := s.site("a", "internal-7", "up")
	site.PublicName = "Shop"
	s.save(http.MethodPost, "", on("shop", site), 201)
	if r := s.do(s.h.Anon(), http.MethodGet, s.at("shop"), nil, 200, ""); r.Contains("internal-7") || !r.Contains(`"Shop"`) {
		t.Errorf("the public name does not hide the own one: %s", r.Body())
	}
}

func near(got *float64, want float64) bool { return got != nil && *got > want-0.01 && *got < want+0.01 }

func TestS21_BLK_3_UptimeOfSitesAndHeartbeats(t *testing.T) {
	t.Parallel()
	s := newScenario(t)
	site := s.site("shop", "Shop", "degraded")
	// 23 hours of 2025-12-30 up, one half down and a quarter down inside maintenance.
	for hour := range 24 {
		down, maint := 0, 0
		if hour == 5 {
			down, maint = 1800, 900
		}
		s.h.Exec(t, `INSERT INTO site_checks_1h (site_id, ts, checks, fails, avg_ms, p95_ms, max_ms, down_s, paused_s, unknown_s, maint_s)
			VALUES ('shop', ?, 60, 0, 1, 1, 1, ?, 0, 0, ?)`, s.now.Add(time.Duration(hour-48)*time.Hour).Unix(), down, maint)
	}
	var hb struct{ ID string }
	s.do(s.f.Dev, http.MethodPost, "/heartbeats", map[string]any{"name": "Nightly"}, 201, "").Decode(&hb)
	s.h.Exec(t, "UPDATE heartbeats SET status='down' WHERE id=?", hb.ID)
	s.h.Exec(t, "DELETE FROM heartbeat_status_log WHERE heartbeat_id=?", hb.ID)
	// Down from 21:00 to 23:00 UTC on 2025-12-29, which is midnight to 02:00 on the 30th in Tallinn's zone + 1.
	for ago, status := range map[time.Duration]string{80 * time.Hour: "up", 51 * time.Hour: "down", 49 * time.Hour: "up", 0: "down"} {
		s.h.Exec(t, "INSERT INTO heartbeat_status_log (heartbeat_id, ts_ms, status) VALUES (?, ?, ?)", hb.ID, s.ms(ago), status)
	}
	in := on("shop", site, item{Kind: "heartbeat", ID: hb.ID})
	in["time_zone"] = "Europe/Moscow"
	s.save(http.MethodPost, "", in, 201)
	v := s.open("shop")
	first, second := v.Blocks[0], v.Blocks[1]
	if v.State != "down" || first.State != "degraded" || second.State != "down" {
		t.Errorf("states: page %s, site %s, heartbeat %s", v.State, first.State, second.State)
	}
	known := 24*3600.0 - 900
	want := (1 - 1800/known) * 100
	if len(first.Days) != 90 || !near(first.Uptime, want) || !near(first.on("2025-12-30").Uptime, want) || first.on("2025-12-30").MaintenanceS != 900 {
		t.Errorf("site: %d days, uptime %v, day %+v, want %.2f", len(first.Days), first.Uptime, first.on("2025-12-30"), want)
	}
	if first.on("2025-12-29").Uptime != nil {
		t.Error("a day without checks has an uptime")
	}
	// Midnight in Moscow is 21:00 UTC, so the two hours are of the 30th there.
	if len(second.Days) != 90 || !near(second.on("2025-12-29").Uptime, 100) || !near(second.on("2025-12-30").Uptime, 22.0/24*100) {
		t.Errorf("heartbeat: %d days, 29th %v, 30th %v", len(second.Days), second.on("2025-12-29").Uptime, second.on("2025-12-30").Uptime)
	}
}

func (s scenario) server(name string) string {
	s.t.Helper()
	s.h.Exec(s.t, `INSERT INTO servers (id, workspace_id, name, status, host_info, created, updated)
		VALUES ('server', ?, ?, 'offline', '{"hostname":"hidden-host"}', 1, 1)`, s.f.W.ID, name)
	return "server"
}

func (s scenario) backupJob() string {
	s.t.Helper()
	s.h.Exec(s.t, `INSERT INTO backup_sources (id, server_id, name, type, database, created, updated)
		VALUES ('source', 'server', 'shop-db', 'postgres', 'hidden_database', 1, 1)`)
	s.h.Exec(s.t, "INSERT INTO backup_jobs (id, source_id, schedule_from_ms, created, updated) VALUES ('job', 'source', 1, 1, 1)")
	return "job"
}

func (s scenario) backupRun(id, status string, ago time.Duration) {
	s.t.Helper()
	var snapshot any
	if status == "success" {
		snapshot = strings.Repeat("a", 64)
	}
	s.h.Exec(s.t, `INSERT INTO backup_runs (id, job_id, trigger, command_id, status, created_ms, finished_ms, snapshot_id, error)
		VALUES (?, 'job', 'manual', ?, ?, 1, ?, ?, 'hidden error')`, id, id, status, s.ms(ago), snapshot)
}

func (s scenario) errorProject() string {
	s.t.Helper()
	s.h.Exec(s.t, `INSERT INTO error_projects (id, workspace_id, int_id, name, public_key, user_hash_key, created, updated)
		VALUES ('project', ?, 7, 'Checkout', ?, 'k', 1, 1)`, s.f.W.ID, strings.Repeat("a", 32))
	return "project"
}

func TestS21_BLK_4_ServersBackupsAndErrors(t *testing.T) {
	t.Parallel()
	s := newScenario(t)
	server := s.server("Web")
	for _, m := range [][3]any{{10, 20.0, 100}, {12, 40.0, 300}} {
		ts := s.now.Add(-time.Duration(m[0].(int)) * time.Minute).Unix()
		s.h.Exec(t, "INSERT INTO metrics_1m (server_id, ts, cpu, mem_used, mem_total, n) VALUES ('server', ?, ?, ?, 1000, 1)", ts, m[1], m[2])
		s.h.Exec(t, `INSERT INTO disk_metrics_1m (server_id, mount, ts, used_sum, avail_sum, total_max, pct_max, n)
			VALUES ('server', '/hidden', ?, 90, 10, 100, 90, 1), ('server', '/', ?, 10, 90, 100, 10, 1)`, ts, ts)
	}
	s.h.Exec(t, "INSERT INTO metrics_1m (server_id, ts, cpu, n) VALUES ('server', ?, 99, 1)", s.now.Add(-25*time.Hour).Unix())
	s.backupJob()
	s.backupRun("r1", "failed", 25*time.Hour)
	s.backupRun("r2", "success", 26*time.Hour)
	s.backupRun("r3", "outcome_unknown", 50*time.Hour)
	s.errorProject()
	for _, hour := range []int{1, 2, 30} {
		s.h.Exec(t, "INSERT INTO error_project_counts_1h (project_id, ts, n) VALUES ('project', ?, 5)", s.now.Add(-time.Duration(hour)*time.Hour).Unix())
	}
	s.refused(http.MethodPost, "", "items", "invalid", body("items", []item{{Kind: "server", ID: server}}))
	s.refused(http.MethodPost, "", "items", "invalid", body("items", []item{{Kind: "server", ID: server, Metrics: []string{"load"}}}))
	s.save(http.MethodPost, "", on("shop", item{Kind: "server", ID: server, Metrics: []string{"memory", "disk"}},
		item{Kind: "backup_job", ID: "job"}, item{Kind: "error_project", ID: "project"}), 201)
	v := s.open("shop")
	load := v.Blocks[0].Load
	if v.Blocks[0].State != "down" || len(load) != 2 || len(load["memory"]) != 1 || load["memory"][0].Value != 20 || load["disk"][0].Value != 90 {
		t.Errorf("server = %+v, want the average memory of 20 and the fullest disk of 90, no CPU", v.Blocks[0])
	}
	backup := v.Blocks[1]
	if backup.Name != "shop-db" || len(backup.Days) != 30 || backup.on("2025-12-30").Backup != "ok" ||
		backup.on("2025-12-29").Backup != "failed" || backup.on("2025-12-31").Backup != "" {
		t.Errorf("backups = %+v", backup)
	}
	errors := v.Blocks[2]
	if n := errors.on("2025-12-31").Events; len(errors.Days) != 30 || n == nil || *n != 10 || *errors.on("2025-12-30").Events != 5 || *errors.on("2025-12-29").Events != 0 {
		t.Errorf("errors = %+v", errors)
	}
}

func TestS21_PUB_1_OnlyPagesThatAreOn(t *testing.T) {
	t.Parallel()
	s := newScenario(t)
	site := s.site("shop", "Shop", "up")
	p := s.save(http.MethodPost, "", body("slug", "shop", "items", []item{site}), 201)
	closed := func(code, why string) {
		t.Helper()
		r := s.h.Anon().Do(http.MethodGet, public+code, nil)
		if r.Status() != 404 || r.Code() != "not_found" || !r.Contains(`"message":"not found"`) {
			t.Errorf("%s: HTTP %d %s", why, r.Status(), r.Body())
		}
	}
	closed(p.Code, "a new page")
	shop := on("shop", site)
	shop["lang"] = "auto"
	s.save(http.MethodPatch, "/"+p.ID, shop, 200)
	if v := s.open("shop"); v.Slug != "shop" || v.Lang != "auto" {
		t.Errorf("the page tells the name %q and the language %q", v.Slug, v.Lang)
	}
	closed("shop", "a name without the code")
	old := p.Code
	p = s.save(http.MethodPatch, "/"+p.ID, on("store", site), 200)
	s.open("store")
	closed(old, "the address before a rename")
	confirm := apptest.Confirm("workspace.suspend", s.f.W.ID)
	if r := s.f.Adm.Do(http.MethodPost, "/api/watchet/workspaces/"+s.f.W.ID+"/suspend", nil, confirm); r.Status() >= 300 {
		t.Fatalf("suspend: %d %s", r.Status(), r.Body())
	}
	closed(p.Code, "a suspended workspace")
	confirm = apptest.Confirm("workspace.resume", s.f.W.ID)
	if r := s.f.Adm.Do(http.MethodPost, "/api/watchet/workspaces/"+s.f.W.ID+"/resume", nil, confirm); r.Status() >= 300 {
		t.Fatalf("resume: %d %s", r.Status(), r.Body())
	}
	s.open("store")
	s.h.Restart()
	s.open("store")
	s.save(http.MethodPatch, "/"+p.ID, body("slug", "store", "items", []item{site}), 200)
	closed(p.Code, "a page turned off")
	s.save(http.MethodPatch, "/"+p.ID, on("store", site), 200)
	s.do(s.f.Dev, http.MethodDelete, "/status-pages/"+p.ID, nil, 204, "")
	closed(p.Code, "a deleted page")
}

// keysOf lists every key of a JSON value with its path.
func keysOf(prefix string, value any, out map[string]bool) {
	switch v := value.(type) {
	case map[string]any:
		for key, inner := range v {
			out[prefix+key] = true
			keysOf(prefix+key+".", inner, out)
		}
	case []any:
		for _, inner := range v {
			keysOf(prefix, inner, out)
		}
	}
}

func TestS21_PUB_2_NothingButTheChosen(t *testing.T) {
	t.Parallel()
	s := newScenario(t)
	shop := s.site("shop", "Shop", "down")
	s.site("secret", "hidden site", "up")
	s.server("Web")
	s.h.Exec(t, "INSERT INTO metrics_1m (server_id, ts, cpu, mem_used, mem_total, n) VALUES ('server', ?, 5, 1, 2, 1)", s.now.Add(-time.Hour).Unix())
	s.backupJob()
	s.backupRun("r1", "failed", time.Hour)
	s.errorProject()
	s.incident("inc", "site", "shop", "site_down", time.Hour, -1)
	s.do(s.f.Dev, http.MethodPost, "/incidents/inc/messages", map[string]any{"text": "We are on it"}, 201, "")
	s.do(s.f.Dev, http.MethodPost, "/maintenance/start", map[string]any{
		"name": "hidden window", "duration_min": 30, "all": true, "public_text": "Planned work",
	}, 201, "")
	s.h.Exec(t, "UPDATE workspaces SET name='hidden workspace' WHERE id=?", s.f.W.ID)
	s.save(http.MethodPost, "", on("shop", shop, item{Kind: "server", ID: "server", Metrics: []string{"cpu"}},
		item{Kind: "backup_job", ID: "job"}, item{Kind: "error_project", ID: "project"}), 201)
	r := s.do(s.h.Anon(), http.MethodGet, s.at("shop"), nil, 200, "")
	if text := string(r.Body()); strings.Contains(text, "hidden") || strings.Contains(text, s.f.W.ID) || strings.Contains(text, s.f.W.Slug+`"`) {
		t.Errorf("the page tells what nobody chose: %s", text)
	}
	var value any
	if err := json.Unmarshal(r.Body(), &value); err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	keysOf("", value, found)
	want := strings.Fields(`blocks blocks.days blocks.days.backup blocks.days.day blocks.days.events blocks.kind blocks.load
		blocks.load.cpu blocks.load.cpu.ts_ms blocks.load.cpu.value blocks.maintenance blocks.name blocks.state built_ms incidents
		incidents.end_ms incidents.messages incidents.messages.at_ms incidents.messages.text incidents.object incidents.start_ms
		incidents.state intro lang maintenance maintenance.end_ms maintenance.objects maintenance.start_ms maintenance.text
		slug state time_zone title`)
	got := make([]string, 0, len(found))
	for key := range found {
		got = append(got, key)
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("keys of the answer:\n got %v\nwant %v", got, want)
	}
}

func TestS21_PUB_3_SnapshotOfAMinute(t *testing.T) {
	t.Parallel()
	s := newScenario(t)
	a, b := s.site("a", "Alpha", "up"), s.site("b", "Beta", "up")
	p := s.save(http.MethodPost, "", on("shop", a, b), 201)
	first := s.do(s.h.Anon(), http.MethodGet, s.at("shop"), nil, 200, "")
	if got := first.Header("Cache-Control"); got != "public, max-age=60" {
		t.Errorf("Cache-Control = %q", got)
	}
	s.h.Exec(t, "UPDATE site_state SET status='down' WHERE site_id='a'")
	var visitors sync.WaitGroup
	for range 20 {
		visitors.Go(func() {
			if r := s.h.Anon().Do(http.MethodGet, s.at("shop"), nil); r.Status() != 200 || r.Header("ETag") != first.Header("ETag") {
				t.Errorf("a visitor within the minute: HTTP %d, ETag %s", r.Status(), r.Header("ETag"))
			}
		})
	}
	visitors.Wait()
	s.h.Clock().Advance(50 * time.Second)
	if r := s.do(s.h.Anon(), http.MethodGet, s.at("shop"), nil, 200, ""); r.Header("ETag") != first.Header("ETag") {
		t.Errorf("a new snapshot after 50 seconds: %s", r.Body())
	}
	s.h.Clock().Advance(11 * time.Second)
	second := s.do(s.h.Anon(), http.MethodGet, s.at("shop"), nil, 200, "")
	if !second.Contains(`"down"`) || second.Header("ETag") == first.Header("ETag") {
		t.Errorf("after a minute: %s", second.Body())
	}
	known := s.h.Anon().Do(http.MethodGet, s.at("shop"), nil, apptest.Header("If-None-Match", second.Header("ETag")))
	if known.Status() != 304 || len(known.Body()) != 0 {
		t.Errorf("a repeat with the ETag: HTTP %d, %d bytes", known.Status(), len(known.Body()))
	}
	s.save(http.MethodPatch, "/"+p.ID, on("shop", b), 200)
	if r := s.do(s.h.Anon(), http.MethodGet, s.at("shop"), nil, 200, ""); r.Contains("Alpha") {
		t.Error("a block taken away still shows")
	}
}

func TestS21_PUB_4_SearchEngines(t *testing.T) {
	t.Parallel()
	s := newScenario(t)
	in := on("shop", s.site("shop", "Shop", "up"))
	p := s.save(http.MethodPost, "", in, 201)
	robots := func(path, want string) {
		t.Helper()
		if got := s.h.Anon().Do(http.MethodGet, path, nil).Header("X-Robots-Tag"); got != want {
			t.Errorf("%s: X-Robots-Tag %q, want %q", path, got, want)
		}
	}
	robots(public+p.Code, "noindex")
	robots("/status/"+p.Code+"/shop", "noindex")
	in["indexed"] = true
	s.save(http.MethodPatch, "/"+p.ID, in, 200)
	robots(public+p.Code, "")
	robots("/status/"+p.Code+"/shop", "")
	robots("/status/"+p.Code+"/shop/", "")
	// Only the page's own address may be listed, not one with a name somebody made up.
	robots("/status/"+p.Code+"/other", "noindex")
	robots("/status/"+p.Code, "noindex")
	robots(public+"unknown", "noindex")
	robots("/status/unknown/shop", "noindex")
}

func TestS21_INC_1_OutagesOfThePage(t *testing.T) {
	t.Parallel()
	s := newScenario(t)
	shop := s.site("shop", "Shop", "down")
	s.site("other", "Other", "down")
	day := 24 * time.Hour
	s.incident("open", "site", "shop", "site_down", 40*day, -1)
	s.incident("slow", "site", "shop", "site_degraded", 3*day, 2*day)
	s.incident("old", "site", "shop", "site_down", 32*day, 31*day)
	s.incident("elsewhere", "site", "other", "site_down", day, -1)
	s.incident("disk", "server", "server", "disk_usage", day, -1)
	s.incident("planned", "site", "shop", "site_down", 5*day, 5*day-time.Hour)
	s.incident("longer", "site", "shop", "site_down", 6*day, 5*day)
	s.server("Web")
	for id, start := range map[string]time.Duration{"r1": 5*day + time.Minute, "r2": 6*day + time.Minute} {
		s.h.Exec(t, `INSERT INTO maintenance_runs (id, workspace_id, window_id, name, all_objects, start_ms, end_ms) VALUES (?, ?, ?, 'W', 1, ?, ?)`,
			id, s.f.W.ID, id, s.ms(start), s.ms(start-2*time.Hour))
	}
	s.save(http.MethodPost, "", on("shop", shop, item{Kind: "server", ID: "server", Metrics: []string{"cpu"}}), 201)
	var got []string
	for _, i := range s.open("shop").Incidents {
		end := "open"
		if i.EndMS != nil {
			end = time.UnixMilli(*i.EndMS).UTC().Format(time.DateOnly)
		}
		got = append(got, i.Object+" "+i.State+" "+time.UnixMilli(i.StartMS).UTC().Format(time.DateOnly)+" "+end)
	}
	want := []string{"Shop degraded 2025-12-29 2025-12-30", "Shop down 2025-12-26 2025-12-27", "Shop down 2025-11-22 open"}
	if !slices.Equal(got, want) {
		t.Errorf("incidents:\n got %q\nwant %q", got, want)
	}
}

func TestS21_INC_1_AnOpenOutageIsNeverCutOff(t *testing.T) {
	t.Parallel()
	s := newScenario(t)
	s.save(http.MethodPost, "", on("shop", s.site("shop", "Shop", "down")), 201)
	s.incident("open", "site", "shop", "site_down", 200*time.Hour, -1)
	for i := range 110 {
		start := time.Duration(i+2) * time.Hour
		s.incident(fmt.Sprintf("short%d", i), "site", "shop", "site_down", start, start-time.Minute)
	}
	got := s.open("shop").Incidents
	if len(got) != 100 || got[99].EndMS != nil || got[0].StartMS <= got[1].StartMS {
		t.Fatalf("%d incidents, the oldest %+v; want the open one last, by time", len(got), got[len(got)-1])
	}
}

func TestS21_INC_2_S21_API_2_MessagesOfTheTeam(t *testing.T) {
	t.Parallel()
	s := newScenario(t)
	s.save(http.MethodPost, "", on("shop", s.site("shop", "Shop", "down")), 201)
	s.incident("inc", "site", "shop", "site_down", time.Hour, -1)
	const path = "/incidents/inc/messages"
	for text, code := range map[string]string{" ": "required", strings.Repeat("я", 1001): "too_long"} {
		if r := s.do(s.f.Dev, http.MethodPost, path, map[string]any{"text": text}, 400, "validation"); !r.Contains(code) {
			t.Errorf("%d characters: %s", len(text), r.Body())
		}
	}
	s.do(s.f.Dev, http.MethodPost, "/incidents/none/messages", map[string]any{"text": "x"}, 404, "not_found")
	s.do(s.f.Obs, http.MethodPost, path, map[string]any{"text": "x"}, 403, "forbidden")
	var list struct{ Items []struct{ ID, Text string } }
	for range 2 {
		s.do(s.f.Dev, http.MethodPost, path, map[string]any{"text": "<b>Looking</b>", "rid": "one"}, 201, "").Decode(&list)
	}
	if len(list.Items) != 1 {
		t.Fatalf("a repeated message is there %d times", len(list.Items))
	}
	s.h.Clock().Advance(time.Second)
	s.do(s.f.Dev, http.MethodPost, path, map[string]any{"text": "Fixed"}, 201, "")
	shown := s.open("shop").Incidents[0].Messages
	if len(shown) != 2 || shown[0].Text != "<b>Looking</b>" || shown[1].Text != "Fixed" || shown[1].AtMS != s.now.Add(time.Second).UnixMilli() {
		t.Errorf("messages = %+v", shown)
	}
	s.do(s.f.Dev, http.MethodDelete, path+"/"+list.Items[0].ID, nil, 200, "")
	if left := s.open("shop").Incidents[0].Messages; len(left) != 1 || left[0].Text != "Fixed" {
		t.Errorf("messages after a delete = %+v", left)
	}
	s.do(s.f.Dev, http.MethodDelete, path+"/"+list.Items[0].ID, nil, 404, "not_found")
}

func TestS21_INC_3_HiddenIncidents(t *testing.T) {
	t.Parallel()
	s := newScenario(t)
	shop := s.site("shop", "Shop", "down")
	s.incident("inc", "site", "shop", "site_down", time.Hour, -1)
	s.do(s.f.Dev, http.MethodPost, "/incidents/inc/messages", map[string]any{"text": "We are on it"}, 201, "")
	raw := func() string { return string(s.do(s.h.Anon(), http.MethodGet, s.at("shop"), nil, 200, "").Body()) }

	p := s.save(http.MethodPost, "", on("shop", shop), 201)
	if text := raw(); p.HideIncidents || !strings.Contains(text, "We are on it") {
		t.Fatalf("a new page hides its incidents: %s", text)
	}
	hidden := on("shop", shop)
	hidden["hide_incidents"] = true
	if p = s.save(http.MethodPatch, "/"+p.ID, hidden, 200); !p.HideIncidents {
		t.Error("the edit was not kept")
	}
	if text := raw(); strings.Contains(text, `"incidents"`) || strings.Contains(text, "We are on it") {
		t.Errorf("the page still tells of its incidents: %s", text)
	}
	if v := s.open("shop"); v.State != "down" || len(v.Blocks) != 1 || v.Blocks[0].State != "down" {
		t.Errorf("hiding the incidents changed the state: %+v", v)
	}
	// A page without incidents says so; only a page that hides them leaves them out.
	s.h.Exec(t, "DELETE FROM incidents")
	s.save(http.MethodPatch, "/"+p.ID, on("shop", shop), 200)
	if text := raw(); !strings.Contains(text, `"incidents":[]`) {
		t.Errorf("a page without incidents: %s", text)
	}
}

func TestS21_WIN_1_MaintenanceOnThePage(t *testing.T) {
	t.Parallel()
	s := newScenario(t)
	shop := s.site("shop", "Shop", "down")
	other := s.site("other", "Other", "up")
	chosen := func(id string) []map[string]string { return []map[string]string{{"type": "site", "id": id}} }
	plan := func(start time.Duration, id, text string) string {
		var w struct{ ID string }
		s.do(s.f.Dev, http.MethodPost, "/maintenance", map[string]any{
			"name": "hidden", "repeat": "daily", "start": s.now.Add(start).Format("2006-01-02T15:04"), "time_zone": "UTC",
			"duration_min": 60, "items": chosen(id), "public_text": text,
		}, 201, "").Decode(&w)
		return w.ID
	}
	plan(48*time.Hour, "shop", "New version")
	plan(15*24*time.Hour, "shop", "Too far")
	plan(time.Hour, "other", "Not here")
	s.do(s.f.Dev, http.MethodPost, "/maintenance", map[string]any{
		"name": "x", "repeat": "once", "start": "2026-01-02T00:00", "time_zone": "UTC", "duration_min": 5, "all": true,
		"public_text": strings.Repeat("я", 501),
	}, 400, "validation")
	s.do(s.f.Dev, http.MethodPost, "/maintenance/start", map[string]any{"name": "hidden", "duration_min": 30, "items": chosen("shop"), "public_text": "Now"}, 201, "")
	page := s.save(http.MethodPost, "", on("shop", shop), 201)
	v := s.open("shop")
	if len(v.Maintenance) != 2 || v.Maintenance[0].Text != "Now" || v.Maintenance[1].Text != "New version" ||
		v.Maintenance[1].StartMS != s.now.Add(48*time.Hour).UnixMilli() || v.Maintenance[1].EndMS != s.now.Add(49*time.Hour).UnixMilli() ||
		!slices.Equal(v.Maintenance[0].Objects, []string{"Shop"}) {
		t.Errorf("maintenance = %+v", v.Maintenance)
	}
	if v.State != "maintenance" || v.Blocks[0].State != "down" || !v.Blocks[0].Maintenance {
		t.Errorf("a site down inside a window: page %s, block %+v", v.State, v.Blocks[0])
	}
	// A run keeps the text it started with.
	s.h.Exec(t, "UPDATE maintenance_windows SET public_text='Later' WHERE public_text='Now'")
	s.h.Clock().Advance(61 * time.Second)
	if got := s.open("shop").Maintenance[0].Text; got != "Now" {
		t.Errorf("the running window says %q", got)
	}
	// A window that is only planned marks nothing.
	s.save(http.MethodPatch, "/"+page.ID, on("shop", other), 200)
	if v := s.open("shop"); len(v.Maintenance) != 1 || v.State != "up" || v.Blocks[0].Maintenance {
		t.Errorf("a site with a planned window: %+v", v)
	}
}

func TestS21_API_1_KeyAndAudit(t *testing.T) {
	t.Parallel()
	s := newScenario(t)
	p := s.save(http.MethodPost, "", body("slug", "shop"), 201)
	s.save(http.MethodPatch, "/"+p.ID, body("slug", "shop"), 200)
	s.do(s.f.Obs, http.MethodPost, "/status-pages", body(), 403, "forbidden")
	s.h.Exec(t, `UPDATE workspace_members SET permissions='["maintenance.manage","sites.manage"]' WHERE user_id=(SELECT id FROM users WHERE email='dev@test.local')`)
	s.do(s.f.Dev, http.MethodDelete, "/status-pages/"+p.ID, nil, 403, "forbidden")
	s.do(s.f.Dev, http.MethodGet, "/status-pages", nil, 200, "")
	var actions []string
	for _, row := range s.h.Read(t, "SELECT action FROM audit_log WHERE action LIKE 'status.%' ORDER BY id") {
		actions = append(actions, row["action"].(string))
	}
	if !slices.Equal(actions, []string{"status.create", "status.update"}) {
		t.Errorf("audit = %v", actions)
	}
}
