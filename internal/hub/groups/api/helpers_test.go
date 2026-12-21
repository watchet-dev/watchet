package api_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
)

type item struct {
	ID           string  `json:"id"`
	Name         string  `json:"name"`
	GroupID      *string `json:"group_id"`
	Paused       bool    `json:"paused"`
	Enabled      bool    `json:"enabled"`
	AutoCreated  bool    `json:"auto_created"`
	MutedUntilMS *int64  `json:"muted_until_ms"`
	Status       string  `json:"status"`
	SSLTargetID  *string `json:"ssl_target_id"`
	Server       *item   `json:"server"`
}

type group struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Counts struct {
		Sites      int `json:"sites"`
		SSL        int `json:"ssl"`
		Servers    int `json:"servers"`
		Heartbeats int `json:"heartbeats"`
	} `json:"counts"`
}

type result struct {
	ID    string `json:"id"`
	OK    bool   `json:"ok"`
	Error *struct {
		Code string `json:"code"`
	} `json:"error"`
}

type scenario struct {
	t    *testing.T
	h    *apptest.Hub
	f    apptest.Seed
	base string
}

func newScenario(t *testing.T) scenario {
	t.Helper()
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithFakeNet(true))
	t.Cleanup(func() {
		if t.Failed() {
			t.Log(h.Logs())
		}
	})
	f := h.Seed()
	h.Exec(t, "UPDATE workspaces SET allow_private_targets=1 WHERE id=?", f.W.ID)
	return scenario{t, h, f, "/api/watchet/w/" + f.W.Slug}
}

func want(t *testing.T, r *apptest.Response, status int, code string) {
	t.Helper()
	if r.Status() != status || r.Code() != code {
		t.Fatalf("HTTP %d %s, want %d %s: %s", r.Status(), r.Code(), status, code, r.Body())
	}
}

// fieldCode returns the code of a validation error's field.
func fieldCode(t *testing.T, r *apptest.Response, field string) string {
	t.Helper()
	var body struct {
		Fields map[string]struct{ Code string } `json:"fields"`
	}
	if err := json.Unmarshal(r.Body(), &body); err != nil {
		t.Fatal(err)
	}
	return body.Fields[field].Code
}

func (s scenario) do(c *apptest.Client, method, path string, body any, status int, code string) *apptest.Response {
	s.t.Helper()
	r := c.Do(method, s.base+path, body)
	want(s.t, r, status, code)
	return r
}

// limit leaves the developer only the given permission keys.
func (s scenario) limit(keys ...string) {
	s.t.Helper()
	raw, err := json.Marshal(append([]string{}, keys...))
	if err != nil {
		s.t.Fatal(err)
	}
	s.h.Exec(s.t, `UPDATE workspace_members SET permissions=? WHERE user_id=(SELECT id FROM users WHERE email='dev@test.local')`, string(raw))
}

func (s scenario) group(name string) string {
	s.t.Helper()
	var g group
	s.do(s.f.Dev, http.MethodPost, "/groups", map[string]string{"name": name}, 201, "").Decode(&g)
	return g.ID
}

func (s scenario) groups() []group {
	s.t.Helper()
	var out struct{ Items []group }
	s.do(s.f.Obs, http.MethodGet, "/groups", nil, 200, "").Decode(&out)
	return out.Items
}

func withGroup(body map[string]any, groupID string) map[string]any {
	if groupID != "" {
		body["group_id"] = groupID
	}
	return body
}

func (s scenario) site(url, groupID string) item {
	s.t.Helper()
	var v item
	s.do(s.f.Dev, http.MethodPost, "/sites", withGroup(map[string]any{"url": url}, groupID), 201, "").Decode(&v)
	return v
}

func (s scenario) target(host, groupID string) item {
	s.t.Helper()
	var v item
	s.do(s.f.Dev, http.MethodPost, "/ssl", withGroup(map[string]any{"host": host}, groupID), 201, "").Decode(&v)
	return v
}

func (s scenario) server(name, groupID string) item {
	s.t.Helper()
	var v item
	s.do(s.f.Dev, http.MethodPost, "/servers", withGroup(map[string]any{"name": name}, groupID), 201, "").Decode(&v)
	return *v.Server
}

func (s scenario) heartbeat(name, groupID string) item {
	s.t.Helper()
	var v item
	s.do(s.f.Dev, http.MethodPost, "/heartbeats", withGroup(map[string]any{"name": name}, groupID), 201, "").Decode(&v)
	return v
}

func (s scenario) get(path string) item {
	s.t.Helper()
	var v item
	s.do(s.f.Obs, http.MethodGet, path, nil, 200, "").Decode(&v)
	return v
}

func (s scenario) bulk(kind string, body map[string]any) []result {
	s.t.Helper()
	var out struct{ Results []result }
	s.do(s.f.Dev, http.MethodPost, "/"+kind+"/bulk", body, 200, "").Decode(&out)
	return out.Results
}

// outcome lists each result as its id's error code, "" for success.
func outcome(results []result) map[string]string {
	out := make(map[string]string, len(results))
	for _, r := range results {
		out[r.ID] = ""
		if r.Error != nil {
			out[r.ID] = r.Error.Code
		}
	}
	return out
}

func (s scenario) inAnHour() int64 { return s.h.Clock().Now().Add(time.Hour).UnixMilli() }

func (s scenario) audits(id string) []string {
	s.t.Helper()
	var actions []string
	for _, row := range s.h.Read(s.t, "SELECT action FROM audit_log WHERE target_id=? ORDER BY id", id) {
		actions = append(actions, row["action"].(string))
	}
	return actions
}

func same(group *string, id string) bool {
	return group == nil && id == "" || group != nil && *group == id
}
