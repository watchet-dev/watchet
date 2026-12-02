package api_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
)

func want(t *testing.T, res *apptest.Response, status int, code string) {
	t.Helper()
	if res.Status() != status || code != "" && res.Code() != code {
		t.Fatalf("got %d %s, want %d %s: %s", res.Status(), res.Code(), status, code, res.Body())
	}
}

type ruleView struct {
	ID         string   `json:"id"`
	Kind       string   `json:"kind"`
	RepeatS    int      `json:"repeat_s"`
	Enabled    bool     `json:"enabled"`
	Global     bool     `json:"global"`
	Mandatory  bool     `json:"mandatory"`
	ChannelIDs []string `json:"channel_ids"`
}

func channel(t *testing.T, c *apptest.Client, base string) string {
	t.Helper()
	res := c.Do(http.MethodPost, base+"/channels", map[string]any{"name": "C", "type": "telegram", "config": map[string]any{
		"bot_token": "123456789:ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefgh", "chat_id": 1,
	}})
	want(t, res, http.StatusCreated, "")
	var v struct{ ID string }
	res.Decode(&v)
	return v.ID
}

func rule(kind, target string, channels ...string) map[string]any {
	if channels == nil {
		channels = []string{}
	}
	return map[string]any{"name": "Override", "kind": kind, "target_type": "test", "target_id": target, "channel_ids": channels}
}

func TestS1_API_4_S1_API_5_RuleContract(t *testing.T) {
	t.Parallel()
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithTestSource())
	s := h.Seed()
	base := "/api/watchet/w/" + s.W.Slug
	ch := channel(t, s.Dev, base)
	res := s.Dev.Do(http.MethodPost, base+"/alert-rules", rule("test_down", "src", ch))
	want(t, res, http.StatusCreated, "")
	var r ruleView
	res.Decode(&r)
	if r.Global || r.Mandatory || !r.Enabled || len(r.ChannelIDs) != 1 || r.ChannelIDs[0] != ch {
		t.Fatalf("created rule = %+v", r)
	}
	want(t, s.Dev.Do(http.MethodPost, base+"/alert-rules", rule("test_down", "src")), http.StatusConflict, "rule_exists")
	want(t, s.Dev.Do(http.MethodPost, base+"/alert-rules", rule("hub_health", "src")), http.StatusBadRequest, "validation")
	want(t, s.Dev.Do(http.MethodPost, base+"/alert-rules", rule("test_down", "")), http.StatusBadRequest, "validation")
	want(t, s.Dev.Do(http.MethodPost, base+"/alert-rules", rule("test_point", "src", "missing")), http.StatusNotFound, "not_found")
	item := base + "/alert-rules/" + r.ID
	res = s.Dev.Do(http.MethodPatch, item, map[string]any{"repeat_s": 300, "enabled": false, "channel_ids": []string{}})
	want(t, res, http.StatusOK, "")
	res.Decode(&r)
	if r.RepeatS != 300 || r.Enabled || len(r.ChannelIDs) != 0 {
		t.Fatalf("patched rule = %+v", r)
	}
	want(t, s.Dev.Do(http.MethodPatch, item, map[string]any{"repeat_s": 10}), http.StatusBadRequest, "validation")
	want(t, s.Dev.Do(http.MethodPatch, item, map[string]any{"kind": "test_point"}), http.StatusBadRequest, "bad_request")
	meta := h.Read(t, `SELECT meta FROM audit_log WHERE action = 'rule.update'`)
	if len(meta) != 1 || !strings.Contains(meta[0]["meta"].(string), `"enabled":{"from":true,"to":false}`) ||
		!strings.Contains(meta[0]["meta"].(string), `"fields":["channel_ids","enabled","repeat_s"]`) {
		t.Fatalf("update audit = %v", meta)
	}

	res = s.Dev.Do(http.MethodPost, base+"/alert-rules", rule("test_notice", "src"))
	want(t, res, http.StatusCreated, "")
	var notice ruleView
	res.Decode(&notice)
	if !notice.Mandatory {
		t.Fatalf("mandatory flag missing: %+v", notice)
	}
	want(t, s.Dev.Do(http.MethodPatch, base+"/alert-rules/"+notice.ID, map[string]bool{"enabled": false}), http.StatusConflict, "rule_mandatory")

	h.Exec(t, `INSERT INTO alert_rules (id, workspace_id, name, kind, target_type, created, updated)
		VALUES ('global', ?, 'test_down', 'test_down', 'test', 0, 0)`, s.W.ID)
	want(t, s.Dev.Do(http.MethodDelete, base+"/alert-rules/global", nil), http.StatusConflict, "rule_global")
	want(t, s.Dev.Do(http.MethodDelete, item, nil), http.StatusNoContent, "")
	want(t, s.Dev.Do(http.MethodGet, item, nil), http.StatusNotFound, "not_found")
	if n := h.Read(t, `SELECT count(*) AS n FROM audit_log WHERE action IN ('rule.create', 'rule.delete')`)[0]["n"]; n != int64(3) {
		t.Fatalf("rule audit rows = %v", n)
	}
}

func TestS1_API_6_IncidentsAndAck(t *testing.T) {
	t.Parallel()
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithTestSource())
	s := h.Seed()
	base := "/api/watchet/w/" + s.W.Slug
	for _, src := range []string{"a", "b"} {
		body := map[string]any{"source_id": src, "name": src, "kind": "test_down", "severity": "warning", "reason": "down"}
		want(t, s.Dev.Do(http.MethodPost, base+"/t-alert/open", body), http.StatusOK, "")
	}
	resolve := map[string]any{"source_id": "a", "name": "a", "kind": "test_down", "severity": "warning"}
	want(t, s.Dev.Do(http.MethodPost, base+"/t-alert/resolve", resolve), http.StatusOK, "")
	var page struct {
		Items []struct{ ID, SourceID, State string } `json:"items"`
	}
	s.Obs.Do(http.MethodGet, base+"/incidents?state=open", nil).Decode(&page)
	if len(page.Items) != 1 {
		t.Fatalf("open incidents = %+v", page.Items)
	}
	open := page.Items[0].ID
	s.Obs.Do(http.MethodGet, base+"/incidents?source_type=test&source_id=a", nil).Decode(&page)
	if len(page.Items) != 1 || page.Items[0].State != "resolved" {
		t.Fatalf("filtered incidents = %+v", page.Items)
	}
	want(t, s.Obs.Do(http.MethodGet, base+"/incidents?state=closed", nil), http.StatusBadRequest, "bad_request")
	for _, filter := range []string{"source_type=nosuch", "kind=nosuch"} {
		want(t, s.Obs.Do(http.MethodGet, base+"/incidents?"+filter, nil), http.StatusBadRequest, "bad_request")
	}
	if res := s.Obs.Do(http.MethodGet, base+"/incidents?source_type=test&kind=test_down", nil); res.Status() != http.StatusOK {
		t.Fatalf("known filters: %d %s", res.Status(), res.Body())
	}
	want(t, s.Obs.Do(http.MethodPost, base+"/incidents/"+open+"/ack", nil), http.StatusForbidden, "")
	for range 2 {
		want(t, s.Dev.Do(http.MethodPost, base+"/incidents/"+open+"/ack", nil), http.StatusOK, "")
	}
	if n := h.Read(t, `SELECT count(*) AS n FROM audit_log WHERE action = 'incident.ack'`)[0]["n"]; n != int64(1) {
		t.Fatalf("ack audit rows = %v", n)
	}
	want(t, s.Adm.Do(http.MethodGet, "/api/watchet/hub/incidents/"+open, nil), http.StatusNotFound, "not_found")
	want(t, s.Other.Do(http.MethodPost, "/api/watchet/w/"+s.W2.Slug+"/incidents/"+open+"/ack", nil), http.StatusNotFound, "not_found")
}

func TestS1_MAT_2_RoutingIsolation(t *testing.T) {
	t.Parallel()
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithTestSource())
	s := h.Seed()
	base := "/api/watchet/w/" + s.W.Slug
	mine := channel(t, s.Dev, base)
	theirs := channel(t, s.Other, "/api/watchet/w/"+s.W2.Slug)
	hub := channel(t, s.Adm, "/api/watchet/hub")
	body := map[string]any{"source_id": "src", "name": "src", "kind": "test_down", "severity": "warning", "reason": "down"}
	want(t, s.Dev.Do(http.MethodPost, base+"/t-alert/open", body), http.StatusOK, "")
	rows := h.Read(t, `SELECT channel_id FROM notifications_log WHERE event = 'opened'`)
	if len(rows) != 1 || rows[0]["channel_id"] != mine {
		t.Fatalf("workspace incident queued for %v, want only %s (not %s or %s)", rows, mine, theirs, hub)
	}
	want(t, s.Dev.Do(http.MethodPost, base+"/alert-rules", rule("test_down", "src", theirs)), http.StatusNotFound, "not_found")
	want(t, s.Dev.Do(http.MethodPost, base+"/alert-rules", rule("test_down", "src", hub)), http.StatusNotFound, "not_found")
	res := s.Adm.Do(http.MethodPost, "/api/watchet/hub/alert-rules", map[string]any{
		"name": "Hub", "kind": "hub_health", "target_type": "hub", "target_id": "hub", "channel_ids": []string{mine},
	})
	want(t, res, http.StatusNotFound, "not_found")
}
