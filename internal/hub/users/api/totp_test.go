package api_test

import (
	"testing"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
)

func TestS18_RST_1_S18_RST_3_AdminResetsTwoFactor(t *testing.T) {
	t.Parallel()
	h := apptest.New(t, apptest.WithAdmin())
	s := h.Seed()
	const users = "/api/watchet/users/"
	id := func(email string) string {
		return h.Read(t, "SELECT id FROM users WHERE email = ?", email)[0]["id"].(string)
	}
	check := func(r *apptest.Response, status int, code string) {
		t.Helper()
		if r.Status() != status || code != "" && r.Code() != code {
			t.Fatalf("got %d %s, want %d %s", r.Status(), r.Code(), status, code)
		}
	}
	dev, obs, admin := id("dev@test.local"), id("obs@test.local"), id(apptest.AdminEmail)
	devSecret, _ := h.EnableTOTP(s.Dev)
	devSession := h.LoginTOTP("dev@test.local", apptest.Password, devSecret)
	adminSecret, _ := h.EnableTOTP(s.Adm)
	var list struct {
		Items []struct {
			Email string
			TOTP  bool `json:"totp"`
		}
	}
	s.Adm.Do("GET", "/api/watchet/users", nil).Decode(&list)
	for _, u := range list.Items {
		if u.TOTP != (u.Email == "dev@test.local" || u.Email == apptest.AdminEmail) {
			t.Fatalf("users list: %+v", list.Items)
		}
	}
	check(s.Adm.Do("DELETE", users+dev+"/totp", nil), 403, "confirm_required")
	check(s.Adm.Do("DELETE", users+admin+"/totp", nil, apptest.ConfirmTOTP("user.totp_reset", admin, adminSecret)), 409, "target_admin")
	check(s.Adm.Do("DELETE", users+dev+"/totp", nil, apptest.ConfirmTOTP("user.totp_reset", dev, adminSecret)), 204, "")
	check(devSession.Do("GET", "/api/watchet/me", nil), 401, "unauthenticated")
	check(h.Anon().Do("POST", "/api/watchet/auth/login", map[string]string{"email": "dev@test.local", "password": apptest.Password}), 200, "")
	if h.Login("dev@test.local", apptest.Password) == nil {
		t.Fatal("no session after the reset")
	}
	rows := h.Read(t, "SELECT meta FROM audit_log WHERE action = 'user.totp_reset' AND target_id = ?", dev)
	if len(rows) != 1 || rows[0]["meta"] != `{"sessions_revoked":2}` {
		t.Fatalf("reset audit: %v", rows)
	}
	// A user without TOTP: nothing to change and nothing audited.
	check(s.Adm.Do("DELETE", users+obs+"/totp", nil, apptest.ConfirmTOTP("user.totp_reset", obs, adminSecret)), 204, "")
	if len(h.Read(t, "SELECT id FROM audit_log WHERE action = 'user.totp_reset'")) != 1 {
		t.Fatal("a reset that changed nothing was audited")
	}
	check(s.Adm.Do("DELETE", users+"missing/totp", nil, apptest.ConfirmTOTP("user.totp_reset", "missing", adminSecret)), 404, "not_found")
}
