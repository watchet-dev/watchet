package email_test

import (
	"encoding/base64"
	"io"
	"mime"
	"mime/multipart"
	"net/mail"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/notify"
	"github.com/watchet-dev/watchet/internal/hub/notify/email"
)

func TestS21_SCH_3_EmailCarriesTheFile(t *testing.T) {
	t.Parallel()
	file := "site\r\n" + strings.Repeat("Магазин\r\n", 40)
	raw, err := email.Compose("hub@example.com", []string{"client@example.com"}, notify.Message{
		Event: "report", Title: "Report", Body: "Shop: 99.9%", Report: &alerting.Attachment{Name: "uptime.csv", CSV: file},
	}, time.Unix(0, 0))
	if err != nil {
		t.Fatal(err)
	}
	m, err := mail.ReadMessage(strings.NewReader(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	kind, params, err := mime.ParseMediaType(m.Header.Get("Content-Type"))
	if err != nil || kind != "multipart/mixed" {
		t.Fatalf("content type %q, %v", kind, err)
	}
	parts := multipart.NewReader(m.Body, params["boundary"])
	text, err := parts.NextPart()
	if err != nil || !strings.HasPrefix(text.Header.Get("Content-Type"), "multipart/alternative") {
		t.Fatalf("first part %v, %v", text, err)
	}
	if body, _ := io.ReadAll(text); !strings.Contains(string(body), "Shop: 99.9%") {
		t.Errorf("no table in the text: %s", body)
	}
	attached, err := parts.NextPart()
	if err != nil || attached.FileName() != "uptime.csv" {
		t.Fatalf("second part %v, %v", attached, err)
	}
	if got, err := io.ReadAll(base64.NewDecoder(base64.StdEncoding, attached)); err != nil || string(got) != file {
		t.Errorf("the file = %q, %v", got, err)
	}
	if _, err := parts.NextPart(); err != io.EOF {
		t.Errorf("after the file: %v", err)
	}
}
