package chat

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/alerttext"
	"github.com/watchet-dev/watchet/internal/hub/notify"
)

// Notifier posts messages to one service's incoming webhooks.
type Notifier struct {
	kind    string
	clients notify.Clients
	clock   clock.Clock
}

// New builds the notifier of a channel type of this package on the hub's egress clients.
func New(kind string, clients notify.Clients, c clock.Clock) *Notifier {
	return &Notifier{kind: kind, clients: clients, clock: c}
}

// Kind identifies the channel type.
func (n *Notifier) Kind() string { return n.kind }

// Send posts one message (S16-SL-3, S16-DC-3, S16-GC-3).
func (n *Notifier) Send(ctx context.Context, raw json.RawMessage, m notify.Message) error {
	c, err := Parse(n.kind, raw)
	if err != nil {
		return errors.New(n.kind + ": the channel settings cannot be read")
	}
	var payload any
	switch n.kind {
	case Slack:
		payload = slackMessage(m)
	case Discord:
		payload = discordMessage(m)
	default:
		payload = googleChatMessage(m)
	}
	var body bytes.Buffer
	encoder := json.NewEncoder(&body)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(payload); err != nil {
		return errors.New(n.kind + ": could not encode the message")
	}
	client, err := notify.HTTPClient(ctx, n.clients)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL, &body)
	if err != nil {
		return errors.New(n.kind + ": could not create the request")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Watchet")
	resp, err := client.Do(req)
	if err != nil {
		return notify.Unreachable(n.kind, err)
	}
	defer resp.Body.Close()
	return notify.Answer(resp, n.kind, n.clock.Now())
}

// color is the side bar of a message: red, orange or blue for an alert by severity, green for a resolve, grey for a
// test or a summary (S16-SL-2).
func color(m notify.Message) int {
	switch m.Event {
	case "resolved":
		return 0x30a46c
	case "test", "summary":
		return 0x8b8d98
	}
	switch m.Severity {
	case alerting.Critical:
		return 0xe5484d
	case alerting.Warning:
		return 0xf5a524
	default:
		return 0x3e63dd
	}
}

// link is the message's incident URL when a phone can open it, with the label in the channel's language; "" when a
// service's link syntax cannot hold it.
func link(m notify.Message, forbidden string) (target, label string) {
	target = notify.Link(m.URL)
	if target == "" || strings.ContainsAny(target, forbidden) {
		return "", ""
	}
	return target, alerttext.OpenLabel(m.Lang)
}

// lines joins the non-empty parts of a message text.
func lines(parts ...string) string {
	kept := parts[:0]
	for _, p := range parts {
		if p != "" {
			kept = append(kept, p)
		}
	}
	return strings.Join(kept, "\n")
}

// cut shortens s to at most limit characters, ending a cut text with an ellipsis.
func cut(s string, limit int) string {
	r := []rune(s)
	if len(r) <= limit {
		return s
	}
	return string(r[:limit-1]) + "…"
}

type slackAttachment struct {
	Fallback string `json:"fallback"`
	Color    string `json:"color"`
	Title    string `json:"title"`
	Text     string `json:"text"`
	Footer   string `json:"footer"`
	TS       int64  `json:"ts"`
}

var slackEscape = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

// slackInert escapes alert text and keeps Mattermost, which reads mentions and Markdown in an attachment, from
// turning it into a mention (@channel), a link with words of its own or an image ("](", "][", "]:"): a zero-width
// space follows the character each of them needs.
var slackInert = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "@", "@\u200b", "]", "]\u200b")

// slackMessage is one attachment with the title, the body and the link (S16-SL-2). Mattermost reads it the same way.
func slackMessage(m notify.Message) any {
	title := notify.Icon(m) + " " + slackInert.Replace(m.Title)
	text := slackInert.Replace(m.Body)
	if target, label := link(m, "|<> "); target != "" {
		text = lines(text, "<"+target+"|"+slackEscape.Replace(label)+">")
	}
	return struct {
		Attachments []slackAttachment `json:"attachments"`
	}{[]slackAttachment{{
		Fallback: title, Color: fmt.Sprintf("#%06x", color(m)), Title: title, Text: text, Footer: "Watchet", TS: m.At.Unix(),
	}}}
}

type discordEmbed struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	Color       int    `json:"color"`
	Timestamp   string `json:"timestamp"`
}

var discordEscape = strings.NewReplacer(
	`\`, `\\`, "*", `\*`, "_", `\_`, "~", `\~`, "`", "\\`", "|", `\|`, ">", `\>`, "#", `\#`,
	"[", `\[`, "]", `\]`, "(", `\(`, ")", `\)`,
)

// Discord's limits of an embed's title and description, in characters.
const (
	discordTitle       = 256
	discordDescription = 4096
)

// discordMessage is one embed; allowed_mentions is empty, so an alert never pings anyone (S16-DC-2).
func discordMessage(m notify.Message) any {
	suffix := ""
	if target, label := link(m, "() "); target != "" {
		suffix = "[" + discordEscape.Replace(label) + "](" + target + ")"
	}
	body := discordEscape.Replace(m.Body)
	if suffix != "" {
		body = cut(body, discordDescription-len([]rune(suffix))-2)
		if body != "" {
			body += "\n\n"
		}
	}
	return struct {
		Embeds          []discordEmbed `json:"embeds"`
		AllowedMentions struct {
			Parse []string `json:"parse"`
		} `json:"allowed_mentions"`
	}{Embeds: []discordEmbed{{
		Title:       cut(notify.Icon(m)+" "+discordEscape.Replace(m.Title), discordTitle),
		Description: cut(body+suffix, discordDescription),
		Color:       color(m),
		Timestamp:   m.At.UTC().Format(time.RFC3339),
	}}, AllowedMentions: struct {
		Parse []string `json:"parse"`
	}{Parse: []string{}}}
}

// googleChatInert keeps a "<" of alert text from opening a mention (<users/all>) or a link: Google Chat has no
// escape for it, so a zero-width space follows it.
var googleChatInert = strings.NewReplacer("<", "<\u200b")

// googleChatMessage is a text message: the title in bold, the body and the link (S16-GC-2).
func googleChatMessage(m notify.Message) any {
	text := lines("*"+notify.Icon(m)+" "+googleChatInert.Replace(m.Title)+"*", googleChatInert.Replace(m.Body))
	if target, label := link(m, "|<> "); target != "" {
		text = lines(text, "<"+target+"|"+label+">")
	}
	return struct {
		Text string `json:"text"`
	}{text}
}
