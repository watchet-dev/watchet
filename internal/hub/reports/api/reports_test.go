package api_test

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/app"
	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/jobs"
	"github.com/watchet-dev/watchet/internal/hub/reports"
)

type row struct {
	Name         string   `json:"name"`
	Uptime       *float64 `json:"uptime"`
	DownS        int64    `json:"down_s"`
	MaintenanceS int64    `json:"maintenance_s"`
	NoDataS      int64    `json:"no_data_s"`
	Outages      int      `json:"outages"`
	AvgMS        *int64   `json:"avg_ms"`
}

type report struct {
	From   string   `json:"from"`
	To     string   `json:"to"`
	Uptime *float64 `json:"uptime"`
	Sites  []row    `json:"sites"`
}

type scenario struct {
	t    *testing.T
	h    *apptest.Hub
	f    apptest.Seed
	base string
	now  time.Time
}

func newScenario(t *testing.T, extra ...apptest.Option) scenario {
	t.Helper()
	h := apptest.New(t, append([]apptest.Option{apptest.WithAdmin(), apptest.WithFakeNet(true)}, extra...)...)
	f := h.Seed()
	h.Exec(t, `UPDATE workspace_members SET permissions='["status.manage"]' WHERE user_id=(SELECT id FROM users WHERE email='dev@test.local')`)
	h.Exec(t, `INSERT INTO notification_channels (id, workspace_id, name, type, config, enabled, created, updated)
		VALUES ('channel', ?, 'Chat', 'telegram', '{}', 0, 1, 1)`, f.W.ID)
	return scenario{t, h, f, "/api/watchet/w/" + f.W.Slug, h.Clock().Now()}
}

func (s scenario) do(c *apptest.Client, method, path string, body any, status int, code string) *apptest.Response {
	s.t.Helper()
	r := c.Do(method, s.base+path, body)
	// The code of a good answer is its own, such as a status page's, not an error's.
	if r.Status() != status || status >= 400 && r.Code() != code {
		s.t.Fatalf("%s %s: HTTP %d %s, want %d %s: %s", method, path, r.Status(), r.Code(), status, code, r.Body())
	}
	return r
}

func (s scenario) site(id, name string) {
	s.t.Helper()
	s.h.Exec(s.t, `INSERT INTO sites (id, workspace_id, name, url, check_ssl, paused, created, updated)
		VALUES (?, ?, ?, 'https://'||?||'.test/', 0, 1, 1, 1)`, id, s.f.W.ID, name, id)
	s.h.Exec(s.t, "INSERT OR REPLACE INTO site_state (site_id, status, status_since_ms) VALUES (?, 'up', 1)", id)
}

func (s scenario) hour(id, at string, down, maint int) {
	s.t.Helper()
	ts, err := time.Parse("2006-01-02T15", at)
	if err != nil {
		s.t.Fatal(err)
	}
	s.h.Exec(s.t, `INSERT INTO site_checks_1h (site_id, ts, checks, fails, avg_ms, p95_ms, max_ms, down_s, paused_s, unknown_s, maint_s)
		VALUES (?, ?, 60, 0, 120, 1, 1, ?, 0, 0, ?)`, id, ts.Unix(), down, maint)
}

func schedule(more ...any) map[string]any {
	out := map[string]any{
		"name": "Clients", "scope": "all", "period": "week", "hour": 9, "time_zone": "Europe/Moscow", "lang": "ru", "form": "full",
		"channel_ids": []string{"channel"},
	}
	for i := 0; i < len(more); i += 2 {
		out[more[i].(string)] = more[i+1]
	}
	return out
}

func (s scenario) run() {
	s.t.Helper()
	err := s.h.RunJob("reports")
	for errors.Is(err, jobs.ErrRunning) {
		time.Sleep(5 * time.Millisecond)
		err = s.h.RunJob("reports")
	}
	if err != nil {
		s.t.Fatal(err)
	}
}

func (s scenario) queued() []map[string]any {
	s.t.Helper()
	return s.h.Read(s.t, "SELECT title, body, report_id FROM notifications_log WHERE event='report' ORDER BY id")
}

func TestS21_REP_1_FiguresOfAPeriod(t *testing.T) {
	t.Parallel()
	s := newScenario(t)
	s.site("shop", "Shop")
	s.site("blog", "Blog")
	// 2025-12-10 in Moscow is from 21:00 UTC on the 9th to 21:00 UTC on the 10th.
	s.hour("shop", "2025-12-09T20", 3600, 0)
	s.hour("shop", "2025-12-09T21", 900, 900)
	s.hour("shop", "2025-12-10T20", 0, 0)
	s.hour("shop", "2025-12-10T21", 3600, 0)
	at := time.Date(2025, 12, 9, 21, 0, 0, 0, time.UTC)
	for i, status := range []string{"down", "up", "down", "up"} {
		s.h.Exec(t, "INSERT INTO site_status_log (site_id, ts_ms, status) VALUES ('shop', ?, ?)", at.Add(time.Duration(i)*15*time.Minute).UnixMilli(), status)
	}
	s.h.Exec(t, `INSERT INTO maintenance_runs (id, workspace_id, window_id, name, all_objects, start_ms, end_ms) VALUES ('r', ?, 'w', 'W', 1, ?, ?)`,
		s.f.W.ID, at.Add(30*time.Minute).UnixMilli(), at.Add(45*time.Minute).UnixMilli())
	var got report
	s.do(s.f.Obs, http.MethodGet, "/reports/sla?from=2025-12-10&to=2025-12-10&time_zone=Europe/Moscow", nil, 200, "").Decode(&got)
	if len(got.Sites) != 2 || got.Sites[1].Name != "Blog" || got.Sites[1].Uptime != nil || got.Sites[1].NoDataS != 86400 {
		t.Fatalf("sites = %+v, want Shop, then Blog without data", got.Sites)
	}
	shop := got.Sites[0]
	// 7200 known seconds less 900 in maintenance, 900 of them down: 85.71 percent.
	if shop.Uptime == nil || *shop.Uptime != 85.71 || shop.DownS != 900 || shop.MaintenanceS != 900 || shop.NoDataS != 22*3600 ||
		shop.Outages != 1 || shop.AvgMS == nil || *shop.AvgMS != 120 || *got.Uptime != 85.71 {
		t.Errorf("shop = %+v, uptime %v", shop, *shop.Uptime)
	}
	s.do(s.f.Obs, http.MethodGet, "/reports/sla?from=2025-12-10&to=2025-12-10&sites=blog", nil, 200, "").Decode(&got)
	if len(got.Sites) != 1 || got.Sites[0].Name != "Blog" {
		t.Errorf("chosen sites = %+v", got.Sites)
	}
	// Summer time began at midnight that day in Santiago.
	s.do(s.f.Obs, http.MethodGet, "/reports/sla?from=2025-09-07&to=2025-09-07&time_zone=America/Santiago", nil, 200, "").Decode(&got)
	if got.From != "2025-09-07" || got.To != "2025-09-07" || got.Sites[0].NoDataS != 23*3600 {
		t.Errorf("a day without a midnight: %s to %s, %+v", got.From, got.To, got.Sites[0])
	}
	// The last hours are counted apart from the sum of the older ones.
	s.hour("shop", "2025-12-31T23", 600, 0)
	s.do(s.f.Obs, http.MethodGet, "/reports/sla?from=2025-12-31&to=2025-12-31&sites=shop", nil, 200, "").Decode(&got)
	if got.Sites[0].DownS != 600 {
		t.Errorf("a site down for ten minutes an hour ago: %+v", got.Sites[0])
	}
	for _, query := range []string{"", "?from=2025-12-10&to=2025-12-09", "?from=2024-01-01&to=2025-01-01", "?from=2025-12-10&to=2025-12-10&time_zone=Mars/Base"} {
		s.do(s.f.Obs, http.MethodGet, "/reports/sla"+query, nil, 400, "validation")
	}
}

func TestS21_REP_2_SafeCSV(t *testing.T) {
	t.Parallel()
	s := newScenario(t)
	s.site("a", `=HYPERLINK("https://x.test")`)
	s.site("b", `Shop, "main"`)
	s.site("c", "-1+1")
	s.site("d", "+1")
	s.site("e", "@SUM(A1)")
	r := s.do(s.f.Obs, http.MethodGet, "/reports/sla.csv?from=2025-12-10&to=2025-12-11", nil, 200, "")
	text, ok := strings.CutPrefix(string(r.Body()), "\ufeff")
	if !ok || !strings.Contains(r.Header("Content-Disposition"), "uptime-2025-12-10-2025-12-11.csv") {
		t.Fatalf("no byte order mark or file name: %q", r.Header("Content-Disposition"))
	}
	records, err := csv.NewReader(strings.NewReader(text)).ReadAll()
	if err != nil || len(records) != 6 {
		t.Fatalf("%v: %q", err, text)
	}
	var names []string
	for _, row := range records[1:] {
		names = append(names, row[0])
	}
	slices.Sort(names)
	if !slices.Equal(names, []string{"'+1", "'-1+1", `'=HYPERLINK("https://x.test")`, "'@SUM(A1)", `Shop, "main"`}) {
		t.Errorf("names = %q", names)
	}
}

func TestS21_SCH_1_S21_API_2_ScheduleOfAWorkspace(t *testing.T) {
	t.Parallel()
	s := newScenario(t)
	s.h.Exec(t, `INSERT INTO notification_channels (id, workspace_id, name, type, config, created, updated) VALUES ('foreign', ?, 'F', 'telegram', '{}', 1, 1)`, s.f.W2.ID)
	for _, tc := range []struct {
		code string
		body map[string]any
	}{
		{"required", schedule("name", "")},
		{"invalid", schedule("scope", "some")},
		{"required", schedule("scope", "group")},
		{"required", schedule("scope", "chosen")},
		{"not_found", schedule("scope", "chosen", "site_ids", []string{"none"})},
		{"invalid", schedule("period", "day")},
		{"out_of_range", schedule("hour", 24)},
		{"invalid", schedule("form", "long")},
		{"required", schedule("channel_ids", []string{})},
		{"not_found", schedule("channel_ids", []string{"foreign"})},
	} {
		if r := s.do(s.f.Dev, http.MethodPost, "/report-schedules", tc.body, 400, "validation"); !r.Contains(`"` + tc.code + `"`) {
			t.Errorf("%v: %s", tc.body, r.Body())
		}
	}
	var first, again struct {
		ID     string `json:"id"`
		NextMS int64  `json:"next_ms"`
	}
	s.do(s.f.Dev, http.MethodPost, "/report-schedules", schedule("rid", "one"), 201, "").Decode(&first)
	s.do(s.f.Dev, http.MethodPost, "/report-schedules", schedule("rid", "one"), 201, "").Decode(&again)
	// 2026-01-01 is a Thursday; the next Monday, 09:00 in Moscow, is 06:00 UTC on the 5th.
	if want := time.Date(2026, 1, 5, 6, 0, 0, 0, time.UTC).UnixMilli(); again.ID != first.ID || first.NextMS != want {
		t.Errorf("first %+v, repeated %+v, want next %d", first, again, want)
	}
	s.do(s.f.Dev, http.MethodPatch, "/report-schedules/"+first.ID, schedule("period", "month"), 200, "").Decode(&first)
	if want := time.Date(2026, 1, 1, 6, 0, 0, 0, time.UTC).UnixMilli(); first.NextMS != want {
		t.Errorf("monthly next = %d, want %d", first.NextMS, want)
	}
	for range 19 {
		s.do(s.f.Dev, http.MethodPost, "/report-schedules", schedule(), 201, "")
	}
	s.do(s.f.Dev, http.MethodPost, "/report-schedules", schedule(), 409, "schedule_limit")
	s.do(s.f.Obs, http.MethodDelete, "/report-schedules/"+first.ID, nil, 403, "forbidden")
	s.do(s.f.Dev, http.MethodDelete, "/report-schedules/"+first.ID, nil, 204, "")
}

func TestS21_SCH_2_EachPeriodOnce(t *testing.T) {
	t.Parallel()
	s := newScenario(t)
	s.site("shop", "Shop")
	s.do(s.f.Dev, http.MethodPost, "/report-schedules", schedule(), 201, "")
	s.run()
	if n := len(s.queued()); n != 0 {
		t.Fatalf("%d reports before the time", n)
	}
	// The hub was stopped for three Mondays: only the last week goes out.
	s.h.Exec(t, "UPDATE report_schedules SET next_ms=?", s.now.AddDate(0, 0, -20).UnixMilli())
	s.run()
	s.h.Exec(t, "UPDATE report_schedules SET next_ms=1")
	s.run()
	s.run()
	got := s.queued()
	if len(got) != 1 || got[0]["title"] != "Отчёт о доступности: Clients, 22.12.2025 – 28.12.2025" {
		t.Errorf("queued = %v", got)
	}
}

// TestS21_SCH_2_WaitsForTheHoursBeforeAStop: the hour before a stop is summed up only by the hourly maintenance.
func TestS21_SCH_2_WaitsForTheHoursBeforeAStop(t *testing.T) {
	t.Parallel()
	s := newScenario(t)
	s.site("shop", "Shop")
	s.do(s.f.Dev, http.MethodPost, "/report-schedules", schedule("time_zone", "UTC"), 201, "")
	s.h.Exec(t, "UPDATE report_schedules SET next_ms=1")
	end := time.Date(2025, 12, 29, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct{ last, want int }{{-2, 0}, {-1, 1}} {
		s.h.Exec(t, "INSERT OR REPLACE INTO maintenance_state (task, watermark_ms) VALUES ('sites', ?)", end.Add(time.Duration(tc.last)*time.Hour).UnixMilli())
		s.run()
		if n := len(s.queued()); n != tc.want {
			t.Errorf("%d reports with the hours up to %d summed, want %d", n, tc.last, tc.want)
		}
	}
}

func TestS21_SCH_2_AWeekDoesNotHideItsMonth(t *testing.T) {
	t.Parallel()
	s := newScenario(t)
	s.site("shop", "Shop")
	var sc struct{ ID string }
	s.do(s.f.Dev, http.MethodPost, "/report-schedules", schedule("period", "month"), 201, "").Decode(&sc)
	// The schedule was weekly before; its week of 1 December and the month begin on one day.
	s.h.Exec(t, `INSERT INTO report_sendings (id, workspace_id, schedule_id, first_day, last_day, manual, report, created)
		VALUES ('week', ?, ?, '2025-12-01', '2025-12-07', 0, '{}', 1)`, s.f.W.ID, sc.ID)
	s.h.Clock().Advance(7 * time.Hour) // 10:00 in Moscow on the 1st
	s.h.Exec(t, "UPDATE report_schedules SET next_ms=1")
	s.run()
	if got := s.queued(); len(got) != 1 || got[0]["title"] != "Отчёт о доступности: Clients, 01.12.2025 – 31.12.2025" {
		t.Errorf("queued = %v", got)
	}
}

func TestS21_SCH_2_AChangeLosesNoPeriod(t *testing.T) {
	t.Parallel()
	s := newScenario(t)
	var sc struct {
		ID     string `json:"id"`
		NextMS int64  `json:"next_ms"`
	}
	change := func(more ...any) int64 {
		t.Helper()
		s.do(s.f.Dev, http.MethodPatch, "/report-schedules/"+sc.ID, schedule(append([]any{"period", "month"}, more...)...), 200, "").Decode(&sc)
		return sc.NextMS
	}
	// 03:00 on the 1st in Moscow: the report of December waits for 09:00.
	s.do(s.f.Dev, http.MethodPost, "/report-schedules", schedule("period", "month"), 201, "").Decode(&sc)
	if got, want := change("hour", 5), s.now.Add(2*time.Hour).UnixMilli(); got != want {
		t.Errorf("an hour still to come: %d, want %d", got, want)
	}
	if got, want := change("hour", 2), s.now.UnixMilli(); got != want {
		t.Errorf("an hour that has passed: %d, want at once, %d", got, want)
	}
	s.h.Exec(t, "UPDATE report_schedules SET next_ms=?", s.now.UnixMilli()+1)
	if got, want := change("hour", 2, "name", "Renamed"), s.now.UnixMilli()+1; got != want {
		t.Errorf("only the name changed: %d, want %d", got, want)
	}
	february := time.Date(2026, 1, 31, 23, 0, 0, 0, time.UTC).UnixMilli() // 02:00 in Moscow
	s.h.Exec(t, "UPDATE report_schedules SET next_ms=?", february)
	if got, want := change("hour", 1), february-time.Hour.Milliseconds(); got != want {
		t.Errorf("December was sent: %d, want %d", got, want)
	}
}

func TestS21_SCH_4_S21_API_2_SendNow(t *testing.T) {
	t.Parallel()
	s := newScenario(t)
	var sc struct{ ID string }
	s.do(s.f.Dev, http.MethodPost, "/report-schedules", schedule("form", "summary", "lang", "en"), 201, "").Decode(&sc)
	s.do(s.f.Dev, http.MethodPost, "/report-schedules/"+sc.ID+"/send", map[string]any{}, 409, "no_sites")
	s.site("shop", "Shop")
	s.hour("shop", "2025-12-25T10", 0, 0)
	for range 2 {
		s.do(s.f.Dev, http.MethodPost, "/report-schedules/"+sc.ID+"/send", map[string]any{"rid": "now"}, 204, "")
	}
	if got := s.queued(); len(got) != 1 || !strings.Contains(got[0]["body"].(string), "No site was down.") {
		t.Fatalf("queued = %v", got)
	} else if body := got[0]["body"].(string); !strings.Contains(body, "/reports?schedule="+sc.ID) || !strings.Contains(body, "from=2025-12-22") {
		t.Errorf("no link to the report in %s", body)
	}
	if r := s.do(s.f.Obs, http.MethodGet, "/notifications?event=report", nil, 200, ""); strings.Count(string(r.Body()), `"event":"report"`) != 1 {
		t.Errorf("the history of deliveries: %s", r.Body())
	}
	s.h.Exec(t, "UPDATE report_schedules SET next_ms=1")
	s.run()
	if n := len(s.queued()); n != 2 {
		t.Errorf("%d reports, want the own sending of the period next to the manual one", n)
	}
}

func TestS21_SCH_6_NothingLeftToSendOrNobodyToSendTo(t *testing.T) {
	t.Parallel()
	s := newScenario(t)
	s.site("shop", "Shop")
	s.h.Exec(t, "INSERT INTO item_groups (id, workspace_id, name, created, updated) VALUES ('clients', ?, 'Clients', 1, 1)", s.f.W.ID)
	s.h.Exec(t, "UPDATE sites SET group_id='clients'")
	ids := make(map[string]string)
	for name, fields := range map[string][]any{
		"channel": {"scope", "all"}, "group": {"scope", "group", "group_id", "clients"}, "chosen": {"scope", "chosen", "site_ids", []string{"shop"}},
	} {
		var sc struct{ ID, Problem string }
		s.do(s.f.Dev, http.MethodPost, "/report-schedules", schedule(append(fields, "name", name)...), 201, "").Decode(&sc)
		if sc.Problem != "" {
			t.Errorf("new schedule %s: problem %q", name, sc.Problem)
		}
		ids[name] = sc.ID
	}
	problems := func() map[string]string {
		t.Helper()
		var list struct {
			Items []struct{ Name, Problem string }
		}
		s.do(s.f.Obs, http.MethodGet, "/report-schedules", nil, 200, "").Decode(&list)
		out := make(map[string]string)
		for _, item := range list.Items {
			out[item.Name] = item.Problem
		}
		return out
	}
	s.h.Exec(t, "DELETE FROM report_schedule_channels WHERE schedule_id=?", ids["channel"])
	s.h.Exec(t, "DELETE FROM item_groups")
	if got := problems(); got["channel"] != "no_channels" || got["group"] != "no_sites" || got["chosen"] != "" {
		t.Errorf("problems = %v", got)
	}
	s.h.Exec(t, "DELETE FROM sites")
	if got := problems(); got["chosen"] != "no_sites" {
		t.Errorf("after the site was deleted: %v", got)
	}
	s.do(s.f.Dev, http.MethodPost, "/report-schedules/"+ids["channel"]+"/send", map[string]any{}, 409, "no_channels")
	s.h.Exec(t, "UPDATE report_schedules SET next_ms=1")
	s.run()
	if n := len(s.h.Read(t, "SELECT 1 FROM report_sendings")); n != 0 || len(s.queued()) != 0 {
		t.Errorf("%d periods recorded as sent, %d messages", n, len(s.queued()))
	}
	if n := len(s.h.Read(t, "SELECT 1 FROM report_schedules WHERE next_ms>1")); n != 3 {
		t.Errorf("%d schedules moved on, want 3", n)
	}
}

func TestS21_SCH_7_ManualSendingsAreLimited(t *testing.T) {
	t.Parallel()
	s := newScenario(t)
	s.site("shop", "Shop")
	var sc struct{ ID string }
	s.do(s.f.Dev, http.MethodPost, "/report-schedules", schedule(), 201, "").Decode(&sc)
	for range 10 {
		s.do(s.f.Dev, http.MethodPost, "/report-schedules/"+sc.ID+"/send", map[string]any{}, 204, "")
	}
	s.do(s.f.Dev, http.MethodPost, "/report-schedules/"+sc.ID+"/send", map[string]any{}, 429, "rate_limited")
	if n := len(s.queued()); n != 10 {
		t.Errorf("%d reports, want 10", n)
	}
}

func TestS21_SCH_8_RestoreSkipsWhatWasDue(t *testing.T) {
	t.Parallel()
	module := new(dbModule)
	s := newScenario(t, apptest.WithModules(module))
	s.site("shop", "Shop")
	for _, name := range []string{"Due", "Later"} {
		s.do(s.f.Dev, http.MethodPost, "/report-schedules", schedule("name", name, "time_zone", "UTC"), 201, "")
	}
	s.h.Exec(t, "UPDATE report_schedules SET next_ms=1 WHERE name='Due'")
	var out strings.Builder
	for range 2 {
		if err := module.db.Write(t.Context(), func(tx *db.Tx) error { return reports.SkipRestored(tx.Context(), tx, &out) }); err != nil {
			t.Fatal(err)
		}
	}
	if text := out.String(); strings.Count(text, "2025-12-22 to 2025-12-28") != 1 || !strings.Contains(text, "Due (workspace ") || strings.Contains(text, "Later") {
		t.Errorf("restore printed %q", text)
	}
	s.run()
	if n := len(s.queued()); n != 0 {
		t.Errorf("%d reports went out again", n)
	}
	if n := len(s.h.Read(t, "SELECT 1 FROM report_schedules WHERE next_ms>?", s.now.UnixMilli())); n != 2 {
		t.Errorf("%d schedules wait for their next period, want 2", n)
	}
}

// dbModule hands the hub's database to a test.
type dbModule struct{ db *db.DB }

func (*dbModule) Name() string                { return "reports_fixture" }
func (*dbModule) Start(context.Context) error { return nil }
func (*dbModule) Stop(context.Context) error  { return nil }

func (m *dbModule) Register(a *app.App, _ *httpx.Router) error {
	m.db = a.DB
	return nil
}

func TestS21_SCH_5_S21_API_2_SendOnce(t *testing.T) {
	t.Parallel()
	s := newScenario(t)
	once := func(more ...any) map[string]any {
		out := map[string]any{
			"scope": "chosen", "site_ids": []string{"shop"}, "from": "2025-12-03", "to": "2025-12-09", "time_zone": "Europe/Moscow",
			"lang": "en", "form": "full", "channel_ids": []string{"channel"}, "rid": "once",
		}
		for i := 0; i < len(more); i += 2 {
			out[more[i].(string)] = more[i+1]
		}
		return out
	}
	const path = "/reports/send"
	s.do(s.f.Dev, http.MethodPost, path, once("scope", "all"), 409, "no_sites")
	s.site("shop", "Shop")
	s.site("blog", "Blog")
	s.do(s.f.Obs, http.MethodPost, path, once(), 403, "forbidden")
	for field, value := range map[string]any{
		"channel_ids": []string{}, "site_ids": []string{"none"}, "to": "2025-12-02", "from": "soon", "time_zone": "Mars/Base",
		"form": "long", "lang": "de", "scope": "some",
	} {
		if r := s.do(s.f.Dev, http.MethodPost, path, once(field, value), 400, "validation"); !r.Contains(`"` + field + `"`) {
			t.Errorf("%s = %v: %s", field, value, r.Body())
		}
	}
	for range 2 {
		s.do(s.f.Dev, http.MethodPost, path, once(), 204, "")
	}
	got := s.queued()
	if len(got) != 1 || got[0]["report_id"] == nil {
		t.Fatalf("queued = %v, want one report", got)
	}
	title, body := got[0]["title"].(string), got[0]["body"].(string)
	if !strings.Contains(title, s.f.W.Name) || !strings.Contains(body, "Shop") || strings.Contains(body, "Blog") {
		t.Errorf("%s: %s", title, body)
	}
	for _, part := range []string{"/reports?", "from=2025-12-03", "to=2025-12-09", "sites=shop", "time_zone=Europe%2FMoscow"} {
		if !strings.Contains(body, part) {
			t.Errorf("no %s in the link of %s", part, body)
		}
	}
	if n := len(s.h.Read(t, "SELECT id FROM audit_log WHERE action='reports.send'")); n != 1 {
		t.Errorf("%d audit rows, want 1", n)
	}

	many := make([]string, 31)
	for i := range many {
		many[i] = fmt.Sprintf("many%d", i)
		s.site(many[i], many[i])
	}
	s.do(s.f.Dev, http.MethodPost, path, once("site_ids", many, "rid", "many", "form", "summary"), 204, "")
	withSites := 0
	for _, m := range s.queued() {
		if strings.Contains(m["body"].(string), "sites=") {
			withSites++
		}
	}
	if n := len(s.queued()); n != 2 || withSites != 1 {
		t.Errorf("%d reports queued, %d with sites in the link, want 2 and 1", n, withSites)
	}
}

func TestS21_RET_1_PruneAndPurge(t *testing.T) {
	t.Parallel()
	s := newScenario(t)
	s.site("shop", "Shop")
	for id, days := range map[string]int{"old": -91, "recent": -80} {
		s.h.Exec(t, `INSERT INTO report_sendings (id, workspace_id, schedule_id, first_day, last_day, manual, report, created) VALUES (?, ?, ?, '2025-01-06', '2025-01-12', 0, '{}', ?)`,
			id, s.f.W.ID, id, s.now.AddDate(0, 0, days).UnixMilli())
	}
	s.h.Exec(t, `INSERT INTO incidents (id, workspace_id, source_type, source_id, kind, severity, state, dedupe_key, url, started_ms, last_seen_ms, created, updated)
		VALUES ('inc', ?, 'site', 'shop', 'site_down', 'critical', 'open', 'd', '/w', 1, 1, 1, 1)`, s.f.W.ID)
	s.do(s.f.Dev, http.MethodPost, "/incidents/inc/messages", map[string]any{"text": "Looking"}, 201, "")
	s.do(s.f.Dev, http.MethodPost, "/status-pages", map[string]any{"slug": "shop", "title": "Shop", "lang": "en", "time_zone": "UTC"}, 201, "")
	s.do(s.f.Dev, http.MethodPost, "/report-schedules", schedule(), 201, "")
	hourly := func() {
		t.Helper()
		s.h.AwaitHourlyMetrics(t)
		err := s.h.RunJob("maintenance_hourly")
		for errors.Is(err, jobs.ErrRunning) {
			time.Sleep(5 * time.Millisecond)
			err = s.h.RunJob("maintenance_hourly")
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	hourly()
	if left := s.h.Read(t, "SELECT id FROM report_sendings"); len(left) != 1 || left[0]["id"] != "recent" {
		t.Errorf("sent periods after the prune: %v", left)
	}
	s.h.Exec(t, "UPDATE workspaces SET status='deleted', purge_at=1 WHERE id=?", s.f.W.ID)
	hourly()
	for _, table := range []string{"status_pages", "incident_messages", "report_schedules", "report_sendings"} {
		if left := s.h.Read(t, "SELECT id FROM "+table); len(left) != 0 {
			t.Errorf("%s after the purge: %v", table, left)
		}
	}
}
