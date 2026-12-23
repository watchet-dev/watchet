package telegram_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/notify"
	"github.com/watchet-dev/watchet/internal/hub/notify/telegram"
)

func TestS21_SCH_3_TelegramGetsOneFileWithTheTable(t *testing.T) {
	t.Parallel()
	var calls []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, method, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
		calls = append(calls, method)
		file, header, err := r.FormFile("document")
		if err != nil {
			t.Errorf("no file: %v", err)
			return
		}
		data, _ := io.ReadAll(file)
		caption := r.FormValue("caption")
		if header.Filename != "uptime.csv" || string(data) != "site\r\n" || r.FormValue("chat_id") != "42" || r.FormValue("parse_mode") != "MarkdownV2" {
			t.Errorf("file %q %q, chat %q", header.Filename, data, r.FormValue("chat_id"))
		}
		if n := len(utf16.Encode([]rune(caption))); n > 1024 || !strings.Contains(caption, "Report") ||
			!strings.HasSuffix(caption, "9%\n…\n[Open](https://hub.test/w/shop/reports?schedule=1)") {
			t.Errorf("a caption of %d units: %q", n, caption)
		}
		_, _ = io.WriteString(w, `{"ok":true,"result":{"message_id":7}}`)
	}))
	t.Cleanup(server.Close)
	n, err := telegram.New(server.Client(), server.URL)
	if err != nil {
		t.Fatal(err)
	}
	cfg := json.RawMessage(`{"bot_token":"123:` + strings.Repeat("a", 35) + `","chat_id":42}`)
	ref, err := n.SendRef(t.Context(), cfg, notify.Message{
		Event: "report", Title: "Report", Body: strings.Repeat("Shop.example: 99.9%\n", 100), URL: "https://hub.test/w/shop/reports?schedule=1",
		Report: &alerting.Attachment{Name: "uptime.csv", CSV: "site\r\n"},
	})
	if err != nil || ref != "7" || len(calls) != 1 || calls[0] != "sendDocument" {
		t.Errorf("ref %q, calls %v, %v", ref, calls, err)
	}
}
