package mcpserver_test

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/auth"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

const (
	api      = "/api/watchet"
	endpoint = api + "/mcp"
)

type fixture struct {
	t    *testing.T
	h    *apptest.Hub
	s    apptest.Seed
	base string
}

func newFixture(t *testing.T) fixture {
	h := apptest.New(t, apptest.WithAdmin())
	s := h.Seed()
	return fixture{t: t, h: h, s: s, base: api + "/w/" + s.W.Slug}
}

// token stores an API token of dev@test.local and returns the option that sends it.
func (f fixture) token(name string, keys ...string) apptest.ReqOption {
	f.t.Helper()
	secret, hash := auth.NewToken(auth.APITokenPrefix)
	permissions, err := json.Marshal(append([]string{}, keys...))
	if err != nil {
		f.t.Fatal(err)
	}
	f.h.Exec(f.t, `INSERT INTO api_tokens (id, workspace_id, user_id, name, token_hash, permissions, created_ms)
		SELECT ?, ?, id, ?, ?, ?, 0 FROM users WHERE email = 'dev@test.local'`, "tok-"+name, f.s.W.ID, name, hash[:], string(permissions))
	return apptest.Header("Authorization", "Bearer "+secret)
}

func (f fixture) send(token apptest.ReqOption, method string, params any) *apptest.Response {
	return f.h.Anon().Do("POST", endpoint, map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params}, token,
		apptest.Header("Accept", "application/json, text/event-stream"), apptest.Header("Mcp-Protocol-Version", "2025-06-18"))
}

type toolInfo struct {
	Name        string
	Annotations struct{ ReadOnlyHint bool }
}

func (f fixture) tools(token apptest.ReqOption) []toolInfo {
	f.t.Helper()
	var answer struct{ Result struct{ Tools []toolInfo } }
	r := f.send(token, "tools/list", map[string]any{})
	if r.Status() != 200 {
		f.t.Fatalf("tools/list: %d %s", r.Status(), r.Code())
	}
	r.Decode(&answer)
	return answer.Result.Tools
}

// call returns the text a tool answers and whether it is an error.
func (f fixture) call(token apptest.ReqOption, name string, args map[string]any) (string, bool) {
	f.t.Helper()
	var answer struct {
		Error  *struct{ Message string }
		Result struct {
			IsError bool
			Content []struct{ Text string }
		}
	}
	r := f.send(token, "tools/call", map[string]any{"name": name, "arguments": args})
	if r.Status() != 200 {
		f.t.Fatalf("%s: %d %s", name, r.Status(), r.Code())
	}
	r.Decode(&answer)
	if answer.Error != nil {
		return answer.Error.Message, true
	}
	if len(answer.Result.Content) != 1 {
		f.t.Fatalf("%s answers %d parts", name, len(answer.Result.Content))
	}
	return answer.Result.Content[0].Text, answer.Result.IsError
}

func (f fixture) ok(token apptest.ReqOption, name string, args map[string]any, parts ...string) map[string]any {
	f.t.Helper()
	text, failed := f.call(token, name, args)
	if failed {
		f.t.Fatalf("%s: %s", name, text)
	}
	for _, part := range parts {
		if !strings.Contains(text, part) {
			f.t.Errorf("%s: no %s in %s", name, part, text)
		}
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		f.t.Fatalf("%s: %v in %s", name, err, text)
	}
	return out
}

func (f fixture) refused(token apptest.ReqOption, name string, args map[string]any, part string) {
	f.t.Helper()
	if text, failed := f.call(token, name, args); !failed || !strings.Contains(text, part) {
		f.t.Errorf("%s: want an error with %q, got %s", name, part, text)
	}
}

func (f fixture) create(route string, body any) string {
	f.t.Helper()
	r := f.s.Dev.Do("POST", f.base+route, body)
	if r.Status() != 201 {
		f.t.Fatalf("POST %s: %d %s", route, r.Status(), r.Code())
	}
	var item struct {
		ID     string
		Server struct{ ID string }
	}
	r.Decode(&item)
	return cmp.Or(item.ID, item.Server.ID)
}

func TestS27_SRV_1_OnlyATokenEnters(t *testing.T) {
	f := newFixture(t)
	list := map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list"}
	accept := apptest.Header("Accept", "application/json, text/event-stream")
	token := f.token("reader")
	for name, tc := range map[string]struct {
		r      *apptest.Response
		status int
	}{
		"nobody":           {f.h.Anon().Do("POST", endpoint, list, accept), 401},
		"a session":        {f.s.Dev.Do("POST", endpoint, list, accept), 401},
		"an unknown token": {f.h.Anon().Do("POST", endpoint, list, accept, apptest.Header("Authorization", "Bearer wtp_"+strings.Repeat("A", 43))), 401},
		"a stream":         {f.h.Anon().Do("GET", endpoint, nil, accept, token), 405},
		"a large body":     {f.h.Anon().Do("POST", endpoint, map[string]any{"x": strings.Repeat("a", 17<<10)}, accept, token), 413},
		"many small parts": {f.h.Anon().Do("POST", endpoint, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list", "params": map[string]any{"cursor": make([]int, 7000)}}, accept, token), 200},
		"the token":        {f.h.Anon().Do("POST", endpoint, list, accept, token), 200},
	} {
		if tc.r.Status() != tc.status {
			t.Errorf("%s: %d %s, want %d", name, tc.r.Status(), tc.r.Code(), tc.status)
		}
	}
}

func TestS27_SRV_2_S27_TLS_2_ToolsFollowTheRights(t *testing.T) {
	f := newFixture(t)
	for name, tc := range map[string]struct {
		keys  []string
		tools []string
	}{
		"reader":   {nil, nil},
		"deploy":   {[]string{workspaces.PermMaintenanceManage}, []string{"maintenance"}},
		"servers":  {[]string{workspaces.PermServersManage}, []string{"mute"}},
		"projects": {[]string{workspaces.PermErrorsProjects}, nil},
		"sites":    {[]string{workspaces.PermSitesManage}, []string{"check_site", "mute", "save_certificate", "save_site"}},
		"beats":    {[]string{workspaces.PermHeartbeatsManage}, []string{"mute", "save_heartbeat"}},
		"pages":    {[]string{workspaces.PermStatusManage}, []string{"save_status_page"}},
		"all": {workspaces.TokenPermissions, []string{
			"acknowledge_incident", "check_site", "maintenance", "mute", "save_certificate", "save_heartbeat", "save_site", "save_status_page",
		}},
	} {
		var reading, changing []string
		for _, tool := range f.tools(f.token(name, tc.keys...)) {
			if tool.Annotations.ReadOnlyHint {
				reading = append(reading, tool.Name)
			} else {
				changing = append(changing, tool.Name)
			}
		}
		slices.Sort(changing)
		if len(reading) != 12 || !slices.Equal(changing, tc.tools) {
			t.Errorf("%s: %d reading tools, changing %v, want 12 and %v", name, len(reading), changing, tc.tools)
		}
	}
}

func TestS27_TLS_1_S27_SEC_1_Reading(t *testing.T) {
	f := newFixture(t)
	token := f.token("reader")
	site := f.create("/sites", map[string]any{"name": "Shop", "url": "https://shop.example.com", "headers": map[string]string{"X-Key": "header-secret"}, "body": "body-secret", "method": "POST"})
	server := f.create("/servers", map[string]any{"name": "web-1"})
	f.create("/heartbeats", map[string]any{"name": "Nightly import"})
	f.h.Exec(t, `INSERT INTO incidents (id, workspace_id, source_type, source_id, source_name, kind, severity, state, dedupe_key, url, last_reason, started_ms, last_seen_ms, created, updated)
		VALUES ('i-1', ?, 'site', ?, 'Shop', 'site_down', 'critical', 'open', 'k', '/', 'timeout', 1767225600000, 1767225600000, 0, 0)`, f.s.W.ID, site)

	if latest, _ := f.ok(token, "get_server", map[string]any{"id": server})["status"].(string); latest == "" {
		t.Error("get_server has no status")
	}
	overview := f.ok(token, "get_overview", nil, `"site_down"`, `"started":"2026-01-01T00:00:00Z"`)
	if sites := overview["counts"].(map[string]any)["sites"].(map[string]any); sites["total"] != 1.0 {
		t.Errorf("counts of sites: %v", sites)
	}
	f.ok(token, "list_sites", map[string]any{"query": "shop", "limit": 10}, `"name":"Shop"`, site)
	if text, _ := f.call(token, "get_site", map[string]any{"id": site}); strings.Contains(text, "secret") || !strings.Contains(text, `"i-1"`) {
		t.Errorf("get_site: %s", text)
	}
	f.ok(token, "list_servers", nil, `"name":"web-1"`)
	f.ok(token, "get_server", map[string]any{"id": server, "hours": 48}, `"history"`)
	f.ok(token, "list_incidents", map[string]any{"state": "open"}, `"last_reason":"timeout"`)
	f.ok(token, "list_backups", nil, `"items":[]`)
	f.ok(token, "list_heartbeats", nil, `"name":"Nightly import"`)
	if text, _ := f.call(token, "list_heartbeats", nil); strings.Contains(text, "ping_url") {
		t.Errorf("list_heartbeats: %s", text)
	}
	f.refused(token, "get_site", map[string]any{"id": "nope"}, "not_found")
	f.refused(token, "get_server", map[string]any{"id": server, "hours": 1000}, "1 to 720")
	f.refused(token, "list_sites", map[string]any{"limit": 1000}, "bad_request")
}

func TestS27_SEC_1_ErrorsWithoutTheVisitor(t *testing.T) {
	f := newFixture(t)
	r := f.s.Dev.Do("POST", f.base+"/errors/projects", map[string]string{"name": "Storefront"})
	var project struct {
		IntID     int64  `json:"int_id"`
		PublicKey string `json:"public_key"`
	}
	r.Decode(&project)
	event := map[string]any{
		"event_id": strings.Repeat("a", 32), "timestamp": f.h.Clock().Now().Unix(), "platform": "php", "level": "error", "environment": "production",
		"exception": map[string]any{"values": []any{map[string]any{"type": "RuntimeException", "value": "Cart is empty", "stacktrace": map[string]any{
			"frames": []any{map[string]any{"filename": "app/Cart.php", "function": "total", "lineno": 42, "in_app": true, "context_line": "return $sum;"}},
		}}}},
		"tags":        map[string]string{"plan": "basic"},
		"user":        map[string]string{"id": "visitor-1", "email": "visitor@example.com", "ip_address": "192.0.2.7", "username": "visitor-name"},
		"request":     map[string]any{"url": "https://shop.example.com/visitor-page", "headers": map[string]string{"User-Agent": "visitor-agent"}},
		"breadcrumbs": map[string]any{"values": []any{map[string]string{"message": "visitor-clicked"}}},
		"contexts":    map[string]any{"device": map[string]string{"name": "visitor-phone"}},
		"extra":       map[string]string{"note": "visitor-extra"},
	}
	if r := f.h.Anon().Do("POST", fmt.Sprintf("/api/%d/store/?sentry_key=%s", project.IntID, project.PublicKey), event); r.Status() != 200 {
		t.Fatalf("event: %d %s", r.Status(), r.Code())
	}
	token := f.token("reader")
	var issues []any
	for range 100 { // the event is stored behind the answer
		if issues = f.ok(token, "list_issues", nil)["items"].([]any); len(issues) > 0 {
			break
		}
		f.h.Clock().Advance(time.Second)
		time.Sleep(20 * time.Millisecond)
	}
	if len(issues) != 1 {
		t.Fatalf("%d issues", len(issues))
	}
	f.ok(token, "list_issues", nil, `"name":"Storefront"`, "Cart is empty")
	id := issues[0].(map[string]any)["id"].(string)
	text, failed := f.call(token, "get_issue", map[string]any{"id": id})
	if failed || strings.Contains(text, "visitor") || strings.Contains(text, "192.0.2.7") {
		t.Errorf("get_issue: %s", text)
	}
	f.ok(token, "get_issue", map[string]any{"id": id}, "RuntimeException", "app/Cart.php", `"lineno":42`, `"return $sum;"`, `"plan"`)
}

func TestS27_TLS_3_S27_TLS_4_Changing(t *testing.T) {
	f := newFixture(t)
	token := f.token("assistant", workspaces.TokenPermissions...)
	site := f.create("/sites", map[string]any{"name": "Shop", "url": "https://shop.example.com"})
	server := f.create("/servers", map[string]any{"name": "web-1"})
	f.h.Exec(t, `INSERT INTO incidents (id, workspace_id, source_type, source_id, source_name, kind, severity, state, dedupe_key, url, started_ms, last_seen_ms, created, updated)
		VALUES ('i-1', ?, 'site', ?, 'Shop', 'site_down', 'critical', 'open', 'k', '/', 1, 1, 0, 0)`, f.s.W.ID, site)

	start := map[string]any{"action": "start", "name": "Deploy", "minutes": 10, "objects": []any{map[string]string{"type": "site", "id": site}}, "request_id": "deploy-1"}
	first, again := f.ok(token, "maintenance", start), f.ok(token, "maintenance", start)
	if first["id"] != again["id"] {
		t.Errorf("a repeated start made a second maintenance: %v, %v", first["id"], again["id"])
	}
	if running := f.ok(token, "get_overview", nil)["maintenance_running"].([]any); len(running) != 1 {
		t.Errorf("%d maintenances run", len(running))
	}
	f.ok(token, "maintenance", map[string]any{"action": "end"}, `"name":"Deploy"`)
	f.refused(token, "maintenance", map[string]any{"action": "end"}, "no maintenance is running")
	f.refused(token, "maintenance", map[string]any{"action": "pause"}, "start or end")

	until := f.h.Clock().Now().Add(time.Hour).UTC().Format(time.RFC3339)
	f.ok(token, "mute", map[string]any{"type": "site", "id": site, "minutes": 60}, `"muted_until":"`+until+`"`)
	f.ok(token, "mute", map[string]any{"type": "server", "id": server, "minutes": 60}, `"muted":true`)
	f.ok(token, "mute", map[string]any{"type": "site", "id": site, "minutes": 0}, `"muted":false`)
	if text, _ := f.call(token, "get_site", map[string]any{"id": site}); strings.Contains(text, "muted_until") {
		t.Errorf("the site is still muted: %s", text)
	}
	f.refused(token, "mute", map[string]any{"type": "group", "id": site, "minutes": 5}, "type:")
	f.refused(token, "mute", map[string]any{"type": "site", "id": site, "minutes": -1}, "minutes:")

	f.ok(token, "acknowledge_incident", map[string]any{"id": "i-1"}, `"acked":true`)
	f.refused(token, "check_site", map[string]any{"id": "nope"}, "not_found")
	named := f.h.Read(t, "SELECT DISTINCT action FROM audit_log WHERE action IN ('site.update', 'server.update', 'incident.ack') AND token_name = 'assistant'")
	if len(named) != 3 {
		t.Errorf("the audit names the token only for %v", named)
	}

	over := map[string]any{"action": "start", "name": "Deploy", "minutes": 10, "all": true, "request_id": "deploy"}
	f.ok(token, "maintenance", over)
	f.ok(token, "maintenance", map[string]any{"action": "end"})
	f.refused(token, "maintenance", over, "request_id:")
	f.ok(token, "maintenance", with(over, args{"request_id": "deploy-2"}))
}

func TestS27_SRV_3_S27_SRV_4_LimitsAndRefusals(t *testing.T) {
	f := newFixture(t)
	token := f.token("assistant", workspaces.PermSitesManage)
	site := f.create("/sites", map[string]any{"name": "Shop", "url": "https://shop.example.com"})
	f.h.Exec(t, "UPDATE workspace_members SET permissions = '[]' WHERE workspace_id = ?", f.s.W.ID)
	f.refused(token, "mute", map[string]any{"type": "site", "id": site, "minutes": 5}, "Account → API tokens")
	f.refused(token, "maintenance", map[string]any{"action": "end"}, "maintenance")

	busy := f.token("busy")
	for range 119 {
		f.h.Anon().Do("GET", f.base+"/groups", nil, busy)
	}
	f.refused(busy, "list_heartbeats", nil, "rate_limited")
	if r := f.send(busy, "tools/list", map[string]any{}); r.Status() != 429 {
		t.Errorf("over the limit: %d", r.Status())
	}
}

func TestS27_SEC_3_AnswersArePrivate(t *testing.T) {
	f := newFixture(t)
	for _, method := range []string{"server/discover", "tools/list"} {
		r := f.h.Anon().Do("POST", endpoint, map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": map[string]any{"_meta": map[string]any{
			"io.modelcontextprotocol/protocolVersion": "2026-07-28", "io.modelcontextprotocol/clientCapabilities": map[string]any{},
			"io.modelcontextprotocol/clientInfo": map[string]string{"name": "test", "version": "1"},
		}}}, f.token("private-"+strings.ReplaceAll(method, "/", "-")), apptest.Header("Accept", "application/json, text/event-stream"),
			apptest.Header("Mcp-Protocol-Version", "2026-07-28"), apptest.Header("Mcp-Method", method))
		var answer struct{ Result struct{ CacheScope string } }
		r.Decode(&answer)
		if r.Status() != 200 || answer.Result.CacheScope != "private" {
			t.Errorf("%s: %d, cache scope %q", method, r.Status(), answer.Result.CacheScope)
		}
	}
}
