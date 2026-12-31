package email

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/mail"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/notify"
)

func TestS15_MAIL_1_Config(t *testing.T) {
	t.Parallel()
	stored, err := Normalize(json.RawMessage(`{"to":[" ops@example.com ","Night@Example.com"]}`))
	if err != nil || string(stored) != `{"to":["ops@example.com","Night@Example.com"]}` {
		t.Fatalf("stored = %s, %v", stored, err)
	}
	eleven := make([]string, 11)
	for i := range eleven {
		eleven[i] = `"a` + string(rune('a'+i)) + `@example.com"`
	}
	for name, tc := range map[string]struct{ config, code string }{
		"none":      {`{"to":[]}`, "required"},
		"missing":   {`{}`, "required"},
		"eleven":    {`{"to":[` + strings.Join(eleven, ",") + `]}`, "too_many"},
		"named":     {`{"to":["Ops <ops@example.com>"]}`, "invalid"},
		"not email": {`{"to":["ops"]}`, "invalid"},
		"newline":   {`{"to":["ops@example.com\r\nBcc: x@example.com"]}`, "invalid"},
		"twice":     {`{"to":["ops@example.com","OPS@example.com"]}`, "duplicate"},
		"long":      {`{"to":["` + strings.Repeat("a", 250) + `@example.com"]}`, "invalid"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Normalize(json.RawMessage(tc.config))
			var field *notify.ConfigError
			if !errors.As(err, &field) || field.Code != tc.code {
				t.Fatalf("error = %v, want %s", err, tc.code)
			}
		})
	}
	if _, err := Normalize(json.RawMessage(`{"to":[` + strings.Join(eleven[:10], ",") + `]}`)); err != nil {
		t.Fatalf("ten addresses: %v", err)
	}
	if v := View(stored, true); strings.Contains(strings.Join(v["to"].([]string), ","), "ops@") {
		t.Fatalf("observer view = %v", v)
	}
}

func message() notify.Message {
	return notify.Message{
		Event: "opened", Severity: alerting.Critical, Title: "пример.рф не отвечает", Body: "Причина: HTTP 502\nС 14:05",
		URL: "https://watchet.example/w/a/incidents/1?x=<b>", Lang: "ru", Fields: map[string]string{"delivery_id": "d-1"},
	}
}

func server(security, user string) Server {
	return Server{Host: FakeHost, Port: 587, Security: security, User: user, Password: "smtp-secret-pw", From: "alerts@example.com"}
}

func TestS15_MAIL_2_Session(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	for _, tc := range []struct {
		mode, security, mechanism string
	}{
		{"starttls", "starttls", "PLAIN"},
		{"tls", "tls", "LOGIN"},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			f := NewFakeSMTP(t, tc.mode, tc.mechanism)
			to := []string{"ops@example.com", "night@example.com"}
			msg, err := Compose("alerts@example.com", to, message(), now)
			if err != nil {
				t.Fatal(err)
			}
			note, err := server(tc.security, "watchet").deliver(t.Context(), f.Network, to, msg)
			if err != nil || note != "" {
				t.Fatalf("deliver = %q, %v", note, err)
			}
			mails := f.Mails()
			if len(mails) != 1 || mails[0].From != "alerts@example.com" || strings.Join(mails[0].To, ",") != strings.Join(to, ",") ||
				mails[0].User != "watchet" || mails[0].Pass != "smtp-secret-pw" || mails[0].Hello != "example.com" {
				t.Fatalf("mails = %+v", mails)
			}
			checkMessage(t, mails[0].Data)
		})
	}

	f := NewFakeSMTP(t, "plain")
	if _, err := server("starttls", "").deliver(t.Context(), f.Network, []string{"ops@example.com"}, []byte("x")); err == nil ||
		!strings.Contains(err.Error(), "STARTTLS") {
		t.Fatalf("no STARTTLS = %v", err)
	}
	f = NewFakeSMTP(t, "tls")
	other := server("tls", "")
	other.Host = "other.test"
	if _, err := other.deliver(t.Context(), f.Network, []string{"ops@example.com"}, []byte("x")); err == nil {
		t.Fatal("a certificate for another host was accepted")
	}
	f = NewFakeSMTP(t, "tls")
	if _, err := server("tls", "watchet").deliver(t.Context(), f.Network, []string{"ops@example.com"}, []byte("x")); err == nil ||
		!strings.Contains(err.Error(), "authentication") {
		t.Fatalf("no AUTH offered = %v", err)
	}
}

func checkMessage(t *testing.T, data string) {
	t.Helper()
	m, err := mail.ReadMessage(strings.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	subject, err := new(mime.WordDecoder).DecodeHeader(m.Header.Get("Subject"))
	if err != nil || subject != "пример.рф не отвечает" {
		t.Fatalf("subject = %q, %v", subject, err)
	}
	for name, want := range map[string]string{
		"From": `"Watchet" <alerts@example.com>`, "To": "<ops@example.com>, <night@example.com>",
		"Auto-Submitted": "auto-generated", "X-Watchet-Delivery": "d-1", "Date": "Wed, 04 Mar 2026 05:06:07 +0000",
	} {
		if got := m.Header.Get(name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	if id := m.Header.Get("Message-ID"); !strings.HasSuffix(id, "@example.com>") {
		t.Errorf("Message-ID = %q", id)
	}
	kind, params, err := mime.ParseMediaType(m.Header.Get("Content-Type"))
	if err != nil || kind != "multipart/alternative" {
		t.Fatalf("content type %q, %v", kind, err)
	}
	parts := multipart.NewReader(m.Body, params["boundary"])
	var texts []string
	for {
		p, err := parts.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(p)
		texts = append(texts, p.Header.Get("Content-Type")+"\n"+string(body))
	}
	if len(texts) != 2 {
		t.Fatalf("parts = %d", len(texts))
	}
	plain, html := texts[0], texts[1]
	for _, want := range []string{
		"text/plain; charset=utf-8", "пример.рф не отвечает", "Причина: HTTP 502", "С 14:05",
		"Открыть в Watchet: https://watchet.example/w/a/incidents/1?x=<b>",
	} {
		if !strings.Contains(plain, want) {
			t.Errorf("text part lacks %q:\n%s", want, plain)
		}
	}
	for _, want := range []string{
		"text/html; charset=utf-8", `<html lang="ru">`, "#dc2626", "<p", "Причина: HTTP 502",
		`href="https://watchet.example/w/a/incidents/1?x=%3cb%3e"`, ">Открыть в Watchet</a>",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("HTML part lacks %q:\n%s", want, html)
		}
	}
}

// TestS15_MAIL_2_PathIsNoLink leaves out the link of a hub without a public URL: a path a mail client cannot open.
func TestS15_MAIL_2_PathIsNoLink(t *testing.T) {
	t.Parallel()
	m := message()
	m.URL = "/w/a/sites/1"
	raw, err := Compose("alerts@example.com", []string{"ops@example.com"}, m, time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC))
	if err != nil || strings.Contains(string(raw), "/w/a/sites/1") || strings.Contains(string(raw), "Watchet</a>") {
		t.Fatalf("a path became a link: %v\n%s", err, raw)
	}
}

// TestS15_MAIL_2_RetryKeepsTheMessageID composes one delivery twice, as a retry does: the Message-ID stays the same,
// so a mail client can fold a second copy into the first, and a long Russian title and ten long addresses still
// give header lines a strict server accepts.
func TestS15_MAIL_2_RetryKeepsTheMessageID(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	m := message()
	m.Title = strings.TrimSpace(strings.Repeat("Сайт не отвечает ", 12))
	to := make([]string, 10)
	for i := range to {
		to[i] = fmt.Sprintf("night-shift-%d@%sexample.com", i, strings.Repeat("mail-relay.", 12))
	}
	first, err := Compose("alerts@example.com", to, m, now)
	if err != nil {
		t.Fatal(err)
	}
	again, err := Compose("alerts@example.com", to, m, now)
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]string, 2)
	for i, raw := range [][]byte{first, again} {
		head, _, _ := strings.Cut(string(raw), "\r\n\r\n")
		for line := range strings.SplitSeq(head, "\r\n") {
			if len(line) > 998 {
				t.Fatalf("header line of %d characters: %.80s…", len(line), line)
			}
		}
		parsed, err := mail.ReadMessage(bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		subject, err := new(mime.WordDecoder).DecodeHeader(parsed.Header.Get("Subject"))
		if err != nil || subject != m.Title {
			t.Fatalf("subject = %q, %v", subject, err)
		}
		if list, err := parsed.Header.AddressList("To"); err != nil || len(list) != 10 {
			t.Fatalf("To = %v, %v", list, err)
		}
		ids[i] = parsed.Header.Get("Message-ID")
	}
	if ids[0] != "<d-1@example.com>" || ids[1] != ids[0] {
		t.Fatalf("Message-IDs = %q", ids)
	}
	m.Fields = nil
	test, err := Compose("alerts@example.com", to[:1], m, now)
	if err != nil || bytes.Contains(test, []byte("<d-1@")) || !bytes.Contains(test, []byte("@example.com>\r\n")) {
		t.Fatalf("a test message without a delivery: %v\n%.400s", err, test)
	}
}

func TestS15_MAIL_3_Failures(t *testing.T) {
	t.Parallel()
	f := NewFakeSMTP(t, "starttls")
	f.Refuse["gone@example.com"] = "550 5.1.1 no such user"
	to := []string{"gone@example.com", "ops@example.com"}
	note, err := server("starttls", "").deliver(t.Context(), f.Network, to, []byte("Subject: x\r\n\r\nx\r\n"))
	if err != nil || note != "email: refused 1 of 2 recipients: 550 5.1.1 no such user" ||
		len(f.Mails()) != 1 || strings.Join(f.Mails()[0].To, ",") != "ops@example.com" {
		t.Fatalf("partly refused = %q, %v, %+v", note, err, f.Mails())
	}
	_, err = server("starttls", "").deliver(t.Context(), f.Network, []string{"gone@example.com"}, []byte("x"))
	var answer *SMTPError
	if !errors.As(err, &answer) || !answer.Permanent() || err.Error() != "email: 550 5.1.1 no such user" {
		t.Fatalf("all refused = %v", err)
	}

	busy := NewFakeSMTP(t, "starttls")
	busy.MailReply = "451 4.3.0 try again later"
	_, err = server("starttls", "").deliver(t.Context(), busy.Network, []string{"ops@example.com"}, []byte("x"))
	if !errors.As(err, &answer) || answer.Permanent() || answer.Code != 451 {
		t.Fatalf("4xx = %v", err)
	}

	denied := NewFakeSMTP(t, "starttls", "PLAIN")
	denied.AuthReply = "535 5.7.8 bad credentials for watchet smtp-secret-pw"
	_, err = server("starttls", "watchet").deliver(t.Context(), denied.Network, []string{"ops@example.com"}, []byte("x"))
	if !errors.As(err, &answer) || !answer.Permanent() || strings.Contains(err.Error(), "smtp-secret-pw") ||
		strings.Contains(err.Error(), "watchet") {
		t.Fatalf("auth refused = %v", err)
	}
}
