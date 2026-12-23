package telegram

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"mime/multipart"
	"strconv"
	"strings"

	"github.com/watchet-dev/watchet/internal/hub/notify"
)

// maxCaption is how long Telegram lets the text of a file be, in UTF-16 units.
const maxCaption = 1024

// caption keeps the link of a report that is too long: the last lines give way to it, and the file has them all.
func caption(m notify.Message) string {
	text, cut := render(m, maxCaption)
	for lines := strings.Split(m.Body, "\n"); cut && len(lines) > 1; text, cut = render(m, maxCaption) {
		lines = lines[:len(lines)-1]
		m.Body = strings.Join(lines, "\n") + "\n…"
	}
	return text
}

// sendReport sends a report as one file with the table as its text, so a retry never repeats half of it (S21-SCH-3).
func (n *Notifier) sendReport(ctx context.Context, cfg config, m notify.Message) (string, error) {
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	for _, field := range [][2]string{
		{"chat_id", fmt.Sprint(cfg.chat)}, {"caption", caption(m)}, {"parse_mode", "MarkdownV2"},
	} {
		if err := form.WriteField(field[0], field[1]); err != nil {
			return "", errors.New("telegram: could not encode request")
		}
	}
	file, err := form.CreateFormFile("document", m.Report.Name)
	if err == nil {
		_, err = file.Write([]byte(m.Report.CSV))
	}
	if err != nil || form.Close() != nil {
		return "", errors.New("telegram: could not encode request")
	}
	var sent sentMessage
	if err := n.post(ctx, cfg, "sendDocument", form.FormDataContentType(), body.Bytes(), &sent); err != nil {
		return "", err
	}
	return strconv.FormatInt(sent.MessageID, 10), nil
}
