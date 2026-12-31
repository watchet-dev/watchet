package account_test

import (
	"bytes"
	"encoding/base64"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/auth"
)

type totpSetup struct {
	Secret    string
	URI       string
	QR        string
	ExpiresMS int64 `json:"expires_ms"`
}

func setupTOTP(t *testing.T, client *apptest.Client) ([]byte, totpSetup) {
	t.Helper()
	r := client.Do("POST", root+"account/totp/setup", map[string]string{"password": apptest.Password})
	want(t, r, 200, "")
	var setup totpSetup
	r.Decode(&setup)
	secret, err := auth.DecodeTOTPSecret(setup.Secret)
	if err != nil {
		t.Fatal(err)
	}
	return secret, setup
}

type totpState struct {
	Enabled bool
	SinceMS *int64 `json:"since_ms"`
	Left    int    `json:"recovery_codes_left"`
}

func readTOTP(t *testing.T, client *apptest.Client) totpState {
	t.Helper()
	r := client.Do("GET", root+"account/totp", nil)
	want(t, r, 200, "")
	var state totpState
	r.Decode(&state)
	return state
}

func TestS18_ENR_1_S18_ENR_2_S18_ENR_5_S18_OTP_3_Enrolment(t *testing.T) {
	t.Parallel()
	h := apptest.New(t, apptest.WithAdmin())
	admin := h.Login(apptest.AdminEmail, apptest.Password)
	other := h.Login(apptest.AdminEmail, apptest.Password)
	if readTOTP(t, admin).Enabled || !admin.Do("GET", root+"me", nil).Contains(`"totp":false`) {
		t.Fatal("TOTP reported on before enrolment")
	}
	want(t, admin.Do("POST", root+"account/totp/setup", map[string]string{"password": "wrong"}), 403, "password_invalid")
	secret, setup := setupTOTP(t, admin)
	png, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(setup.QR, "data:image/png;base64,"))
	if err != nil || !strings.HasPrefix(setup.QR, "data:image/png;base64,") || !bytes.HasPrefix(png, []byte("\x89PNG")) {
		t.Fatal("the QR code is not a PNG data URL")
	}
	if len(secret) != 20 || !strings.Contains(setup.URI, "secret="+setup.Secret) ||
		setup.ExpiresMS != h.Clock().Now().Add(10*time.Minute).UnixMilli() {
		t.Fatalf("setup: %+v", setup)
	}
	want(t, admin.Do("POST", root+"account/totp/enable", map[string]string{"code": "000000"}), 400, "totp_code_invalid")
	r := admin.Do("POST", root+"account/totp/enable", map[string]string{"code": h.NextTOTPCode(secret)})
	want(t, r, 200, "")
	var enabled struct {
		Codes []string `json:"recovery_codes"`
	}
	r.Decode(&enabled)
	if len(enabled.Codes) != 10 {
		t.Fatalf("%d recovery codes", len(enabled.Codes))
	}
	want(t, other.Do("GET", root+"me", nil), 401, "unauthenticated")
	if !admin.Do("GET", root+"me", nil).Contains(`"totp":true`) {
		t.Fatal("me does not report TOTP on")
	}
	state := readTOTP(t, admin)
	if !state.Enabled || state.SinceMS == nil || state.Left != 10 {
		t.Fatalf("status: %+v", state)
	}
	want(t, admin.Do("POST", root+"account/totp/setup", map[string]string{"password": apptest.Password}), 409, "totp_enabled")
	stored := h.Read(t, "SELECT totp_secret FROM users WHERE email = ?", apptest.AdminEmail)[0]["totp_secret"].(string)
	if !strings.HasPrefix(stored, "v1:") || strings.Contains(stored, setup.Secret) {
		t.Fatal("the secret is not sealed with the hub key")
	}
	for _, row := range h.Read(t, "SELECT hash FROM totp_recovery_codes") {
		for _, code := range enabled.Codes {
			if bytes.Contains(row["hash"].([]byte), []byte(code)) {
				t.Fatal("a recovery code is stored in clear")
			}
		}
	}
	audit := h.Read(t, "SELECT meta FROM audit_log WHERE action = 'account.totp_enable'")
	if len(audit) != 1 || audit[0]["meta"] != `{"sessions_revoked":1}` {
		t.Fatalf("audit: %v", audit)
	}
	for _, secretText := range append([]string{setup.Secret}, enabled.Codes...) {
		if strings.Contains(h.Logs(), secretText) {
			t.Fatal("a secret reached the log")
		}
		for _, row := range h.Read(t, "SELECT meta FROM audit_log") {
			if strings.Contains(row["meta"].(string), secretText) {
				t.Fatal("a secret reached the audit log")
			}
		}
	}
}

func TestS18_ENR_2_SetupExpires(t *testing.T) {
	t.Parallel()
	h := apptest.New(t, apptest.WithAdmin())
	admin := h.Login(apptest.AdminEmail, apptest.Password)
	want(t, admin.Do("POST", root+"account/totp/enable", map[string]string{"code": "000000"}), 409, "totp_setup_expired")
	secret, _ := setupTOTP(t, admin)
	h.Clock().Advance(10 * time.Minute)
	want(t, admin.Do("POST", root+"account/totp/enable", map[string]string{"code": h.NextTOTPCode(secret)}), 409, "totp_setup_expired")
	secret, _ = setupTOTP(t, admin)
	for range 10 {
		want(t, admin.Do("POST", root+"account/totp/enable", map[string]string{"code": "000000"}), 400, "totp_code_invalid")
	}
	want(t, admin.Do("POST", root+"account/totp/enable", map[string]string{"code": h.NextTOTPCode(secret)}), 409, "totp_setup_expired")
	if readTOTP(t, admin).Enabled {
		t.Fatal("TOTP turned on after the setup expired")
	}
}

func TestS18_ENR_3_S18_ENR_4_S18_ENR_5_DisableAndNewCodes(t *testing.T) {
	t.Parallel()
	h := apptest.New(t, apptest.WithAdmin())
	admin := h.Login(apptest.AdminEmail, apptest.Password)
	secret, codes := h.EnableTOTP(admin)
	other := h.LoginTOTP(apptest.AdminEmail, apptest.Password, secret)
	body := func(password, code string) map[string]string {
		return map[string]string{"password": password, "code": code}
	}
	newCodes := root + "account/totp/recovery-codes"
	want(t, admin.Do("POST", newCodes, body(apptest.Password, "")), 403, "totp_code_required")
	want(t, admin.Do("POST", newCodes, body(apptest.Password, "000000")), 403, "totp_code_invalid")
	want(t, admin.Do("POST", newCodes, body(apptest.Password, codes[0])), 403, "totp_code_invalid")
	want(t, admin.Do("POST", newCodes, body("wrong", h.NextTOTPCode(secret))), 403, "password_invalid")
	r := admin.Do("POST", newCodes, body(apptest.Password, h.NextTOTPCode(secret)))
	want(t, r, 200, "")
	var fresh struct {
		Codes []string `json:"recovery_codes"`
	}
	r.Decode(&fresh)
	if len(fresh.Codes) != 10 || fresh.Codes[0] == codes[0] || readTOTP(t, admin).Left != 10 {
		t.Fatal("recovery codes were not replaced")
	}
	signIn := func(code string) *apptest.Response {
		t.Helper()
		client := h.Anon()
		var challenge struct{ Ticket string }
		client.Do("POST", root+"auth/login", map[string]string{"email": apptest.AdminEmail, "password": apptest.Password}).Decode(&challenge)
		return client.Do("POST", root+"auth/login/totp", map[string]string{"ticket": challenge.Ticket, "code": code})
	}
	want(t, signIn(codes[1]), 400, "totp_code_invalid")
	want(t, signIn(fresh.Codes[1]), 200, "")
	if len(h.Read(t, "SELECT id FROM audit_log WHERE action = 'account.totp_recovery_codes'")) != 1 {
		t.Fatal("new recovery codes not audited")
	}

	disable := root + "account/totp/disable"
	want(t, admin.Do("POST", disable, body(apptest.Password, "")), 403, "totp_code_required")
	want(t, admin.Do("POST", disable, body(apptest.Password, fresh.Codes[1])), 403, "totp_code_invalid") // used at sign-in
	// A lost phone: a recovery code turns TOTP off (owner, 2026-12-21).
	want(t, admin.Do("POST", disable, body(apptest.Password, fresh.Codes[2])), 204, "")
	want(t, other.Do("GET", root+"me", nil), 401, "unauthenticated")
	if readTOTP(t, admin).Enabled || !admin.Do("GET", root+"me", nil).Contains(`"totp":false`) {
		t.Fatal("TOTP still on")
	}
	rows := h.Read(t, "SELECT totp_secret, totp_since, (SELECT count(*) FROM totp_recovery_codes) AS codes FROM users WHERE email = ?", apptest.AdminEmail)
	if rows[0]["totp_secret"] != "" || rows[0]["totp_since"] != nil || rows[0]["codes"] != int64(0) {
		t.Fatalf("stored second factor left: %v", rows[0])
	}
	if len(h.Read(t, "SELECT id FROM audit_log WHERE action = 'account.totp_disable'")) != 1 {
		t.Fatal("disable not audited")
	}
	want(t, admin.Do("POST", disable, body(apptest.Password, "000000")), 409, "totp_not_enabled")
	want(t, admin.Do("POST", newCodes, body(apptest.Password, "000000")), 409, "totp_not_enabled")
	want(t, admin.Do("POST", root+"auth/login", map[string]string{"email": apptest.AdminEmail, "password": apptest.Password}), 200, "")
}

func TestS18_LOG_1_S18_LOG_2_S18_LOG_3_SignInOverHTTP(t *testing.T) {
	t.Parallel()
	h := apptest.New(t, apptest.WithAdmin())
	secret, codes := h.EnableTOTP(h.Login(apptest.AdminEmail, apptest.Password))
	client := h.Anon()
	login := map[string]string{"email": apptest.AdminEmail, "password": apptest.Password}
	want(t, client.Do("POST", root+"auth/login", map[string]string{"email": apptest.AdminEmail, "password": "wrong"}), 400, "invalid_credentials")
	r := client.Do("POST", root+"auth/login", login)
	want(t, r, 200, "")
	var challenge struct {
		Required  bool `json:"totp_required"`
		Ticket    string
		ExpiresMS int64 `json:"expires_ms"`
	}
	r.Decode(&challenge)
	if !challenge.Required || challenge.Ticket == "" || r.Header("Set-Cookie") != "" || r.Contains(`"user"`) {
		t.Fatal("the password step signed in")
	}
	want(t, client.Do("GET", root+"me", nil), 401, "unauthenticated")
	code := func(ticket, code string) *apptest.Response {
		return client.Do("POST", root+"auth/login/totp", map[string]string{"ticket": ticket, "code": code})
	}
	want(t, code("wtt_unknown", h.NextTOTPCode(secret)), 400, "totp_ticket_invalid")
	want(t, code(challenge.Ticket, "000000"), 400, "totp_code_invalid")
	r = code(challenge.Ticket, h.NextTOTPCode(secret))
	want(t, r, 200, "")
	if r.Header("Set-Cookie") == "" || !r.Contains(`"email":"`+apptest.AdminEmail+`"`) {
		t.Fatal("the code step did not sign in")
	}
	want(t, client.Do("GET", root+"me", nil), 200, "")
	client.Do("POST", root+"auth/login", login).Decode(&challenge)
	want(t, code(challenge.Ticket, codes[0]), 200, "")
	audit := h.Read(t, "SELECT meta FROM audit_log WHERE action = 'auth.login' ORDER BY id DESC LIMIT 2")
	if audit[0]["meta"] != `{"method":"recovery_code","recovery_codes_left":9}` || audit[1]["meta"] != `{"method":"totp"}` {
		t.Fatalf("sign-in audit: %v", audit)
	}
}

func TestS18_CNF_1_ConfirmationsAskForTheCode(t *testing.T) {
	t.Parallel()
	fixture := &writeFixture{}
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithModules(fixture))
	for _, action := range []string{
		"user.admin", "user.status", "workspace.delete", "workspace.owner", "ownership_invite.create", "owner.transfer",
		"backup.read_access", "backup.allow_large_cleanup", "user.totp_reset", "member.remove",
		"invite.create", "member.update", "member.self", "smtp.update", "smtp.delete", "telegram_bot.update",
		"telegram_bot.delete", "settings.netcheck", "settings.urls", "settings.retention", "workspace.totp_off",
		"workspace.limits", "workspace_invite.create",
	} {
		if !fixture.app.Access.NeedsCode(action) || !fixture.app.Access.NeedsConfirm(action) {
			t.Errorf("%s does not ask for the code", action)
		}
	}
	for _, action := range []string{"workspace.suspend", "server.delete", "backup.resolve_alerts"} {
		if fixture.app.Access.NeedsCode(action) {
			t.Errorf("%s asks for the code", action)
		}
	}
	s := h.Seed()
	secret, codes := h.EnableTOTP(s.Adm)
	confirm := func(action, code string) *apptest.Response {
		return s.Adm.Do("POST", root+"auth/confirm", map[string]string{
			"password": apptest.Password, "action": action, "target": s.W.ID, "code": code,
		})
	}
	want(t, confirm("workspace.suspend", ""), 200, "")
	want(t, confirm("workspace.delete", ""), 403, "totp_code_required")
	want(t, confirm("workspace.delete", "000000"), 403, "totp_code_invalid")
	want(t, confirm("workspace.delete", codes[0]), 403, "totp_code_invalid")
	for _, action := range []string{"member.remove", "invite.create", "member.update", "member.self", "workspace.limits", "workspace_invite.create"} {
		want(t, confirm(action, ""), 403, "totp_code_required")
	}
	want(t, s.Adm.Do("POST", root+"workspaces/"+s.W.ID+"/delete", nil, apptest.ConfirmTOTP("workspace.delete", s.W.ID, secret)), 200, "")
	// A user without TOTP confirms with the password alone.
	want(t, s.Dev.Do("POST", root+"auth/confirm", map[string]string{
		"password": apptest.Password, "action": "workspace.delete", "target": s.W.ID,
	}), 200, "")
	// Wrong codes count as failed confirmations: three more make five, and the sixth attempt is throttled.
	for range 3 {
		want(t, confirm("workspace.delete", "000000"), 403, "totp_code_invalid")
	}
	want(t, confirm("workspace.delete", h.NextTOTPCode(secret)), 429, "rate_limited")
}

// A confirmation given for the password alone does not confirm an action once TOTP is on, whenever it was issued.
func TestS18_CNF_1_EnrolmentVoidsPasswordOnlyConfirmations(t *testing.T) {
	t.Parallel()
	h := apptest.New(t, apptest.WithAdmin())
	s := h.Seed()
	r := s.Adm.Do("POST", root+"auth/confirm", map[string]string{
		"password": apptest.Password, "action": "workspace.delete", "target": s.W.ID,
	})
	want(t, r, 200, "")
	var confirmation struct {
		Token string `json:"confirm_token"`
	}
	r.Decode(&confirmation)
	h.EnableTOTP(s.Adm)
	stale := func(_ *apptest.Client, req *http.Request) { req.Header.Set("X-Watchet-Confirm", confirmation.Token) }
	want(t, s.Adm.Do("POST", root+"workspaces/"+s.W.ID+"/delete", nil, stale), 403, "confirm_invalid")
}

func TestS18_CNF_2_PasswordChangeAsksForTheCode(t *testing.T) {
	t.Parallel()
	h := apptest.New(t, apptest.WithAdmin())
	admin := h.Login(apptest.AdminEmail, apptest.Password)
	secret, _ := h.EnableTOTP(admin)
	change := func(code string) *apptest.Response {
		return admin.Do("POST", root+"account/password", map[string]string{"current": apptest.Password, "new": "a new fixture password", "code": code})
	}
	want(t, change(""), 403, "totp_code_required")
	want(t, change("000000"), 403, "totp_code_invalid")
	want(t, h.Anon().Do("POST", root+"auth/login", map[string]string{"email": apptest.AdminEmail, "password": apptest.Password}), 200, "")
	want(t, change(h.NextTOTPCode(secret)), 204, "")
	h.LoginTOTP(apptest.AdminEmail, "a new fixture password", secret)
}
