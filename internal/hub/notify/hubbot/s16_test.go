package hubbot_test

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
)

// alertMessage is a sendMessage of an alert, as the fake Bot API saw it.
type alertMessage struct {
	ID       int64
	Chat     int64
	Text     string
	Keyboard json.RawMessage
	Rows     [][]struct{ Text, Data string }
}

// alerts returns the MarkdownV2 messages the hub sent to a chat, oldest first.
func alerts(t *testing.T, h *apptest.Hub, chat int64) []alertMessage {
	t.Helper()
	var out []alertMessage
	for _, r := range h.Telegram().Requests() {
		var body struct {
			ChatID      int64           `json:"chat_id"`
			Text        string          `json:"text"`
			ParseMode   string          `json:"parse_mode"`
			ReplyMarkup json.RawMessage `json:"reply_markup"`
		}
		if !strings.HasSuffix(r.Path, "/sendMessage") || json.Unmarshal(r.Body, &body) != nil || body.ParseMode == "" ||
			body.ChatID != chat {
			continue
		}
		m := alertMessage{ID: r.MessageID, Chat: chat, Text: body.Text, Keyboard: body.ReplyMarkup}
		if body.ReplyMarkup != nil {
			var k struct {
				Rows [][]struct {
					Text string `json:"text"`
					Data string `json:"callback_data"`
				} `json:"inline_keyboard"`
			}
			if err := json.Unmarshal(body.ReplyMarkup, &k); err != nil {
				t.Fatal(err)
			}
			for _, row := range k.Rows {
				var buttons []struct{ Text, Data string }
				for _, b := range row {
					buttons = append(buttons, struct{ Text, Data string }{b.Text, b.Data})
				}
				m.Rows = append(m.Rows, buttons)
			}
		}
		out = append(out, m)
	}
	return out
}

// botCall is a request of the hub bot to the fake Bot API for one method.
type botCall struct {
	CallbackID  string          `json:"callback_query_id"`
	Text        string          `json:"text"`
	ChatID      int64           `json:"chat_id"`
	MessageID   int64           `json:"message_id"`
	Entities    json.RawMessage `json:"entities"`
	ReplyMarkup json.RawMessage `json:"reply_markup"`
}

func calls(t *testing.T, h *apptest.Hub, method string) []botCall {
	t.Helper()
	var out []botCall
	for _, r := range h.Telegram().Requests() {
		if !strings.HasSuffix(r.Path, "/"+method) {
			continue
		}
		var c botCall
		if err := json.Unmarshal(r.Body, &c); err != nil {
			t.Fatal(err)
		}
		out = append(out, c)
	}
	return out
}

// answered waits for the hub's answer to a press and returns its notice.
func answered(t *testing.T, h *apptest.Hub, press string) string {
	t.Helper()
	var notice string
	eventually(t, "the answer to press "+press, func() bool {
		for _, c := range calls(t, h, "answerCallbackQuery") {
			if c.CallbackID == press {
				notice = c.Text
				return true
			}
		}
		return false
	})
	return notice
}

// groupChannel connects the group chat -100 to the workspace through the hub's bot and returns the API paths of
// the workspace. The network stays online when a test moves the clock past the hub's network check.
func groupChannel(t *testing.T) (*apptest.Hub, apptest.Seed, string) {
	t.Helper()
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithTelegram(), apptest.WithTestSource(), apptest.WithFakeNet(true))
	s := h.Seed()
	setBot(t, s, botToken)
	awaitState(t, h, s, "ok", 0)
	l := newLink(t, s.Dev, linkPath(s), map[string]any{"name": "Ops", "group": true, "lang": "en", "tz": "UTC"})
	h.Telegram().Push(apptest.TelegramMessage{Chat: -100, Group: "Ops", Text: "/start@" + apptest.TelegramBot + " " + code(t, l)})
	reply(t, h, -100, 1)
	return h, s, "/api/watchet/w/" + s.W.Slug
}

func openAlert(t *testing.T, h *apptest.Hub, s apptest.Seed, base, source string) alertMessage {
	t.Helper()
	before := len(alerts(t, h, -100))
	open := map[string]any{"source_id": source, "name": "API", "kind": "test_down", "severity": "warning", "reason": "down"}
	want(t, s.Dev.Do(http.MethodPost, base+"/t-alert/open", open), http.StatusOK, "")
	var sent []alertMessage
	eventually(t, "the alert message", func() bool {
		sent = alerts(t, h, -100)
		return len(sent) > before
	})
	// The sender stores the message ID as the delivery's ref only after the send returns: a read right after
	// the message arrives saw an empty ref on CI.
	msg := sent[len(sent)-1]
	eventually(t, "the delivery's ref", func() bool {
		return len(h.Read(t, `SELECT id FROM notifications_log WHERE ref = ?`, strconv.FormatInt(msg.ID, 10))) > 0
	})
	return msg
}

func TestS16_TG_1_S16_TG_3_S16_TG_6_S16_TG_7_Acknowledge(t *testing.T) {
	t.Parallel()
	h, s, base := groupChannel(t)
	tg := h.Telegram()
	alert := openAlert(t, h, s, base, "api")
	delivery := h.Read(t, `SELECT id, incident_id, ref FROM notifications_log WHERE event = 'opened'`)[0]
	id := delivery["id"].(string)
	if delivery["ref"] != strconv.FormatInt(alert.ID, 10) || len(alert.Rows) != 2 || len(alert.Rows[0]) != 1 ||
		alert.Rows[0][0].Text != "✅ Acknowledge" || alert.Rows[0][0].Data != "a:"+id || len(alert.Rows[1]) != 3 ||
		alert.Rows[1][0].Text != "🔕 1 h" || alert.Rows[1][1].Data != "m8:"+id || alert.Rows[1][2].Data != "m24:"+id {
		t.Fatalf("alert = %+v, delivery = %v", alert, delivery)
	}
	entities := json.RawMessage(`[{"type":"bold","offset":3,"length":11}]`)
	press := apptest.TelegramPress{
		ID: "p1", Chat: -100, MessageID: alert.ID, Data: "a:" + id, From: "Ann", Last: "Lee", Username: "ann",
		Text: "🟠 API is down", Entities: entities, Keyboard: alert.Keyboard,
	}
	tg.Press(press)
	if notice := answered(t, h, "p1"); notice != "Acknowledged" {
		t.Fatalf("notice = %q", notice)
	}
	incident := delivery["incident_id"].(string)
	var view struct {
		Acked   bool   `json:"acked"`
		AckedBy string `json:"acked_by"`
	}
	res := s.Obs.Do(http.MethodGet, base+"/incidents/"+incident, nil)
	want(t, res, http.StatusOK, "")
	res.Decode(&view)
	if !view.Acked || view.AckedBy != "Ann Lee (@ann)" {
		t.Fatalf("incident = %+v", view)
	}
	eventually(t, "the edit", func() bool { return len(calls(t, h, "editMessageText")) == 1 })
	edit := calls(t, h, "editMessageText")[0]
	if edit.ChatID != -100 || edit.MessageID != alert.ID || edit.Text != "🟠 API is down\n✅ Acknowledged by Ann Lee (@ann)" ||
		string(edit.Entities) != string(entities) || strings.Contains(string(edit.ReplyMarkup), "a:"+id) ||
		!strings.Contains(string(edit.ReplyMarkup), "m24:"+id) {
		t.Fatalf("edit = %+v (%s)", edit, edit.ReplyMarkup)
	}
	// Telegram delivers the same press again: nothing changes.
	tg.Press(press)
	eventually(t, "the repeated press", func() bool { return tg.Pending() == 0 && len(calls(t, h, "answerCallbackQuery")) == 2 })
	// Another member presses the same button on the old keyboard.
	press.ID, press.From, press.Last, press.Username = "p2", "Bob", "", ""
	tg.Press(press)
	if notice := answered(t, h, "p2"); notice != "Already acknowledged" {
		t.Fatalf("second press = %q", notice)
	}
	eventually(t, "the keyboard edit", func() bool { return len(calls(t, h, "editMessageReplyMarkup")) == 1 })
	if k := calls(t, h, "editMessageReplyMarkup")[0]; strings.Contains(string(k.ReplyMarkup), "a:"+id) {
		t.Fatalf("keyboard = %s", k.ReplyMarkup)
	}
	audit := h.Read(t, `SELECT actor, meta FROM audit_log WHERE action = 'incident.ack'`)
	if len(audit) != 1 || audit[0]["actor"] != "telegram" ||
		audit[0]["meta"] != `{"kind":"test_down","by":"Ann Lee (@ann)","telegram_user_id":77}` {
		t.Fatalf("audit = %v", audit)
	}
	var log struct {
		Items []struct {
			Action string
			Actor  struct{ Kind string } `json:"actor"`
		} `json:"items"`
	}
	res = s.Dev.Do(http.MethodGet, base+"/audit", nil)
	want(t, res, http.StatusOK, "")
	res.Decode(&log)
	if len(log.Items) == 0 || log.Items[0].Action != "incident.ack" || log.Items[0].Actor.Kind != "telegram" {
		t.Fatalf("audit view = %s", res.Body())
	}
}

func TestS16_TG_2_ForeignChatsAndCopiesAreRefused(t *testing.T) {
	t.Parallel()
	h, s, base := groupChannel(t)
	tg := h.Telegram()
	alert := openAlert(t, h, s, base, "api")
	data := alert.Rows[0][0].Data
	for i, p := range []apptest.TelegramPress{
		{Chat: -999, MessageID: alert.ID, Data: data},                 // a copy forwarded to another chat
		{Chat: -100, MessageID: alert.ID + 50, Data: data},            // a copy in the same chat
		{Chat: -100, MessageID: alert.ID, Data: "a:01NOSUCHDELIVERY"}, // a delivery that does not exist
	} {
		p.ID, p.From, p.Language, p.Text = "x"+strconv.Itoa(i), "Eve", "ru", "🟠 API is down"
		tg.Press(p)
		if notice := answered(t, h, p.ID); notice != "This button does not work here" && notice != "Эта кнопка здесь не работает" {
			t.Fatalf("press %d = %q", i, notice)
		}
	}
	if rows := h.Read(t, `SELECT 1 FROM incidents WHERE acked = 1`); len(rows) != 0 {
		t.Fatal("a refused press acknowledged the incident")
	}
	if len(calls(t, h, "editMessageText"))+len(calls(t, h, "editMessageReplyMarkup")) != 0 {
		t.Fatal("a refused press edited a message")
	}
	// A channel that is turned off refuses the presses of its chat until it is on again.
	channelPath := base + "/channels/" + h.Read(t, `SELECT id FROM notification_channels`)[0]["id"].(string)
	want(t, s.Dev.Do(http.MethodPatch, channelPath, map[string]any{"enabled": false}), http.StatusOK, "")
	for i, action := range []string{data, alert.Rows[1][2].Data} {
		id := "off" + strconv.Itoa(i)
		tg.Press(apptest.TelegramPress{ID: id, Chat: -100, MessageID: alert.ID, Data: action, From: "Ann", Text: "x"})
		if notice := answered(t, h, id); notice != "This button does not work here" {
			t.Fatalf("press %d on a disabled channel = %q", i, notice)
		}
	}
	if rows := h.Read(t, `SELECT 1 FROM audit_log WHERE action IN ('incident.ack', 'incident.mute')`); len(rows) != 0 {
		t.Fatal("a press on a disabled channel changed something")
	}
	want(t, s.Dev.Do(http.MethodPatch, channelPath, map[string]any{"enabled": true}), http.StatusOK, "")
	// The channel moves to another bot: its old buttons stop working.
	setBot(t, s, otherToken)
	awaitState(t, h, s, "ok", 0)
	tg.Press(apptest.TelegramPress{ID: "y", Chat: -100, MessageID: alert.ID, Data: data, From: "Ann", Text: "x"})
	if notice := answered(t, h, "y"); notice != "This button does not work here" {
		t.Fatalf("press after the bot changed = %q", notice)
	}
}

func TestS16_TG_4_S16_TG_5_S16_TG_6_MuteAndResolved(t *testing.T) {
	t.Parallel()
	h, s, base := groupChannel(t)
	tg := h.Telegram()
	alert := openAlert(t, h, s, base, "api")
	id := h.Read(t, `SELECT id FROM notifications_log WHERE event = 'opened'`)[0]["id"].(string)
	now := h.Clock().Now().UTC()
	until := now.Add(8 * time.Hour)
	press := apptest.TelegramPress{
		ID: "m", Chat: -100, MessageID: alert.ID, Data: "m8:" + id, From: "Ann", Text: "🟠 API is down", Keyboard: alert.Keyboard,
	}
	tg.Press(press)
	if notice := answered(t, h, "m"); notice != "Muted until "+until.Format("15:04") {
		t.Fatalf("mute = %q", notice)
	}
	eventually(t, "the edit", func() bool { return len(calls(t, h, "editMessageText")) == 1 })
	if edit := calls(t, h, "editMessageText")[0]; edit.Text != "🟠 API is down\n🔕 Muted until "+until.Format("15:04")+" by Ann" ||
		!strings.Contains(string(edit.ReplyMarkup), "a:"+id) {
		t.Fatalf("edit = %+v", edit)
	}
	// Telegram delivering the same press again a minute later neither extends the mute nor audits it again (S16-TG-6).
	h.Clock().Advance(time.Minute)
	tg.Press(press)
	eventually(t, "the answer to the redelivered press", func() bool {
		n := 0
		for _, c := range calls(t, h, "answerCallbackQuery") {
			if c.CallbackID == "m" {
				n++
			}
		}
		return n == 2
	})
	press.ID, press.Data = "m1", "m1:"+id
	tg.Press(press)
	if notice := answered(t, h, "m1"); notice != "Already muted until "+until.Format("15:04") {
		t.Fatalf("shorter mute = %q", notice)
	}
	audit := h.Read(t, `SELECT actor, meta FROM audit_log WHERE action = 'incident.mute'`)
	if len(audit) != 1 || audit[0]["actor"] != "telegram" || !strings.Contains(audit[0]["meta"].(string),
		`"source_type":"test","source_id":"api","muted_until_ms":`+strconv.FormatInt(until.UnixMilli(), 10)) {
		t.Fatalf("audit = %v", audit)
	}
	// A longer mute replaces the line of the earlier one and keeps the rest of the message; the entities of the
	// replaced lines are left to Telegram (S16-TG-4).
	press.ID, press.Data = "m24", "m24:"+id
	press.Text = "🟠 API is down\n🔕 Muted until " + until.Format("15:04") + " by Ann (@ann)\n✅ Acknowledged by Bob"
	press.Entities = json.RawMessage(`[{"type":"bold","offset":0,"length":14},{"type":"mention","offset":40,"length":4}]`)
	tg.Press(press)
	answered(t, h, "m24")
	eventually(t, "the second edit", func() bool { return len(calls(t, h, "editMessageText")) == 2 })
	if edit := calls(t, h, "editMessageText")[1]; !strings.HasPrefix(edit.Text, "🟠 API is down\n✅ Acknowledged by Bob\n🔕 Muted until ") ||
		strings.Count(edit.Text, "🔕") != 1 || string(edit.Entities) != `[{"type":"bold","offset":0,"length":14}]` {
		t.Fatalf("second mute edit = %+v", edit)
	}
	want(t, s.Dev.Do(http.MethodPost, base+"/t-alert/resolve", map[string]any{"source_id": "api", "name": "API", "kind": "test_down", "severity": "warning"}), http.StatusOK, "")
	eventually(t, "the recovery", func() bool { return len(alerts(t, h, -100)) == 2 })
	if len(calls(t, h, "editMessageText")) != 2 || len(calls(t, h, "editMessageReplyMarkup")) != 0 {
		t.Fatal("the resolve edited the alert message")
	}
	press.ID, press.Data = "late", "a:"+id
	tg.Press(press)
	if notice := answered(t, h, "late"); notice != "Incident already resolved" {
		t.Fatalf("press after the resolve = %q", notice)
	}
	eventually(t, "the buttons removed", func() bool { return len(calls(t, h, "editMessageReplyMarkup")) == 1 })
	if k := calls(t, h, "editMessageReplyMarkup")[0]; string(k.ReplyMarkup) != `{"inline_keyboard":[]}` {
		t.Fatalf("keyboard = %s", k.ReplyMarkup)
	}
	if rows := h.Read(t, `SELECT 1 FROM incidents WHERE acked = 1`); len(rows) != 0 {
		t.Fatal("a press on a resolved incident acknowledged it")
	}
}
