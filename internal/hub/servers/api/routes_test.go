package api_test

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/app"
	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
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
	r = h.Anon().Do("POST", enrollPath, body)
	want(t, r, 421, "")
	if len(r.Body()) != 0 {
		t.Fatal("misdirected enrollment returned a response body")
	}
}

func TestS1_API_15_EquivalentEnrollmentAuthorityPorts(t *testing.T) {
	h := apptest.New(t, apptest.WithEnv(map[string]string{
		"WATCHET_PUBLIC_URL": "https://ui.test", "WATCHET_MACHINE_URL": "https://machine.test:8443",
	}))
	for _, tc := range []struct {
		host   string
		status int
		code   string
	}{
		{"ui.test:00443", 421, ""},
		{"machine.test:08443", 403, "enroll_invalid"},
	} {
		r := h.Anon().Do("POST", enrollPath, map[string]string{"code": "invalid", "hostname": "pi"}, func(_ *apptest.Client, req *http.Request) {
			req.Host = tc.host
			req.Header.Del("Origin")
		})
		want(t, r, tc.status, tc.code)
	}
}

func TestS1_SRV_3_OtherHubURLKeepsTheCode(t *testing.T) {
	f := setup(t)
	anon := f.h.Anon()
	issue := f.create(t, "pi")
	enroll := func(hub string, opts ...apptest.ReqOption) *apptest.Response {
		return anon.Do("POST", enrollPath, map[string]string{"code": issue.Code, "hostname": "pi", "hub_url": hub}, opts...)
	}
	want(t, enroll("ftp://elsewhere.test"), 400, "validation")
	r := enroll("https://elsewhere.test")
	want(t, r, 409, "hub_url_mismatch")
	var refused struct {
		HubURL string `json:"hub_url"`
	}
	r.Decode(&refused)
	if refused.HubURL != f.h.URL() || r.Contains(issue.Code) {
		t.Fatalf("mismatch answer: %s", r.Body())
	}
	r = enroll("https://elsewhere.test", apptest.Header("Accept", "text/plain"))
	want(t, r, 409, "")
	if string(r.Body()) != "WATCHET_ERROR=hub_url_mismatch\nWATCHET_HUB_URL="+f.h.URL()+"\n" {
		t.Fatalf("env mismatch answer: %q", r.Body())
	}
	want(t, enroll(strings.ToUpper(f.h.URL())+"/"), 200, "")
}

func TestS1_SRV_3_EnvFileAnswer(t *testing.T) {
	f := setup(t)
	anon := f.h.Anon()
	issue := f.create(t, "pi")
	body := map[string]string{"code": issue.Code, "hostname": "pi", "hub_url": f.h.URL()}
	r := anon.Do("POST", enrollPath, body, apptest.Header("Accept", "text/plain"))
	want(t, r, 200, "")
	pattern := regexp.MustCompile(`^WATCHET_HUB_URL=` + regexp.QuoteMeta(f.h.URL()) + `\nWATCHET_AGENT_TOKEN=wta_[A-Za-z0-9_-]{43}\n$`)
	if !pattern.Match(r.Body()) || !strings.HasPrefix(r.Header("Content-Type"), "text/plain") || r.Header("Cache-Control") != "no-store" {
		t.Fatalf("env answer: %q %s", r.Body(), r.Header("Content-Type"))
	}
	r = anon.Do("POST", enrollPath, body, apptest.Header("Accept", "text/plain"))
	want(t, r, 403, "")
	if string(r.Body()) != "WATCHET_ERROR=enroll_invalid\n" {
		t.Fatalf("env refusal: %q", r.Body())
	}
}

func TestS1_SRV_3_EnrollmentLimitsRejectedBodies(t *testing.T) {
	h := apptest.New(t)
	anon := h.Anon()
	for range 5 {
		want(t, anon.Do("POST", enrollPath, map[string]string{"unexpected": "x"},
			apptest.Header("Content-Type", "text/plain")), 415, "unsupported_media_type")
		want(t, anon.Do("POST", enrollPath, map[string]string{"hostname": strings.Repeat("x", 4096)}), 413, "payload_too_large")
	}
	r := anon.Do("POST", enrollPath, map[string]string{"code": "invalid", "hostname": "pi"})
	want(t, r, 429, "rate_limited")
	if r.Header("Retry-After") != "90" {
		t.Fatal("incorrect enrollment Retry-After")
	}
}

func TestS1_API_16_S1_MAT_4_ServerIdentityRouteWorkspaceIsolation(t *testing.T) {
	f := setup(t)
	var issue servers.Enrollment
	r := f.seed.Other.Do("POST", "/api/watchet/w/"+f.seed.W2.Slug+"/servers", map[string]string{"name": "other"})
	want(t, r, 201, "")
	r.Decode(&issue)
	want(t, f.seed.Other.Do("GET", "/api/watchet/w/"+f.seed.W2.Slug+"/servers/"+issue.Server.ID+"/commands", nil), 200, "")
	for _, id := range []string{issue.Server.ID, "unknown"} {
		path := f.path + "/" + id + "/commands"
		want(t, f.seed.Obs.Do("GET", path, nil), 404, "not_found")
		want(t, f.seed.Dev.Do("POST", path, infoRequest()), 404, "not_found")
	}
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

func TestS1_API_18_ServerLifecycleAudit(t *testing.T) {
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

func infoRequest() map[string]any {
	return map[string]any{"name": "agent.info", "args": map[string]any{}}
}

func TestS1_API_13_CommandPages(t *testing.T) {
	f := setup(t)
	id := f.create(t, "pi").Server.ID
	old, newest, failed, update := strings.Repeat("0", 26), strings.Repeat("1", 26), strings.Repeat("2", 26), strings.Repeat("3", 26)
	f.h.Exec(t, `INSERT INTO agent_commands(id,server_id,name,args,state,timeout_s,created,finished_ms,result)
		VALUES (?,?,'agent.info','{}','done',30,1,3,'{"value":"[redacted]"}'),
		       (?,?,'agent.info','{}','done',30,1,3,'{}'),
		       (?,?,'agent.info','{}','failed',30,2,3,NULL),
		       (?,?,'agent.update','{}','failed',30,0,3,NULL)`, old, id, newest, id, failed, id, update, id)
	path := f.path + "/" + id + "/commands"
	want(t, f.seed.Obs.Do("GET", path+"?state=bogus", nil), 400, "bad_request")
	want(t, f.seed.Obs.Do("GET", path+"?cursor=bogus", nil), 400, "bad_request")
	want(t, f.seed.Obs.Do("GET", path+"?name="+strings.Repeat("x", 65), nil), 400, "bad_request")
	var page struct {
		Items []struct{ ID string }
		Next  *string `json:"next_cursor"`
	}
	r := f.seed.Obs.Do("GET", path+"?name=agent.update&state=failed&limit=1", nil)
	want(t, r, 200, "")
	r.Decode(&page)
	if len(page.Items) != 1 || page.Items[0].ID != update || page.Next != nil {
		t.Fatalf("name filter returned %+v", page.Items)
	}
	query := path + "?state=done&limit=1"
	r = f.seed.Obs.Do("GET", query, nil)
	want(t, r, 200, "")
	r.Decode(&page)
	if len(page.Items) != 1 || page.Items[0].ID != newest || page.Next == nil {
		t.Fatal("unexpected first command page")
	}
	r = f.seed.Obs.Do("GET", query+"&cursor="+*page.Next, nil)
	want(t, r, 200, "")
	r.Decode(&page)
	if len(page.Items) != 1 || page.Items[0].ID != old || page.Next != nil || !r.Contains(`"result":{"value":"[redacted]"}`) {
		t.Fatal("unexpected last command page")
	}
}

func TestS1_API_14_S1_API_18_RunAgentInfo(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithAgents())
	s := h.Seed()
	f := fixture{h, s, "/api/watchet/w/" + s.W.Slug + "/servers"}
	issue := f.create(t, "pi")
	id := issue.Server.ID
	var enrolled servers.Enrolled
	enroll := h.Anon().Do("POST", enrollPath, map[string]string{"code": issue.Code, "hostname": "pi"})
	want(t, enroll, 200, "")
	enroll.Decode(&enrolled)
	path := f.path + "/" + id + "/commands"
	run := func() *apptest.Response { return s.Dev.Do("POST", path, infoRequest()) }
	r := s.Dev.Do("POST", path, map[string]any{"name": "test.sleep", "args": map[string]any{}})
	want(t, r, 400, "validation")
	if !r.Contains("not_allowed") {
		t.Fatal("unsupported command did not return not_allowed")
	}
	r = run()
	want(t, r, 503, "agent_offline")
	if !r.Contains(`"message":"agent offline"`) {
		t.Fatal("missing offline message")
	}
	agent := h.Agent(t, id, enrolled.Token)
	if err := agent.Connect(t.Context()); err != nil {
		t.Fatal(err)
	}
	r = run()
	want(t, r, 200, "")
	var command struct {
		ID, State string
		TimeoutS  int `json:"timeout_s"`
	}
	r.Decode(&command)
	if command.ID == "" || command.State != "done" || command.TimeoutS != 30 || !r.Contains("uptime_s") {
		t.Fatal("agent.info did not return the final command")
	}
	release := make(chan struct{})
	defer close(release)
	agent.HoldNext("command", release)
	response := make(chan *apptest.Response, 1)
	go func() { response <- run() }()
	timer := time.NewTimer(3 * time.Second)
	defer timer.Stop()
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	received := func() bool {
		for _, frame := range agent.Received() {
			if frame.Type == "command" && frame.ID != command.ID {
				return true
			}
		}
		return false
	}
	for !received() {
		select {
		case r := <-response:
			t.Fatalf("command returned early: %d %s", r.Status(), r.Code())
		case <-timer.C:
			t.Fatal("command did not reach the agent")
		case <-tick.C:
		}
	}
	h.Clock().Advance(29 * time.Second)
	select {
	case r := <-response:
		t.Fatalf("command returned before its deadline: %d %s", r.Status(), r.Code())
	default:
	}
	h.Clock().Advance(time.Second)
	select {
	case r = <-response:
	case <-timer.C:
		t.Fatal("command did not time out")
	}
	want(t, r, 504, "agent_timeout")
	var timeout struct {
		Details struct {
			CommandID string `json:"command_id"`
		}
	}
	r.Decode(&timeout)
	rows := h.Read(t, "SELECT id FROM agent_commands WHERE server_id=? AND id<>?", id, command.ID)
	if len(rows) != 1 || timeout.Details.CommandID != rows[0]["id"] {
		t.Fatal("timeout is missing the submitted command ID")
	}
	rows = h.Read(t, "SELECT meta FROM audit_log WHERE action='server.command' AND target_id=?", id)
	if len(rows) != 1 || rows[0]["meta"] != fmt.Sprintf(`{"name":"agent.info","command_id":"%s"}`, command.ID) {
		t.Fatal("command audit did not record exactly the successful call")
	}
}

func TestS1_API_14_CommandRateLimit(t *testing.T) {
	f := setup(t)
	path := f.path + "/" + f.create(t, "pi").Server.ID + "/commands"
	for range 10 {
		want(t, f.seed.Dev.Do("POST", path, infoRequest()), 503, "agent_offline")
	}
	r := f.seed.Dev.Do("POST", path, infoRequest())
	want(t, r, 429, "rate_limited")
	if r.Header("Retry-After") != "6" {
		t.Fatal("incorrect command Retry-After")
	}
}

type commandWriterFixture struct{ db *db.DB }

func (*commandWriterFixture) Name() string { return "command_writer_fixture" }

func (f *commandWriterFixture) Register(a *app.App, _ *httpx.Router) error {
	f.db = a.DB
	return nil
}

func (*commandWriterFixture) Start(context.Context) error { return nil }
func (*commandWriterFixture) Stop(context.Context) error  { return nil }

func TestS1_API_14_SubmissionDeadline(t *testing.T) {
	writer := &commandWriterFixture{}
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithAgents(), apptest.WithModules(writer))
	s := h.Seed()
	f := fixture{h, s, "/api/watchet/w/" + s.W.Slug + "/servers"}
	issue := f.create(t, "pi")
	var enrolled servers.Enrolled
	enroll := h.Anon().Do("POST", enrollPath, map[string]string{"code": issue.Code, "hostname": "pi"})
	want(t, enroll, http.StatusOK, "")
	enroll.Decode(&enrolled)
	id := issue.Server.ID
	agent := h.Agent(t, id, enrolled.Token)
	if err := agent.Connect(t.Context()); err != nil {
		t.Fatal(err)
	}
	started, release := make(chan struct{}), make(chan struct{})
	done := make(chan error, 1)
	defer func() {
		close(release)
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	go func() {
		done <- writer.db.Write(t.Context(), func(*db.Tx) error {
			close(started)
			<-release
			return nil
		})
	}()
	<-started
	response := make(chan *apptest.Response, 1)
	path := "/api/watchet/w/" + s.W.Slug + "/servers/" + id + "/commands"
	go func() { response <- s.Dev.Do("POST", path, infoRequest()) }()
	deadline := time.NewTimer(3 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	for writer.db.Stats().QueueNormal == 0 {
		select {
		case r := <-response:
			t.Fatalf("command returned before queuing: %d %s", r.Status(), r.Code())
		case <-deadline.C:
			t.Fatal("command submission did not enter the writer queue")
		case <-ticker.C:
		}
	}
	h.Clock().Advance(30 * time.Second)
	select {
	case r := <-response:
		want(t, r, 500, "internal")
	case <-deadline.C:
		t.Fatal("command submission did not time out")
	}
	if rows := h.Read(t, "SELECT id FROM agent_commands WHERE server_id=?", id); len(rows) != 0 {
		t.Fatal("expired submission created a command")
	}
}

func TestS7_API_1_Trigger(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithAgents(), apptest.WithAgentRelease("2.0.0"))
	s := h.Seed()
	f := fixture{h, s, "/api/watchet/w/" + s.W.Slug + "/servers"}
	id := f.create(t, "pi").Server.ID
	var item servers.Server
	s.Dev.Do("GET", f.path+"/"+id, nil).Decode(&item)
	if item.ReleaseVersion != "2.0.0" {
		t.Fatal(item.ReleaseVersion)
	}
	path := f.path + "/" + id + "/commands"
	body := map[string]any{"name": "agent.update", "args": map[string]string{}}
	want(t, s.Obs.Do("POST", path, body), 403, "forbidden")
	want(t, s.Other.Do("POST", path, body), 404, "not_found")
	want(t, s.Other.Do("POST", "/api/watchet/w/"+s.W2.Slug+"/servers/"+id+"/commands", body), 404, "not_found")
	for _, k := range []string{"version", "url", "payload"} {
		want(t, s.Dev.Do("POST", path, map[string]any{"name": "agent.update", "args": map[string]string{k: "bad"}}), 400, "validation")
	}
	var first, second servers.Command
	for _, dst := range []*servers.Command{&first, &second} {
		r := s.Dev.Do("POST", path, body)
		want(t, r, 200, "")
		r.Decode(dst)
	}
	if first.ID == "" || first.ID != second.ID || first.State != "pending" {
		t.Fatal(first, second)
	}
	repeat := func() string {
		t.Helper()
		var c servers.Command
		r := s.Dev.Do("POST", path, body)
		want(t, r, 200, "")
		r.Decode(&c)
		return c.ID
	}
	// An update queued by an older hub is still the one in progress.
	h.Exec(t, `UPDATE agent_commands SET args='{"version":"1.5.0"}' WHERE id=?`, first.ID)
	if got := repeat(); got != first.ID {
		t.Fatal("a second update was queued while one is active")
	}
	h.Exec(t, `UPDATE agent_commands SET args='{"version":"2.0.0"}',state='done',finished_ms=1 WHERE id=?`, first.ID)
	h.Exec(t, `UPDATE servers SET agent_version='2.0.0' WHERE id=?`, id)
	if got := repeat(); got != first.ID {
		t.Fatal("a completed update to the same release was queued again")
	}
	// The machine was restored from an older snapshot, so it reports the version before the update.
	h.Exec(t, `UPDATE servers SET agent_version='1.5.0' WHERE id=?`, id)
	again := repeat()
	if again == first.ID {
		t.Fatal("a rolled back agent was not updated again")
	}
	if got := repeat(); got != again {
		t.Fatal("the repeated update was queued twice")
	}
	var patched servers.Server
	r := s.Dev.Do("PATCH", f.path+"/"+id, map[string]any{"name": "pi-renamed"})
	want(t, r, 200, "")
	r.Decode(&patched)
	if patched.ReleaseVersion != "2.0.0" {
		t.Fatal("a settings save dropped the advertised release")
	}
}

func TestS7_API_3_Disabled(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithAgents())
	s := h.Seed()
	f := fixture{h, s, "/api/watchet/w/" + s.W.Slug + "/servers"}
	server := f.create(t, "pi").Server
	var item servers.Server
	s.Dev.Do("GET", f.path+"/"+server.ID, nil).Decode(&item)
	if item.ReleaseVersion != "" {
		t.Error("advertised disabled release")
	}
	want(t, s.Dev.Do("POST", f.path+"/"+server.ID+"/commands", map[string]any{"name": "agent.update"}), 409, "update_disabled")
}

func TestS8_HUB_1_ServesNoAgents(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithAgentRelease("1.2.3"))
	for _, path := range []string{"/install-agent.sh", "/dl/agent/linux-amd64", "/dl/agent/linux-amd64.sha256"} {
		if r := h.Anon().Do("GET", path, nil); r.Status() != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", path, r.Status())
		}
	}
}

func TestS7_API_3_S8_HUB_2_AdvertisesTheNearestTag(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithAgents(), apptest.WithAgentRelease("2.0.0-3-gabc1234"))
	s := h.Seed()
	f := fixture{h, s, "/api/watchet/w/" + s.W.Slug + "/servers"}
	var item servers.Server
	s.Dev.Do("GET", f.path+"/"+f.create(t, "pi").Server.ID, nil).Decode(&item)
	if item.ReleaseVersion != "2.0.0" {
		t.Fatalf("advertised %q, want the tag 2.0.0", item.ReleaseVersion)
	}
}
