package hubbot

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/alerttext"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/notify"
	"github.com/watchet-dev/watchet/internal/hub/notify/telegram"
)

// Incidents acts on the incident of an alert from its buttons; the alert engine implements it.
type Incidents interface {
	AckFromChat(ctx context.Context, tx *db.Tx, scope *string, id string, by alerting.ChatUser) (alerting.PressResult, error)
	MuteFromChat(ctx context.Context, tx *db.Tx, scope *string, id string, until time.Time, by alerting.ChatUser) (alerting.PressResult, error)
}

// UseIncidents connects the buttons of alerts to the alert engine. Call it before Start.
func (s *Service) UseIncidents(i Incidents) { s.incidents = i }

// maxText is the length limit of a Telegram message, in UTF-16 units.
const maxText = 4096

// pressed is what a press did, for the answer and the edit.
type pressed struct {
	locale  alerttext.Locale
	repeat  bool // Telegram delivered this press before (S16-TG-6)
	refused bool // the press does not count here (S16-TG-2)
	result  alerting.PressResult
}

// press acts on a button of an alert (S16-TG-2…6). An error leaves the update unconfirmed, so Telegram sends it
// again; the press's ID then makes the second delivery change nothing.
func (s *Service) press(ctx context.Context, token string, c *telegram.Callback) error {
	p, ok := telegram.ParsePress(c.Data)
	if !ok || c.Message == nil {
		s.answer(ctx, token, c.ID, "")
		return nil
	}
	by := alerting.ChatUser{Name: presserName(c.From), TelegramID: c.From.ID}
	var out pressed
	err := s.db.Write(ctx, func(tx *db.Tx) error {
		out = pressed{locale: alerttext.New(alerttext.TelegramLang(c.From.LanguageCode), "")}
		fresh, err := recordPress(ctx, tx, c.ID)
		if err != nil || !fresh {
			out.repeat = true
			return err
		}
		sent, ok, err := s.pressTarget(ctx, tx, token, p.Delivery, c.Message, &out.locale)
		if err != nil || !ok || s.incidents == nil {
			out.refused = true
			return err
		}
		if p.Action == telegram.ActionAck {
			out.result, err = s.incidents.AckFromChat(ctx, tx, sent.WorkspaceID, *sent.IncidentID, by)
		} else {
			until := tx.Now().Add(time.Duration(p.Hours) * time.Hour)
			out.result, err = s.incidents.MuteFromChat(ctx, tx, sent.WorkspaceID, *sent.IncidentID, until, by)
		}
		return err
	})
	if err != nil {
		return err
	}
	s.show(ctx, token, c, p, out, by)
	return nil
}

// pressTarget checks a press against the delivery its button names (S16-TG-2): the message is the one the hub
// sent for it, in the channel's chat, and the channel is on and uses the current bot. locale becomes the channel's.
func (s *Service) pressTarget(ctx context.Context, tx *db.Tx, token, delivery string, m *telegram.Sent, locale *alerttext.Locale) (notify.SentMessage, bool, error) {
	sent, err := notify.SentByID(ctx, tx, delivery)
	if errors.Is(err, db.ErrNotFound) {
		return sent, false, nil
	}
	if err != nil || sent.ChannelID == nil || sent.IncidentID == nil {
		return sent, false, err
	}
	ch, err := pressChannel(ctx, tx, *sent.ChannelID)
	if errors.Is(err, db.ErrNotFound) {
		return sent, false, nil
	}
	if err != nil {
		return sent, false, err
	}
	*locale = alerttext.New(ch.Lang, ch.TZ)
	// A config the hub cannot read (a lost key) refuses the press like a foreign chat.
	plain, openErr := s.keys.Open(channelTable, configColumn, ch.ID, ch.Config)
	cfg, hub := telegram.ParseHubConfig(plain)
	ok := ch.Enabled && openErr == nil && hub && cfg.ChatID == m.Chat.ID && cfg.BotID == telegram.BotID(token) &&
		sent.Ref == strconv.FormatInt(m.MessageID, 10)
	return sent, ok, nil
}

// show answers a press and edits its message: the result's line at the end, and the buttons that still apply
// (S16-TG-3, S16-TG-4, S16-TG-5).
func (s *Service) show(ctx context.Context, token string, c *telegram.Callback, p telegram.Press, out pressed, by alerting.ChatUser) {
	l, now := out.locale, s.clock.Now()
	var notice, line string
	keyboard := currentKeyboard(c.Message)
	switch {
	case out.repeat:
	case out.refused || out.result.Outcome == alerting.PressGone:
		notice = l.PressRefused()
	case out.result.Outcome == alerting.PressResolved:
		notice, keyboard = l.PressResolved(), telegram.Keyboard{Rows: [][]telegram.Button{}}
	case p.Action == telegram.ActionAck:
		notice, keyboard = l.AckAlready(), withoutAck(keyboard)
		if out.result.Outcome == alerting.PressDone {
			notice, line = l.AckDone(), l.AckedBy(by.Name)
		}
	case out.result.Outcome == alerting.PressDone:
		notice, line = l.MuteDone(out.result.MutedUntil, now), l.MutedBy(out.result.MutedUntil, now, by.Name)
	default:
		notice = l.MuteAlready(out.result.MutedUntil, now)
	}
	call, cancel := clock.WithTimeout(ctx, s.clock, callTimeout)
	defer cancel()
	s.answer(call, token, c.ID, notice)
	m := c.Message
	text, entities := m.Text+"\n"+line, m.Entities
	if p.Action != telegram.ActionAck {
		text, entities = withMuteLine(m.Text, m.Entities, line)
	}
	var err error
	switch {
	case out.repeat || out.refused:
		return
	case line != "" && m.Date != 0 && m.Text != "" && len(utf16.Encode([]rune(text))) <= maxText:
		err = s.client.EditMessage(call, token, m.Chat.ID, m.MessageID, text, entities, keyboard)
	case !sameKeyboard(keyboard, currentKeyboard(m)):
		err = s.client.EditKeyboard(call, token, m.Chat.ID, m.MessageID, keyboard)
	}
	if err != nil {
		s.log.WarnContext(ctx, "the hub's Telegram bot could not update an alert after a button press", "error", err.Error())
	}
}

// withMuteLine is an alert's text with line in place of the mute line an earlier press added, so the message shows
// only the latest mute (S16-TG-4). The presses' lines are the run of acknowledge and mute lines at the end. Entities
// inside that run are dropped: Telegram marks the mentions in them again.
func withMuteLine(text string, entities json.RawMessage, line string) (string, json.RawMessage) {
	lines := strings.Split(text, "\n")
	start := len(lines)
	for start > 1 && (strings.HasPrefix(lines[start-1], alerttext.AckedMark) || strings.HasPrefix(lines[start-1], alerttext.MutedMark)) {
		start--
	}
	kept := slices.Clone(lines[:start])
	for _, l := range lines[start:] {
		if !strings.HasPrefix(l, alerttext.MutedMark) {
			kept = append(kept, l)
		}
	}
	if len(kept) == len(lines) {
		return text + "\n" + line, entities
	}
	end := len(utf16.Encode([]rune(strings.Join(lines[:start], "\n"))))
	return strings.Join(append(kept, line), "\n"), entitiesBefore(entities, end)
}

// entitiesBefore keeps the entities that end by offset, counted in UTF-16 code units as Telegram counts them.
func entitiesBefore(raw json.RawMessage, offset int) json.RawMessage {
	var all []json.RawMessage
	if json.Unmarshal(raw, &all) != nil {
		return nil
	}
	kept := make([]json.RawMessage, 0, len(all))
	for _, e := range all {
		var span struct{ Offset, Length int }
		if json.Unmarshal(e, &span) == nil && span.Offset+span.Length <= offset {
			kept = append(kept, e)
		}
	}
	out, err := json.Marshal(kept)
	if err != nil {
		return nil
	}
	return out
}

// answer ends the loading state of a button; a failure only costs the notice.
func (s *Service) answer(ctx context.Context, token, id, notice string) {
	if err := s.client.AnswerCallback(ctx, token, id, notice); err != nil {
		s.log.WarnContext(ctx, "the hub's Telegram bot could not answer a button press", "error", err.Error())
	}
}

// presserName is a Telegram user as the incident and the audit show them: "Ivan Petrov (@ivan)".
func presserName(u telegram.User) string {
	name, handle := clean(u.FirstName+" "+u.LastName), clean(u.Username)
	switch {
	case name != "" && handle != "":
		return name + " (@" + handle + ")"
	case handle != "":
		return "@" + handle
	case name != "":
		return name
	}
	return "Telegram " + strconv.FormatInt(u.ID, 10)
}

func currentKeyboard(m *telegram.Sent) telegram.Keyboard {
	if m.ReplyMarkup == nil {
		return telegram.Keyboard{Rows: [][]telegram.Button{}}
	}
	return *m.ReplyMarkup
}

// withoutAck drops the Acknowledge button and any row it leaves empty.
func withoutAck(k telegram.Keyboard) telegram.Keyboard {
	out := telegram.Keyboard{Rows: [][]telegram.Button{}}
	for _, row := range k.Rows {
		kept := make([]telegram.Button, 0, len(row))
		for _, b := range row {
			if p, ok := telegram.ParsePress(b.Data); !ok || p.Action != telegram.ActionAck {
				kept = append(kept, b)
			}
		}
		if len(kept) > 0 {
			out.Rows = append(out.Rows, kept)
		}
	}
	return out
}

func sameKeyboard(a, b telegram.Keyboard) bool {
	if len(a.Rows) != len(b.Rows) {
		return false
	}
	for i := range a.Rows {
		if len(a.Rows[i]) != len(b.Rows[i]) {
			return false
		}
		for j := range a.Rows[i] {
			if a.Rows[i][j] != b.Rows[i][j] {
				return false
			}
		}
	}
	return true
}
