// Package notify delivers durable alert notifications.
package notify

import (
	"context"
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/watchet-dev/watchet/internal/hub/alerting"
)

// Message is the immutable payload stored when the engine queues a delivery.
type Message = alerting.Message

// Notifier sends one message using the decrypted configuration of a channel.
type Notifier interface {
	Kind() string
	Send(ctx context.Context, cfg json.RawMessage, m Message) error
}

// RefSender is a Notifier that reports the ID the service gave a sent message, such as a Telegram message_id. The
// sender uses SendRef in place of Send and keeps the ID with the delivery (S16-TG-1).
type RefSender interface {
	SendRef(ctx context.Context, cfg json.RawMessage, m Message) (string, error)
}

// RateExempt is a Notifier with messages that must not be collapsed into the rate limit's summary (S1-OUT-6), such
// as a Pushover recovery that cancels its incident's emergency repeats (S16-PO-4). The sender sends such a row even
// when the channel is over the limit.
type RateExempt interface {
	RateExempt(cfg json.RawMessage, m Message) bool
}

// rateExempt tells whether n asks for the row with this body to go out over the rate limit.
func rateExempt(n Notifier, cfg json.RawMessage, body string) bool {
	e, ok := n.(RateExempt)
	if !ok {
		return false
	}
	var m Message
	return json.Unmarshal([]byte(body), &m) == nil && e.RateExempt(cfg, m)
}

func truncate(s string, limit int) string {
	s = strings.ToValidUTF8(s, "�")
	if len(s) <= limit {
		return s
	}
	for limit > 0 && !utf8.RuneStart(s[limit]) {
		limit--
	}
	return s[:limit]
}

// Icon is the emoji that starts a message in a chat service: the severity of an opened or escalated alert, else
// the event.
func Icon(m Message) string {
	switch m.Event {
	case "opened", "escalated":
		switch m.Severity {
		case alerting.Critical:
			return "🔴"
		case alerting.Warning:
			return "🟠"
		default:
			return "🔵"
		}
	case "resolved":
		return "✅"
	case "reminder":
		return "🔁"
	case "test":
		return "🧪"
	case "summary":
		return "📋"
	default:
		return "ℹ️"
	}
}
