package telegram_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/notify"
	"github.com/watchet-dev/watchet/internal/hub/notify/telegram"
)

// TestS16_TG_1_ButtonsOnlyOnOpenIncidentsOfTheHubBot checks which messages carry buttons: an open incident's
// message through the hub's bot gets Acknowledge, and the mutes only when its object can be muted; a resolve, a
// test and a channel with its own bot get none. The message_id comes back as the delivery's ref.
func TestS16_TG_1_ButtonsOnlyOnOpenIncidentsOfTheHubBot(t *testing.T) {
	t.Parallel()
	var markups []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var sent struct {
			ReplyMarkup json.RawMessage `json:"reply_markup"`
		}
		_ = json.Unmarshal(body, &sent)
		markups = append(markups, string(sent.ReplyMarkup))
		_, _ = io.WriteString(w, `{"ok":true,"result":{"message_id":321}}`)
	}))
	defer srv.Close()
	n, err := telegram.New(srv.Client(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	n.UseHubBot(func() string { return token })
	n.UseMutable(func(source string) bool { return source == "server" })
	hub := json.RawMessage(`{"hub_bot":true,"bot_id":123,"chat_id":-100,"chat_title":"Ops"}`)
	resolved := time.Date(2026, 1, 1, 1, 0, 0, 0, time.UTC)
	message := func(event, source string, resolvedAt *time.Time) notify.Message {
		return notify.Message{
			Event: event, Severity: alerting.Critical, Title: "web is offline", Lang: "ru",
			Fields: map[string]string{"delivery_id": "D1"},
			Source: &alerting.MessageSource{Type: source, ID: "web"}, Incident: &alerting.MessageIncident{ID: "I1", ResolvedAt: resolvedAt},
		}
	}
	for _, tc := range []struct {
		name   string
		config json.RawMessage
		m      notify.Message
		want   string
	}{
		{
			"server", hub, message("opened", "server", nil),
			`{"inline_keyboard":[[{"text":"✅ Принять","callback_data":"a:D1"}],[{"text":"🔕 1 ч","callback_data":"m1:D1"},` +
				`{"text":"🔕 8 ч","callback_data":"m8:D1"},{"text":"🔕 24 ч","callback_data":"m24:D1"}]]}`,
		},
		{"hub incident", hub, message("reminder", "hub", nil), `{"inline_keyboard":[[{"text":"✅ Принять","callback_data":"a:D1"}]]}`},
		{"resolve", hub, message("resolved", "server", &resolved), ``},
		{"test", hub, notify.Message{Event: "test", Title: "Test", Fields: map[string]string{"delivery_id": "D2"}}, ``},
		{"own bot", config("-100"), message("opened", "server", nil), ``},
	} {
		ref, err := n.SendRef(t.Context(), tc.config, tc.m)
		if err != nil || ref != "321" {
			t.Fatalf("%s: ref %q, %v", tc.name, ref, err)
		}
		if got := markups[len(markups)-1]; got != tc.want {
			t.Errorf("%s: keyboard %s", tc.name, got)
		}
	}
}

// TestS16_TG_2_PressData checks that only the data the hub writes reads back as a press.
func TestS16_TG_2_PressData(t *testing.T) {
	t.Parallel()
	for data, want := range map[string]telegram.Press{
		"a:D1":   {Action: "a", Delivery: "D1"},
		"m8:D1":  {Action: "m", Hours: 8, Delivery: "D1"},
		"m24:D1": {Action: "m", Hours: 24, Delivery: "D1"},
	} {
		if got, ok := telegram.ParsePress(data); !ok || got != want {
			t.Errorf("%s = %+v, %v", data, got, ok)
		}
	}
	for _, data := range []string{"", "a", "a:", "m2:D1", "m+8:D1", "x:D1", "m8", "a:" + strings.Repeat("x", 65)} {
		if _, ok := telegram.ParsePress(data); ok {
			t.Errorf("%q read as a press", data)
		}
	}
}
