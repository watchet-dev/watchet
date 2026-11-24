package account_test

import (
	"context"
	"encoding/json"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/app"
	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/users"
)

const root = "/api/watchet/"

func setupRequest(h *apptest.Hub) map[string]any {
	return map[string]any{
		"code": h.SetupCode(), "email": apptest.AdminEmail, "password": apptest.Password,
		"name": "Owner", "lang": "en", "tz": "UTC", "workspace_name": "Workspace", "workspace_slug": "ws",
	}
}

func want(t *testing.T, result *apptest.Response, status int, code string) {
	t.Helper()
	if result.Status() != status || code != "" && result.Code() != code {
		t.Fatalf("response: %d (%s), want %d (%s)", result.Status(), result.Code(), status, code)
	}
}

func TestS0_SETUP_1_S0_SETUP_2_S0_SETUP_5_S0_SETUP_6_S0_SETUP_7_ConcurrentSetup(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	code := h.SetupCode()
	if len(code) != 14 || strings.Count(h.Logs(), code) != 1 || strings.Count(h.Logs(), "/setup") != 1 {
		t.Fatal("unexpected setup log lines")
	}
	client := h.Anon()
	want(t, client.Do("GET", root+"me", nil), 503, "setup_required")
	invalid := setupRequest(h)
	invalid["code"] = "wrong"
	want(t, client.Do("POST", root+"setup", invalid), 403, "setup_code_invalid")
	body := setupRequest(h)
	body["code"] = strings.ToLower(strings.ReplaceAll(code, "-", " "))
	var group sync.WaitGroup
	results := make(chan *apptest.Response, 4)
	for range cap(results) {
		group.Go(func() { results <- h.Anon().Do("POST", root+"setup", body) })
	}
	group.Wait()
	close(results)
	success := 0
	for result := range results {
		if result.Status() == 201 {
			success++
			if !strings.Contains(result.Header("Set-Cookie"), "__Host-wt_session=") {
				t.Fatal("setup did not set HTTPS cookie")
			}
			continue
		}
		want(t, result, 403, "setup_done")
	}
	if success != 1 {
		t.Fatalf("successful setups: %d", success)
	}
	for _, query := range []string{"SELECT id FROM users", "SELECT id FROM workspaces", "SELECT user_id FROM workspace_members WHERE role = 'developer'", "SELECT id FROM sessions"} {
		if rows := h.Read(t, query); len(rows) != 1 {
			t.Fatal("setup did not create exactly one row")
		}
	}
	if rows := h.Read(t, "SELECT id FROM audit_log WHERE action IN ('setup.complete','workspace.create')"); len(rows) != 2 {
		t.Fatal("setup audit entries missing")
	}
	var status struct{ Required bool }
	client.Do("GET", root+"setup/status", nil).Decode(&status)
	if status.Required {
		t.Fatal("setup still required")
	}
	want(t, client.Do("POST", root+"setup", nil), 403, "setup_done")
}

func TestS0_SETUP_3_S0_SETUP_4_ExpiryAndThrottling(t *testing.T) {
	t.Parallel()
	h := apptest.New(t, apptest.WithEnv(map[string]string{"WATCHET_LOG_LEVEL": "error"}))
	if h.SetupCode() == "" || !strings.Contains(h.Logs(), "/setup") {
		t.Fatal("setup instructions were hidden by the log threshold")
	}
	client := h.Anon()
	body := setupRequest(h)
	body["code"] = "wrong"
	for range 10 {
		want(t, client.Do("POST", root+"setup", body), 403, "setup_code_invalid")
	}
	limited := client.Do("POST", root+"setup", setupRequest(h))
	want(t, limited, 429, "rate_limited")
	if limited.Header("Retry-After") != "90" {
		t.Fatal("bad setup retry interval")
	}
	h.Clock().Advance(time.Hour)
	want(t, client.Do("POST", root+"setup", setupRequest(h)), 403, "setup_code_invalid")
	if !strings.Contains(h.Logs(), "restart") {
		t.Fatal("setup expiry was not logged")
	}
}

func TestS0_RED_6_SetupAuditRedactsEscapedCredentials(t *testing.T) {
	t.Parallel()
	const secret = "fixture-metrics-with-a-\"-character"
	h := apptest.New(t, apptest.WithEnv(map[string]string{"WATCHET_METRICS_TOKEN": secret}))
	body := setupRequest(h)
	body["workspace_name"] = secret
	want(t, h.Anon().Do("POST", root+"setup", body), 201, "")
	rows := h.Read(t, "SELECT meta FROM audit_log WHERE action = 'workspace.create'")
	if len(rows) != 1 {
		t.Fatal("missing workspace audit entry")
	}
	var meta struct{ Name string }
	if err := json.Unmarshal([]byte(rows[0]["meta"].(string)), &meta); err != nil {
		t.Fatal(err)
	}
	if meta.Name != "***" {
		t.Fatal("audit metadata contains an escaped credential")
	}
}

func TestS0_SETUP_6_URLAndRollback(t *testing.T) {
	t.Parallel()
	fixture := &writeFixture{query: `CREATE TRIGGER fail_setup_fixture BEFORE INSERT ON audit_log
		WHEN NEW.action = 'workspace.create' BEGIN SELECT RAISE(ABORT, 'fixture failure'); END`}
	h := apptest.New(t, apptest.WithEnv(map[string]string{"WATCHET_PUBLIC_URL": ""}), apptest.WithModules(fixture))
	client := h.Anon()
	body := setupRequest(h)
	want(t, client.Do("POST", root+"setup", body), 400, "validation")
	body["public_url"] = h.URL()
	want(t, client.Do("POST", root+"setup", body), 500, "internal")
	for _, query := range []string{
		"SELECT id FROM users", "SELECT id FROM workspaces", "SELECT user_id FROM workspace_members",
		"SELECT id FROM sessions", "SELECT id FROM audit_log", "SELECT id FROM settings WHERE public_url <> ''",
	} {
		if rows := h.Read(t, query); len(rows) != 0 {
			t.Fatal("failed setup left a database change")
		}
	}
	if err := fixture.exec(t.Context(), "DROP TRIGGER fail_setup_fixture"); err != nil {
		t.Fatal(err)
	}
	want(t, client.Do("POST", root+"setup", body), 201, "")
	want(t, client.Do("GET", root+"me", nil), 200, "")
	if rows := h.Read(t, "SELECT public_url FROM settings WHERE public_url <> ''"); len(rows) != 1 {
		t.Fatal("setup URL was not saved")
	}
	withEnv := apptest.New(t)
	body = setupRequest(withEnv)
	body["public_url"] = "https://other.test"
	want(t, withEnv.Anon().Do("POST", root+"setup", body), 400, "validation")
	body["public_url"] = withEnv.URL()
	want(t, withEnv.Anon().Do("POST", root+"setup", body), 201, "")
	if rows := withEnv.Read(t, "SELECT public_url FROM settings WHERE public_url <> ''"); len(rows) != 0 {
		t.Fatal("environment URL was persisted")
	}
}

type writeFixture struct {
	app   *app.App
	query string
}

func (*writeFixture) Name() string                                 { return "account fixture" }
func (f *writeFixture) Register(a *app.App, _ *httpx.Router) error { f.app = a; return nil }
func (f *writeFixture) Start(ctx context.Context) error {
	if f.query == "" {
		return nil
	}
	return f.exec(ctx, f.query)
}
func (*writeFixture) Stop(context.Context) error { return nil }
func (f *writeFixture) exec(ctx context.Context, query string) error {
	return f.app.DB.Write(ctx, func(tx *db.Tx) error {
		_, err := tx.ExecContext(ctx, query)
		return err
	})
}

func TestS0_AUTH_5_DisabledLoginAndProfileValidation(t *testing.T) {
	t.Parallel()
	fixture := &writeFixture{}
	h := apptest.New(t, apptest.WithSetup(), apptest.WithModules(fixture))
	client := h.Login(apptest.AdminEmail, apptest.Password)
	want(t, client.Do("PATCH", root+"account", map[string]string{}), 400, "bad_request")
	bad := client.Do("PATCH", root+"account", map[string]string{"name": "\x00", "lang": "unsupported", "tz": "Local"})
	want(t, bad, 400, "validation")
	var envelope struct{ Fields map[string]any }
	bad.Decode(&envelope)
	if len(envelope.Fields) != 3 || bad.Contains("unsupported") {
		t.Fatal("validation did not report all fields without submitted values")
	}
	response := client.Do("PATCH", root+"account", map[string]string{"name": " New Name ", "lang": "ru", "tz": "Asia/Tbilisi"})
	want(t, response, 200, "")
	if !response.Contains(`"name":"New Name"`) || !response.Contains(`"lang":"ru"`) {
		t.Fatal("profile response is stale")
	}
	ctx := t.Context()
	if err := fixture.app.DB.Write(ctx, func(tx *db.Tx) error {
		admin, err := users.ByEmail(ctx, tx, apptest.AdminEmail)
		if err != nil {
			return err
		}
		if err := users.SetDisabled(ctx, tx, admin.ID, true); err != nil {
			return err
		}
		_, err = fixture.app.Auth.RevokeAll(ctx, tx, admin.ID, "")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	want(t, client.Do("GET", root+"me", nil), 401, "unauthenticated")
	want(t, client.Do("POST", root+"auth/login", map[string]string{"email": apptest.AdminEmail, "password": apptest.Password}), 400, "invalid_credentials")
}

func TestS0_AUTH_14_ConfirmationLimits(t *testing.T) {
	t.Parallel()
	h := apptest.New(t, apptest.WithSetup())
	first := h.Login(apptest.AdminEmail, apptest.Password)
	second := h.Login(apptest.AdminEmail, apptest.Password)
	third := h.Login(apptest.AdminEmail, apptest.Password)
	bad := map[string]string{"password": "incorrect", "action": "settings.urls", "target": "global"}
	for range 5 {
		want(t, first.Do("POST", root+"auth/confirm", bad), 403, "password_invalid")
	}
	result := first.Do("POST", root+"account/password", map[string]string{"current": "incorrect", "new": "replacement password"})
	want(t, result, 429, "rate_limited")
	if result.Header("Retry-After") != "180" {
		t.Fatal("bad per-session confirmation wait")
	}
	for range 5 {
		want(t, second.Do("POST", root+"auth/confirm", bad), 403, "password_invalid")
	}
	result = third.Do("POST", root+"auth/confirm", bad)
	want(t, result, 429, "rate_limited")
	if result.Header("Retry-After") != "90" {
		t.Fatal("bad per-user confirmation wait")
	}
}

func TestS0_AUTH_10_RevocationPaths(t *testing.T) {
	t.Parallel()
	h := apptest.New(t, apptest.WithSetup())
	first := h.Login(apptest.AdminEmail, apptest.Password)
	second := h.Login(apptest.AdminEmail, apptest.Password)
	var sessions struct {
		Items []struct {
			ID      string
			Current bool
		}
	}
	first.Do("GET", root+"auth/sessions", nil).Decode(&sessions)
	for _, session := range sessions.Items {
		if !session.Current {
			want(t, first.Do("DELETE", root+"auth/sessions/"+session.ID, nil), 204, "")
		}
	}
	want(t, second.Do("GET", root+"me", nil), 401, "unauthenticated")
	want(t, first.Do("POST", root+"auth/logout", nil), 204, "")
	want(t, first.Do("GET", root+"me", nil), 401, "unauthenticated")
	first = h.Login(apptest.AdminEmail, apptest.Password)
	second = h.Login(apptest.AdminEmail, apptest.Password)
	want(t, first.Do("POST", root+"account/password", map[string]any{"current": apptest.Password, "new": "replacement fixture password"}), 204, "")
	want(t, first.Do("GET", root+"me", nil), 200, "")
	want(t, second.Do("GET", root+"me", nil), 401, "unauthenticated")
	second = h.Login(apptest.AdminEmail, "replacement fixture password")
	want(t, first.Do("POST", root+"auth/logout-all", nil), 204, "")
	want(t, second.Do("GET", root+"me", nil), 401, "unauthenticated")
	want(t, first.Do("GET", root+"me", nil), 401, "unauthenticated")
}

func TestS0_AUTH_5_S0_AUTH_12_S0_AUTH_13_LoginErrorsAndCSRF(t *testing.T) {
	t.Parallel()
	h := apptest.New(t)
	anon := h.Anon()
	want(t, anon.Do("POST", root+"setup", setupRequest(h), apptest.CrossOrigin()), 403, "cross_origin")
	want(t, anon.Do("POST", root+"setup", setupRequest(h)), 201, "")
	valid := map[string]any{"email": apptest.AdminEmail, "password": apptest.Password}
	want(t, anon.Do("POST", root+"auth/login", valid, apptest.CrossOrigin()), 403, "cross_origin")
	for _, email := range []string{apptest.AdminEmail, "nonexistent@test.local", "not an email"} {
		want(t, anon.Do("POST", root+"auth/login", map[string]any{"email": email, "password": "wrong"}), 400, "invalid_credentials")
	}
	login := anon.Do("POST", root+"auth/login", valid)
	want(t, login, 200, "")
	if login.Contains("wts_") || !strings.Contains(login.Header("Set-Cookie"), "wts_") {
		t.Fatal("session token location")
	}
}

func TestS0_AUTH_14_S0_AUTH_15_S0_AUTH_16_LoginThrottles(t *testing.T) {
	t.Parallel()
	h := apptest.New(t, apptest.WithSetup())
	anon := h.Anon()
	bad := func(email string) map[string]string { return map[string]string{"email": email, "password": "wrong"} }
	for range 5 {
		want(t, anon.Do("POST", root+"auth/login", bad("empty@test.local"), apptest.FromIP("192.0.2.1")), 400, "invalid_credentials")
	}
	pair := anon.Do("POST", root+"auth/login", bad("empty@test.local"), apptest.FromIP("192.0.2.1"))
	want(t, pair, 429, "rate_limited")
	if pair.Header("Retry-After") != "180" {
		t.Fatal("bad pair retry interval")
	}
	for i := range 20 {
		want(t, anon.Do("POST", root+"auth/login", bad(fmt.Sprintf("empty%d@test.local", i)), apptest.FromIP("192.0.2.2")), 400, "invalid_credentials")
	}
	ip := anon.Do("POST", root+"auth/login", bad("other@test.local"), apptest.FromIP("192.0.2.2"))
	want(t, ip, 429, "rate_limited")
	if ip.Header("Retry-After") != "45" {
		t.Fatal("bad IP retry interval")
	}
	for i := range 10 {
		want(t, anon.Do("POST", root+"auth/login", bad(apptest.AdminEmail), apptest.FromIP(fmt.Sprintf("192.0.2.%d", i+10))), 400, "invalid_credentials")
	}
	result := make(chan *apptest.Response, 1)
	go func() {
		result <- anon.Do("POST", root+"auth/login", map[string]any{"email": apptest.AdminEmail, "password": apptest.Password}, apptest.FromIP("192.0.2.30"))
	}()
	// Wait for the 2 s throttle delay itself: counting all timers raced with earlier requests' deadlines.
	giveUp := time.After(15 * time.Second)
	for h.Clock().WaitersIn(2*time.Second) == 0 {
		select {
		case <-result:
			t.Fatal("login completed without scheduling the delay")
		case <-giveUp:
			t.Fatal("the login never scheduled the 2 s delay")
		default:
		}
		runtime.Gosched()
	}
	h.Clock().Advance(1999 * time.Millisecond)
	select {
	case <-result:
		t.Fatal("attempt replied before 2 seconds")
	default:
	}
	h.Clock().Advance(time.Millisecond)
	want(t, <-result, 200, "")
}
