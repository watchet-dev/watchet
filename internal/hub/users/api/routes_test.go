package api_test

import (
	"testing"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
)

func TestS0_USR_1_S0_USR_2_S0_USR_3_S0_AUTH_10(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin())
	s := h.Seed()
	const users = "/api/watchet/users"
	id := func(email string) string {
		return h.Read(t, "SELECT id FROM users WHERE email = ?", email)[0]["id"].(string)
	}
	dev, admin := id("dev@test.local"), id(apptest.AdminEmail)
	check := func(r *apptest.Response, status int, code string) {
		t.Helper()
		if r.Status() != status || code != "" && r.Code() != code {
			t.Fatalf("got %d %s, want %d %s", r.Status(), r.Code(), status, code)
		}
	}
	check(s.Adm.Do("GET", users, nil), 200, "")
	check(s.Adm.Do("PATCH", users+"/"+dev, map[string]bool{"disabled": true, "is_admin": true}), 400, "bad_request")
	check(s.Adm.Do("PATCH", users+"/"+dev, map[string]bool{"disabled": true}), 403, "confirm_required")
	check(s.Adm.Do("PATCH", users+"/"+admin, map[string]bool{"disabled": true}, apptest.Confirm("user.status", admin)), 403, "self_action")
	check(s.Adm.Do("PATCH", users+"/"+dev, map[string]bool{"disabled": true}, apptest.Confirm("user.status", dev)), 200, "")
	check(s.Dev.Do("GET", "/api/watchet/me", nil), 401, "unauthenticated")
	check(h.Anon().Do("POST", "/api/watchet/auth/login", map[string]string{"email": "dev@test.local", "password": apptest.Password}), 400, "invalid_credentials")
	check(s.Adm.Do("PATCH", users+"/"+dev, map[string]bool{"disabled": false}, apptest.Confirm("user.status", dev)), 200, "")
	check(s.Dev.Do("GET", "/api/watchet/me", nil), 401, "unauthenticated")
}

func TestS0_USR_2_concurrentAdminRevocation(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin())
	s := h.Seed()
	const base = "/api/watchet/users/"
	id := func(email string) string {
		return h.Read(t, "SELECT id FROM users WHERE email = ?", email)[0]["id"].(string)
	}
	admin, dev := id(apptest.AdminEmail), id("dev@test.local")
	promoted := s.Adm.Do("PATCH", base+dev, map[string]bool{"is_admin": true}, apptest.Confirm("user.admin", dev))
	if promoted.Status() != 200 {
		t.Fatalf("promotion: %d %s", promoted.Status(), promoted.Code())
	}
	result := make(chan int, 2)
	start := make(chan struct{})
	for c, target := range map[*apptest.Client]string{s.Dev: admin, s.Adm: dev} {
		var confirmation struct {
			Token string `json:"confirm_token"`
		}
		response := c.Do("POST", "/api/watchet/auth/confirm", map[string]string{"password": apptest.Password, "action": "user.admin", "target": target})
		if response.Status() != 200 {
			t.Fatalf("confirmation: %d %s", response.Status(), response.Code())
		}
		response.Decode(&confirmation)
		go func() {
			<-start
			result <- c.Do("PATCH", base+target, map[string]bool{"is_admin": false}, apptest.Header("X-Watchet-Confirm", confirmation.Token)).Status()
		}()
	}
	close(start)
	a, b := <-result, <-result
	if min(a, b) != 200 || max(a, b) != 403 {
		t.Fatalf("concurrent revocations returned %d, %d", a, b)
	}
	if rows := h.Read(t, "SELECT id FROM users WHERE is_admin=1 AND disabled=0"); len(rows) != 1 {
		t.Fatalf("enabled admins = %d", len(rows))
	}
}
