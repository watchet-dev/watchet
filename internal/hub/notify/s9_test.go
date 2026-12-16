package notify

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

func (f fixture) locale(id, lang, tz string) {
	f.t.Helper()
	f.write(func(tx *db.Tx) error {
		_, err := tx.ExecContext(f.t.Context(), "UPDATE notification_channels SET lang = ?, tz = ? WHERE id = ?", lang, tz, id)
		return err
	})
}

func TestS9_MSG_4_TestNotificationInChannelLanguage(t *testing.T) {
	t.Parallel()
	f := setup(t)
	f.channel("a", true, `{}`)
	f.locale("a", "ru", "Europe/Moscow")
	var sent Message
	s := f.sender(func(_ context.Context, _ json.RawMessage, m Message) error { sent = m; return nil }, Network{})
	result, err := s.TestSend(t.Context(), nil, "a", nil)
	if err != nil || !result.OK {
		t.Fatalf("test send = %+v, %v", result, err)
	}
	body := "Watchet может присылать оповещения в этот чат.\nЯзык: русский\nЧасовой пояс: Europe/Moscow, сейчас 03:00"
	if sent.Title != "Тестовое уведомление" || sent.Body != body || sent.Lang != "ru" || sent.Event != "test" {
		t.Fatalf("test message = %+v", sent)
	}
	var title string
	if err := f.db.Reader().QueryRowContext(t.Context(), "SELECT title FROM notifications_log WHERE event = 'test'").Scan(&title); err != nil || title != sent.Title {
		t.Fatalf("stored title %q, %v", title, err)
	}
}

func TestS9_MSG_4_SummaryInChannelLanguage(t *testing.T) {
	t.Parallel()
	f := setup(t)
	f.channel("a", true, `{}`)
	f.locale("a", "ru", "UTC")
	var sent []Message
	s := f.sender(func(_ context.Context, _ json.RawMessage, m Message) error {
		sent = append(sent, m)
		return nil
	}, Network{})
	for i := range 22 {
		f.queue(fmt.Sprintf("row %02d", i), nil, "a", "opened", 0)
	}
	s.pass(t.Context())
	f.clock.Advance(rateWindow)
	s.pass(t.Context())
	if len(sent) != 21 {
		t.Fatalf("sent %d messages", len(sent))
	}
	summary := sent[20]
	if summary.Event != "summary" || summary.Title != "Другие оповещения" || summary.Body != "Ещё 2 оповещения: row 20, row 21" || summary.Lang != "ru" {
		t.Fatalf("summary = %+v", summary)
	}
}

type forbidden struct{}

const blocked = "telegram: 403 Forbidden: bot was blocked by the user"

func (forbidden) Error() string   { return blocked }
func (forbidden) Permanent() bool { return true }

func TestS9_CH_4_PermanentFailureIsNotRetried(t *testing.T) {
	t.Parallel()
	f := setup(t)
	f.channel("a", true, `{}`)
	f.queue("row", nil, "a", "opened", 0)
	calls := 0
	s := f.sender(func(context.Context, json.RawMessage, Message) error {
		calls++
		return forbidden{}
	}, Network{})
	s.pass(t.Context())
	f.clock.Advance(rateWindow)
	s.pass(t.Context())
	if r := f.status("row"); calls != 1 || r.state != "failed" || r.attempts != 1 || r.next != 0 || r.detail != blocked {
		t.Fatalf("calls %d, result %+v", calls, r)
	}
	var status, detail string
	err := f.db.Reader().QueryRowContext(t.Context(), "SELECT last_status, last_error FROM notification_channels WHERE id = 'a'").Scan(&status, &detail)
	if err != nil || status != "failed" || detail != blocked {
		t.Fatalf("channel result: %s %s %v", status, detail, err)
	}
}
