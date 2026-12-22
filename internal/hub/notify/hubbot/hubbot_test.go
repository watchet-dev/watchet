package hubbot_test

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
)

const (
	botToken   = "4242:abcdefghijklmnopqrstuvwxyz0123456789"
	otherToken = "5151:abcdefghijklmnopqrstuvwxyz0123456789"
	botPath    = "/api/watchet/hub/telegram-bot"
)

type botView struct {
	Username  string `json:"username"`
	Token     string `json:"token"`
	State     string `json:"state"`
	Error     string `json:"error"`
	CheckedMS *int64 `json:"checked_ms"`
}

type linkView struct {
	ID        string  `json:"id"`
	URL       string  `json:"url"`
	Bot       string  `json:"bot"`
	Group     bool    `json:"group"`
	ExpiresMS int64   `json:"expires_ms"`
	State     string  `json:"state"`
	Error     string  `json:"error"`
	ChannelID *string `json:"channel_id"`
}

type channelView struct {
	ID         string         `json:"id"`
	Name       string         `json:"name"`
	Lang       string         `json:"lang"`
	TZ         string         `json:"tz"`
	Enabled    bool           `json:"enabled"`
	IsDefault  bool           `json:"is_default"`
	Config     map[string]any `json:"config"`
	LastStatus string         `json:"last_status"`
	LastError  string         `json:"last_error"`
	CreatedBy  string         `json:"created_by"`
}

func want(t *testing.T, res *apptest.Response, status int, code string) {
	t.Helper()
	if res.Status() != status || code != "" && res.Code() != code {
		t.Fatalf("got %d %s, want %d %s: %s", res.Status(), res.Code(), status, code, res.Body())
	}
}

func eventually(t *testing.T, what string, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !done() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func setup(t *testing.T) (*apptest.Hub, apptest.Seed) {
	t.Helper()
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithTelegram())
	return h, h.Seed()
}

// saveBot and removeBot carry the password confirmation the hub asks for (S9-BOT-5).
func saveBot(c *apptest.Client, token string) *apptest.Response {
	return c.Do(http.MethodPut, botPath, map[string]string{"token": token}, apptest.Confirm("telegram_bot.update", "global"))
}

func removeBot(c *apptest.Client) *apptest.Response {
	return c.Do(http.MethodDelete, botPath, nil, apptest.Confirm("telegram_bot.delete", "global"))
}

func setBot(t *testing.T, s apptest.Seed, token string) botView {
	t.Helper()
	res := saveBot(s.Adm, token)
	want(t, res, http.StatusOK, "")
	var v botView
	res.Decode(&v)
	return v
}

func bot(t *testing.T, s apptest.Seed) botView {
	t.Helper()
	res := s.Adm.Do(http.MethodGet, botPath, nil)
	want(t, res, http.StatusOK, "")
	var v botView
	res.Decode(&v)
	return v
}

func awaitState(t *testing.T, h *apptest.Hub, s apptest.Seed, state string, advance time.Duration) botView {
	t.Helper()
	var v botView
	eventually(t, "bot state "+state, func() bool {
		if v = bot(t, s); v.State == state {
			return true
		}
		h.Clock().Advance(advance)
		return false
	})
	return v
}

func newLink(t *testing.T, c *apptest.Client, path string, body any) linkView {
	t.Helper()
	res := c.Do(http.MethodPost, path, body)
	want(t, res, http.StatusCreated, "")
	var v linkView
	res.Decode(&v)
	return v
}

func code(t *testing.T, l linkView) string {
	t.Helper()
	m := regexp.MustCompile(`^https://t\.me/watchet_test_bot\?start(?:group)?=([A-Za-z0-9_-]{32})$`).FindStringSubmatch(l.URL)
	if m == nil {
		t.Fatalf("link url %q", l.URL)
	}
	return m[1]
}

// reply waits for the bot's n-th reply to a chat and returns it.
func reply(t *testing.T, h *apptest.Hub, chat int64, n int) string {
	t.Helper()
	var replies []string
	eventually(t, "a bot reply", func() bool {
		replies = h.Telegram().Replies(chat)
		return len(replies) >= n
	})
	return replies[n-1]
}

func linkPath(s apptest.Seed) string { return "/api/watchet/w/" + s.W.Slug + "/telegram-links" }

func channel(t *testing.T, c *apptest.Client, path, id string) channelView {
	t.Helper()
	res := c.Do(http.MethodGet, path+"/"+id, nil)
	want(t, res, http.StatusOK, "")
	var v channelView
	res.Decode(&v)
	return v
}

func TestS9_BOT_1_TokenIsCheckedStoredAndRemoved(t *testing.T) {
	t.Parallel()
	h, s := setup(t)
	tg := h.Telegram()
	want(t, saveBot(s.Adm, "not-a-token"), http.StatusBadRequest, "validation")
	tg.ScriptMe(apptest.TelegramReply{Status: 401, Body: `{"ok":false,"error_code":401,"description":"Unauthorized"}`})
	res := saveBot(s.Adm, botToken)
	want(t, res, http.StatusBadRequest, "validation")
	if !res.Contains(`"rejected"`) {
		t.Fatalf("refused token: %s", res.Body())
	}
	tg.ScriptMe(apptest.TelegramReply{Status: 502, Body: `bad gateway`})
	want(t, saveBot(s.Adm, botToken), http.StatusBadGateway, "telegram_unreachable")
	if v := bot(t, s); v.State != "off" || v.Username != "" || v.Token != "" {
		t.Fatalf("bot after refusals = %+v", v)
	}

	v := setBot(t, s, botToken)
	if v.Username != apptest.TelegramBot || v.Token != "••••6789" {
		t.Fatalf("saved bot = %+v", v)
	}
	awaitState(t, h, s, "ok", 0)
	stored := h.Read(t, `SELECT telegram_bot_token AS token, telegram_bot_username AS username FROM settings`)
	if !strings.HasPrefix(stored[0]["token"].(string), "v1:") || stored[0]["username"] != apptest.TelegramBot {
		t.Fatalf("stored bot = %v", stored)
	}
	want(t, removeBot(s.Adm), http.StatusNoContent, "")
	if v := bot(t, s); v.State != "off" || v.Username != "" || v.Token != "" {
		t.Fatalf("removed bot = %+v", v)
	}
	audit := h.Read(t, `SELECT action, meta FROM audit_log WHERE action LIKE 'telegram_bot.%' ORDER BY id`)
	if len(audit) != 2 || audit[0]["action"] != "telegram_bot.update" || audit[1]["action"] != "telegram_bot.delete" {
		t.Fatalf("audit = %v", audit)
	}
	for _, row := range audit {
		if row["meta"] != `{"username":"`+apptest.TelegramBot+`"}` {
			t.Fatalf("audit meta = %v", row["meta"])
		}
	}
	if strings.Contains(h.Logs(), botToken) || len(h.Read(t, `SELECT 1 FROM audit_log WHERE meta LIKE ?`, "%"+botToken+"%")) != 0 {
		t.Fatal("the token reached a log or the audit")
	}
}

// Replacing and removing the bot need the password, and the authenticator code of an admin with two-factor sign-in
// on. A request without a valid confirmation never reaches Telegram and leaves the bot as it was.
func TestS9_BOT_5_ChangesAreConfirmed(t *testing.T) {
	t.Parallel()
	h, s := setup(t)
	setBot(t, s, botToken)
	awaitState(t, h, s, "ok", 0)
	body := map[string]string{"token": otherToken}
	// Telegram would refuse the token: a request that got that far answers 400.
	h.Telegram().ScriptMe(apptest.TelegramReply{Status: 401, Body: `{"ok":false,"error_code":401,"description":"Unauthorized"}`})
	want(t, s.Adm.Do(http.MethodPut, botPath, body), http.StatusForbidden, "confirm_required")
	want(t, s.Adm.Do(http.MethodPut, botPath, body, apptest.Confirm("telegram_bot.delete", "global")), http.StatusForbidden, "confirm_invalid")
	want(t, saveBot(s.Adm, otherToken), http.StatusBadRequest, "validation")
	want(t, s.Adm.Do(http.MethodDelete, botPath, nil), http.StatusForbidden, "confirm_required")
	if v := bot(t, s); v.Token != "••••6789" || v.Username != apptest.TelegramBot {
		t.Fatalf("an unconfirmed request changed the bot: %+v", v)
	}

	secret, _ := h.EnableTOTP(s.Adm)
	for _, action := range []string{"telegram_bot.update", "telegram_bot.delete"} {
		want(t, s.Adm.Do(http.MethodPost, "/api/watchet/auth/confirm", map[string]string{
			"password": apptest.Password, "action": action, "target": "global",
		}), http.StatusForbidden, "totp_code_required")
	}
	want(t, s.Adm.Do(http.MethodPut, botPath, body, apptest.ConfirmTOTP("telegram_bot.update", "global", secret)), http.StatusOK, "")
	want(t, s.Adm.Do(http.MethodDelete, botPath, nil, apptest.ConfirmTOTP("telegram_bot.delete", "global", secret)), http.StatusNoContent, "")
}

func TestS9_BOT_2_AnyUserSeesTheUsername(t *testing.T) {
	t.Parallel()
	_, s := setup(t)
	var v struct{ Username string }
	res := s.Obs.Do(http.MethodGet, "/api/watchet/telegram-bot", nil)
	want(t, res, http.StatusOK, "")
	res.Decode(&v)
	if v.Username != "" {
		t.Fatalf("username without a bot = %q", v.Username)
	}
	setBot(t, s, botToken)
	res = s.Obs.Do(http.MethodGet, "/api/watchet/telegram-bot", nil)
	res.Decode(&v)
	if v.Username != apptest.TelegramBot || res.Contains("token") {
		t.Fatalf("username = %s", res.Body())
	}
}

func TestS9_BOT_3_PollStates(t *testing.T) {
	t.Parallel()
	h, s := setup(t)
	tg := h.Telegram()
	setBot(t, s, botToken)
	awaitState(t, h, s, "ok", 0)
	for _, tc := range []struct {
		status int
		state  string
		wait   time.Duration
	}{
		{409, "conflict", 30 * time.Second},
		{401, "unauthorized", 5 * time.Minute},
		{500, "unreachable", time.Second},
	} {
		tg.ScriptPoll(apptest.TelegramReply{Status: tc.status, Body: `{"ok":false,"description":"scripted failure"}`})
		v := awaitState(t, h, s, tc.state, 0)
		if !strings.Contains(v.Error, "scripted failure") || v.CheckedMS == nil {
			t.Fatalf("%s = %+v", tc.state, v)
		}
		time.Sleep(100 * time.Millisecond)
		if v := bot(t, s); v.State != tc.state {
			t.Fatalf("polled again before the %s wait: %+v", tc.state, v)
		}
		awaitState(t, h, s, "ok", tc.wait)
	}
	if n := strings.Count(h.Logs(), "cannot receive messages"); n != 3 {
		t.Fatalf("warnings = %d, want one per failing state", n)
	}
}

func TestS9_BOT_3_UnreadableUpdatesAreSkipped(t *testing.T) {
	t.Parallel()
	h, s := setup(t)
	tg := h.Telegram()
	setBot(t, s, botToken)
	awaitState(t, h, s, "ok", 0)
	// Twenty long group messages make one batch larger than the client reads; one more update cannot be decoded.
	long := strings.Repeat("x", 60_000)
	for range 20 {
		tg.Push(apptest.TelegramMessage{Chat: -7, Group: "Chatty", Text: long})
	}
	tg.PushRaw(`"not a message"`)
	tg.Push(apptest.TelegramMessage{Chat: 51, From: "Ann", Text: "/start"})
	reply(t, h, 51, 1)
	eventually(t, "every update confirmed", func() bool { return tg.Pending() == 0 })
}

func TestS9_BOT_3_AnUpdateThatKeepsFailingIsSkipped(t *testing.T) {
	t.Parallel()
	h, s := setup(t)
	tg := h.Telegram()
	setBot(t, s, botToken)
	awaitState(t, h, s, "ok", 0)
	h.Exec(t, `DROP TABLE telegram_links`)
	tg.Push(apptest.TelegramMessage{Chat: 52, From: "Ann", Text: "/start " + strings.Repeat("a", 32)})
	tg.Push(apptest.TelegramMessage{Chat: 53, From: "Bob", Text: "/start"})
	eventually(t, "the update after the failing one", func() bool {
		h.Clock().Advance(time.Minute)
		return len(tg.Replies(53)) == 1
	})
	if !strings.Contains(h.Logs(), "skipped a Telegram update") || len(tg.Replies(52)) != 0 {
		t.Fatalf("replies to the failing chat %q, logs:\n%s", tg.Replies(52), h.Logs())
	}
}

func TestS9_BOT_4_StartReadsTheStoredToken(t *testing.T) {
	t.Parallel()
	h, s := setup(t)
	setBot(t, s, botToken)
	h.Telegram().ScriptMe(apptest.TelegramReply{Body: `{"ok":true,"result":{"id":4242,"username":"renamed_bot"}}`})
	h.Restart()
	adm := h.Login(apptest.AdminEmail, apptest.Password)
	eventually(t, "the renamed bot", func() bool {
		var v botView
		adm.Do(http.MethodGet, botPath, nil).Decode(&v)
		return v.Username == "renamed_bot" && v.State == "ok"
	})
	if stored := h.Read(t, `SELECT telegram_bot_username AS u FROM settings`); stored[0]["u"] != "renamed_bot" {
		t.Fatalf("stored username = %v", stored)
	}
	h.Telegram().ScriptMe(apptest.TelegramReply{Status: 502, Body: `down`})
	h.Restart()
	adm = h.Login(apptest.AdminEmail, apptest.Password)
	var v botView
	adm.Do(http.MethodGet, botPath, nil).Decode(&v)
	if v.Username != "renamed_bot" {
		t.Fatalf("unreachable Telegram dropped the username: %+v", v)
	}
}

func TestS9_LNK_1_CreateLink(t *testing.T) {
	t.Parallel()
	h, s := setup(t)
	want(t, s.Dev.Do(http.MethodPost, linkPath(s), map[string]any{}), http.StatusConflict, "telegram_bot_off")
	setBot(t, s, botToken)
	l := newLink(t, s.Dev, linkPath(s), map[string]any{})
	secret := code(t, l)
	if l.State != "waiting" || l.Bot != apptest.TelegramBot || l.Group || l.ChannelID != nil ||
		l.ExpiresMS != h.Clock().Now().Add(15*time.Minute).UnixMilli() {
		t.Fatalf("link = %+v", l)
	}
	stored := h.Read(t, `SELECT lang, tz, enabled, is_default, hex(code_hash) AS hash FROM telegram_links WHERE id = ?`, l.ID)
	if stored[0]["lang"] != "en" || stored[0]["tz"] != "UTC" || stored[0]["enabled"] != int64(1) ||
		strings.Contains(strings.ToLower(stored[0]["hash"].(string)), strings.ToLower(secret)) {
		t.Fatalf("stored link = %v", stored)
	}
	group := newLink(t, s.Dev, linkPath(s), map[string]any{"group": true, "lang": "ru", "tz": "Europe/Moscow", "is_default": false})
	if !strings.Contains(group.URL, "?startgroup=") || !group.Group {
		t.Fatalf("group link = %+v", group)
	}
	want(t, s.Dev.Do(http.MethodPost, linkPath(s), map[string]any{"lang": "de"}), http.StatusBadRequest, "validation")
	h.Exec(t, `UPDATE workspaces SET limit_channels = 0 WHERE id = ?`, s.W.ID)
	want(t, s.Dev.Do(http.MethodPost, linkPath(s), map[string]any{}), http.StatusConflict, "quota_exceeded")
	h.Exec(t, `UPDATE workspaces SET limit_channels = 10 WHERE id = ?`, s.W.ID)
	for range 6 {
		want(t, s.Dev.Do(http.MethodPost, linkPath(s), map[string]any{}), http.StatusCreated, "")
	}
	want(t, s.Dev.Do(http.MethodPost, linkPath(s), map[string]any{}), http.StatusTooManyRequests, "rate_limited")
	want(t, s.Obs.Do(http.MethodPost, linkPath(s), map[string]any{}), http.StatusForbidden, "")
}

func TestS9_LNK_2_LinkState(t *testing.T) {
	t.Parallel()
	h, s := setup(t)
	setBot(t, s, botToken)
	l := newLink(t, s.Dev, linkPath(s), map[string]any{})
	hub := newLink(t, s.Adm, "/api/watchet/hub/telegram-links", map[string]any{})
	get := func(c *apptest.Client, path string) *apptest.Response { return c.Do(http.MethodGet, path, nil) }
	res := get(s.Dev, linkPath(s)+"/"+l.ID)
	want(t, res, http.StatusOK, "")
	var v linkView
	res.Decode(&v)
	if v.State != "waiting" || v.URL != "" {
		t.Fatalf("waiting link = %+v", v)
	}
	want(t, get(s.Dev, linkPath(s)+"/"+hub.ID), http.StatusNotFound, "not_found")
	want(t, get(s.Adm, "/api/watchet/hub/telegram-links/"+l.ID), http.StatusNotFound, "not_found")
	want(t, get(s.Other, "/api/watchet/w/"+s.W2.Slug+"/telegram-links/"+l.ID), http.StatusNotFound, "not_found")
	h.Clock().Advance(15 * time.Minute)
	get(s.Dev, linkPath(s)+"/"+l.ID).Decode(&v)
	if v.State != "expired" {
		t.Fatalf("expired link = %+v", v)
	}
}

func TestS9_LNK_3_S9_LNK_4_PrivateChatConnectsOnce(t *testing.T) {
	t.Parallel()
	h, s := setup(t)
	tg := h.Telegram()
	setBot(t, s, botToken)
	l := newLink(t, s.Dev, linkPath(s), map[string]any{"lang": "ru", "tz": "Europe/Moscow"})
	start := apptest.TelegramMessage{Chat: 42, From: "Ann", Language: "en", Text: "/start " + code(t, l)}
	tg.Push(start)
	linked := "Готово. Watchet будет присылать в этот чат оповещения пространства «Workspace W»."
	if got := reply(t, h, 42, 1); got != linked {
		t.Fatalf("reply = %q", got)
	}
	var v linkView
	s.Dev.Do(http.MethodGet, linkPath(s)+"/"+l.ID, nil).Decode(&v)
	if v.State != "connected" || v.ChannelID == nil {
		t.Fatalf("connected link = %+v", v)
	}
	channels := "/api/watchet/w/" + s.W.Slug + "/channels"
	ch := channel(t, s.Dev, channels, *v.ChannelID)
	if ch.Name != "Ann" || ch.Lang != "ru" || ch.TZ != "Europe/Moscow" || !ch.Enabled || !ch.IsDefault ||
		ch.Config["hub_bot"] != true || ch.Config["chat_id"] != "42" || ch.Config["chat_title"] != "Ann" {
		t.Fatalf("channel = %+v", ch)
	}
	dev := h.Read(t, `SELECT id FROM users WHERE email = 'dev@test.local'`)[0]["id"]
	if ch.CreatedBy != dev {
		t.Fatalf("author = %q, want the link's %v", ch.CreatedBy, dev)
	}
	audit := h.Read(t, `SELECT actor, workspace_id FROM audit_log WHERE action = 'channel.create'`)
	if len(audit) != 1 || audit[0]["actor"] != dev || audit[0]["workspace_id"] != s.W.ID {
		t.Fatalf("audit = %v", audit)
	}

	// Start pressed again, and the same update delivered twice: one channel, the same id, the same reply.
	tg.Push(start)
	tg.Push(start)
	if got := reply(t, h, 42, 3); got != linked {
		t.Fatalf("repeated reply = %q", got)
	}
	if rows := h.Read(t, `SELECT id FROM notification_channels`); len(rows) != 1 || rows[0]["id"] != *v.ChannelID {
		t.Fatalf("channels after repeats = %v", rows)
	}

	tg.Push(apptest.TelegramMessage{Chat: 43, From: "Bob", Language: "en", Text: start.Text})
	if got := reply(t, h, 43, 1); !strings.HasPrefix(got, "Эта ссылка уже использована") {
		t.Fatalf("other chat reply = %q", got)
	}
	tg.Push(apptest.TelegramMessage{Chat: 44, From: "Eve", Language: "ru", Text: "/start " + strings.Repeat("x", 32)})
	if got := reply(t, h, 44, 1); got != "Ссылка недействительна. Создайте новую в Watchet." {
		t.Fatalf("unknown code reply = %q", got)
	}
	tg.Push(apptest.TelegramMessage{Chat: 45, From: "Max", Language: "de", Text: "/start"})
	if got := reply(t, h, 45, 1); !strings.HasPrefix(got, "This bot sends alerts from Watchet.") {
		t.Fatalf("help reply = %q", got)
	}
	expired := newLink(t, s.Dev, linkPath(s), map[string]any{})
	h.Clock().Advance(15 * time.Minute)
	tg.Push(apptest.TelegramMessage{Chat: 46, From: "Old", Text: "/start " + code(t, expired)})
	if got := reply(t, h, 46, 1); got != "This link has expired. Create a new one in Watchet." {
		t.Fatalf("expired reply = %q", got)
	}
	tg.Push(apptest.TelegramMessage{Chat: -7, Group: "Chatter", Text: "/start"})
	tg.Push(apptest.TelegramMessage{Chat: 42, From: "Ann", Text: "hello"})
	eventually(t, "the ignored messages", func() bool { return tg.Pending() == 0 })
	if len(tg.Replies(-7)) != 0 || len(tg.Replies(42)) != 3 {
		t.Fatal("the bot answered a message it should ignore")
	}
}

func TestS9_LNK_3_GroupAndHubLinks(t *testing.T) {
	t.Parallel()
	h, s := setup(t)
	tg := h.Telegram()
	setBot(t, s, botToken)
	l := newLink(t, s.Adm, "/api/watchet/hub/telegram-links", map[string]any{"group": true, "is_default": false})
	tg.Push(apptest.TelegramMessage{Chat: -100, Group: "Ops room", From: "Ann", Text: "/start@" + apptest.TelegramBot + " " + code(t, l)})
	if got := reply(t, h, -100, 1); got != "Done. Watchet will send alerts about the hub to this chat." {
		t.Fatalf("hub reply = %q", got)
	}
	rows := h.Read(t, `SELECT id, name, workspace_id, is_default FROM notification_channels`)
	if len(rows) != 1 || rows[0]["name"] != "Ops room" || rows[0]["workspace_id"] != nil || rows[0]["is_default"] != int64(0) {
		t.Fatalf("hub channel = %v", rows)
	}
	named := newLink(t, s.Dev, linkPath(s), map[string]any{"name": "On call", "group": true})
	tg.Push(apptest.TelegramMessage{Chat: -200, Group: "Team", Text: "/start@other_bot " + code(t, named)})
	tg.Push(apptest.TelegramMessage{Chat: -200, Group: "Team", Text: "/start@" + apptest.TelegramBot + " " + code(t, named)})
	reply(t, h, -200, 1)
	if rows := h.Read(t, `SELECT name FROM notification_channels WHERE workspace_id = ?`, s.W.ID); len(rows) != 1 || rows[0]["name"] != "On call" {
		t.Fatalf("named channel = %v", rows)
	}
}

func TestS9_LNK_5_AuthorAndQuotaAreRechecked(t *testing.T) {
	t.Parallel()
	h, s := setup(t)
	tg := h.Telegram()
	setBot(t, s, botToken)
	limited := newLink(t, s.Dev, linkPath(s), map[string]any{})
	forbidden := newLink(t, s.Dev, linkPath(s), map[string]any{})
	h.Exec(t, `UPDATE workspaces SET limit_channels = 0 WHERE id = ?`, s.W.ID)
	tg.Push(apptest.TelegramMessage{Chat: 42, From: "Ann", Text: "/start " + code(t, limited)})
	if got := reply(t, h, 42, 1); !strings.HasPrefix(got, "The workspace has reached its channel limit") {
		t.Fatalf("limit reply = %q", got)
	}
	h.Exec(t, `UPDATE workspaces SET limit_channels = 10 WHERE id = ?`, s.W.ID)
	member := `user_id = (SELECT id FROM users WHERE email = 'dev@test.local')`
	grants := h.Read(t, `SELECT permissions FROM workspace_members WHERE `+member)[0]["permissions"]
	h.Exec(t, `UPDATE workspace_members SET role = 'observer', permissions = '[]' WHERE `+member)
	tg.Push(apptest.TelegramMessage{Chat: 43, From: "Bob", Text: "/start " + code(t, forbidden)})
	if got := reply(t, h, 43, 1); !strings.HasPrefix(got, "The person who created this link can no longer add channels") {
		t.Fatalf("forbidden reply = %q", got)
	}
	states := h.Read(t, `SELECT error FROM telegram_links ORDER BY error`)
	if len(states) != 2 || states[0]["error"] != "channel_limit" || states[1]["error"] != "forbidden" {
		t.Fatalf("link errors = %v", states)
	}
	var v linkView
	h.Exec(t, `UPDATE workspace_members SET role = 'developer', permissions = ? WHERE `+member, grants)
	s.Dev.Do(http.MethodGet, linkPath(s)+"/"+forbidden.ID, nil).Decode(&v)
	if v.State != "failed" || v.Error != "forbidden" {
		t.Fatalf("failed link = %+v", v)
	}
	if rows := h.Read(t, `SELECT 1 FROM notification_channels`); len(rows) != 0 {
		t.Fatal("a refused link created a channel")
	}
}

func TestS9_LNK_6_SupergroupMigration(t *testing.T) {
	t.Parallel()
	h, s := setup(t)
	tg := h.Telegram()
	setBot(t, s, botToken)
	l := newLink(t, s.Dev, linkPath(s), map[string]any{"group": true})
	tg.Push(apptest.TelegramMessage{Chat: -5, Group: "Ops", Text: "/start " + code(t, l)})
	reply(t, h, -5, 1)
	tg.Push(apptest.TelegramMessage{Chat: -5, Group: "Ops", MigrateTo: -1005})
	eventually(t, "the migration", func() bool { return tg.Pending() == 0 })
	channels := "/api/watchet/w/" + s.W.Slug + "/channels"
	id := h.Read(t, `SELECT id FROM notification_channels`)[0]["id"].(string)
	if ch := channel(t, s.Dev, channels, id); ch.Config["chat_id"] != "-1005" {
		t.Fatalf("migrated channel = %+v", ch)
	}
	want(t, s.Dev.Do(http.MethodPost, channels+"/"+id+"/test", nil), http.StatusOK, "")
	requests := tg.Requests()
	if last := requests[len(requests)-1]; !strings.Contains(string(last.Body), `"chat_id":-1005`) {
		t.Fatalf("test message went to %s", last.Body)
	}
	tg.Push(apptest.TelegramMessage{Chat: -1005, Group: "Ops", Text: "/start " + code(t, l)})
	if r := reply(t, h, -1005, 1); !strings.HasPrefix(r, "Done.") {
		t.Fatalf("Start again from the supergroup: %q", r)
	}
}

func TestS9_CH_2_S9_CH_3_S9_CH_4_HubBotChannel(t *testing.T) {
	t.Parallel()
	h, s := setup(t)
	tg := h.Telegram()
	setBot(t, s, botToken)
	l := newLink(t, s.Dev, linkPath(s), map[string]any{"name": "Ann's chat"})
	tg.Push(apptest.TelegramMessage{Chat: 4210, From: "Ann", Text: "/start " + code(t, l)})
	reply(t, h, 4210, 1)
	channels := "/api/watchet/w/" + s.W.Slug + "/channels"
	id := h.Read(t, `SELECT id FROM notification_channels`)[0]["id"].(string)
	if ch := channel(t, s.Obs, channels, id); ch.Config["chat_id"] != "••••" || ch.Config["hub_bot"] != true || ch.Config["bot_token"] != nil {
		t.Fatalf("observer view = %+v", ch.Config)
	}
	path := channels + "/" + id
	want(t, s.Dev.Do(http.MethodPatch, path, map[string]any{"config": map[string]any{"chat_id": 1}}), http.StatusBadRequest, "validation")
	want(t, s.Dev.Do(http.MethodPatch, path, map[string]any{"name": "Renamed", "lang": "ru", "enabled": true}), http.StatusOK, "")
	hubConfig := map[string]any{"hub_bot": true, "bot_id": 4242, "chat_id": 1, "chat_title": "x"}
	want(t, s.Dev.Do(http.MethodPost, channels, map[string]any{"name": "Fake", "type": "telegram", "config": hubConfig}), http.StatusBadRequest, "validation")

	type testResult struct {
		OK    bool
		Error string
	}
	test := func() (result testResult) {
		res := s.Dev.Do(http.MethodPost, path+"/test", nil)
		want(t, res, http.StatusOK, "")
		res.Decode(&result)
		return result
	}
	if r := test(); !r.OK {
		t.Fatalf("test send = %+v", r)
	}
	requests := tg.Requests()
	last := requests[len(requests)-1]
	var sent struct {
		ChatID int64  `json:"chat_id"`
		Text   string `json:"text"`
	}
	if err := json.Unmarshal(last.Body, &sent); err != nil || last.Path != "/bot"+botToken+"/sendMessage" || sent.ChatID != 4210 ||
		!strings.Contains(sent.Text, "Тестовое уведомление") {
		t.Fatalf("test message %s %s", last.Path, last.Body)
	}
	setBot(t, s, otherToken)
	if r := test(); r.OK || r.Error != "telegram: the hub bot changed, reconnect this chat" {
		t.Fatalf("other bot = %+v", r)
	}
	want(t, removeBot(s.Adm), http.StatusNoContent, "")
	if r := test(); r.OK || r.Error != "telegram: the hub bot is not set up" {
		t.Fatalf("no bot = %+v", r)
	}
	setBot(t, s, botToken)
	tg.Script(apptest.TelegramReply{Status: 403, Body: `{"ok":false,"error_code":403,"description":"Forbidden: bot was blocked by the user"}`})
	if r := test(); r.OK || r.Error != "telegram: 403 Forbidden: bot was blocked by the user" {
		t.Fatalf("blocked = %+v", r)
	}
	if ch := channel(t, s.Dev, channels, id); ch.LastStatus != "failed" || ch.Name != "Renamed" {
		t.Fatalf("blocked channel = %+v", ch)
	}
}

// The race this guards is narrow: before the fix the bot usually loaded its token before the sender's first pass.
func TestS9_BOT_4_S9_CH_3_DueDeliveryAfterRestartUsesStoredToken(t *testing.T) {
	t.Parallel()
	h, s := setup(t)
	tg := h.Telegram()
	setBot(t, s, botToken)
	l := newLink(t, s.Dev, linkPath(s), map[string]any{})
	tg.Push(apptest.TelegramMessage{Chat: 4211, From: "Ann", Text: "/start " + code(t, l)})
	reply(t, h, 4211, 1)
	channelID := h.Read(t, `SELECT id FROM notification_channels`)[0]["id"].(string)
	now := h.Clock().Now().UnixMilli()
	h.Exec(t, `INSERT INTO notifications_log (id, workspace_id, channel_id, event, state, attempts, next_attempt_ms, title, body,
		created, updated) VALUES ('due', ?, ?, 'point', 'pending', 3, ?, 'Fixture', ?, ?, ?)`,
		s.W.ID, channelID, now, `{"event":"point","severity":"info","title":"Fixture","body":"Due at restart"}`, now, now)
	h.Restart()
	var row map[string]any
	eventually(t, "the due delivery", func() bool {
		row = h.Read(t, `SELECT state, error FROM notifications_log WHERE id = 'due'`)[0]
		return row["state"] != "pending"
	})
	if row["state"] != "sent" {
		t.Fatalf("a delivery due at restart ran before the stored token was read: %v", row)
	}
}

func TestS9_BOT_1_TokenChangeStopsTheCurrentBatch(t *testing.T) {
	t.Parallel()
	h, s := setup(t)
	tg := h.Telegram()
	setBot(t, s, botToken)
	first := newLink(t, s.Dev, linkPath(s), map[string]any{})
	second := newLink(t, s.Dev, linkPath(s), map[string]any{})
	want(t, removeBot(s.Adm), http.StatusNoContent, "")
	tg.Push(apptest.TelegramMessage{Chat: 61, From: "Ann", Text: "/start " + code(t, first)})
	tg.Push(apptest.TelegramMessage{Chat: 62, From: "Bob", Text: "/start " + code(t, second)})
	tg.Script(apptest.TelegramReply{Hang: true})
	setBot(t, s, botToken)
	state := func(l linkView) string {
		var v linkView
		s.Dev.Do(http.MethodGet, linkPath(s)+"/"+l.ID, nil).Decode(&v)
		return v.State
	}
	eventually(t, "the first link", func() bool { return state(first) == "connected" })
	want(t, removeBot(s.Adm), http.StatusNoContent, "")
	tg.Release()
	time.Sleep(200 * time.Millisecond)
	if got := state(second); got != "waiting" {
		t.Fatalf("the removed bot went on with its batch: second link %s", got)
	}
	if n := len(h.Read(t, `SELECT 1 FROM notification_channels`)); n != 1 || len(tg.Replies(62)) != 0 {
		t.Fatalf("channels = %d, replies to the second chat = %q", n, tg.Replies(62))
	}
}

func TestS9_LNK_6_UnreadableChannelIsMarked(t *testing.T) {
	t.Parallel()
	h, s := setup(t)
	tg := h.Telegram()
	setBot(t, s, botToken)
	group := newLink(t, s.Dev, linkPath(s), map[string]any{"group": true})
	tg.Push(apptest.TelegramMessage{Chat: -6, Group: "Ops", Text: "/start " + code(t, group)})
	reply(t, h, -6, 1)
	private := newLink(t, s.Dev, linkPath(s), map[string]any{})
	tg.Push(apptest.TelegramMessage{Chat: 66, From: "Ann", Text: "/start " + code(t, private)})
	reply(t, h, 66, 1)
	ids := func(l linkView) string {
		var v linkView
		s.Dev.Do(http.MethodGet, linkPath(s)+"/"+l.ID, nil).Decode(&v)
		return *v.ChannelID
	}
	broken, readable := ids(group), ids(private)
	// A sealed config is bound to its row: the private chat's config cannot be opened in the group's row.
	h.Exec(t, `UPDATE notification_channels SET config = (SELECT config FROM notification_channels WHERE id = ?) WHERE id = ?`,
		readable, broken)
	channels := "/api/watchet/w/" + s.W.Slug + "/channels"
	for range 2 {
		tg.Push(apptest.TelegramMessage{Chat: -6, Group: "Ops", MigrateTo: -1006})
		eventually(t, "the migration", func() bool { return tg.Pending() == 0 })
		if ch := channel(t, s.Dev, channels, broken); ch.LastStatus != "failed" ||
			ch.LastError != "telegram: the channel settings cannot be read, connect this chat again" {
			t.Fatalf("unreadable channel = %+v", ch)
		}
		if ch := channel(t, s.Dev, channels, readable); ch.LastStatus == "failed" || ch.Config["chat_id"] != "66" {
			t.Fatalf("readable channel = %+v", ch)
		}
	}
	if !strings.Contains(h.Logs(), broken) {
		t.Fatalf("no warning names the unreadable channel:\n%s", h.Logs())
	}
}
