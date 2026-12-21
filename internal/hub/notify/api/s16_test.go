package api_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
)

const (
	slackHook   = "https://hooks.slack.com/services/T000/B000/slack-url-secret"
	discordHook = "https://discord.com/api/webhooks/1234567890/discord-url-secret"
	pushToken   = "azGDORePK8gMaC0QOYAMyEEuzJnyUi"
	pushUser    = "uQiRzpo4DXghDmr9QzzfQu27cmVRsG"
)

// TestS16_CH_1_S16_CH_2_ChatAndPushConfigs creates, reads and patches the Stage 16 types through the API: the
// webhook URL never comes back, only its host; Pushover's keys are masked; a PATCH without them keeps them.
func TestS16_CH_1_S16_CH_2_ChatAndPushConfigs(t *testing.T) {
	t.Parallel()
	h := apptest.New(t, apptest.WithAdmin())
	s := h.Seed()
	path := "/api/watchet/w/" + s.W.Slug + "/channels"
	slack := createTyped(t, s.Dev, path, map[string]any{"name": "Ops", "type": "slack", "config": map[string]any{"url": slackHook}})
	if len(slack.Config) != 1 || slack.Config["host"] != "hooks.slack.com" {
		t.Fatalf("slack = %v", slack.Config)
	}
	discord := createTyped(t, s.Dev, path, map[string]any{"name": "Dev", "type": "discord", "config": map[string]any{"url": discordHook}})
	chat := createTyped(t, s.Dev, path, map[string]any{"name": "Chat", "type": "googlechat", "config": map[string]any{
		"url": "https://chat.googleapis.com/v1/spaces/AAAA/messages?key=chat-key&token=chat-url-secret",
	}})
	push := createTyped(t, s.Dev, path, map[string]any{"name": "Phone", "type": "pushover", "config": map[string]any{
		"token": pushToken, "user": pushUser, "emergency": true, "retry_s": 120, "expire_s": 1800,
	}})
	if push.Config["token"] != "••••nyUi" || push.Config["user"] != "••••VRsG" || push.Config["emergency"] != true ||
		push.Config["retry_s"] != float64(120) || push.Config["expire_s"] != float64(1800) {
		t.Fatalf("pushover = %v", push.Config)
	}
	secretsOf := []string{"slack-url-secret", "discord-url-secret", "chat-url-secret", "chat-key", pushToken, pushUser}
	for _, c := range []*apptest.Client{s.Dev, s.Obs} {
		for _, res := range []*apptest.Response{c.Do(http.MethodGet, path, nil), c.Do(http.MethodGet, path+"/"+discord.ID, nil)} {
			want(t, res, http.StatusOK, "")
			for _, secret := range secretsOf {
				if res.Contains(secret) {
					t.Fatalf("an answer shows %s: %s", secret, res.Body())
				}
			}
			if c == s.Obs && res.Contains("discord.com") {
				t.Fatalf("an observer sees the host: %s", res.Body())
			}
		}
	}
	// A PATCH without the URL or the keys keeps them; a new URL replaces the old one.
	want(t, s.Dev.Do(http.MethodPatch, path+"/"+slack.ID, map[string]any{"name": "Ops room"}), http.StatusOK, "")
	res := s.Dev.Do(http.MethodPatch, path+"/"+slack.ID, map[string]any{"config": map[string]any{"url": "https://mm.example.test/hooks/abc"}})
	want(t, res, http.StatusOK, "")
	var moved typedView
	res.Decode(&moved)
	if moved.Config["host"] != "mm.example.test" {
		t.Fatalf("moved = %v", moved.Config)
	}
	res = s.Dev.Do(http.MethodPatch, path+"/"+push.ID, map[string]any{"config": map[string]any{"emergency": false}})
	want(t, res, http.StatusOK, "")
	var calm typedView
	res.Decode(&calm)
	if calm.Config["token"] != "••••nyUi" || calm.Config["emergency"] != false || calm.Config["retry_s"] != float64(120) {
		t.Fatalf("patched pushover = %v", calm.Config)
	}
	for _, tc := range []struct {
		method, path string
		body         map[string]any
		field, code  string
	}{
		{http.MethodPost, path, map[string]any{"name": "D", "type": "discord", "config": map[string]any{"url": slackHook}}, "config.url", "discord_url"},
		{http.MethodPost, path, map[string]any{"name": "G", "type": "googlechat", "config": map[string]any{"url": slackHook}}, "config.url", "googlechat_url"},
		{http.MethodPost, path, map[string]any{"name": "S", "type": "slack", "config": map[string]any{}}, "config.url", "required"},
		{http.MethodPatch, path + "/" + push.ID, map[string]any{"config": map[string]any{"retry_s": 3600, "expire_s": 900}}, "config.retry_s", "above_expire"},
		{http.MethodPatch, path + "/" + chat.ID, map[string]any{"config": map[string]any{"room": "x"}}, "config", "invalid"},
	} {
		res := s.Dev.Do(tc.method, tc.path, tc.body)
		want(t, res, http.StatusBadRequest, "validation")
		if !res.Contains(`"`+tc.field+`"`) || !res.Contains(`"code":"`+tc.code+`"`) {
			t.Errorf("%v: %s", tc.body, res.Body())
		}
	}
	for _, row := range h.Read(t, `SELECT meta FROM audit_log`) {
		for _, secret := range secretsOf {
			if meta, _ := row["meta"].(string); strings.Contains(meta, secret) {
				t.Fatal("the audit holds a secret")
			}
		}
	}
	hub := createTyped(t, s.Adm, "/api/watchet/hub/channels", map[string]any{"name": "Hub", "type": "slack", "config": map[string]any{"url": slackHook}})
	if hub.Config["host"] != "hooks.slack.com" {
		t.Fatalf("hub channel = %v", hub.Config)
	}
}

// TestS16_CH_3_LoopbackRefused checks that a Slack channel sends through the egress guard of its scope: a
// workspace channel and a hub channel both refuse the hub's loopback address.
func TestS16_CH_3_LoopbackRefused(t *testing.T) {
	t.Parallel()
	h := apptest.New(t, apptest.WithAdmin())
	s := h.Seed()
	for _, c := range []struct {
		client *apptest.Client
		path   string
	}{{s.Dev, "/api/watchet/w/" + s.W.Slug + "/channels"}, {s.Adm, "/api/watchet/hub/channels"}} {
		slack := createTyped(t, c.client, c.path, map[string]any{
			"name": "Local", "type": "slack", "config": map[string]any{"url": h.URL() + "/hook"},
		})
		res := c.client.Do(http.MethodPost, c.path+"/"+slack.ID+"/test", nil)
		want(t, res, http.StatusOK, "")
		var r struct {
			OK    bool   `json:"ok"`
			Error string `json:"error"`
		}
		res.Decode(&r)
		if r.OK || !strings.Contains(r.Error, "address not allowed") || strings.Contains(r.Error, "/hook") {
			t.Fatalf("%s: %+v", c.path, r)
		}
	}
}
