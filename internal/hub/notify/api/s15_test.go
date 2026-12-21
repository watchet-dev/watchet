package api_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
)

type typedView struct {
	ID     string         `json:"id"`
	Type   string         `json:"type"`
	Config map[string]any `json:"config"`
}

func createTyped(t *testing.T, c *apptest.Client, path string, body map[string]any) typedView {
	t.Helper()
	res := c.Do(http.MethodPost, path, body)
	want(t, res, http.StatusCreated, "")
	var v typedView
	res.Decode(&v)
	return v
}

func TestS15_CH_1_TypedConfigs(t *testing.T) {
	t.Parallel()
	h := apptest.New(t, apptest.WithAdmin())
	s := h.Seed()
	path := "/api/watchet/w/" + s.W.Slug + "/channels"
	ntfy := createTyped(t, s.Dev, path, map[string]any{"name": "Phone", "type": "ntfy", "config": map[string]any{"topic": "ops-alerts"}})
	if ntfy.Config["url"] != "https://ntfy.sh" || ntfy.Config["topic"] != "ops-alerts" {
		t.Fatalf("ntfy = %v", ntfy.Config)
	}
	for _, tc := range []struct {
		body  map[string]any
		field string
	}{
		{map[string]any{"name": "W", "type": "webhook", "config": map[string]any{"url": "ftp://x.example"}}, "config.url"},
		{map[string]any{"name": "N", "type": "ntfy", "config": map[string]any{"topic": "a b"}}, "config.topic"},
		{map[string]any{"name": "N", "type": "ntfy", "config": map[string]any{"topic": "a", "extra": 1}}, "config"},
		{map[string]any{"name": "S", "type": "slack", "config": map[string]any{}}, "type"},
	} {
		res := s.Dev.Do(http.MethodPost, path, tc.body)
		want(t, res, http.StatusBadRequest, "validation")
		if !res.Contains(`"` + tc.field + `"`) {
			t.Errorf("%v: %s", tc.body, res.Body())
		}
	}
	// PATCH merges the sent fields and checks the result.
	res := s.Dev.Do(http.MethodPatch, path+"/"+ntfy.ID, map[string]any{"config": map[string]any{"url": "https://ntfy.example.com", "token": "tk_0123456789abcdef"}})
	want(t, res, http.StatusOK, "")
	var patched typedView
	res.Decode(&patched)
	if patched.Config["url"] != "https://ntfy.example.com" || patched.Config["topic"] != "ops-alerts" || patched.Config["token"] != "••••cdef" {
		t.Fatalf("patched = %v", patched.Config)
	}
	want(t, s.Dev.Do(http.MethodPatch, path+"/"+ntfy.ID, map[string]any{"config": map[string]any{"topic": ""}}), http.StatusBadRequest, "validation")
	want(t, s.Dev.Do(http.MethodPatch, path+"/"+ntfy.ID, map[string]any{"config": map[string]any{"token": "••••cdef"}}), http.StatusBadRequest, "validation")
	want(t, s.Dev.Do(http.MethodPatch, path+"/"+ntfy.ID, map[string]any{"new_secret": true}), http.StatusBadRequest, "validation")
	audit := h.Read(t, `SELECT meta FROM audit_log WHERE action IN ('channel.create', 'channel.update') ORDER BY id`)
	if len(audit) != 2 || !strings.Contains(audit[0]["meta"].(string), `"type":"ntfy"`) || !strings.Contains(audit[1]["meta"].(string), `"fields":["config"]`) {
		t.Fatalf("audit = %v", audit)
	}
	// An empty token removes the stored one.
	res = s.Dev.Do(http.MethodPatch, path+"/"+ntfy.ID, map[string]any{"config": map[string]any{"token": ""}})
	want(t, res, http.StatusOK, "")
	var cleared typedView
	res.Decode(&cleared)
	if _, ok := cleared.Config["token"]; ok || cleared.Config["topic"] != "ops-alerts" {
		t.Fatalf("cleared = %v", cleared.Config)
	}
}

func TestS15_CH_2_S15_WH_2_MaskingAndSecret(t *testing.T) {
	t.Parallel()
	h := apptest.New(t, apptest.WithAdmin())
	s := h.Seed()
	path := "/api/watchet/w/" + s.W.Slug + "/channels"
	hook := createTyped(t, s.Dev, path, map[string]any{"name": "Hook", "type": "webhook", "config": map[string]any{
		"url": "https://hooks.example.com/in?key=query-secret", "headers": map[string]string{"Authorization": "Bearer header-secret-value"},
	}})
	secret, _ := hook.Config["secret"].(string)
	if len(secret) != 43 || hook.Config["method"] != "POST" {
		t.Fatalf("created = %v", hook.Config)
	}
	want(t, s.Dev.Do(http.MethodPost, path, map[string]any{
		"name": "Mine", "type": "webhook",
		"config": map[string]any{"url": "https://hooks.example.com/in", "secret": "my-own"},
	}), http.StatusBadRequest, "validation")
	for _, c := range []*apptest.Client{s.Dev, s.Obs} {
		res := c.Do(http.MethodGet, path+"/"+hook.ID, nil)
		want(t, res, http.StatusOK, "")
		if res.Contains(secret) || res.Contains("header-secret-value") {
			t.Fatalf("a GET shows a secret: %s", res.Body())
		}
		if (c == s.Obs) == res.Contains("query-secret") {
			t.Fatalf("URL masking for observer=%v: %s", c == s.Obs, res.Body())
		}
	}
	list := s.Dev.Do(http.MethodGet, path, nil)
	if list.Contains(secret) || list.Contains("header-secret-value") {
		t.Fatalf("the list shows a secret: %s", list.Body())
	}
	// A masked header sent back keeps its value; a new secret is shown once.
	res := s.Dev.Do(http.MethodPatch, path+"/"+hook.ID, map[string]any{
		"new_secret": true, "config": map[string]any{"headers": map[string]string{"Authorization": "••••alue", "X-Team": "ops"}},
	})
	want(t, res, http.StatusOK, "")
	var rotated typedView
	res.Decode(&rotated)
	next, _ := rotated.Config["secret"].(string)
	if len(next) != 43 || next == secret {
		t.Fatalf("rotated = %v", rotated.Config)
	}
	headers, _ := rotated.Config["headers"].(map[string]any)
	if headers["Authorization"] != "••••alue" || headers["X-Team"] != "••••" {
		t.Fatalf("headers = %v", headers)
	}
	if again := s.Dev.Do(http.MethodGet, path+"/"+hook.ID, nil); again.Contains(next) {
		t.Fatal("the new secret is shown again")
	}
	audit := h.Read(t, `SELECT meta FROM audit_log WHERE action = 'channel.update'`)
	if len(audit) != 1 || !strings.Contains(audit[0]["meta"].(string), `"fields":["config","secret"]`) {
		t.Fatalf("audit = %v", audit)
	}
	for _, row := range h.Read(t, `SELECT meta FROM audit_log`) {
		if meta, _ := row["meta"].(string); strings.Contains(meta, next) || strings.Contains(meta, "header-secret-value") {
			t.Fatal("the audit holds a secret")
		}
	}
	// The hub's own channels take the same types.
	hub := createTyped(t, s.Adm, "/api/watchet/hub/channels", map[string]any{
		"name": "Hub hook", "type": "webhook",
		"config": map[string]any{"url": "https://hooks.example.com/hub", "method": "PUT"},
	})
	if hub.Config["method"] != "PUT" || len(hub.Config["secret"].(string)) != 43 {
		t.Fatalf("hub channel = %v", hub.Config)
	}
}

// TestS15_CH_3_LoopbackRefused checks through the API that a workspace webhook cannot reach loopback, and nor can a
// hub channel, whose policy allows private networks only.
func TestS15_CH_3_LoopbackRefused(t *testing.T) {
	t.Parallel()
	h := apptest.New(t, apptest.WithAdmin())
	s := h.Seed()
	for _, c := range []struct {
		client *apptest.Client
		path   string
	}{{s.Dev, "/api/watchet/w/" + s.W.Slug + "/channels"}, {s.Adm, "/api/watchet/hub/channels"}} {
		hook := createTyped(t, c.client, c.path, map[string]any{
			"name": "Local", "type": "webhook",
			"config": map[string]any{"url": h.URL() + "/hook"},
		})
		res := c.client.Do(http.MethodPost, c.path+"/"+hook.ID+"/test", nil)
		want(t, res, http.StatusOK, "")
		var r struct {
			OK    bool   `json:"ok"`
			Error string `json:"error"`
		}
		res.Decode(&r)
		if r.OK || !strings.Contains(r.Error, "address not allowed") {
			t.Fatalf("%s: %+v", c.path, r)
		}
	}
}
