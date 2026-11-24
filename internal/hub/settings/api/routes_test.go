package api_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/app"
	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/auth"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/jobs"
)

const (
	settingsPath = "/api/watchet/settings"
	systemPath   = "/api/watchet/system"
	metricsPath  = "/api/watchet/self/metrics"
)

type fixtureJob struct{}

func (fixtureJob) Name() string { return "fixture_backup" }
func (fixtureJob) Register(a *app.App, _ *httpx.Router) error {
	schedule, err := jobs.Cron("30 3 * * *", time.UTC)
	if err != nil {
		return err
	}
	return a.Jobs.Register(jobs.Job{Name: "selfbackup", Schedule: schedule, Timeout: time.Minute, Run: func(context.Context) error { return nil }})
}
func (fixtureJob) Start(context.Context) error { return nil }
func (fixtureJob) Stop(context.Context) error  { return nil }

func expect(t *testing.T, r *apptest.Response, status int, code string) {
	t.Helper()
	if r.Status() != status || code != "" && r.Code() != code {
		t.Fatalf("got %d %s, want %d %s", r.Status(), r.Code(), status, code)
	}
}

func TestS0_SET_1_S0_SET_3_S0_SET_4(t *testing.T) {
	h := apptest.New(t, apptest.WithSetup(), apptest.WithModules(fixtureJob{}))
	a := h.Login(apptest.AdminEmail, apptest.Password)
	expect(t, a.Do("GET", settingsPath, nil), 200, "")
	invalid := map[string]any{"self_backup_keep": 91, "self_backup_cron": "@daily", "ssl_crit_d": 14, "retention_audit_d": 0}
	r := a.Do("PATCH", settingsPath, invalid)
	expect(t, r, 400, "validation")
	var response struct{ Fields map[string]httpx.FieldError }
	r.Decode(&response)
	for key := range invalid {
		if _, ok := response.Fields[key]; !ok {
			t.Errorf("no validation error for %s", key)
		}
	}
	r = a.Do("PATCH", settingsPath, map[string]any{"self_backup_keep": 3, "self_backup_cron": "15 8 * * *", "ssl_warn_d": 4, "ssl_crit_d": 3})
	expect(t, r, 200, "")
	var view struct {
		Keep int `json:"self_backup_keep"`
	}
	r.Decode(&view)
	if view.Keep != 3 {
		t.Fatalf("keep = %d", view.Keep)
	}
	r = a.Do("GET", systemPath, nil)
	expect(t, r, 200, "")
	var system struct{ Jobs []jobs.Status }
	r.Decode(&system)
	for _, job := range system.Jobs {
		if job.Name == "selfbackup" && job.NextRun.Equal(time.Date(2026, 1, 1, 8, 15, 0, 0, time.UTC)) {
			rows := h.Read(t, "SELECT meta FROM audit_log WHERE action='settings.update'")
			if len(rows) != 1 || !strings.Contains(rows[0]["meta"].(string), "self_backup_cron") {
				t.Fatal("settings audit missing changed field")
			}
			return
		}
	}
	t.Fatal("new next run missing from system")
}

func TestS0_SET_2_originConfirmationAndLock(t *testing.T) {
	t.Run("confirm", func(t *testing.T) {
		h := apptest.New(t, apptest.WithSetup())
		a := h.Login(apptest.AdminEmail, apptest.Password)
		body := map[string]string{"machine_url": "https://MACHINE.EXAMPLE:443/"}
		expect(t, a.Do("PATCH", settingsPath, body), 403, "confirm_required")
		r := a.Do("PATCH", settingsPath, body, apptest.Confirm("settings.urls", "global"))
		expect(t, r, 200, "")
		var view struct {
			Machine string `json:"effective_machine_url"`
		}
		r.Decode(&view)
		if view.Machine != "https://machine.example" {
			t.Fatalf("effective machine origin = %q", view.Machine)
		}
		rows := h.Read(t, "SELECT meta FROM audit_log WHERE action='settings.update'")
		if len(rows) != 1 || !strings.Contains(rows[0]["meta"].(string), `"to":"https://machine.example"`) {
			t.Fatal("missing audit URL change")
		}
	})
	t.Run("locked", func(t *testing.T) {
		h := apptest.New(t, apptest.WithSetup(), apptest.WithEnv(map[string]string{"WATCHET_MACHINE_URL": "https://machine.example"}))
		a := h.Login(apptest.AdminEmail, apptest.Password)
		expect(t, a.Do("PATCH", settingsPath, map[string]any{"machine_url": "", "self_backup_keep": 99}), 409, "url_locked")
	})
}

func TestS0_OBS_1_S0_OBS_2_S0_OBS_3(t *testing.T) {
	unset := apptest.New(t, apptest.WithSetup(), apptest.WithEnv(map[string]string{"WATCHET_METRICS_TOKEN": ""}))
	expect(t, unset.Anon().Do("GET", metricsPath, nil), 404, "not_found")
	const token = "metrics-fixture-secret-string-for-tests"
	h := apptest.New(t, apptest.WithSetup(), apptest.WithEnv(map[string]string{
		"WATCHET_METRICS_TOKEN": token, "WATCHET_HEARTBEAT_URL": "https://heartbeat.example/fixture-secret-path",
	}))
	a := h.Login(apptest.AdminEmail, apptest.Password)
	expect(t, a.Do("GET", metricsPath, nil), 401, "unauthenticated")
	response := h.Anon().Do("GET", metricsPath, nil, apptest.Header("Authorization", "Bearer "+token))
	expect(t, response, 200, "")
	if got := response.Header("Content-Type"); got != "text/plain; version=0.0.4" {
		t.Fatalf("content type %q", got)
	}
	for _, metric := range []string{"watchet_build_info{", "watchet_uptime_seconds", "watchet_http_responses_total{", "watchet_job_failures_total{", "watchet_disk_free_bytes"} {
		if !strings.Contains(string(response.Body()), metric) {
			t.Errorf("missing sample for %q", metric)
		}
	}
	for _, line := range strings.Split(strings.TrimSpace(string(response.Body())), "\n") {
		if strings.HasPrefix(line, "#") {
			continue
		}
		if _, err := fmt.Sscanf(line[strings.LastIndex(line, " ")+1:], "%f", new(float64)); err != nil {
			t.Errorf("invalid sample value: %s", line)
		}
	}
	r := a.Do(http.MethodGet, systemPath, nil)
	expect(t, r, 200, "")
	body := string(r.Body())
	if strings.Contains(body, token) || strings.Contains(body, "fixture-secret-path") || !strings.Contains(body, "heartbeat.example") {
		t.Fatal("incorrect system secret masking")
	}
}

type sessionsJob struct{ app *app.App }

func (*sessionsJob) Name() string                                 { return "sessions_fixture" }
func (m *sessionsJob) Register(a *app.App, _ *httpx.Router) error { m.app = a; return nil }
func (*sessionsJob) Start(context.Context) error                  { return nil }
func (*sessionsJob) Stop(context.Context) error                   { return nil }
func TestS0_JOB_6_sessionBoundaries(t *testing.T) {
	fixture := new(sessionsJob)
	h := apptest.New(t, apptest.WithSetup(), apptest.WithModules(fixture), apptest.WithEnv(map[string]string{"WATCHET_MIN_FREE_MB": "0"}))
	a := fixture.app
	now := h.Clock().Now().UnixMilli()
	threshold := now - (30 * 24 * time.Hour).Milliseconds()
	revokedBefore := threshold - 1
	user := h.Read(t, "SELECT id FROM users WHERE email=?", apptest.AdminEmail)[0]["id"].(string)
	if err := a.DB.Write(t.Context(), func(tx *db.Tx) error {
		rows := []struct {
			id            string
			idle, expires int64
			revoked       *int64
		}{
			{"expired-before", threshold - 2, threshold - 1, nil},
			{"expired-at", threshold - 1, threshold, nil},
			{"idle-only", threshold - 1, now + 100, nil},
			{"revoked-before", now, now + 100, &revokedBefore},
			{"revoked-at", now, now + 100, &threshold},
			{"active", now + 10, now + 100, nil},
		}
		for _, row := range rows {
			hash := auth.TokenHash(row.id)
			_, err := tx.ExecContext(t.Context(), `INSERT INTO sessions(id,user_id,token_hash,created_ms,last_seen_ms,idle_expires_ms,expires_ms,revoked_ms)
 VALUES (?,?,?,?,?,?,?,?)`, row.id, user, hash[:], threshold-10, threshold-10, row.idle, row.expires, row.revoked)
			if err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := a.Jobs.RunNow(t.Context(), "sessions_gc"); err != nil {
		t.Fatal(err)
	}
	got := h.Read(t, "SELECT id FROM sessions WHERE length(id)<26 ORDER BY id")
	if len(got) != 4 || got[0]["id"] != "active" || got[1]["id"] != "expired-at" || got[2]["id"] != "idle-only" || got[3]["id"] != "revoked-at" {
		t.Fatalf("unexpected retained sessions %v", got)
	}
}
