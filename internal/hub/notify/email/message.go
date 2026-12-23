package email

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"html/template"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"net/textproto"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/alerttext"
	"github.com/watchet-dev/watchet/internal/hub/notify"
)

// oneLine turns a header value into one line of printable characters, so a title cannot add a header.
func oneLine(s string) string {
	return strings.Join(strings.FieldsFunc(s, func(r rune) bool { return unicode.IsControl(r) }), " ")
}

// accent is the color of the message's left edge, by event and severity.
func accent(m notify.Message) string {
	switch {
	case m.Event == "resolved":
		return "#16a34a"
	case m.Event == "test" || m.Event == "summary" || m.Event == "report":
		return "#64748b"
	case m.Severity == alerting.Critical:
		return "#dc2626"
	case m.Severity == alerting.Warning:
		return "#d97706"
	default:
		return "#2563eb"
	}
}

var page = template.Must(template.New("email").Parse(`<!DOCTYPE html>
<html lang="{{.Lang}}"><head><meta charset="utf-8"><title>{{.Title}}</title></head>
<body style="margin:0;padding:24px;background:#f4f5f7;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;color:#111827">
<table role="presentation" width="100%" cellspacing="0" cellpadding="0" style="max-width:560px;margin:0 auto;background:#ffffff;border-radius:8px;border-left:4px solid {{.Accent}}">
<tr><td style="padding:20px 24px">
<h1 style="margin:0 0 12px;font-size:18px;line-height:24px;font-weight:600">{{.Title}}</h1>
{{range .Lines}}<p style="margin:0 0 6px;font-size:14px;line-height:20px;color:#374151">{{.}}</p>
{{end}}{{if .URL}}<p style="margin:16px 0 0"><a href="{{.URL}}" style="display:inline-block;padding:8px 14px;border-radius:6px;background:#111827;color:#ffffff;font-size:14px;text-decoration:none">{{.Open}}</a></p>
{{end}}</td></tr></table>
<p style="max-width:560px;margin:12px auto 0;font-size:12px;color:#6b7280">Watchet</p>
</body></html>
`))

type pageData struct {
	Lang, Title, Accent, URL, Open string
	Lines                          []string
}

// plainText is the text part: the title, the body lines and the link.
func plainText(m notify.Message) string {
	var b strings.Builder
	b.WriteString(m.Title)
	b.WriteString("\n")
	if m.Body != "" {
		b.WriteString("\n" + m.Body + "\n")
	}
	if m.URL != "" {
		b.WriteString("\n" + alerttext.OpenLabel(m.Lang) + ": " + m.URL + "\n")
	}
	return b.String()
}

// deliveryID is an outbox row's ID as it may stand in a Message-ID.
var deliveryID = regexp.MustCompile(`^[0-9A-Za-z-]{1,64}$`)

// messageID is the delivery's ID, so a retry of the same delivery keeps its Message-ID and a mail client can fold
// a second copy into the first; a test message, which has no delivery, gets a random one.
func messageID(delivery string) (string, error) {
	if deliveryID.MatchString(delivery) {
		return delivery, nil
	}
	id := make([]byte, 12)
	if _, err := rand.Read(id); err != nil {
		return "", err
	}
	return hex.EncodeToString(id), nil
}

// Compose builds the message (S15-MAIL-2): headers, a plain text part and an HTML part.
func Compose(from string, to []string, m notify.Message, now time.Time) ([]byte, error) {
	m.URL = notify.Link(m.URL)
	var out bytes.Buffer
	body := multipart.NewWriter(&out)
	id, err := messageID(m.Fields["delivery_id"])
	if err != nil {
		return nil, err
	}
	_, domain, _ := strings.Cut(from, "@")
	content := `multipart/alternative; boundary="` + body.Boundary() + `"`
	var files bytes.Buffer
	mixed := multipart.NewWriter(&files)
	if m.Report != nil {
		if _, err := mixed.CreatePart(textproto.MIMEHeader{"Content-Type": {content}}); err != nil {
			return nil, err
		}
		content = `multipart/mixed; boundary="` + mixed.Boundary() + `"`
	}
	recipients := make([]string, len(to))
	for i, address := range to {
		recipients[i] = (&mail.Address{Address: address}).String()
	}
	// Long headers are folded, an address or an encoded word per line: a line over 998 characters is refused by
	// a strict server with a 5xx, which fails the delivery at once.
	headers := [][2]string{
		{"From", (&mail.Address{Name: "Watchet", Address: from}).String()},
		{"To", strings.Join(recipients, ",\r\n ")},
		{"Subject", strings.ReplaceAll(mime.QEncoding.Encode("utf-8", oneLine(m.Title)), "?= =?", "?=\r\n =?")},
		{"Date", now.Format(time.RFC1123Z)},
		{"Message-ID", "<" + id + "@" + domain + ">"},
		{"MIME-Version", "1.0"},
		{"Auto-Submitted", "auto-generated"},
		{"Content-Type", content},
	}
	if delivery := m.Fields["delivery_id"]; delivery != "" {
		headers = append(headers, [2]string{"X-Watchet-Delivery", oneLine(delivery)})
	}
	var head bytes.Buffer
	for _, h := range headers {
		head.WriteString(h[0] + ": " + h[1] + "\r\n")
	}
	head.WriteString("\r\n")

	data := pageData{
		Lang: m.Lang, Title: m.Title, Accent: accent(m), URL: m.URL, Open: alerttext.OpenLabel(m.Lang),
	}
	if data.Lang == "" {
		data.Lang = "en"
	}
	if m.Body != "" {
		data.Lines = strings.Split(m.Body, "\n")
	}
	var html bytes.Buffer
	if err := page.Execute(&html, data); err != nil {
		return nil, err
	}
	for _, part := range []struct{ kind, text string }{{"text/plain", plainText(m)}, {"text/html", html.String()}} {
		w, err := body.CreatePart(textproto.MIMEHeader{
			"Content-Type":              {part.kind + "; charset=utf-8"},
			"Content-Transfer-Encoding": {"quoted-printable"},
		})
		if err != nil {
			return nil, err
		}
		qp := quotedprintable.NewWriter(w)
		if _, err := qp.Write([]byte(strings.ReplaceAll(part.text, "\n", "\r\n"))); err != nil {
			return nil, err
		}
		if err := qp.Close(); err != nil {
			return nil, err
		}
	}
	if err := body.Close(); err != nil {
		return nil, err
	}
	if m.Report != nil {
		files.Write(out.Bytes())
		if err := attach(mixed, m.Report); err != nil {
			return nil, err
		}
		return append(head.Bytes(), files.Bytes()...), nil
	}
	return append(head.Bytes(), out.Bytes()...), nil
}

// attach ends the message with a report's file (S21-SCH-3).
func attach(mixed *multipart.Writer, file *alerting.Attachment) error {
	w, err := mixed.CreatePart(textproto.MIMEHeader{
		"Content-Type":              {"text/csv; charset=utf-8"},
		"Content-Disposition":       {`attachment; filename="` + oneLine(file.Name) + `"`},
		"Content-Transfer-Encoding": {"base64"},
	})
	if err != nil {
		return err
	}
	encoded := base64.StdEncoding.EncodeToString([]byte(file.CSV))
	for len(encoded) > 0 {
		line := encoded[:min(76, len(encoded))]
		encoded = encoded[len(line):]
		if _, err := io.WriteString(w, line+"\r\n"); err != nil {
			return err
		}
	}
	return mixed.Close()
}
