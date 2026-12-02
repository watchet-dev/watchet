package api_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
)

const token = "123456789:ABCDEFGHIJKLMNOPQRSTUVWXYZcanary9876"

type channelView struct {
	ID        string            `json:"id"`
	Name      string            `json:"name"`
	Enabled   bool              `json:"enabled"`
	IsDefault bool              `json:"is_default"`
	Config    map[string]string `json:"config"`
}

func telegramBody(name string, chat any) map[string]any {
	return map[string]any{"name": name, "type": "telegram", "config": map[string]any{"bot_token": token, "chat_id": chat}}
}

func create(t *testing.T, c *apptest.Client, path string, body any) channelView {
	t.Helper()
	res := c.Do(http.MethodPost, path, body)
	if res.Status() != http.StatusCreated {
		t.Fatalf("create channel: %d %s %s", res.Status(), res.Code(), res.Body())
	}
	var v channelView
	res.Decode(&v)
	return v
}

func want(t *testing.T, res *apptest.Response, status int, code string) {
	t.Helper()
	if res.Status() != status || code != "" && res.Code() != code {
		t.Fatalf("got %d %s, want %d %s: %s", res.Status(), res.Code(), status, code, res.Body())
	}
}

func TestS1_API_1_S1_API_10_ChannelMaskingAndAudit(t *testing.T) {
	t.Parallel()
	h := apptest.New(t, apptest.WithAdmin())
	s := h.Seed()
	path := "/api/watchet/w/" + s.W.Slug + "/channels"
	ch := create(t, s.Dev, path, telegramBody("Ops", -1001234567890))
	if ch.Config["bot_token"] != "••••9876" || ch.Config["chat_id"] != "-1001234567890" || !ch.Enabled || !ch.IsDefault {
		t.Fatalf("developer view = %+v", ch)
	}
	res := s.Obs.Do(http.MethodGet, path+"/"+ch.ID, nil)
	want(t, res, http.StatusOK, "")
	var obs channelView
	res.Decode(&obs)
	if obs.Config["chat_id"] != "••••7890" || obs.Config["bot_token"] != "••••9876" {
		t.Fatalf("observer view = %+v", obs.Config)
	}
	list := s.Obs.Do(http.MethodGet, path, nil)
	want(t, list, http.StatusOK, "")
	if list.Contains(token) || list.Contains("1001234567890") {
		t.Fatal("observer list leaks a secret")
	}
	want(t, s.Dev.Do(http.MethodPatch, path+"/"+ch.ID, map[string]any{"name": "Ops 2", "config": map[string]any{"chat_id": "@watchet_ops"}}), http.StatusOK, "")
	want(t, s.Dev.Do(http.MethodPost, path, map[string]any{"name": "Bad", "type": "ntfy", "config": map[string]any{}}), http.StatusBadRequest, "validation")
	want(t, s.Dev.Do(http.MethodDelete, path+"/"+ch.ID, nil), http.StatusNoContent, "")
	audit := h.Read(t, `SELECT action, meta FROM audit_log WHERE action LIKE 'channel.%' ORDER BY id`)
	var actions []string
	for _, row := range audit {
		actions = append(actions, row["action"].(string))
		if strings.Contains(row["meta"].(string), "canary") || strings.Contains(row["meta"].(string), "watchet_ops") {
			t.Fatalf("audit meta holds a config value: %s", row["meta"])
		}
	}
	if strings.Join(actions, ",") != "channel.create,channel.update,channel.delete" {
		t.Fatalf("audit actions = %v", actions)
	}
	if !strings.Contains(audit[1]["meta"].(string), `"fields":["config","name"]`) {
		t.Fatalf("update meta = %s", audit[1]["meta"])
	}
	if strings.Contains(h.Logs(), "canary") {
		t.Fatal("a log line holds the bot token")
	}
}

func TestS1_API_2_S1_API_3_ChannelWrites(t *testing.T) {
	t.Parallel()
	h := apptest.New(t, apptest.WithAdmin())
	s := h.Seed()
	path := "/api/watchet/w/" + s.W.Slug + "/channels"
	bad := telegramBody("Bad", "not a chat")
	want(t, s.Dev.Do(http.MethodPost, path, bad), http.StatusBadRequest, "validation")
	off := false
	body := telegramBody("Quiet", 42)
	body["enabled"], body["is_default"] = off, off
	ch := create(t, s.Dev, path, body)
	if ch.Enabled || ch.IsDefault {
		t.Fatalf("explicit flags ignored: %+v", ch)
	}
	item := path + "/" + ch.ID
	want(t, s.Dev.Do(http.MethodPatch, item, map[string]any{"type": "telegram"}), http.StatusBadRequest, "bad_request")
	want(t, s.Dev.Do(http.MethodPatch, item, map[string]any{"config": map[string]any{"bot_token": "••••9876"}}), http.StatusBadRequest, "validation")
	want(t, s.Dev.Do(http.MethodPatch, item, map[string]any{"config": map[string]any{"chat_id": "bad chat"}}), http.StatusBadRequest, "validation")
	res := s.Dev.Do(http.MethodPatch, item, map[string]any{"enabled": true, "config": map[string]any{"chat_id": 7}})
	want(t, res, http.StatusOK, "")
	var patched channelView
	res.Decode(&patched)
	if !patched.Enabled || patched.Config["chat_id"] != "7" || patched.Config["bot_token"] != "••••9876" {
		t.Fatalf("merged config lost the stored token: %+v", patched)
	}
	if rows := h.Read(t, `SELECT count(*) AS n FROM audit_log WHERE action = 'channel.update'`); rows[0]["n"] != int64(1) {
		t.Fatalf("failed PATCHes wrote audit rows: %v", rows)
	}
}

func TestS1_API_9_ChannelScopes(t *testing.T) {
	t.Parallel()
	h := apptest.New(t, apptest.WithAdmin())
	s := h.Seed()
	w := "/api/watchet/w/" + s.W.Slug + "/channels"
	w2 := "/api/watchet/w/" + s.W2.Slug + "/channels"
	hub := "/api/watchet/hub/channels"
	mine := create(t, s.Dev, w, telegramBody("W", 1))
	theirs := create(t, s.Other, w2, telegramBody("W2", 2))
	hubs := create(t, s.Adm, hub, telegramBody("Hub", 3))
	for _, probe := range []struct {
		client *apptest.Client
		path   string
	}{
		{s.Dev, w + "/" + theirs.ID}, {s.Dev, w + "/" + hubs.ID}, {s.Other, w2 + "/" + mine.ID}, {s.Adm, hub + "/" + mine.ID},
	} {
		for _, method := range []string{http.MethodGet, http.MethodPatch, http.MethodDelete} {
			var body any
			if method == http.MethodPatch {
				body = map[string]string{"name": "x"}
			}
			want(t, probe.client.Do(method, probe.path, body), http.StatusNotFound, "not_found")
		}
		want(t, probe.client.Do(http.MethodPost, probe.path+"/test", nil), http.StatusNotFound, "not_found")
	}
	var page struct{ Items []channelView }
	s.Adm.Do(http.MethodGet, hub, nil).Decode(&page)
	if len(page.Items) != 1 || page.Items[0].ID != hubs.ID {
		t.Fatalf("hub list = %+v", page.Items)
	}
}

func TestS1_API_7_DeliveryHistory(t *testing.T) {
	t.Parallel()
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithTestSource())
	s := h.Seed()
	base := "/api/watchet/w/" + s.W.Slug
	ch := create(t, s.Dev, base+"/channels", telegramBody("Ops", 1))
	open := map[string]any{"source_id": "src", "name": "Source", "kind": "test_down", "severity": "warning", "reason": "down"}
	want(t, s.Dev.Do(http.MethodPost, base+"/t-alert/open", open), http.StatusOK, "")
	res := s.Obs.Do(http.MethodGet, base+"/notifications?event=opened&channel="+ch.ID+"&ok=false", nil)
	want(t, res, http.StatusOK, "")
	if res.Contains(`"body"`) {
		t.Fatal("delivery list returns the message body")
	}
	var page struct {
		Items []struct {
			ID, Event, State string
			OK               bool
			IncidentID       *string `json:"incident_id"`
		}
	}
	if err := json.Unmarshal(res.Body(), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Items[0].Event != "opened" || page.Items[0].OK || page.Items[0].IncidentID == nil {
		t.Fatalf("deliveries = %+v", page.Items)
	}
	for _, q := range []string{"?ok=yes", "?event=nope", "?event=opened&event=resolved", "?channel="} {
		want(t, s.Obs.Do(http.MethodGet, base+"/notifications"+q, nil), http.StatusBadRequest, "bad_request")
	}
	var empty struct{ Items []any }
	s.Obs.Do(http.MethodGet, base+"/notifications?ok=true", nil).Decode(&empty)
	if len(empty.Items) != 0 {
		t.Fatalf("ok=true matched unsent rows: %v", empty.Items)
	}
	var hub struct{ Items []any }
	s.Adm.Do(http.MethodGet, "/api/watchet/hub/notifications", nil).Decode(&hub)
	if len(hub.Items) != 0 {
		t.Fatalf("hub history shows workspace rows: %v", hub.Items)
	}
}
