package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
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

func expect(t *testing.T, r *apptest.Response, status int, code string) {
	t.Helper()
	if r.Status() != status || code != "" && r.Code() != code {
		t.Fatalf("got %d %s, want %d %s", r.Status(), r.Code(), status, code)
	}
}

func TestS1_NET_4_SettingsTargets(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin())
	a := h.Login(apptest.AdminEmail, apptest.Password)
	for _, target := range []string{"", "dns.example:1,[2001:db8::1]:65535,192.0.2.1:443"} {
		r := a.Do("PATCH", settingsPath, map[string]any{"netcheck_targets": target, "retention_notifications_d": 123},
			apptest.Confirm("settings.netcheck", "global"))
		expect(t, r, 200, "")
		var got map[string]any
		r.Decode(&got)
		if got["netcheck_targets"] != target || got["retention_notifications_d"] != float64(123) {
			t.Fatalf("settings response omitted new values: %v", got)
		}
	}
	for _, target := range []string{"a:1,b:1,c:1,d:1,e:1,f:1", "dns.example", "dns.example:0", "dns.example:65536", "a:+123", "-dns:443", "a..b:443", "a:443,", "[fe80::1%eth0]:443", "http://a:443"} {
		r := a.Do("PATCH", settingsPath, map[string]any{"netcheck_targets": target})
		expect(t, r, 400, "validation")
		var got struct{ Fields map[string]httpx.FieldError }
		r.Decode(&got)
		if _, ok := got.Fields["netcheck_targets"]; !ok {
			t.Errorf("no field error for %q", target)
		}
	}
	expect(t, a.Do("PATCH", settingsPath, map[string]any{"retention_notifications_d": 0}), 400, "validation")
}

// The network check decides whether the hub alerts at all, so changing its targets needs the password, and the
// authenticator code of an admin with two-factor sign-in on. The same value sent again asks for nothing.
func TestS1_NET_5_S0_SET_4_ChangedTargetsAreConfirmed(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithFakeNet(true))
	a := h.Login(apptest.AdminEmail, apptest.Password)
	const initial, first, second = "1.1.1.1:443,8.8.8.8:443,9.9.9.9:443", "dns.example:53", "dns.example:853"
	targets := func(value string) map[string]any { return map[string]any{"netcheck_targets": value} }
	stored := func(value string) {
		t.Helper()
		if row := h.Read(t, "SELECT netcheck_targets FROM settings")[0]; row["netcheck_targets"] != value {
			t.Fatalf("stored targets = %v, want %s", row, value)
		}
	}
	expect(t, a.Do("PATCH", settingsPath, targets(first)), 403, "confirm_required")
	expect(t, a.Do("PATCH", settingsPath, targets(first), apptest.Confirm("settings.urls", "global")), 403, "confirm_invalid")
	stored(initial)
	expect(t, a.Do("PATCH", settingsPath, map[string]any{"netcheck_targets": initial, "self_backup_keep": 9}), 200, "")
	expect(t, a.Do("PATCH", settingsPath, targets(first), apptest.Confirm("settings.netcheck", "global")), 200, "")
	stored(first)

	// One confirmation covers a request that changes the targets and an address; the one for addresses does not.
	secret, _ := h.EnableTOTP(a)
	expect(t, a.Do("POST", "/api/watchet/auth/confirm", map[string]string{
		"password": apptest.Password, "action": "settings.netcheck", "target": "global",
	}), 403, "totp_code_required")
	both := targets(second)
	both["machine_url"] = "https://machine.example"
	expect(t, a.Do("PATCH", settingsPath, both, apptest.ConfirmTOTP("settings.urls", "global", secret)), 403, "confirm_invalid")
	stored(first)
	expect(t, a.Do("PATCH", settingsPath, both, apptest.ConfirmTOTP("settings.netcheck", "global", secret)), 200, "")
	stored(second)

	audit := h.Read(t, "SELECT meta FROM audit_log WHERE action = 'settings.update' ORDER BY id")
	if len(audit) != 3 {
		t.Fatalf("audit = %v", audit)
	}
	for i, change := range []string{
		"", `"netcheck_targets":{"from":"` + initial + `","to":"` + first + `"}`,
		`"netcheck_targets":{"from":"` + first + `","to":"` + second + `"}`,
	} {
		meta, _ := audit[i]["meta"].(string)
		if !strings.Contains(meta, change) || change == "" && strings.Contains(meta, "netcheck_targets") {
			t.Fatalf("audit row %d = %s, want %s", i, meta, change)
		}
	}
}

func TestS0_SET_1_S0_SET_3_S0_SET_4(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin())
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
	edit := map[string]any{"self_backup_keep": 8, "self_backup_cron": "15 8 * * *", "ssl_warn_d": 4, "ssl_crit_d": 3}
	expect(t, a.Do("PATCH", settingsPath, edit), 403, "confirm_required") // the schedule changes (S0-SET-5)
	r = a.Do("PATCH", settingsPath, edit, apptest.Confirm("settings.retention", "global"))
	expect(t, r, 200, "")
	var view struct {
		Keep int `json:"self_backup_keep"`
	}
	r.Decode(&view)
	if view.Keep != 8 {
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

// A lower limit deletes history and archives for good, so it needs the password, and the code of an admin with
// two-factor sign-in on; a higher one deletes nothing and needs neither.
func TestS0_SET_5_S25_CH_3_LoweredRetentionIsConfirmed(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin())
	a := h.Login(apptest.AdminEmail, apptest.Password)
	raise := map[string]any{
		"self_backup_keep": 8, "retention_raw_h": 25, "retention_1m_d": 8, "retention_1h_d": 366, "retention_containers_1h_d": 31,
		"retention_checks_d": 8, "retention_checks_1h_d": 366, "retention_incidents_d": 366,
		"retention_notifications_d": 366, "retention_commands_d": 366, "retention_runs_d": 366, "retention_audit_d": 366,
	}
	expect(t, a.Do("PATCH", settingsPath, raise), 200, "")
	confirm := apptest.Confirm("settings.retention", "global")
	for key, value := range raise {
		lower := map[string]any{key: value.(int) - 1}
		expect(t, a.Do("PATCH", settingsPath, lower), 403, "confirm_required")
		if stored := h.Read(t, "SELECT "+key+" AS n FROM settings")[0]["n"]; stored != int64(value.(int)) {
			t.Fatalf("%s = %v without a confirmation", key, stored)
		}
		expect(t, a.Do("PATCH", settingsPath, lower, confirm), 200, "")
		expect(t, a.Do("PATCH", settingsPath, lower), 200, "")
	}
	// A rare schedule stops the self-backups.
	schedule := map[string]any{"self_backup_cron": "15 8 * * *"}
	expect(t, a.Do("PATCH", settingsPath, schedule), 403, "confirm_required")
	expect(t, a.Do("PATCH", settingsPath, schedule, confirm), 200, "")
	// The confirmation of an address or of the network check covers a limit lowered with it, not the other way.
	secret, _ := h.EnableTOTP(a)
	expect(t, a.Do("POST", "/api/watchet/auth/confirm", map[string]string{
		"password": apptest.Password, "action": "settings.retention", "target": "global",
	}), 403, "totp_code_required")
	both := map[string]any{"self_backup_keep": 1, "machine_url": "https://machine.example"}
	expect(t, a.Do("PATCH", settingsPath, both, apptest.ConfirmTOTP("settings.retention", "global", secret)), 403, "confirm_invalid")
	expect(t, a.Do("PATCH", settingsPath, both, apptest.ConfirmTOTP("settings.urls", "global", secret)), 200, "")
}

func TestS0_SET_1_CronWithoutRunIsRefused(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin())
	a := h.Login(apptest.AdminEmail, apptest.Password)
	expect(t, a.Do("PATCH", settingsPath, map[string]any{"self_backup_cron": "15 8 * * *"},
		apptest.Confirm("settings.retention", "global")), 200, "")
	for _, expr := range []string{"0 0 30 2 *", "0 0 31 4 *"} {
		r := a.Do("PATCH", settingsPath, map[string]any{"self_backup_cron": expr})
		expect(t, r, 400, "validation")
		var response struct{ Fields map[string]httpx.FieldError }
		r.Decode(&response)
		if _, ok := response.Fields["self_backup_cron"]; !ok {
			t.Errorf("%s: no field error", expr)
		}
	}
	r := a.Do("GET", settingsPath, nil)
	expect(t, r, 200, "")
	var view struct {
		Cron string `json:"self_backup_cron"`
	}
	r.Decode(&view)
	if view.Cron != "15 8 * * *" {
		t.Fatalf("cron = %q", view.Cron)
	}
}

func TestS0_SET_2_originConfirmationAndLock(t *testing.T) {
	t.Run("confirm", func(t *testing.T) {
		h := apptest.New(t, apptest.WithAdmin())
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
		h := apptest.New(t, apptest.WithAdmin(), apptest.WithEnv(map[string]string{"WATCHET_MACHINE_URL": "https://machine.example"}))
		a := h.Login(apptest.AdminEmail, apptest.Password)
		expect(t, a.Do("PATCH", settingsPath, map[string]any{"machine_url": "", "self_backup_keep": 99}), 409, "url_locked")
	})
}

func TestS0_OBS_1_S0_OBS_2_S0_OBS_3(t *testing.T) {
	unset := apptest.New(t, apptest.WithAdmin(), apptest.WithEnv(map[string]string{"WATCHET_METRICS_TOKEN": ""}))
	expect(t, unset.Anon().Do("GET", metricsPath, nil), 404, "not_found")
	const token = "metrics-fixture-secret-string-for-tests"
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithEnv(map[string]string{
		"WATCHET_METRICS_TOKEN": token, "WATCHET_HEARTBEAT_URL": "https://heartbeat.example/fixture-secret-path",
	}))
	a := h.Login(apptest.AdminEmail, apptest.Password)
	expect(t, a.Do("GET", metricsPath, nil), 401, "unauthenticated")
	response := h.Anon().Do("GET", metricsPath, nil, apptest.Header("Authorization", "Bearer "+token))
	expect(t, response, 200, "")
	if got := response.Header("Content-Type"); got != "text/plain; version=0.0.4" {
		t.Fatalf("content type %q", got)
	}
	samples := map[string]bool{}
	labels := regexp.MustCompile(`(class|result|queue|status|op|kind)="([^"]*)"`)
	for _, line := range strings.Split(strings.TrimSpace(string(response.Body())), "\n") {
		if strings.HasPrefix(line, "#") {
			continue
		}
		metric := line[:strings.IndexAny(line, "{ ")]
		samples[metric] = true
		if _, err := fmt.Sscanf(line[strings.LastIndex(line, " ")+1:], "%f", new(float64)); err != nil {
			t.Errorf("invalid sample value: %s", line)
		}
		for _, m := range labels.FindAllStringSubmatch(line, -1) {
			var allowed []string
			switch metric {
			case "watchet_http_responses_total":
				allowed = []string{"2xx", "3xx", "4xx", "5xx"}
			case "watchet_auth_logins_total":
				allowed = []string{"ok", "fail", "throttled"}
			case "watchet_checks_total":
				allowed = []string{"ok", "fail", "uncounted"}
			case "watchet_metrics_samples_total":
				allowed = []string{"stored", "duplicate", "skipped"}
			case "watchet_metrics_task_result":
				allowed = []string{"ok", "deferred", "failed"}
			case "watchet_metrics_busy_total":
				allowed = []string{"live", "replay"}
			case "watchet_servers":
				allowed = []string{"pending", "online", "offline"}
			case "watchet_ingest_events_total":
				allowed = []string{"accepted", "dropped", "rate_limited", "rejected"}
			case "watchet_backup_requests_total":
				switch m[1] {
				case "op":
					allowed = []string{"create", "read", "list", "delete"}
				case "result":
					allowed = []string{"ok", "refused", "error"}
				}
			case "watchet_backup_storage_bytes":
				if m[1] == "kind" {
					allowed = []string{"used", "trash"}
				}
			}
			if !slices.Contains(allowed, m[2]) {
				t.Errorf("label outside its fixed set: %s", line)
			}
		}
	}
	for _, metric := range []string{
		"watchet_build_info", "watchet_uptime_seconds", "watchet_process_resident_memory_bytes", "watchet_go_heap_bytes",
		"watchet_go_goroutines", "watchet_db_write_queue", "watchet_db_commits_total", "watchet_db_rollbacks_total",
		"watchet_db_busy_total", "watchet_db_write_seconds_sum", "watchet_db_write_seconds_count", "watchet_db_write_seconds_max",
		"watchet_http_responses_total", "watchet_auth_logins_total", "watchet_ratelimit_rejected_total",
		"watchet_job_last_success_timestamp_seconds", "watchet_job_failures_total", "watchet_disk_free_bytes", "watchet_disk_low",
		"watchet_metrics_samples_total", "watchet_metrics_task_result", "watchet_metrics_busy_total", "watchet_servers",
		"watchet_metrics_rollup_lag_seconds", "watchet_metrics_task_started_ms", "watchet_metrics_task_seconds",
		"watchet_ingest_events_total", "watchet_ingest_requests_in_flight", "watchet_error_stored_bytes",
		"watchet_backup_requests_total", "watchet_backup_storage_bytes", "watchet_backup_uploads_in_flight",
	} {
		if !samples[metric] {
			t.Errorf("missing sample for %q", metric)
		}
	}

	system := func() map[string]any {
		r := a.Do(http.MethodGet, systemPath, nil)
		expect(t, r, 200, "")
		var got map[string]any
		if err := json.Unmarshal(r.Body(), &got); err != nil {
			t.Fatal(err)
		}
		return got
	}
	first := system()
	if got, want := slices.Sorted(maps.Keys(first)), []string{
		"build_date", "commit", "config", "data_dir", "data_dir_bytes", "db_bytes", "disk_free_bytes", "disk_low",
		"go_version", "goroutines", "jobs", "keyring", "rss_bytes", "sqlite_version", "started_ms", "uptime_s",
		"url_locks", "version", "wal_bytes", "writer",
	}; !slices.Equal(got, want) {
		t.Fatalf("system keys %v, want %v", got, want)
	}
	for field, want := range map[string][]string{
		"url_locks": {"machine_url", "public_url"},
		"keyring":   {"active_kid", "kids"},
		"writer":    {"busy", "commits", "queue_low", "queue_normal", "rollbacks", "slow"},
	} {
		if got := slices.Sorted(maps.Keys(first[field].(map[string]any))); !slices.Equal(got, want) {
			t.Errorf("%s keys %v, want %v", field, got, want)
		}
	}
	config := map[string]string{}
	for _, entry := range first["config"].([]any) {
		e := entry.(map[string]any)
		config[e["key"].(string)] = e["value"].(string)
		if e["source"] == "" {
			t.Errorf("config %v without source", e)
		}
	}
	if config["WATCHET_METRICS_TOKEN"] != "set" || config["WATCHET_ENCRYPTION_KEYS_OLD"] != "unset" ||
		config["WATCHET_HEARTBEAT_URL"] != "heartbeat.example" {
		t.Fatalf("secret config display %v", config)
	}
	if body, _ := json.Marshal(first); strings.Contains(string(body), token) || strings.Contains(string(body), "fixture-secret-path") {
		t.Fatal("system leaks a secret")
	}

	size := first["data_dir_bytes"].(float64)
	if err := os.WriteFile(filepath.Join(first["data_dir"].(string), "usage-fixture"), make([]byte, 1<<20), 0o600); err != nil {
		t.Fatal(err)
	}
	h.Clock().Advance(59 * time.Second)
	if got := system()["data_dir_bytes"].(float64); got != size {
		t.Fatalf("data_dir_bytes refreshed before 60 s: %v -> %v", size, got)
	}
	h.Clock().Advance(2 * time.Second)
	if got := system()["data_dir_bytes"].(float64); got < size+1<<20 {
		t.Fatalf("data_dir_bytes not refreshed after 60 s: %v -> %v", size, got)
	}
	locked := filepath.Join(first["data_dir"].(string), "unreadable")
	if err := os.Mkdir(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o700) })
	h.Clock().Advance(61 * time.Second)
	system()
}

type sessionsJob struct{ app *app.App }

func (*sessionsJob) Name() string                                 { return "sessions_fixture" }
func (m *sessionsJob) Register(a *app.App, _ *httpx.Router) error { m.app = a; return nil }
func (*sessionsJob) Start(context.Context) error                  { return nil }
func (*sessionsJob) Stop(context.Context) error                   { return nil }
func TestS0_JOB_6_sessionBoundaries(t *testing.T) {
	fixture := new(sessionsJob)
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithModules(fixture), apptest.WithEnv(map[string]string{"WATCHET_MIN_FREE_MB": "0"}))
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

type metricsFixture struct{}

func (metricsFixture) Name() string { return "metrics_fixture" }

func (metricsFixture) Register(a *app.App, _ *httpx.Router) error {
	return a.RegisterMetrics(func(w io.Writer) {
		_, _ = io.WriteString(w, "watchet_test_metric 42\n")
	})
}

func (metricsFixture) Start(context.Context) error { return nil }
func (metricsFixture) Stop(context.Context) error  { return nil }

func TestS2_OBS_1_AdditionalMetrics(t *testing.T) {
	const token = "known-fixture-metrics-token-at-least-32"
	h := apptest.New(t, apptest.WithModules(metricsFixture{}), apptest.WithEnv(map[string]string{"WATCHET_METRICS_TOKEN": token}))
	r := h.Anon().Do("GET", metricsPath, nil, apptest.Header("Authorization", "Bearer "+token))
	expect(t, r, 200, "")
	body := string(r.Body())
	if !strings.Contains(body, "watchet_disk_low ") || !strings.HasSuffix(body, "watchet_test_metric 42\n") {
		t.Fatal("extra metrics did not follow the built-in metrics")
	}
	for _, sample := range []string{
		"watchet_check_drift_seconds{quantile=\"0.5\"} 0",
		"watchet_check_drift_seconds{quantile=\"0.99\"} 0",
		"watchet_check_drift_seconds_max 0", "watchet_checks_in_flight 0",
		"watchet_checks_total{result=\"ok\"} 0", "watchet_checks_total{result=\"fail\"} 0",
		"watchet_checks_total{result=\"uncounted\"} 0", "watchet_check_results_dropped_total 0",
	} {
		if !strings.Contains(body, sample+"\n") {
			t.Errorf("missing %s", sample)
		}
	}
}
