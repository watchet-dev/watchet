package telegram_test

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/egress"
	"github.com/watchet-dev/watchet/internal/hub/notify"
	"github.com/watchet-dev/watchet/internal/hub/notify/telegram"
)

const token = "123:" + "abcdefghijklmnopqrstuvwxyz_123456"

func config(chat string) json.RawMessage {
	return json.RawMessage(`{"bot_token":"` + token + `","chat_id":` + chat + `}`)
}

func TestS1_TG_1_Config(t *testing.T) {
	t.Parallel()
	for _, chat := range []string{`-9223372036854775808`, `"9223372036854775807"`, `"@hello_1"`} {
		if err := telegram.ValidateConfig(config(chat)); err != nil {
			t.Errorf("valid chat %s: %v", chat, err)
		}
	}
	for _, raw := range []json.RawMessage{
		config(`9223372036854775808`), config(`"@abc"`), config(`1e1`), config(`null`),
		json.RawMessage(`{"bot_token":"wrong","chat_id":1}`),
		json.RawMessage(`{"bot_token":"` + token + `","chat_id":1,"extra":true}`),
		json.RawMessage(`{"Bot_Token":"` + token + `","chat_id":1}`),
	} {
		if err := telegram.ValidateConfig(raw); err == nil || strings.Contains(err.Error(), token) {
			t.Fatal("invalid config must return a safe validation error")
		}
	}
}

func TestS1_TG_2_APIURL(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{"", "https://api.telegram.org/bot-api/", "http://127.0.0.1:4321", "http://[::1]", "http://localhost"} {
		if _, err := telegram.NormalizeAPIURL(raw); err != nil {
			t.Errorf("valid URL %q: %v", raw, err)
		}
	}
	for _, raw := range []string{"/api", "http://192.168.1.1", "http://telegram.org", "https://", "https://u:p@host", "https://host?query", "https://host#fragment", "https://host:65536"} {
		if _, err := telegram.NormalizeAPIURL(raw); err == nil {
			t.Errorf("accepted %q", raw)
		}
	}
}

func TestS1_TG_2_S1_TG_3_GoldenRequests(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("testdata/requests.json")
	if err != nil {
		t.Fatal(err)
	}
	var golden map[string]json.RawMessage
	if err := json.Unmarshal(raw, &golden); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, event string
		severity    alerting.Severity
	}{
		{"opened", "opened", alerting.Warning},
		{"escalated", "escalated", alerting.Critical},
		{"opened_info", "opened", alerting.Info},
		{"resolved", "resolved", alerting.Info},
		{"reminder", "reminder", alerting.Info},
		{"point", "point", alerting.Info},
		{"test", "test", alerting.Info},
		{"summary", "summary", alerting.Info},
	} {
		t.Run(tc.name, func(t *testing.T) {
			requests := make(chan []byte, 1)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/api/bot"+token+"/sendMessage" || r.Header.Get("Content-Type") != "application/json" {
					t.Error("incorrect Telegram request method, path, or content type")
				}
				body, err := io.ReadAll(r.Body)
				if err != nil {
					t.Error(err)
				}
				requests <- body
				_, _ = io.WriteString(w, `{"ok":true,"result":{"message_id":1}}`)
			}))
			defer server.Close()
			n, err := telegram.New(server.Client(), server.URL+"/api/")
			if err != nil {
				t.Fatal(err)
			}
			err = n.Send(t.Context(), config(`"@hello_1"`), notify.Message{
				Event: tc.event, Severity: tc.severity, Title: "A *title*_",
				Body: "_*[]()~`>#+-=|{}.!\\\nline 2", URL: "https://watchet.test/a)\\b",
			})
			if err != nil {
				t.Fatal(err)
			}
			var actual, expected map[string]any
			if err := json.Unmarshal(<-requests, &actual); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(golden[tc.name], &expected); err != nil {
				t.Fatal(err)
			}
			if len(actual) != len(expected) {
				t.Fatalf("payload field count = %d, want %d", len(actual), len(expected))
			}
			for key, want := range expected {
				if actual[key] != want {
					t.Errorf("%s = %q, want %q", key, actual[key], want)
				}
			}
		})
	}
}

func TestS1_TG_3_UTF16Truncation(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ title, body string }{
		{"A", strings.Repeat("😀!", 4096)},
		{strings.Repeat("😀!", 4096), "B"},
	} {
		text := telegram.Render(notify.Message{Event: "test", Title: tc.title, Body: tc.body, URL: "https://watchet.test"})
		if units := len(utf16.Encode([]rune(text))); units > 4096 || units < 4092 || !strings.HasSuffix(text, "…") {
			t.Fatalf("truncated text = %d UTF-16 units, suffix ellipsis = %v", units, strings.HasSuffix(text, "…"))
		}
		if strings.HasSuffix(text, `\…`) || strings.Count(text, "*") != 2 {
			t.Fatal("truncation broke MarkdownV2")
		}
	}
}

func TestS1_TG_4_Responses(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		status int
		body   string
		want   string
		delay  time.Duration
	}{
		{401, `{"ok":false,"description":"Unauthorized ` + token + `"}`, "telegram: 401 Unauthorized ***", 0},
		{429, `{"ok":false,"description":"Too Many Requests","parameters":{"retry_after":90}}`, "telegram: 429 Too Many Requests", 90 * time.Second},
		{200, `{"ok":false,"description":"` + strings.Repeat("★", 100) + `"}`, "telegram: 200 " + strings.Repeat("★", 66), 0},
		{500, `untrusted HTML`, "telegram: 500", 0},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(tc.status)
			_, _ = io.WriteString(w, tc.body)
		}))
		n, err := telegram.New(server.Client(), server.URL)
		if err != nil {
			server.Close()
			t.Fatal(err)
		}
		err = n.Send(t.Context(), config(`-1001234567`), notify.Message{Event: "test", Title: "Test"})
		server.Close()
		if err == nil || err.Error() != tc.want {
			t.Fatalf("incorrect response error for HTTP %d", tc.status)
		}
		var retry interface{ RetryAfter() time.Duration }
		if tc.delay != 0 && (!errors.As(err, &retry) || retry.RetryAfter() != tc.delay) {
			t.Fatal("retry_after missing")
		}
	}
}

func TestS1_OUT_9_TelegramTransportError(t *testing.T) {
	t.Parallel()
	client := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		return nil, &url.Error{Op: "dial", URL: r.URL.String(), Err: errors.New("unreachable " + token)}
	})}
	n, err := telegram.New(client, "https://api.telegram.org")
	if err != nil {
		t.Fatal(err)
	}
	err = n.Send(t.Context(), config(`"@hello_1"`), notify.Message{Title: "Test"})
	var urlErr *url.Error
	if err == nil || errors.As(err, &urlErr) || err.Error() != "telegram: Post dial: unreachable ***" {
		t.Fatal("transport error retained URL/secret or omitted the dial failure")
	}
}

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestS1_OUT_9_EgressRefusalRetainsSafeCause(t *testing.T) {
	t.Parallel()
	client := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		return nil, &url.Error{Op: "dial", URL: r.URL.String(), Err: egress.ErrNotAllowed}
	})}
	n, err := telegram.New(client, "https://api.telegram.org")
	if err != nil {
		t.Fatal(err)
	}
	err = n.Send(t.Context(), config(`"@hello_1"`), notify.Message{Title: "Test"})
	var urlErr *url.Error
	if !errors.Is(err, egress.ErrNotAllowed) || errors.As(err, &urlErr) || strings.Contains(err.Error(), token) {
		t.Fatal("egress refusal lost its safe classification or retained the request URL")
	}
}
