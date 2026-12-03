package api_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/servers"
)

const enrollPath = "/api/watchet/agent/enroll"

type fixture struct {
	h    *apptest.Hub
	seed apptest.Seed
	path string
}

func setup(t *testing.T) fixture {
	t.Helper()
	h := apptest.New(t, apptest.WithAdmin())
	s := h.Seed()
	return fixture{h, s, "/api/watchet/w/" + s.W.Slug + "/servers"}
}

func want(t *testing.T, r *apptest.Response, status int, code string) {
	t.Helper()
	if r.Status() != status || code != "" && r.Code() != code {
		t.Fatalf("got %d %s, want %d %s", r.Status(), r.Code(), status, code)
	}
}

func (f fixture) create(t *testing.T, name string) servers.Enrollment {
	t.Helper()
	r := f.seed.Dev.Do("POST", f.path, map[string]any{"name": name, "tags": []string{"prod"}})
	want(t, r, 201, "")
	var result servers.Enrollment
	r.Decode(&result)
	if result.Server == nil {
		t.Fatal("missing server")
	}
	return result
}

func TestS1_API_11_List(t *testing.T) {
	f := setup(t)
	z := f.create(t, "zulu")
	a := f.create(t, "Alpha")
	b := f.create(t, "Alpha")
	f.h.Exec(t, "UPDATE servers SET host_info=? WHERE id=?", `{"hostname":"ALPHABET"}`, z.Server.ID)
	var page struct {
		Items []servers.Server
		Next  *string `json:"next_cursor"`
	}
	path := f.path + "?q=alPHa&limit=1"
	for _, id := range []string{a.Server.ID, b.Server.ID, z.Server.ID} {
		r := f.seed.Obs.Do("GET", path, nil)
		want(t, r, 200, "")
		r.Decode(&page)
		if len(page.Items) != 1 || page.Items[0].ID != id {
			t.Fatalf("unexpected page: %+v", page.Items)
		}
		if page.Next != nil {
			path = f.path + "?q=alPHa&limit=1&cursor=" + *page.Next
		}
	}
	if page.Next != nil {
		t.Fatal("unexpected next page")
	}
	for _, query := range []string{"?q=" + strings.Repeat("x", 81), "?cursor=bad", "?limit=0"} {
		want(t, f.seed.Obs.Do("GET", f.path+query, nil), 400, "bad_request")
	}
}

func TestS1_API_12_CreateAndPatch(t *testing.T) {
	f := setup(t)
	for _, body := range []any{map[string]any{}, map[string]any{"name": "pi", "connected": true}, map[string]any{"name": "pi", "tags": []string{"x", "x"}}} {
		want(t, f.seed.Dev.Do("POST", f.path, body), 400, "bad_request")
	}
	issue := f.create(t, "pi")
	path := f.path + "/" + issue.Server.ID
	want(t, f.seed.Obs.Do("GET", path, nil), 200, "")
	want(t, f.seed.Dev.Do("PATCH", path, map[string]any{"token_hash": "fixture"}), 400, "bad_request")
	r := f.seed.Dev.Do("PATCH", path, map[string]any{"name": "pi-updated", "tags": []string{"new"}, "muted_until_ms": nil})
	want(t, r, 200, "")
	var updated servers.Server
	r.Decode(&updated)
	if updated.Name != "pi-updated" || fmt.Sprint(updated.Tags) != "[new]" {
		t.Fatal("patch response did not reflect writable fields")
	}
	f.h.Exec(t, "UPDATE workspaces SET limit_servers=1 WHERE id=?", f.seed.W.ID)
	want(t, f.seed.Dev.Do("POST", f.path, map[string]string{"name": "overflow"}), 409, "quota_exceeded")
}

func TestS1_API_15_Enroll(t *testing.T) {
	f := setup(t)
	anon := f.h.Anon()
	want(t, anon.Do("POST", enrollPath, map[string]string{"hostname": strings.Repeat("x", 4096)}), 413, "payload_too_large")
	want(t, anon.Do("POST", enrollPath, map[string]string{"unexpected": "x"}), 400, "bad_request")
	issue := f.create(t, "pi")
	body := map[string]string{"code": issue.Code, "hostname": "pi"}
	r := anon.Do("POST", enrollPath, body)
	want(t, r, 200, "")
	if r.Header("Cache-Control") != "no-store" {
		t.Fatal("enroll response lacks no-store")
	}
	want(t, anon.Do("POST", enrollPath, body), 403, "enroll_invalid")

	h := apptest.New(t, apptest.WithEnv(map[string]string{"WATCHET_MACHINE_URL": "https://machine.test"}))
	want(t, h.Anon().Do("POST", enrollPath, body), 421, "")
}

func TestEnrollmentLimitsEveryDecodedAttempt(t *testing.T) {
	h := apptest.New(t)
	anon := h.Anon()
	for range 10 {
		want(t, anon.Do("POST", enrollPath, map[string]string{"unexpected": "x"}), 400, "bad_request")
	}
	r := anon.Do("POST", enrollPath, map[string]string{"code": "invalid", "hostname": "pi"})
	want(t, r, 429, "rate_limited")
	if r.Header("Retry-After") != "90" {
		t.Fatal("incorrect enrollment Retry-After")
	}
}

func TestServerIdentityRouteWorkspaceIsolation(t *testing.T) {
	f := setup(t)
	var issue servers.Enrollment
	r := f.seed.Other.Do("POST", "/api/watchet/w/"+f.seed.W2.Slug+"/servers", map[string]string{"name": "other"})
	want(t, r, 201, "")
	r.Decode(&issue)
	for _, method := range []string{"GET", "PATCH", "DELETE", "POST"} {
		for _, id := range []string{issue.Server.ID, "unknown"} {
			path := f.path + "/" + id
			if method == "POST" {
				path += "/rotate-token"
			}
			var body any
			if method == "PATCH" {
				body = map[string]string{"name": "updated"}
			}
			want(t, f.seed.Dev.Do(method, path, body), 404, "not_found")
		}
	}
}

func TestS1_API_17_EnrollmentResponseBoundaries(t *testing.T) {
	f := setup(t)
	r := f.seed.Dev.Do("POST", f.path, map[string]string{"name": "pi"})
	want(t, r, 201, "")
	var issue servers.Enrollment
	r.Decode(&issue)
	path := f.path + "/" + issue.Server.ID
	if r.Header("Cache-Control") != "no-store" || !strings.HasPrefix(issue.Code, "wte_") {
		t.Fatal("invalid create credential response")
	}
	r = f.seed.Dev.Do("POST", path+"/rotate-token", nil, apptest.Confirm("server.rotate_token", issue.Server.ID))
	want(t, r, 200, "")
	var rotation servers.Enrollment
	r.Decode(&rotation)
	if r.Header("Cache-Control") != "no-store" || rotation.Code == issue.Code || !strings.HasPrefix(rotation.Code, "wte_") {
		t.Fatal("invalid rotate credential response")
	}
	for _, route := range []string{f.path, path, "/api/watchet/w/" + f.seed.W.Slug + "/audit"} {
		r := f.seed.Obs.Do(http.MethodGet, route, nil)
		want(t, r, 200, "")
		if r.Contains(issue.Code) || r.Contains(rotation.Code) {
			t.Fatal("credential in read response")
		}
	}
}

func TestServerLifecycleAudit(t *testing.T) {
	f := setup(t)
	issue := f.create(t, "pi")
	path := f.path + "/" + issue.Server.ID
	want(t, f.seed.Dev.Do("PATCH", path, map[string]string{"name": "pi-updated"}), 200, "")
	want(t, f.seed.Dev.Do("PATCH", path, map[string]string{"id": "discarded"}), 400, "bad_request")
	body := map[string]string{"code": issue.Code, "hostname": issue.Code}
	r := f.h.Anon().Do("POST", enrollPath, body)
	want(t, r, 200, "")
	var agent servers.Enrolled
	r.Decode(&agent)
	want(t, f.h.Anon().Do("POST", enrollPath, body), 403, "enroll_invalid")
	want(t, f.seed.Dev.Do("POST", path+"/rotate-token", nil), 403, "confirm_required")
	want(t, f.seed.Dev.Do("POST", path+"/rotate-token", nil, apptest.Confirm("server.rotate_token", issue.Server.ID)), 200, "")
	want(t, f.seed.Dev.Do("DELETE", path, nil, apptest.Confirm("server.delete", issue.Server.ID)), 204, "")
	rows := f.h.Read(t, "SELECT action, actor, meta FROM audit_log WHERE target_id=? ORDER BY id", issue.Server.ID)
	actions := []string{"server.create", "server.update", "server.enroll", "server.rotate_token", "server.delete"}
	if len(rows) != len(actions) {
		t.Fatalf("server audit count is %d, want %d", len(rows), len(actions))
	}
	for i, row := range rows {
		meta := fmt.Sprint(row["meta"])
		if row["action"] != actions[i] || strings.Contains(meta, issue.Code) || strings.Contains(meta, agent.Token) {
			t.Fatalf("wrong audit action or credential in audit at row %d", i)
		}
	}
	if rows[2]["actor"] != "agent:"+issue.Server.ID {
		t.Fatal("wrong enrollment actor")
	}
}
