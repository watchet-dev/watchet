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
