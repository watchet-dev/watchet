package telegram

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/watchet-dev/watchet/internal/hub/alerttext"
	"github.com/watchet-dev/watchet/internal/hub/notify"
)

// Button is an inline button that sends its data back to the bot.
type Button struct {
	Text string `json:"text"`
	Data string `json:"callback_data"`
}

// Keyboard is the inline keyboard of a message; one without rows removes the buttons.
type Keyboard struct {
	Rows [][]Button `json:"inline_keyboard"`
}

// Press actions in a button's data (S16-TG-1).
const (
	ActionAck  = "a"
	ActionMute = "m"
)

// MuteHours are the mutes a message offers.
var MuteHours = []int{1, 8, 24}

// Actions is the keyboard of an alert's message in the channel's language: Acknowledge when ack, the mutes when
// mute. delivery is the outbox row the message was sent for.
func Actions(lang, delivery string, ack, mute bool) Keyboard {
	l := alerttext.New(lang, "")
	k := Keyboard{Rows: [][]Button{}}
	if ack {
		k.Rows = append(k.Rows, []Button{{Text: l.AckButton(), Data: ActionAck + ":" + delivery}})
	}
	if mute {
		row := make([]Button, 0, len(MuteHours))
		for _, h := range MuteHours {
			row = append(row, Button{Text: l.MuteButton(h), Data: ActionMute + strconv.Itoa(h) + ":" + delivery})
		}
		k.Rows = append(k.Rows, row)
	}
	return k
}

// Press is a button's data read back: the action, the hours of a mute and the delivery.
type Press struct {
	Action   string
	Hours    int
	Delivery string
}

// ParsePress reads a button's data; ok is false for data the hub did not write.
func ParsePress(data string) (Press, bool) {
	head, delivery, found := strings.Cut(data, ":")
	if !found || delivery == "" || len(delivery) > 64 {
		return Press{}, false
	}
	if head == ActionAck {
		return Press{Action: ActionAck, Delivery: delivery}, true
	}
	for _, h := range MuteHours {
		if head == ActionMute+strconv.Itoa(h) {
			return Press{Action: ActionMute, Hours: h, Delivery: delivery}, true
		}
	}
	return Press{}, false
}

// alertActions is the keyboard a hub bot message of an open incident gets (S16-TG-1); ok is false for any other
// message.
func (n *Notifier) alertActions(m notify.Message) (Keyboard, bool) {
	delivery := ""
	if m.Fields != nil {
		delivery = m.Fields["delivery_id"]
	}
	switch {
	case delivery == "", m.Incident == nil, m.Incident.ResolvedAt != nil:
		return Keyboard{}, false
	case m.Event != "opened" && m.Event != "escalated" && m.Event != "reminder":
		return Keyboard{}, false
	}
	mute := m.Source != nil && n.mutable != nil && n.mutable(m.Source.Type)
	return Actions(m.Lang, delivery, true, mute), true
}

// Callback is a press of an inline button (S16-TG-2).
type Callback struct {
	ID      string `json:"id"`
	From    User   `json:"from"`
	Message *Sent  `json:"message"`
	Data    string `json:"data"`
}

// Sent is the bot's message a pressed button belongs to. Date 0 marks one Telegram no longer shows the bot: its
// text and entities are missing.
type Sent struct {
	MessageID   int64           `json:"message_id"`
	Date        int64           `json:"date"`
	Chat        Chat            `json:"chat"`
	Text        string          `json:"text"`
	Entities    json.RawMessage `json:"entities"`
	ReplyMarkup *Keyboard       `json:"reply_markup"`
}

// AnswerCallback ends a button's loading state, with a short notice when text is not empty.
func (n *Notifier) AnswerCallback(ctx context.Context, token, id, text string) error {
	return n.call(ctx, config{token: token}, "answerCallbackQuery", struct {
		ID   string `json:"callback_query_id"`
		Text string `json:"text,omitempty"`
	}{id, text}, nil)
}

// EditMessage replaces the text of a bot message, keeping its formatting entities, and its buttons.
func (n *Notifier) EditMessage(ctx context.Context, token string, chat, message int64, text string, entities json.RawMessage, keyboard Keyboard) error {
	if len(entities) == 0 {
		entities = json.RawMessage("[]")
	}
	return n.call(ctx, config{token: token, chat: chat}, "editMessageText", struct {
		ChatID                int64           `json:"chat_id"`
		MessageID             int64           `json:"message_id"`
		Text                  string          `json:"text"`
		Entities              json.RawMessage `json:"entities"`
		DisableWebPagePreview bool            `json:"disable_web_page_preview"`
		ReplyMarkup           Keyboard        `json:"reply_markup"`
	}{chat, message, text, entities, true, keyboard}, nil)
}

// EditKeyboard replaces the buttons of a bot message; a keyboard without rows removes them.
func (n *Notifier) EditKeyboard(ctx context.Context, token string, chat, message int64, keyboard Keyboard) error {
	return n.call(ctx, config{token: token, chat: chat}, "editMessageReplyMarkup", struct {
		ChatID      int64    `json:"chat_id"`
		MessageID   int64    `json:"message_id"`
		ReplyMarkup Keyboard `json:"reply_markup"`
	}{chat, message, keyboard}, nil)
}
