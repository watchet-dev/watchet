package telegram_test

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/notify"
	"github.com/watchet-dev/watchet/internal/hub/notify/telegram"
)

// botAPI is a Bot API stub that records each request and answers with the reply for its method.
type botAPI struct {
	mu       sync.Mutex
	requests map[string][]string
	replies  map[string]string
	status   map[string]int
}

func newBotAPI(t *testing.T) (*botAPI, *telegram.Notifier) {
	t.Helper()
	api := &botAPI{requests: map[string][]string{}, replies: map[string]string{}, status: map[string]int{}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		api.mu.Lock()
		defer api.mu.Unlock()
		api.requests[r.URL.Path] = append(api.requests[r.URL.Path], string(body))
		method := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
		if status := api.status[method]; status != 0 {
			w.WriteHeader(status)
		}
		reply := api.replies[method]
		if reply == "" {
			reply = `{"ok":true,"result":true}`
		}
		_, _ = io.WriteString(w, reply)
	}))
	t.Cleanup(server.Close)
	n, err := telegram.New(server.Client(), server.URL)
	if err != nil {
		t.Fatal(err)
	}
	return api, n
}

func (a *botAPI) reply(method string, status int, body string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.status[method], a.replies[method] = status, body
}

func (a *botAPI) sent(path string) []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.requests[path]
}

func TestS9_MSG_2_OpenLabelInMessageLanguage(t *testing.T) {
	t.Parallel()
	for lang, label := range map[string]string{"": "Open", "en": "Open in Watchet", "ru": "Открыть в Watchet"} {
		text := telegram.Render(notify.Message{Event: "resolved", Title: "T", URL: "https://watchet.test/a", Lang: lang})
		if !strings.HasSuffix(text, "\n["+label+"](https://watchet.test/a)") {
			t.Errorf("lang %q rendered %q", lang, text)
		}
	}
}

func hubConfig(bot int64) json.RawMessage {
	raw, _ := json.Marshal(map[string]any{"hub_bot": true, "bot_id": bot, "chat_id": -100777, "chat_title": "Ops"})
	return raw
}

func TestS9_CH_3_HubBotChannelUsesTheCurrentToken(t *testing.T) {
	t.Parallel()
	api, n := newBotAPI(t)
	current := ""
	n.UseHubBot(func() string { return current })
	m := notify.Message{Event: "test", Title: "Test"}
	if err := n.Send(t.Context(), hubConfig(123), m); err == nil || err.Error() != "telegram: the hub bot is not set up" {
		t.Fatalf("no bot: %v", err)
	}
	current = "456:" + strings.Repeat("b", 35)
	if err := n.Send(t.Context(), hubConfig(123), m); err == nil || err.Error() != "telegram: the hub bot changed, reconnect this chat" {
		t.Fatalf("other bot: %v", err)
	}
	current = token
	if err := n.Send(t.Context(), hubConfig(123), m); err != nil {
		t.Fatal(err)
	}
	sent := api.sent("/bot" + token + "/sendMessage")
	if len(sent) != 1 || !strings.Contains(sent[0], `"chat_id":-100777`) {
		t.Fatalf("requests %v", sent)
	}
	if telegram.ValidateConfig(hubConfig(123)) == nil {
		t.Fatal("a hub bot config must not be accepted from a client")
	}
	if cfg, ok := telegram.ParseHubConfig(hubConfig(123)); !ok || cfg.ChatID != -100777 || cfg.ChatTitle != "Ops" || cfg.BotID != 123 {
		t.Fatalf("parsed %+v %v", cfg, ok)
	}
	if _, ok := telegram.ParseHubConfig(config("1")); ok {
		t.Fatal("an own bot config parsed as a hub bot one")
	}
}

func TestS9_CH_4_BlockedBotIsPermanent(t *testing.T) {
	t.Parallel()
	api, n := newBotAPI(t)
	for status, permanent := range map[int]bool{403: true, 400: false, 500: false} {
		api.reply("sendMessage", status, `{"ok":false,"description":"Forbidden: bot was blocked by the user"}`)
		err := n.Send(t.Context(), config("1"), notify.Message{Title: "T"})
		var p interface{ Permanent() bool }
		if err == nil || errors.As(err, &p) && p.Permanent() != permanent || !errors.As(err, &p) && permanent {
			t.Errorf("HTTP %d: %v", status, err)
		}
	}
}

func TestS9_BOT_1_GetMe(t *testing.T) {
	t.Parallel()
	api, n := newBotAPI(t)
	api.reply("getMe", 200, `{"ok":true,"result":{"id":123,"is_bot":true,"username":"watchet_test_bot"}}`)
	bot, err := n.GetMe(t.Context(), token)
	if err != nil || bot.ID != 123 || bot.Username != "watchet_test_bot" {
		t.Fatalf("getMe = %+v, %v", bot, err)
	}
	api.reply("getMe", 401, `{"ok":false,"description":"Unauthorized"}`)
	if _, err := n.GetMe(t.Context(), token); telegram.Status(err) != 401 || strings.Contains(err.Error(), token) {
		t.Fatalf("rejected token: %v", err)
	}
	if telegram.BotID(token) != 123 || telegram.BotID("bad") != 0 {
		t.Fatal("bot id from token")
	}
}

func TestS9_BOT_3_GetUpdatesAndReply(t *testing.T) {
	t.Parallel()
	api, n := newBotAPI(t)
	api.reply("getUpdates", 200, `{"ok":true,"result":[{"update_id":7,"message":{"text":"/start abc","chat":{"id":42,"type":"private","first_name":"Ann"},
		"from":{"id":42,"first_name":"Ann","language_code":"ru"}}},{"update_id":8,"message":{"chat":{"id":-5,"type":"group","title":"Ops"},"migrate_to_chat_id":-1005}}]}`)
	updates, err := n.GetUpdates(t.Context(), token, 7, 20, 50*time.Second)
	if err != nil || len(updates) != 2 {
		t.Fatalf("updates %+v, %v", updates, err)
	}
	first, second := updates[0], updates[1]
	if first.ID != 7 || first.Message.Text != "/start abc" || first.Message.Chat.ID != 42 || first.Message.From.LanguageCode != "ru" ||
		second.Message.Chat.Title != "Ops" || second.Message.MigrateToChatID != -1005 {
		t.Fatalf("decoded %+v %+v", first.Message, second.Message)
	}
	var poll map[string]any
	sent := api.sent("/bot" + token + "/getUpdates")
	if len(sent) != 1 || json.Unmarshal([]byte(sent[0]), &poll) != nil || poll["offset"] != float64(7) || poll["timeout"] != float64(50) ||
		len(poll["allowed_updates"].([]any)) != 1 {
		t.Fatalf("getUpdates request %v", sent)
	}
	if err := n.SendText(t.Context(), token, 42, "Готово *"); err != nil {
		t.Fatal(err)
	}
	reply := api.sent("/bot" + token + "/sendMessage")
	if len(reply) != 1 || reply[0] != `{"chat_id":42,"text":"Готово *"}` {
		t.Fatalf("reply %v", reply)
	}
	api.reply("getUpdates", 409, `{"ok":false,"description":"Conflict: terminated by other getUpdates request"}`)
	if _, err := n.GetUpdates(t.Context(), token, 9, 20, time.Second); telegram.Status(err) != 409 {
		t.Fatalf("conflict: %v", err)
	}
}

func TestS9_BOT_3_UnreadableUpdateKeepsItsID(t *testing.T) {
	t.Parallel()
	api, n := newBotAPI(t)
	api.reply("getUpdates", 200, `{"ok":true,"result":[{"update_id":7,"message":"garbage"},
		{"update_id":8,"message":{"text":"hi","chat":{"id":1,"type":"private"}}}]}`)
	updates, err := n.GetUpdates(t.Context(), token, 7, 1, time.Second)
	if err != nil || len(updates) != 2 || updates[0].ID != 7 || updates[0].Message != nil || updates[1].Message.Text != "hi" {
		t.Fatalf("updates %+v, %v", updates, err)
	}
	var poll map[string]any
	if sent := api.sent("/bot" + token + "/getUpdates"); json.Unmarshal([]byte(sent[0]), &poll) != nil || poll["limit"] != float64(1) {
		t.Fatalf("getUpdates request %v", sent)
	}
}
