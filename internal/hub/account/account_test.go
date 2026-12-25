package account_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/app"
	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/users"
)

const root = "/api/watchet/"

func want(t *testing.T, result *apptest.Response, status int, code string) {
	t.Helper()
	if result.Status() != status || code != "" && result.Code() != code {
		t.Fatalf("response: %d (%s), want %d (%s)", result.Status(), result.Code(), status, code)
	}
}

func TestS0_SETUP_1_S0_HTTP_12_NoUsers(t *testing.T) {
	t.Parallel()
	h := apptest.New(t, apptest.WithEnv(map[string]string{"WATCHET_LOG_LEVEL": "error"}))
	const hint = "no users yet; create the admin with: watchet user create-admin <email> --name <name>"
	if strings.Count(h.Logs(), hint) != 1 {
		t.Fatal("the create-admin hint is missing or hidden by the log threshold")
	}
	client := h.Anon()
	want(t, client.Do("GET", root+"me", nil), 401, "")
	want(t, client.Do("POST", root+"auth/login", map[string]string{"email": apptest.AdminEmail, "password": apptest.Password}),
		400, "invalid_credentials")
	want(t, client.Do("GET", root+"health", nil), 200, "")
	admin := apptest.New(t, apptest.WithAdmin())
	admin.Restart()
	if strings.Count(admin.Logs(), hint) != 1 {
		t.Fatal("hint logged again after a user exists")
	}
}

func TestS0_RED_6_AuditRedactsEscapedCredentials(t *testing.T) {
	t.Parallel()
	const secret = "fixture-metrics-with-a-\"-character"
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithEnv(map[string]string{"WATCHET_METRICS_TOKEN": secret}))
	admin := h.Login(apptest.AdminEmail, apptest.Password)
	want(t, admin.Do("POST", root+"workspaces", map[string]string{"name": secret, "slug": "escaped"}), 201, "")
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
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithModules(fixture))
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
	h := apptest.New(t, apptest.WithAdmin())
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
	h := apptest.New(t, apptest.WithAdmin())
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
	h := apptest.New(t, apptest.WithAdmin())
	anon := h.Anon()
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

// stalled sends a request whose body never arrives and expects a refusal all the same.
func stalled(t *testing.T, h *apptest.Hub, path, ip string, announced int64, status int) {
	t.Helper()
	body, unsent := io.Pipe()
	defer unsent.Close()
	req, err := http.NewRequestWithContext(t.Context(), "POST", h.URL()+root+path, io.MultiReader(strings.NewReader("{"), body))
	if err != nil {
		t.Fatal(err)
	}
	req.ContentLength = announced
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Forwarded-For", ip)
	started := time.Now()
	res, err := h.HTTPClient().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if waited := time.Since(started); res.StatusCode != status || waited > 10*time.Second {
		t.Fatalf("%s: answer %d after %v, want %d before the body", path, res.StatusCode, waited, status)
	}
}

func TestS0_AUTH_28_RefusedBeforeItsBody(t *testing.T) {
	t.Parallel()
	h := apptest.New(t, apptest.WithAdmin())
	anon := h.Anon()
	const ip = "192.0.2.40"
	for range 20 {
		want(t, anon.Do("POST", root+"auth/login", []string{}, apptest.FromIP(ip)), 400, "bad_request")
	}
	stalled(t, h, "auth/login", ip, 60, 429)
	stalled(t, h, "auth/login/totp", ip, 60, 429)
	stalled(t, h, "auth/login", "192.0.2.41", 9000, 413)
	ticket := map[string]string{"ticket": "unknown", "code": "1"}
	for range 20 {
		want(t, anon.Do("POST", root+"auth/login/totp", ticket, apptest.FromIP("192.0.2.42")), 400, "totp_ticket_invalid")
	}
	want(t, anon.Do("POST", root+"auth/login/totp", ticket, apptest.FromIP("192.0.2.42")), 429, "rate_limited")
	for range 30 {
		want(t, anon.Do("POST", root+"join/view", map[string]string{"token": "unknown"}, apptest.FromIP(ip)), 404, "not_found")
	}
	stalled(t, h, "join/view", ip, 60, 429)
}

func TestS0_AUTH_14_S0_AUTH_15_S0_AUTH_16_LoginThrottles(t *testing.T) {
	t.Parallel()
	h := apptest.New(t, apptest.WithAdmin())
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
