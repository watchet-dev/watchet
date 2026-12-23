package dashboard_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/app"
	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/dashboard"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
)

type keys struct{}

func (keys) Name() string                { return "dashboard-keys" }
func (keys) Start(context.Context) error { return nil }
func (keys) Stop(context.Context) error  { return nil }
func (keys) Register(a *app.App, _ *httpx.Router) error {
	return errors.Join(
		a.Dashboard.Register("fixtures", func(context.Context, string) (any, error) { return map[string]int{"up": 3}, nil }),
		a.Dashboard.Register("broken", func(context.Context, string) (any, error) { return nil, errors.New("fixture failure") }),
		a.Dashboard.Register("slow", func(ctx context.Context, _ string) (any, error) { <-ctx.Done(); return "late", nil }),
	)
}

func TestS1_DSH_1_KeyRegistration(t *testing.T) {
	t.Parallel()
	r := dashboard.New(nil, clock.NewFake(time.Unix(0, 0)), nil, nil, nil)
	ok := func(context.Context, string) (any, error) { return nil, nil }
	if err := r.Register("sites", ok); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"", "Sites", "1x", "sites", "problems", "recent", "notices", "workspace", "usage", "a234567890123456789012345678901234"} {
		if err := r.Register(key, ok); err == nil {
			t.Errorf("key %q was accepted", key)
		}
	}
	r.Freeze()
	if err := r.Register("later", ok); err == nil {
		t.Error("registration after freeze was accepted")
	}
}

type summary struct {
	Problems []struct {
		Kind, Severity string
		StartedMS      int64 `json:"started_ms"`
	} `json:"problems"`
	Recent  []struct{ Event string } `json:"recent"`
	Notices []struct {
		Kind   string
		Reason string
	} `json:"notices"`
	Workspace struct {
		AllowPrivateTargets bool           `json:"allow_private_targets"`
		Limits              map[string]int `json:"limits"`
	} `json:"workspace"`
	Sites  map[string]int `json:"fixtures"`
	Broken *string        `json:"broken"`
	Slow   *string        `json:"slow"`
}

func TestS1_DSH_2_S1_DSH_3_S1_DSH_4_Summary(t *testing.T) {
	t.Parallel()
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithTestSource(), apptest.WithModules(keys{}))
	s := h.Seed()
	base := "/api/watchet/w/" + s.W.Slug
	open := func(src, severity string) {
		t.Helper()
		body := map[string]any{"source_id": src, "name": src, "kind": "test_down", "severity": severity, "reason": "down"}
		if res := s.Dev.Do(http.MethodPost, base+"/t-alert/open", body); res.Status() != http.StatusOK {
			t.Fatalf("open: %d", res.Status())
		}
		h.Clock().Advance(time.Second)
	}
	open("a", "warning")
	open("b", "critical")
	open("c", "warning")
	notice := map[string]any{"source_id": "n", "name": "n", "kind": "test_notice", "severity": "info", "reason": "admin joined"}
	if res := s.Dev.Do(http.MethodPost, base+"/t-alert/notify", notice); res.Status() != http.StatusOK {
		t.Fatalf("notify: %d", res.Status())
	}
	h.Exec(t, `INSERT INTO notifications_log (id, workspace_id, event, state, title, body, created, updated)
		VALUES (?, ?, 'test', 'failed', 'Fixture', '{}', ?, 0)`, db.NewID(h.Clock()), s.W.ID, h.Clock().Now().UnixMilli())

	done := make(chan *apptest.Response, 1)
	go func() { done <- s.Obs.Do(http.MethodGet, base+"/dashboard/summary", nil) }()
	var res *apptest.Response
	for res == nil {
		select {
		case res = <-done:
		case <-time.After(20 * time.Millisecond):
			h.Clock().Advance(500 * time.Millisecond)
		}
	}
	if res.Status() != http.StatusOK {
		t.Fatalf("summary: %d %s", res.Status(), res.Body())
	}
	var got summary
	res.Decode(&got)
	if len(got.Problems) != 3 || got.Problems[0].Severity != "critical" ||
		got.Problems[1].StartedMS < got.Problems[2].StartedMS {
		t.Fatalf("problems = %+v", got.Problems)
	}
	if len(got.Recent) != 1 || got.Recent[0].Event != "test" {
		t.Fatalf("recent = %+v", got.Recent)
	}
	if len(got.Notices) != 1 || got.Notices[0].Kind != "test_notice" || got.Notices[0].Reason != "admin joined" {
		t.Fatalf("notices = %+v", got.Notices)
	}
	if got.Workspace.AllowPrivateTargets || got.Workspace.Limits["channels"] != 10 {
		t.Fatalf("workspace = %+v", got.Workspace)
	}
	if got.Sites["up"] != 3 || got.Broken != nil || got.Slow != nil {
		t.Fatalf("keys: sites=%v broken=%v slow=%v", got.Sites, got.Broken, got.Slow)
	}
	if !res.Contains(`"broken":null`) || !res.Contains(`"slow":null`) {
		t.Fatalf("failed keys are not null: %s", res.Body())
	}
	if res := s.Adm.Do(http.MethodGet, base+"/dashboard/summary", nil); res.Status() != http.StatusForbidden {
		t.Fatalf("non-member admin got %d", res.Status())
	}
}

func TestS1_DSH_5_Usage(t *testing.T) {
	t.Parallel()
	h := apptest.New(t, apptest.WithAdmin())
	s := h.Seed()
	now := h.Clock().Now().UnixMilli()
	for i, ws := range []any{s.W.ID, s.W.ID, nil} {
		h.Exec(t, `INSERT INTO notification_channels (id, workspace_id, name, type, config, created, updated)
			VALUES (?, ?, 'c', 'telegram', '{}', ?, ?)`, db.NewID(h.Clock()), ws, now+int64(i), now)
	}
	h.Exec(t, `INSERT INTO servers (id, workspace_id, name, created, updated) VALUES (?, ?, 's', ?, ?)`,
		db.NewID(h.Clock()), s.W.ID, now, now)
	h.Exec(t, `INSERT INTO sites (id, workspace_id, name, url, check_ssl, created, updated)
		VALUES (?, ?, 'a', 'https://a.example', 1, ?, ?)`, db.NewID(h.Clock()), s.W.ID, now, now)
	for i, auto := range []int{0, 1, 0} {
		h.Exec(t, `INSERT INTO ssl_targets (id, workspace_id, host, port, auto_created, created, updated)
			VALUES (?, ?, 'a.example', ?, ?, ?, ?)`, db.NewID(h.Clock()), s.W.ID, 443+i, auto, now, now)
	}
	for i, deleted := range []any{nil, now} {
		h.Exec(t, `INSERT INTO error_projects (id, workspace_id, int_id, name, public_key, user_hash_key, deleted_ms, created, updated)
			VALUES (?, ?, ?, 'p', ?, 'k', ?, ?, ?)`, db.NewID(h.Clock()), s.W.ID, 900+i, fmt.Sprintf("%032x", i), deleted, now, now)
	}

	res := s.Obs.Do(http.MethodGet, "/api/watchet/w/"+s.W.Slug+"/dashboard/summary", nil)
	if res.Status() != http.StatusOK {
		t.Fatalf("summary: %d %s", res.Status(), res.Body())
	}
	var got struct {
		Workspace struct {
			Limits map[string]int `json:"limits"`
		} `json:"workspace"`
		Usage map[string]int64 `json:"usage"`
	}
	res.Decode(&got)
	want := map[string]int64{"channels": 2, "servers": 1, "sites": 1, "ssl_targets": 2, "error_projects": 1, "backup_gb": 0, "heartbeats": 0, "emails_day": 0, "status_pages": 0}
	if !maps.Equal(got.Usage, want) {
		t.Fatalf("usage = %v, want %v", got.Usage, want)
	}
	for key := range got.Workspace.Limits {
		if _, ok := got.Usage[key]; !ok {
			t.Errorf("limit %q has no usage", key)
		}
	}
}
