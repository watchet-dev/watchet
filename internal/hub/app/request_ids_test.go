package app_test

import (
	"maps"
	"net/http"
	"testing"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
)

// creates are the forms whose repeated request must make nothing twice.
var creates = map[string]struct {
	path, table string
	body        map[string]any
}{
	"site":          {"/sites", "sites", map[string]any{"url": "https://1.1.1.1/", "check_ssl": false}},
	"channel":       {"/channels", "notification_channels", map[string]any{"name": "Hook", "type": "webhook", "config": map[string]any{"url": "https://1.1.1.1/hook"}}},
	"heartbeat":     {"/heartbeats", "heartbeats", map[string]any{"name": "Backup"}},
	"server":        {"/servers", "servers", map[string]any{"name": "Web"}},
	"error project": {"/errors/projects", "error_projects", map[string]any{"name": "Shop"}},
}

// created posts a create with a request id and returns the id of the object in the answer.
func created(t *testing.T, c *apptest.Client, path string, body map[string]any, rid any) (string, *apptest.Response) {
	t.Helper()
	sent := maps.Clone(body)
	sent["rid"] = rid
	response := c.Do(http.MethodPost, path, sent)
	if response.Status() != http.StatusCreated {
		t.Fatalf("POST %s = %d %s", path, response.Status(), response.Body())
	}
	var answer struct {
		ID     string `json:"id"`
		Server struct {
			ID string `json:"id"`
		} `json:"server"`
	}
	response.Decode(&answer)
	return answer.ID + answer.Server.ID, response
}

func rows(t *testing.T, h *apptest.Hub, query string, args ...any) int64 {
	t.Helper()
	return h.Read(t, "SELECT count(*) AS n FROM "+query, args...)[0]["n"].(int64)
}

func TestS0_HTTP_20_RepeatedCreateMakesNothingTwice(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin())
	s := h.Seed()
	for name, form := range creates {
		t.Run(name, func(t *testing.T) {
			path := "/api/watchet/w/" + s.W.Slug + form.path
			first, _ := created(t, s.Dev, path, form.body, "form-1")
			audited := rows(t, h, "audit_log")
			if again, _ := created(t, s.Dev, path, form.body, "form-1"); again != first || first == "" {
				t.Fatalf("the repeat made %q, the first request %q", again, first)
			}
			if n := rows(t, h, form.table+" WHERE workspace_id=?", s.W.ID); n != 1 {
				t.Fatalf("%d rows after a repeat", n)
			}
			if n := rows(t, h, "audit_log"); n != audited {
				t.Fatalf("the repeat wrote %d audit rows", n-audited)
			}
			if other, _ := created(t, s.Dev, path, form.body, "form-2"); other == first {
				t.Fatal("another request got the first object")
			}
			if other, _ := created(t, s.Dev, path, form.body, nil); other == first {
				t.Fatal("a request without an id got the first object")
			}
			for _, bad := range []any{"", "two words", 7} {
				sent := maps.Clone(form.body)
				sent["rid"] = bad
				if got := s.Dev.Do(http.MethodPost, path, sent).Status(); got != http.StatusBadRequest {
					t.Fatalf("rid %v answered %d", bad, got)
				}
			}
		})
	}
}

func TestS0_HTTP_20_RepeatKeepsToItsScope(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin())
	s := h.Seed()
	form := creates["channel"]
	home, _ := created(t, s.Dev, "/api/watchet/w/"+s.W.Slug+form.path, form.body, "form-1")
	hub, _ := created(t, s.Adm, "/api/watchet/hub/channels", form.body, "form-1")
	again, _ := created(t, s.Adm, "/api/watchet/hub/channels", form.body, "form-1")
	if hub == home || hub != again {
		t.Fatalf("workspace %q, hub %q, hub again %q", home, hub, again)
	}
}

func TestS0_HTTP_20_RepeatIgnoresTheQuota(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin())
	s := h.Seed()
	h.Exec(t, "UPDATE workspaces SET limit_heartbeats=1 WHERE id=?", s.W.ID)
	form := creates["heartbeat"]
	path := "/api/watchet/w/" + s.W.Slug + form.path
	first, _ := created(t, s.Dev, path, form.body, "form-1")
	if again, _ := created(t, s.Dev, path, form.body, "form-1"); again != first {
		t.Fatalf("the repeat made %q, the first request %q", again, first)
	}
}

func TestS0_HTTP_20_RepeatedChannelShowsItsSecret(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin())
	s := h.Seed()
	form := creates["channel"]
	path := "/api/watchet/w/" + s.W.Slug + form.path
	var first, again struct {
		Config struct {
			Secret string `json:"secret"`
		} `json:"config"`
	}
	_, response := created(t, s.Dev, path, form.body, "form-1")
	response.Decode(&first)
	_, response = created(t, s.Dev, path, form.body, "form-1")
	response.Decode(&again)
	if first.Config.Secret == "" || again.Config.Secret != first.Config.Secret {
		t.Fatalf("secrets %q and %q", first.Config.Secret, again.Config.Secret)
	}
}

func TestS0_HTTP_20_RepeatedServerGetsAnotherCode(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin())
	s := h.Seed()
	form := creates["server"]
	path := "/api/watchet/w/" + s.W.Slug + form.path
	enroll := func(code string) *apptest.Response {
		return h.Anon().Do(http.MethodPost, "/api/watchet/agent/enroll", map[string]string{"code": code, "hostname": "test"})
	}
	var first, again, late struct {
		Code      string `json:"enroll_code"`
		Install   string `json:"install_cmd"`
		ExpiresMS int64  `json:"enroll_expires_ms"`
	}
	_, response := created(t, s.Dev, path, form.body, "form-1")
	response.Decode(&first)
	_, response = created(t, s.Dev, path, form.body, "form-1")
	response.Decode(&again)
	if got := enroll(first.Code).Status(); got != http.StatusForbidden {
		t.Fatalf("the lost code answered %d", got)
	}
	if got := enroll(again.Code); got.Status() != http.StatusOK {
		t.Fatalf("the new code answered %d %s", got.Status(), got.Body())
	}
	token := h.Read(t, "SELECT hex(token_hash) AS h, token_gen AS g FROM servers WHERE workspace_id=?", s.W.ID)[0]
	_, response = created(t, s.Dev, path, form.body, "form-1")
	response.Decode(&late)
	if late.Code != "" || late.Install != "" {
		t.Fatal("a repeat after the enrollment carries a code")
	}
	if now := h.Read(t, "SELECT hex(token_hash) AS h, token_gen AS g FROM servers WHERE workspace_id=?", s.W.ID)[0]; !maps.Equal(token, now) {
		t.Fatalf("the repeat changed the token: %v, %v", token, now)
	}
}
