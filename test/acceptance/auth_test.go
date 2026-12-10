//go:build itest

package acceptance

import (
	"bytes"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/test/hubtest"
)

const api = hubtest.API

func running(t *testing.T) (*hubtest.Hub, *http.Client) {
	t.Helper()
	h := hubtest.New(t, "watchet")
	h.StartReady(3 * time.Second)
	admin := h.Client()
	h.CreateAdmin(admin)
	return h, admin
}

func sessionCookie(t *testing.T, r hubtest.Response) *http.Cookie {
	t.Helper()
	for _, cookie := range r.Cookies {
		if cookie.Name == "wt_session" && cookie.Value != "" && cookie.HttpOnly &&
			cookie.Path == "/" && cookie.Domain == "" && cookie.SameSite == http.SameSiteLaxMode {
			return cookie
		}
	}
	t.Fatal("no expected session cookie")
	return nil
}

func TestS0_A1_S0_RUN_4_S0_HB_3_S0_6_FirstRun(t *testing.T) {
	h := hubtest.New(t, "watchet")
	h.StartReady(3 * time.Second)
	stopWatching := watchSockets(t, h.PID())
	c := h.Client()
	log := h.Logs()
	for _, line := range []string{"no users yet; create the admin with: watchet user create-admin", "back it up"} {
		if !strings.Contains(strings.ToLower(log), line) {
			t.Errorf("missing first-run instructions %q", line)
		}
	}
	if info, err := os.Stat(filepath.Join(h.Dir, "encryption.key")); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatal("generated key file not private")
	}
	h.Do(c, "GET", api+"/me", nil).Want(t, 401, "")
	h.Login(c, hubtest.Email, hubtest.Password).Want(t, 400, "invalid_credentials")
	sessionCookie(t, h.CreateAdmin(c))
	if out, _, exit := h.CLI(hubtest.Password+"\n", "user", "create-admin", hubtest.Email, "--name", "Again", "--password-stdin"); exit != 1 {
		t.Fatalf("second create-admin exit %d: %s", exit, out)
	}
	me := h.Do(c, "GET", api+"/me", nil).Want(t, 200, "")
	if !bytes.Contains(me.Body, []byte(`"is_admin":true`)) {
		t.Fatal("created user is not an admin")
	}
	audit := h.Do(c, "GET", api+"/audit", nil).Want(t, 200, "")
	for _, action := range []string{"user.create_admin", "auth.login"} {
		if !bytes.Contains(audit.Body, []byte(action)) {
			t.Errorf("missing %s audit", action)
		}
	}
	var backup struct{ Name string }
	h.Do(c, "POST", api+"/self-backups", nil).Want(t, 201, "").Decode(t, &backup)
	keys := keyCanaries(t, mustRead(t, filepath.Join(h.Dir, "encryption.key")))
	readArchive(t, filepath.Join(h.Dir, "backups", backup.Name), keys...)
	if err := filepath.WalkDir(h.Dir, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		want := os.FileMode(0o600)
		if entry.IsDir() {
			want = 0o700
		}
		if info.Mode().Perm() != want {
			return fmt.Errorf("%s mode %o, want %o", filepath.Base(path), info.Mode().Perm(), want)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	stopWatching()
	h.Stop()
	h.StartReady(3 * time.Second)
	stopWatching = watchSockets(t, h.PID())
	h.Do(c, "GET", api+"/me", nil).Want(t, 200, "")
	if strings.Contains(h.Logs(), "no users yet") {
		t.Fatal("restarted hub logged the create-admin hint")
	}
	stopWatching()
	h.Stop()
}

func TestS0_A2_Sessions(t *testing.T) {
	h, first := running(t)
	stopWatching := watchSockets(t, h.PID())
	second, third := h.Client(), h.Client()
	h.Login(second, hubtest.Email, "wrong password").Want(t, 400, "invalid_credentials")
	before := first.Jar.Cookies(parseURL(t, h.Origin))
	signedIn := sessionCookie(t, h.Login(second, hubtest.Email, hubtest.Password).Want(t, 200, ""))
	if len(before) != 1 || before[0].Value == signedIn.Value {
		t.Fatal("sign-in reused the preceding session cookie")
	}
	var sessions struct {
		Items []struct {
			ID      string
			Current bool
		}
	}
	h.Do(second, "GET", api+"/auth/sessions", nil).Want(t, 200, "").Decode(t, &sessions)
	if len(sessions.Items) != 2 || sessions.Items[0].ID == sessions.Items[1].ID {
		t.Fatal("sessions list did not show two distinct sessions")
	}
	for _, item := range sessions.Items {
		if !item.Current {
			h.Do(second, "DELETE", api+"/auth/sessions/"+item.ID, nil).Want(t, 204, "")
		}
	}
	h.Do(first, "GET", api+"/me", nil).Want(t, 401, "unauthenticated")
	h.Login(third, hubtest.Email, hubtest.Password).Want(t, 200, "")
	const newPassword = "replacement fixture password"
	h.Do(second, "POST", api+"/account/password", map[string]string{"current": hubtest.Password, "new": newPassword}).Want(t, 204, "")
	h.Do(third, "GET", api+"/me", nil).Want(t, 401, "unauthenticated")
	h.Login(third, hubtest.Email, hubtest.Password).Want(t, 400, "invalid_credentials")
	h.Login(third, hubtest.Email, newPassword).Want(t, 200, "")
	h.Do(second, "POST", api+"/auth/logout-all", nil).Want(t, 204, "")
	for _, c := range []*http.Client{first, second, third} {
		h.Do(c, "GET", api+"/me", nil).Want(t, 401, "unauthenticated")
	}
	stopWatching()
	h.Stop()
}

func parseURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal("invalid fixture URL")
	}
	return u
}

type workspace struct {
	ID, Slug, Status string
	PurgeAt          *int64 `json:"purge_at"`
}

func createWorkspace(h *hubtest.Hub, admin *http.Client, slug string) workspace {
	h.T.Helper()
	var w workspace
	h.Do(admin, "POST", api+"/workspaces", map[string]string{"name": "Acceptance " + slug, "slug": slug}).
		Want(h.T, 201, "").Decode(h.T, &w)
	return w
}

func issueInvite(h *hubtest.Hub, admin *http.Client, w workspace, password, email, role string) hubtest.Response {
	h.T.Helper()
	confirm := h.Confirm(admin, password, "invite.create", w.ID)
	return h.Do(admin, "POST", api+"/w/"+w.Slug+"/invites", map[string]string{"email": email, "role": role},
		"X-Watchet-Confirm", confirm).Want(h.T, 201, "")
}

func inviteToken(h *hubtest.Hub, response hubtest.Response) string {
	h.T.Helper()
	var body struct{ Link string }
	response.Decode(h.T, &body)
	token, ok := strings.CutPrefix(body.Link, h.Origin+"/invite#wti_")
	if !ok || len(token) != 43 {
		h.T.Fatal("invite link format invalid")
	}
	return "wti_" + token
}

func joinBody(token, password string) map[string]string {
	return map[string]string{"token": token, "name": "Invited user", "lang": "en", "tz": "UTC", "password": password}
}

func userID(h *hubtest.Hub, client *http.Client) string {
	h.T.Helper()
	var me struct{ User struct{ ID string } }
	h.Do(client, "GET", api+"/me", nil).Want(h.T, 200, "").Decode(h.T, &me)
	return me.User.ID
}

func TestS0_A3_ObserverInvite(t *testing.T) {
	h, admin := running(t)
	stopWatching := watchSockets(t, h.PID())
	w := createWorkspace(h, admin, "observer-test")
	const email = "observer@acceptance.test"
	token := inviteToken(h, issueInvite(h, admin, w, hubtest.Password, email, "observer"))
	obs := h.Client()
	view := h.Do(obs, "POST", api+"/join/view", map[string]string{"token": token}).Want(t, 200, "")
	if !bytes.Contains(view.Body, []byte(email)) {
		t.Fatal("invite not bound to expected email")
	}
	sessionCookie(t, h.Do(obs, "POST", api+"/join/accept", joinBody(token, hubtest.Password)).Want(t, 201, ""))
	h.Do(obs, "GET", api+"/w/"+w.Slug+"/members", nil).Want(t, 200, "")
	h.Do(obs, "POST", api+"/w/"+w.Slug+"/invites", map[string]string{"email": "extra@acceptance.test", "role": "developer"}).
		Want(t, 403, "forbidden")
	h.Do(obs, "GET", api+"/w/initial/members", nil).Want(t, 404, "not_found")
	h.Do(h.Client(), "POST", api+"/join/accept", joinBody(token, hubtest.Password)).Want(t, 410, "")
	var audit struct{ Items []struct{ Action, IP string } }
	h.Do(admin, "GET", api+"/w/"+w.Slug+"/audit?action=invite.", nil).Want(t, 200, "").Decode(t, &audit)
	if len(audit.Items) != 2 || audit.Items[0].Action != "invite.accept" || audit.Items[1].Action != "invite.create" ||
		audit.Items[0].IP != "127.0.0.1" || audit.Items[1].IP != "127.0.0.1" {
		t.Fatal("invite audit or IP missing")
	}
	id := userID(h, obs)
	h.Do(admin, "PATCH", api+"/users/"+id, map[string]bool{"disabled": true}, "X-Watchet-Confirm",
		h.Confirm(admin, hubtest.Password, "user.status", id)).Want(t, 200, "")
	h.Do(obs, "GET", api+"/me", nil).Want(t, 401, "unauthenticated")
	h.Login(obs, email, hubtest.Password).Want(t, 400, "invalid_credentials")
	stopWatching()
	h.Stop()
}

func transition(h *hubtest.Hub, admin *http.Client, w workspace, action string) hubtest.Response {
	h.T.Helper()
	return h.Do(admin, "POST", api+"/workspaces/"+w.ID+"/"+action, nil, "X-Watchet-Confirm",
		h.Confirm(admin, hubtest.Password, "workspace."+action, w.ID)).Want(h.T, 200, "")
}

func inviteDeveloper(h *hubtest.Hub, admin *http.Client, w workspace) *http.Client {
	h.T.Helper()
	token := inviteToken(h, issueInvite(h, admin, w, hubtest.Password, "developer@acceptance.test", "developer"))
	dev := h.Client()
	h.Do(dev, "POST", api+"/join/accept", joinBody(token, hubtest.Password)).Want(h.T, 201, "")
	return dev
}

func TestS0_A4_AdminBoundary(t *testing.T) {
	h, admin := running(t)
	stopWatching := watchSockets(t, h.PID())
	w := createWorkspace(h, admin, "admin-boundary")
	dev := inviteDeveloper(h, admin, w)
	// The creating admin owns the workspace; hand it to the developer, who then removes the admin.
	devID, adminID := userID(h, dev), userID(h, admin)
	h.Do(admin, "POST", api+"/w/"+w.Slug+"/owner", map[string]string{"user_id": devID}, "X-Watchet-Confirm",
		h.Confirm(admin, hubtest.Password, "owner.transfer", w.ID+":"+devID)).Want(t, 200, "")
	h.Do(dev, "DELETE", api+"/w/"+w.Slug+"/members/"+adminID, nil, "X-Watchet-Confirm",
		h.Confirm(dev, hubtest.Password, "member.remove", w.ID+":"+adminID)).Want(t, 204, "")
	// Inject a future-stage audit action through the store to make filtering observable.
	privateAudit(t, h, w, userID(h, dev))
	path := api + "/w/" + w.Slug
	h.Do(admin, "GET", path+"/members", nil).Want(t, 200, "")
	if r := h.Do(admin, "GET", path+"/audit", nil).Want(t, 200, ""); bytes.Contains(r.Body, []byte("fixture.private")) {
		t.Fatal("non-member administrator saw private audit entry")
	}
	h.Do(admin, "POST", path+"/members/self", map[string]string{"role": "developer"}, "X-Watchet-Confirm",
		h.Confirm(admin, hubtest.Password, "member.self", w.ID)).Want(t, 200, "")
	audit := h.Do(dev, "GET", path+"/audit", nil).Want(t, 200, "")
	if !bytes.Contains(audit.Body, []byte("member.self_add")) || !bytes.Contains(audit.Body, []byte("fixture.private")) {
		t.Fatal("developer audit is missing entries")
	}
	id := userID(h, admin)
	h.Do(admin, "PATCH", path+"/members/"+id, map[string]string{"role": "observer"}, "X-Watchet-Confirm",
		h.Confirm(admin, hubtest.Password, "member.update", w.ID+":"+id)).Want(t, 403, "self_action")
	h.Do(admin, "POST", api+"/workspaces/"+w.ID+"/delete", nil, "X-Watchet-Confirm",
		h.Confirm(admin, hubtest.Password, "workspace.suspend", w.ID)).Want(t, 403, "confirm_invalid")
	stopWatching()
	h.Stop()
}

func TestS0_A5_WorkspaceLifecycle(t *testing.T) {
	h, admin := running(t)
	w := createWorkspace(h, admin, "lifecycle")
	dev := inviteDeveloper(h, admin, w)
	path := api + "/w/" + w.Slug
	transition(h, admin, w, "suspend")
	confirm := h.Confirm(dev, hubtest.Password, "invite.create", w.ID)
	h.Do(dev, "POST", path+"/invites", map[string]string{"email": "extra@acceptance.test", "role": "observer"},
		"X-Watchet-Confirm", confirm).Want(t, 409, "workspace_suspended")
	h.Do(dev, "GET", path+"/members", nil).Want(t, 200, "")
	transition(h, admin, w, "resume")
	now := time.Now()
	var deleted workspace
	transition(h, admin, w, "delete").Decode(t, &deleted)
	for _, endpoint := range []string{"/members", "/audit", "/invites"} {
		h.Do(dev, "GET", path+endpoint, nil).Want(t, 404, "not_found")
	}
	if bytes.Contains(h.Do(dev, "GET", api+"/me", nil).Want(t, 200, "").Body, []byte(w.ID)) {
		t.Fatal("deleted workspace still in me")
	}
	if deleted.PurgeAt == nil || time.UnixMilli(*deleted.PurgeAt).Before(now.Add(7*24*time.Hour)) ||
		time.UnixMilli(*deleted.PurgeAt).After(time.Now().Add(7*24*time.Hour)) {
		t.Fatal("deleted workspace did not get a seven-day purge timestamp")
	}
	var restored workspace
	transition(h, admin, w, "restore").Decode(t, &restored)
	if restored.Status != "active" || restored.Slug != w.Slug || restored.ID != w.ID {
		t.Fatal("restored workspace identity or state changed")
	}
	h.Do(admin, "POST", api+"/workspaces", map[string]string{"name": "Duplicate", "slug": w.Slug}).Want(t, 409, "slug_taken")
	h.Stop()
}

func TestS0_A6_ForwardedHeaders(t *testing.T) {
	for _, trusted := range []bool{true, false} {
		t.Run(fmt.Sprint(trusted), func(t *testing.T) {
			h := hubtest.New(t, "watchet")
			if !trusted {
				h.Env = []string{"WATCHET_TRUSTED_PROXIES=none"}
			}
			h.StartReady(3 * time.Second)
			c := h.Client()
			h.CreateAdmin(c)
			r := h.Do(c, "GET", api+"/health", nil, "Host", "evil.example").Want(t, 421, "")
			if len(r.Body) != 0 {
				t.Fatal("foreign host response contained a body")
			}
			h.Do(c, "GET", api+"/health", nil, "Host", "localhost:"+parseURL(t, h.Origin).Port()).Want(t, 200, "")
			for range 5 {
				h.Login(c, hubtest.Email, "wrong password", "X-Forwarded-For", "203.0.113.7").Want(t, 400, "invalid_credentials")
			}
			h.Login(c, hubtest.Email, "wrong password", "X-Forwarded-For", "203.0.113.7").Want(t, 429, "rate_limited")
			want, code := 400, "invalid_credentials"
			if !trusted {
				want, code = 429, "rate_limited"
			}
			h.Login(c, hubtest.Email, "wrong password", "X-Forwarded-For", "203.0.113.8").Want(t, want, code)
			h.Stop()
		})
	}
}

func TestS0_A16_Throttling(t *testing.T) {
	h, _ := running(t)
	c := h.Client()
	for range 5 {
		h.Login(c, "other@acceptance.test", "wrong password", "X-Forwarded-For", "203.0.113.1").Want(t, 400, "invalid_credentials")
	}
	r := h.Login(c, "other@acceptance.test", "wrong password", "X-Forwarded-For", "203.0.113.1").Want(t, 429, "rate_limited")
	if r.Header.Get("Retry-After") == "" {
		t.Fatal("missing Retry-After")
	}
	for i := 2; i <= 11; i++ {
		h.Login(c, hubtest.Email, "wrong password", "X-Forwarded-For", fmt.Sprintf("203.0.113.%d", i)).Want(t, 400, "invalid_credentials")
	}
	start := time.Now()
	h.Login(c, hubtest.Email, hubtest.Password, "X-Forwarded-For", "203.0.113.12").Want(t, 200, "")
	if time.Since(start) < 2*time.Second {
		t.Fatal("email throttle did not delay successful login")
	}
	h.Stop()
}
