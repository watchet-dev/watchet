package webhook_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/notify"
	"github.com/watchet-dev/watchet/internal/hub/notify/webhook"
)

func TestS21_SCH_3_WebhookGetsTheFields(t *testing.T) {
	t.Parallel()
	encode := func(m notify.Message) string {
		body, err := json.Marshal(webhook.NewPayload(m, time.Unix(0, 0)))
		if err != nil {
			t.Fatal(err)
		}
		return string(body)
	}
	m := notify.Message{Event: "report", Title: "Report"}
	if short := encode(m); !strings.Contains(short, `"event":"report"`) || strings.Contains(short, `"report":`) {
		t.Errorf("a summary = %s", short)
	}
	m.Report = &alerting.Attachment{CSV: "x", Data: json.RawMessage(`{"uptime":99.9}`)}
	if full := encode(m); !strings.Contains(full, `"report":{"uptime":99.9}`) {
		t.Errorf("a full report = %s", full)
	}
}
