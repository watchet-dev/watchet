package api_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/jobs"
)

type object struct {
	Type string `json:"type"`
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
}

type window struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Repeat      string   `json:"repeat"`
	Items       []object `json:"items"`
	NextStartMS *int64   `json:"next_start_ms"`
}

type run struct {
	ID       string   `json:"id"`
	WindowID string   `json:"window_id"`
	Name     string   `json:"name"`
	StartMS  int64    `json:"start_ms"`
	EndMS    int64    `json:"end_ms"`
	Items    []object `json:"items"`
}

type overview struct {
	Items   []window `json:"items"`
	Running []run    `json:"running"`
}

type scenario struct {
	t    *testing.T
	h    *apptest.Hub
	f    apptest.Seed
	base string
}

func newScenario(t *testing.T) scenario {
	t.Helper()
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithFakeNet(true))
	f := h.Seed()
	s := scenario{t, h, f, "/api/watchet/w/" + f.W.Slug}
	s.permit("sites.manage", "heartbeats.manage", "groups.manage", "maintenance.manage")
	return s
}

func (s scenario) permit(keys ...string) {
	s.t.Helper()
	raw, err := json.Marshal(keys)
	if err != nil {
		s.t.Fatal(err)
	}
	s.h.Exec(s.t, `UPDATE workspace_members SET permissions=? WHERE user_id=(SELECT id FROM users WHERE email='dev@test.local')`, string(raw))
}

func (s scenario) do(c *apptest.Client, method, path string, body any, status int, code string) *apptest.Response {
	s.t.Helper()
	r := c.Do(method, s.base+path, body)
	if r.Status() != status || r.Code() != code {
		s.t.Fatalf("%s %s: HTTP %d %s, want %d %s: %s", method, path, r.Status(), r.Code(), status, code, r.Body())
	}
	return r
}

func (s scenario) field(r *apptest.Response, name string) string {
	s.t.Helper()
	var body struct {
		Fields map[string]struct{ Code string } `json:"fields"`
	}
	r.Decode(&body)
	return body.Fields[name].Code
}

func (s scenario) id(path string, body map[string]any) string {
	s.t.Helper()
	var v struct{ ID string }
	s.do(s.f.Dev, http.MethodPost, path, body, 201, "").Decode(&v)
	return v.ID
}

func (s scenario) create(body map[string]any) window {
	s.t.Helper()
	var v window
	s.do(s.f.Dev, http.MethodPost, "/maintenance", body, 201, "").Decode(&v)
	return v
}

func (s scenario) list() overview {
	s.t.Helper()
	var v overview
	s.do(s.f.Obs, http.MethodGet, "/maintenance", nil, 200, "").Decode(&v)
	return v
}

func (s scenario) history() []run {
	s.t.Helper()
	var v struct{ Items []run }
	s.do(s.f.Obs, http.MethodGet, "/maintenance/history", nil, 200, "").Decode(&v)
	return v.Items
}

// at is a local start in UTC some time from now.
func (s scenario) at(d time.Duration) string {
	return s.h.Clock().Now().UTC().Add(d).Format("2006-01-02T15:04")
}

func daily(start string) map[string]any {
	return map[string]any{"name": "Nightly", "repeat": "daily", "start": start, "time_zone": "UTC", "duration_min": 60, "all": true}
}

func with(body map[string]any, more ...any) map[string]any {
	for i := 0; i < len(more); i += 2 {
		body[more[i].(string)] = more[i+1]
	}
	return body
}

func (s scenario) runs() int { return len(s.h.Read(s.t, "SELECT id FROM maintenance_runs")) }

func TestS20_WIN_1_RefusedFields(t *testing.T) {
	t.Parallel()
	s := newScenario(t)
	soon := s.at(time.Hour)
	for _, tc := range []struct {
		field, code string
		body        map[string]any
	}{
		{"name", "required", with(daily(soon), "name", "")},
		{"repeat", "invalid", with(daily(soon), "repeat", "yearly")},
		{"start", "invalid", daily("tomorrow")},
		{"start", "invalid", daily("2026-12-01T3:00")},
		{"time_zone", "invalid", with(daily(soon), "time_zone", "Mars/Base")},
		{"duration_min", "out_of_range", with(daily(soon), "duration_min", 1441)},
		{"duration_min", "out_of_range", with(daily(soon), "repeat", "once", "duration_min", 0)},
		{"weekdays", "required", with(daily(soon), "repeat", "weekly")},
		{"weekdays", "invalid", with(daily(soon), "repeat", "weekly", "weekdays", []int{1, 1})},
		{"start", "past", with(daily(s.at(-time.Hour)), "repeat", "once")},
		{"until", "past", with(daily(s.at(-72*time.Hour)), "until", s.at(-48 * time.Hour)[:10])},
		{"items", "required", with(daily(soon), "all", false)},
		{"items", "too_long", with(daily(soon), "all", false, "items", make([]object, 201))},
	} {
		r := s.do(s.f.Dev, http.MethodPost, "/maintenance", tc.body, 400, "validation")
		if got := s.field(r, tc.field); got != tc.code {
			t.Errorf("%v: %s = %q, want %s", tc.body, tc.field, got, tc.code)
		}
	}
	if len(s.list().Items) != 0 {
		t.Error("a refused window was stored")
	}
}

func TestS20_WIN_3_ObjectsOfTheWorkspace(t *testing.T) {
	t.Parallel()
	s := newScenario(t)
	heartbeat := s.id("/heartbeats", map[string]any{"name": "Backup job"})
	chosen := func(typ, id string) map[string]any {
		return with(daily(s.at(time.Hour)), "all", false, "items", []object{{Type: typ, ID: id}})
	}
	for typ, code := range map[string]string{"site": "not_found", "ssl": "invalid"} {
		r := s.do(s.f.Dev, http.MethodPost, "/maintenance", chosen(typ, heartbeat), 400, "validation")
		if got := s.field(r, "items"); got != code {
			t.Errorf("%s: %q, want %s", typ, got, code)
		}
	}
	group := s.id("/groups", map[string]any{"name": "Client"})
	w := s.create(with(chosen("heartbeat", heartbeat), "items", []object{{Type: "heartbeat", ID: heartbeat}, {Type: "group", ID: group}}))
	if want := []object{{"group", group, "Client"}, {"heartbeat", heartbeat, "Backup job"}}; !slices.Equal(w.Items, want) {
		t.Fatalf("items = %v", w.Items)
	}
	s.do(s.f.Dev, http.MethodDelete, "/heartbeats/"+heartbeat, nil, 204, "")
	if items := s.list().Items[0].Items; len(items) != 1 {
		t.Fatalf("items without the heartbeat = %v", items)
	}
	s.do(s.f.Dev, http.MethodDelete, "/groups/"+group, nil, 204, "")
	if items := s.list().Items[0].Items; len(items) != 0 {
		t.Fatalf("a deleted object is still listed: %v", items)
	}
}

func TestS20_WIN_4_Limit(t *testing.T) {
	t.Parallel()
	s := newScenario(t)
	for i := range 100 {
		s.h.Exec(t, `INSERT INTO maintenance_windows (id, workspace_id, name, repeat, start_local, time_zone, duration_min, all_objects, next_start_ms, created, updated)
			VALUES (?, ?, 'W', 'daily', '2026-01-01T03:00', 'UTC', 60, 1, 9000000000000, 0, 0)`, fmt.Sprintf("w%d", i), s.f.W.ID)
	}
	s.do(s.f.Dev, http.MethodPost, "/maintenance", daily(s.at(time.Hour)), 409, "window_limit")
	s.do(s.f.Dev, http.MethodPatch, "/maintenance/w1", daily(s.at(time.Hour)), 200, "")
	s.h.Exec(t, "UPDATE maintenance_windows SET next_start_ms=NULL WHERE id='w0'")
	s.create(daily(s.at(time.Hour)))
	// The finished window has no place to come back to.
	s.do(s.f.Dev, http.MethodPatch, "/maintenance/w0", daily(s.at(time.Hour)), 409, "window_limit")
}

func TestS20_RUN_1_RunsAreCreatedOnce(t *testing.T) {
	t.Parallel()
	s := newScenario(t)
	w := s.create(daily(s.at(10 * time.Minute)))
	planned := *w.NextStartMS
	if s.runs() != 0 {
		t.Fatal("a run was created long before its start")
	}
	// The hub is stopped over two starts; both runs keep their planned times.
	s.h.RestartAfter(25 * time.Hour)
	rows := s.h.Read(t, "SELECT start_ms, end_ms FROM maintenance_runs ORDER BY start_ms")
	if len(rows) != 2 || rows[0]["start_ms"] != planned || rows[1]["start_ms"] != planned+24*3600_000 ||
		rows[0]["end_ms"] != planned+3600_000 {
		t.Fatalf("runs = %v, first start planned at %d", rows, planned)
	}
	// As after a crash that lost the last write: the window still waits for a start that already has its run.
	s.h.Exec(t, "UPDATE maintenance_windows SET next_start_ms=?", planned)
	for range 2 {
		s.job("maintenance_windows")
	}
	if n := s.runs(); n != 2 {
		t.Fatalf("%d runs after repeated jobs, want 2", n)
	}
	// The minute job creates the next one, 2 minutes ahead.
	s.h.Clock().Advance(time.UnixMilli(planned).Add(48*time.Hour - 3*time.Minute).Sub(s.h.Clock().Now()))
	s.job("maintenance_windows")
	if n := s.runs(); n != 2 {
		t.Fatalf("%d runs 3 minutes before the start, want 2", n)
	}
	s.h.Clock().Advance(90 * time.Second)
	s.job("maintenance_windows")
	if n := s.runs(); n != 3 {
		t.Fatalf("%d runs 90 seconds before the start, want 3", n)
	}
}

// job runs a job at the clock's time, after the run an advanced clock may have started on its own.
func (s scenario) job(name string) {
	s.t.Helper()
	stop := time.Now().Add(10 * time.Second)
	for {
		err := s.h.RunJob(name)
		if err == nil {
			return
		}
		if !errors.Is(err, jobs.ErrRunning) || time.Now().After(stop) {
			s.t.Fatal(err)
		}
		time.Sleep(time.Millisecond)
	}
}

func TestS20_RUN_2_RunKeepsItsObjects(t *testing.T) {
	t.Parallel()
	s := newScenario(t)
	group := s.id("/groups", map[string]any{"name": "Client"})
	inside := s.id("/heartbeats", map[string]any{"name": "Inside", "group_id": group})
	outside := s.id("/heartbeats", map[string]any{"name": "Outside"})
	s.id("/maintenance/start", map[string]any{
		"name": "Deploy", "duration_min": 30, "items": []object{{Type: "group", ID: group}},
	})
	s.do(s.f.Dev, http.MethodPatch, "/heartbeats/"+outside, map[string]any{"group_id": group}, 200, "")
	s.do(s.f.Dev, http.MethodPatch, "/heartbeats/"+inside, map[string]any{"group_id": nil}, 200, "")
	running := s.list().Running
	if len(running) != 1 || !slices.Equal(running[0].Items, []object{{"heartbeat", inside, "Inside"}}) {
		t.Fatalf("running = %+v", running)
	}
}

func TestS20_RUN_3_S20_API_3_StartAndEndNow(t *testing.T) {
	t.Parallel()
	s := newScenario(t)
	body := map[string]any{"name": "Deploy", "duration_min": 30, "all": true, "rid": "r-1"}
	first := s.id("/maintenance/start", body)
	if again := s.id("/maintenance/start", body); again != first || s.runs() != 1 {
		t.Fatalf("a repeated start made window %s next to %s, %d runs", again, first, s.runs())
	}
	r := s.list().Running[0]
	if r.EndMS-r.StartMS != 30*60_000 || r.WindowID != first {
		t.Fatalf("run = %+v", r)
	}
	s.h.Clock().Advance(5 * time.Minute)
	var ended, repeated run
	s.do(s.f.Dev, http.MethodPost, "/maintenance/runs/"+r.ID+"/end", nil, 200, "").Decode(&ended)
	s.h.Clock().Advance(time.Minute)
	s.do(s.f.Dev, http.MethodPost, "/maintenance/runs/"+r.ID+"/end", nil, 200, "").Decode(&repeated)
	if ended.EndMS < r.StartMS+5*60_000 || ended.EndMS >= r.StartMS+6*60_000 || repeated.EndMS != ended.EndMS {
		t.Fatalf("ended at %d, then %d; started at %d", ended.EndMS, repeated.EndMS, r.StartMS)
	}
	if v := s.list(); len(v.Items) != 0 || len(v.Running) != 0 {
		t.Fatalf("still listed: %+v", v)
	}
	if past := s.history(); len(past) != 1 || past[0].ID != r.ID {
		t.Fatalf("history = %+v", past)
	}
	if n := len(s.h.Read(t, "SELECT 1 FROM audit_log WHERE action='maintenance.end'")); n != 1 {
		t.Fatalf("%d audit entries of the end, want 1", n)
	}
}

func TestS20_RUN_4_ThePastIsFixed(t *testing.T) {
	t.Parallel()
	s := newScenario(t)
	once := s.create(with(daily(s.at(2*time.Minute)), "repeat", "once"))
	repeating := s.create(daily(s.at(time.Minute)))
	s.h.Clock().Advance(3 * time.Minute)
	s.do(s.f.Dev, http.MethodPatch, "/maintenance/"+once.ID, daily(s.at(time.Hour)), 409, "window_started")
	s.do(s.f.Dev, http.MethodPatch, "/maintenance/"+repeating.ID, with(daily(s.at(3*time.Hour)), "name", "Later"), 200, "")
	running := s.list().Running
	if len(running) != 2 || slices.ContainsFunc(running, func(r run) bool { return r.Name != "Nightly" }) {
		t.Fatalf("running after the edit = %+v", running)
	}
	s.do(s.f.Dev, http.MethodDelete, "/maintenance/"+repeating.ID, nil, 204, "")
	if past := s.history(); len(past) != 1 || past[0].WindowID != repeating.ID || past[0].Name != "Nightly" {
		t.Fatalf("history after the delete = %+v", past)
	}
}

func TestS20_RUN_4_ACreatedRunFollowsItsWindow(t *testing.T) {
	t.Parallel()
	s := newScenario(t)
	// Both runs exist already, a minute before their start.
	moved, removed := s.create(daily(s.at(2*time.Minute))), s.create(daily(s.at(2*time.Minute)))
	if n := s.runs(); n != 2 {
		t.Fatalf("%d runs created, want 2", n)
	}
	s.do(s.f.Dev, http.MethodPatch, "/maintenance/"+moved.ID, daily(s.at(3*time.Hour)), 200, "")
	s.do(s.f.Dev, http.MethodDelete, "/maintenance/"+removed.ID, nil, 204, "")
	s.h.Clock().Advance(5 * time.Minute)
	s.job("maintenance_windows")
	if v := s.list(); s.runs() != 0 || len(v.Running) != 0 || len(v.Items) != 1 {
		t.Fatalf("%d runs, overview %+v", s.runs(), v)
	}
}

func TestS20_API_2_Permission(t *testing.T) {
	t.Parallel()
	s := newScenario(t)
	w := s.create(daily(s.at(time.Hour)))
	s.do(s.f.Dev, http.MethodPatch, "/maintenance/"+w.ID, daily(s.at(2*time.Hour)), 200, "")
	started := s.id("/maintenance/start", map[string]any{"name": "Deploy", "duration_min": 30, "all": true})
	running := s.list().Running[0].ID
	s.permit("sites.manage", "alerts.manage")
	s.do(s.f.Dev, http.MethodPost, "/maintenance", daily(s.at(time.Hour)), 403, "forbidden")
	s.do(s.f.Dev, http.MethodDelete, "/maintenance/"+w.ID, nil, 403, "forbidden")
	s.do(s.f.Dev, http.MethodGet, "/maintenance", nil, 200, "")
	s.permit("maintenance.manage")
	s.do(s.f.Dev, http.MethodDelete, "/maintenance/unknown", nil, 404, "not_found")
	// The same ids through another workspace.
	theirs := scenario{t, s.h, s.f, "/api/watchet/w/" + s.f.W2.Slug}
	s.h.Exec(t, `UPDATE workspace_members SET permissions='["maintenance.manage"]' WHERE workspace_id=?`, s.f.W2.ID)
	theirs.do(s.f.Other, http.MethodPatch, "/maintenance/"+w.ID, daily(s.at(time.Hour)), 404, "not_found")
	theirs.do(s.f.Other, http.MethodDelete, "/maintenance/"+w.ID, nil, 404, "not_found")
	theirs.do(s.f.Other, http.MethodPost, "/maintenance/runs/"+running+"/end", nil, 404, "not_found")
	if v := s.list(); len(v.Items) != 2 || len(v.Running) != 1 {
		t.Fatalf("another workspace changed the overview: %+v", v)
	}
	s.do(s.f.Dev, http.MethodDelete, "/maintenance/"+w.ID, nil, 204, "")
	for action, id := range map[string]string{"create": w.ID, "update": w.ID, "delete": w.ID, "start": started} {
		if n := len(s.h.Read(t, "SELECT 1 FROM audit_log WHERE action=? AND target_id=?", "maintenance."+action, id)); n != 1 {
			t.Errorf("%s: %d audit entries", action, n)
		}
	}
}

func TestS20_API_1_HistoryInPages(t *testing.T) {
	t.Parallel()
	s := newScenario(t)
	heartbeat := s.id("/heartbeats", map[string]any{"name": "Backup job"})
	for _, name := range []string{"first", "second", "third"} {
		s.id("/maintenance/start", map[string]any{
			"name": name, "duration_min": 1, "items": []object{{Type: "heartbeat", ID: heartbeat}},
		})
		s.h.Clock().Advance(2 * time.Minute)
	}
	var names []string
	path := "/maintenance/history?limit=2"
	for range 2 {
		var page struct {
			Items      []run
			NextCursor *string `json:"next_cursor"`
		}
		s.do(s.f.Obs, http.MethodGet, path, nil, 200, "").Decode(&page)
		for _, r := range page.Items {
			names = append(names, r.Name)
			if !slices.Equal(r.Items, []object{{"heartbeat", heartbeat, "Backup job"}}) {
				t.Errorf("%s covered %v", r.Name, r.Items)
			}
		}
		if page.NextCursor == nil {
			break
		}
		path = "/maintenance/history?limit=2&cursor=" + url.QueryEscape(*page.NextCursor)
	}
	if want := []string{"third", "second", "first"}; !slices.Equal(names, want) {
		t.Fatalf("history = %v, want %v", names, want)
	}
}

func TestS20_API_1_MemberSeesWindowsAndRuns(t *testing.T) {
	t.Parallel()
	s := newScenario(t)
	// Its first run is created at once; the window still names that start as its next one.
	w := s.create(daily(s.at(time.Minute)))
	if want := s.h.Clock().Now().Add(time.Minute).Truncate(time.Minute).UnixMilli(); w.NextStartMS == nil || *w.NextStartMS != want {
		t.Fatalf("created %+v, want the start at %d", w, want)
	}
	s.h.Clock().Advance(2 * time.Minute)
	v := s.list()
	if len(v.Items) != 1 || v.Items[0].NextStartMS == nil || *v.Items[0].NextStartMS != *w.NextStartMS+24*3600_000 ||
		len(v.Running) != 1 || v.Running[0].StartMS != *w.NextStartMS {
		t.Fatalf("overview = %+v, created %+v", v, w)
	}
}
