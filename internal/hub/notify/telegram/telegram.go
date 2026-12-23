// Package telegram sends Watchet notifications through the Telegram Bot API.
package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/watchet-dev/watchet/internal/hub/egress"
	"github.com/watchet-dev/watchet/internal/hub/notify"
	"github.com/watchet-dev/watchet/internal/redact"
)

const defaultAPIURL = "https://api.telegram.org"

// NormalizeAPIURL validates the hub's Telegram API base URL and supplies its default.
func NormalizeAPIURL(raw string) (string, error) {
	if raw == "" {
		return defaultAPIURL, nil
	}
	invalid := errors.New("expected an absolute HTTPS URL or a loopback HTTP URL without credentials, query or fragment")
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.ForceQuery || u.RawQuery != "" ||
		strings.Contains(raw, "#") || strings.HasSuffix(u.Host, ":") {
		return "", invalid
	}
	port := u.Port()
	if port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 {
			return "", invalid
		}
	}
	if u.Scheme == "http" {
		host := u.Hostname()
		if strings.EqualFold(host, "localhost") {
			// Use the literal loopback address so HTTP cannot follow a DNS override.
			u.Host = "127.0.0.1"
			if port != "" {
				u.Host = net.JoinHostPort(u.Host, port)
			}
		} else if ip, err := netip.ParseAddr(host); err != nil || !ip.Unmap().IsLoopback() || ip.Zone() != "" {
			return "", invalid
		}
	} else if u.Scheme != "https" {
		return "", invalid
	}
	return strings.TrimRight(u.String(), "/"), nil
}

var (
	tokenPattern  = regexp.MustCompile(`^[0-9]{1,20}:[A-Za-z0-9_-]{30,64}$`)
	handlePattern = regexp.MustCompile(`^@[A-Za-z0-9_]{5,32}$`)
)

type config struct {
	token string
	chat  any
}

// ValidateConfig checks the complete configuration of a Telegram channel.
func ValidateConfig(raw json.RawMessage) error {
	_, err := parseConfig(raw)
	return err
}

func parseConfig(raw json.RawMessage) (config, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return config{}, errors.New("telegram: expected a config object")
	}
	for key := range fields {
		if key != "bot_token" && key != "chat_id" {
			return config{}, errors.New("telegram: unknown config field")
		}
	}
	var token string
	if json.Unmarshal(fields["bot_token"], &token) != nil || !tokenPattern.MatchString(token) {
		return config{}, errors.New("telegram: invalid bot_token")
	}
	chat := string(fields["chat_id"])
	if strings.HasPrefix(chat, "\"") {
		if json.Unmarshal(fields["chat_id"], &chat) == nil && handlePattern.MatchString(chat) {
			return config{token: token, chat: chat}, nil
		}
	}
	id, err := strconv.ParseInt(chat, 10, 64)
	if err != nil {
		return config{}, errors.New("telegram: invalid chat_id")
	}
	return config{token: token, chat: id}, nil
}

// HubConfig is the stored config of a chat linked through the hub's own bot (S9-LNK-3). The hub writes it;
// ValidateConfig refuses it, so a client can neither create nor edit one.
type HubConfig struct {
	HubBot    bool   `json:"hub_bot"`
	BotID     int64  `json:"bot_id"`
	ChatID    int64  `json:"chat_id"`
	ChatTitle string `json:"chat_title"`
}

// ParseHubConfig decodes a hub bot config; ok is false for a channel with its own bot.
func ParseHubConfig(raw json.RawMessage) (HubConfig, bool) {
	var c HubConfig
	if json.Unmarshal(raw, &c) != nil || !c.HubBot || c.ChatID == 0 {
		return HubConfig{}, false
	}
	return c, true
}

// BotID is the bot's numeric id, the part of a token before the colon; 0 for a malformed token.
func BotID(token string) int64 {
	if !tokenPattern.MatchString(token) {
		return 0
	}
	head, _, _ := strings.Cut(token, ":")
	id, err := strconv.ParseInt(head, 10, 64)
	if err != nil {
		return 0
	}
	return id
}

// ValidToken reports whether a token has the Bot API format (S1-TG-1).
func ValidToken(token string) bool { return tokenPattern.MatchString(token) }

// Notifier is a Telegram Bot API client.
type Notifier struct {
	baseURL string
	client  *http.Client
	hubBot  func() string
	mutable func(sourceType string) bool
}

// New constructs a Telegram notifier using the hub egress client.
func New(client *http.Client, baseURL string) (*Notifier, error) {
	baseURL, err := NormalizeAPIURL(baseURL)
	if err != nil {
		return nil, err
	}
	if client == nil {
		return nil, errors.New("telegram: HTTP client required")
	}
	// The token is part of the URL and can leak through a redirect's Referer.
	// Preserve the supplied transport and stop at the Bot API's original response.
	bot := *client
	bot.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Notifier{baseURL: baseURL, client: &bot}, nil
}

// Kind identifies the Telegram channel type.
func (*Notifier) Kind() string { return "telegram" }

// UseHubBot supplies the token of the hub's own bot to the channels linked through it. Call it before the
// first Send.
func (n *Notifier) UseHubBot(token func() string) { n.hubBot = token }

// UseMutable tells which incidents' objects can be muted with a button (S16-TG-1). Call it before the first Send.
func (n *Notifier) UseMutable(mutable func(sourceType string) bool) { n.mutable = mutable }

// Send posts one message to Telegram.
func (n *Notifier) Send(ctx context.Context, raw json.RawMessage, m notify.Message) error {
	_, err := n.SendRef(ctx, raw, m)
	return err
}

// SendRef posts one message to Telegram and returns its message_id. A hub bot message of an open incident carries
// the Acknowledge and Mute buttons (S16-TG-1).
func (n *Notifier) SendRef(ctx context.Context, raw json.RawMessage, m notify.Message) (string, error) {
	cfg, err := n.resolve(raw)
	if err != nil {
		return "", err
	}
	if m.Report != nil {
		return n.sendReport(ctx, cfg, m)
	}
	var keyboard *Keyboard
	if _, hub := ParseHubConfig(raw); hub {
		if k, ok := n.alertActions(m); ok {
			keyboard = &k
		}
	}
	var sent sentMessage
	err = n.call(ctx, cfg, "sendMessage", struct {
		ChatID                any       `json:"chat_id"`
		Text                  string    `json:"text"`
		ParseMode             string    `json:"parse_mode"`
		DisableWebPagePreview bool      `json:"disable_web_page_preview"`
		ReplyMarkup           *Keyboard `json:"reply_markup,omitempty"`
	}{cfg.chat, Render(m), "MarkdownV2", true, keyboard}, &sent)
	if err != nil {
		return "", err
	}
	if sent.MessageID == 0 {
		return "", nil
	}
	return strconv.FormatInt(sent.MessageID, 10), nil
}

// sentMessage reads the ID of a sent message. Telegram answers a send with the message; a send it accepted counts
// even when the answer carries no ID, which only leaves the message without working buttons.
type sentMessage struct{ MessageID int64 }

func (s *sentMessage) UnmarshalJSON(data []byte) error {
	var m struct {
		MessageID int64 `json:"message_id"`
	}
	if json.Unmarshal(data, &m) == nil {
		s.MessageID = m.MessageID
	}
	return nil
}

// resolve reads the token and chat of a channel; a hub bot channel takes the hub's current token (S9-CH-3).
func (n *Notifier) resolve(raw json.RawMessage) (config, error) {
	hub, ok := ParseHubConfig(raw)
	if !ok {
		return parseConfig(raw)
	}
	token := ""
	if n.hubBot != nil {
		token = n.hubBot()
	}
	switch {
	case token == "":
		return config{}, errors.New("telegram: the hub bot is not set up")
	case BotID(token) != hub.BotID:
		return config{}, errors.New("telegram: the hub bot changed, reconnect this chat")
	}
	return config{token: token, chat: hub.ChatID}, nil
}

// Bot is the identity of a bot as getMe reports it.
type Bot struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
}

// GetMe checks a token and returns its bot (S9-BOT-1).
func (n *Notifier) GetMe(ctx context.Context, token string) (Bot, error) {
	var bot Bot
	err := n.call(ctx, config{token: token}, "getMe", struct{}{}, &bot)
	return bot, err
}

// Update is the part of a Bot API update the hub bot reads.
type Update struct {
	ID       int64     `json:"update_id"`
	Message  *Incoming `json:"message"`
	Callback *Callback `json:"callback_query"`
}

// Incoming is a message sent to the bot or to a group it is in.
type Incoming struct {
	Chat            Chat   `json:"chat"`
	From            *User  `json:"from"`
	Text            string `json:"text"`
	MigrateToChatID int64  `json:"migrate_to_chat_id"`
}

// Chat is the chat a message came from.
type Chat struct {
	ID        int64  `json:"id"`
	Type      string `json:"type"`
	Title     string `json:"title"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
}

// User is the sender of a message.
type User struct {
	ID           int64  `json:"id"`
	FirstName    string `json:"first_name"`
	LastName     string `json:"last_name"`
	Username     string `json:"username"`
	LanguageCode string `json:"language_code"`
}

// GetUpdates long-polls for at most limit messages and button presses from offset on, waiting up to timeout (S9-BOT-3). An update
// whose message cannot be decoded comes back with its ID and no message, so it can still be confirmed.
func (n *Notifier) GetUpdates(ctx context.Context, token string, offset int64, limit int, timeout time.Duration) ([]Update, error) {
	var raw []json.RawMessage
	err := n.call(ctx, config{token: token}, "getUpdates", struct {
		Offset         int64    `json:"offset"`
		Timeout        int64    `json:"timeout"`
		Limit          int      `json:"limit"`
		AllowedUpdates []string `json:"allowed_updates"`
	}{offset, int64(timeout / time.Second), limit, []string{"message", "callback_query"}}, &raw)
	if err != nil {
		return nil, err
	}
	updates := make([]Update, 0, len(raw))
	for _, r := range raw {
		var u Update
		if json.Unmarshal(r, &u) != nil {
			var id struct {
				ID int64 `json:"update_id"`
			}
			if json.Unmarshal(r, &id) != nil {
				return nil, &responseError{status: http.StatusOK, description: "unexpected result"}
			}
			u = Update{ID: id.ID}
		}
		updates = append(updates, u)
	}
	return updates, nil
}

// SendText sends a plain-text reply of the hub bot.
func (n *Notifier) SendText(ctx context.Context, token string, chat int64, text string) error {
	return n.call(ctx, config{token: token, chat: chat}, "sendMessage", struct {
		ChatID int64  `json:"chat_id"`
		Text   string `json:"text"`
	}{chat, text}, nil)
}

// Status is the HTTP status of a Bot API error answer; 0 when the request got no answer.
func Status(err error) int {
	var answer *responseError
	if errors.As(err, &answer) {
		return answer.status
	}
	return 0
}

// call posts one Bot API request and decodes the result into out when out is not nil.
func (n *Notifier) call(ctx context.Context, cfg config, method string, payload, out any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return errors.New("telegram: could not encode request")
	}
	return n.post(ctx, cfg, method, "application/json", body, out)
}

func (n *Notifier) post(ctx context.Context, cfg config, method, contentType string, body []byte, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, n.baseURL+"/bot"+cfg.token+"/"+method, bytes.NewReader(body))
	if err != nil {
		return errors.New("telegram: could not create request")
	}
	req.Header.Set("Content-Type", contentType)
	resp, err := n.client.Do(req)
	if err != nil {
		return cfg.transportError(err)
	}
	defer resp.Body.Close()
	return cfg.readResponse(resp, out)
}

func (c config) clean(s string) string {
	pairs := []string{c.token, "***", url.QueryEscape(c.token), "***"}
	if c.chat != nil {
		pairs = append(pairs, fmt.Sprint(c.chat), "***")
	}
	if c.token == "" {
		pairs = pairs[4:]
	}
	return redact.String(strings.NewReplacer(pairs...).Replace(s))
}

func (c config) transportError(err error) error {
	var operations []string
	for {
		var requestErr *url.Error
		if !errors.As(err, &requestErr) {
			break
		}
		operations = append(operations, c.clean(requestErr.Op))
		err = requestErr.Err
	}
	message := c.clean(err.Error())
	if len(operations) > 0 {
		message = strings.Join(operations, " ") + ": " + message
	}
	// The original transport error may retain the URL. Preserve safe sentinels only.
	for _, cause := range []error{egress.ErrNotAllowed, context.Canceled, context.DeadlineExceeded} {
		if errors.Is(err, cause) {
			return &transportFailure{message: "telegram: " + message, cause: cause}
		}
	}
	return errors.New("telegram: " + message)
}

type transportFailure struct {
	message string
	cause   error
}

func (e *transportFailure) Error() string { return e.message }
func (e *transportFailure) Unwrap() error { return e.cause }

type responseError struct {
	status      int
	description string
	retryAfter  time.Duration
}

func (e *responseError) Error() string {
	return strings.TrimSpace(fmt.Sprintf("telegram: %d %s", e.status, e.description))
}

func (e *responseError) RetryAfter() time.Duration { return e.retryAfter }

// Permanent marks an answer a retry cannot change: the chat blocked the bot or removed it (S9-CH-4).
func (e *responseError) Permanent() bool { return e.status == http.StatusForbidden }

func (c config) readResponse(resp *http.Response, out any) error {
	var body struct {
		OK          bool            `json:"ok"`
		Description string          `json:"description"`
		Result      json.RawMessage `json:"result"`
		Parameters  struct {
			RetryAfter int64 `json:"retry_after"`
		} `json:"parameters"`
	}
	// getUpdates asks for at most 20 messages of at most 4096 characters each.
	const maxResponse = 1 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil || len(data) > maxResponse || json.Unmarshal(data, &body) != nil {
		return &responseError{status: resp.StatusCode}
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 && body.OK {
		if out != nil && json.Unmarshal(body.Result, out) != nil {
			return &responseError{status: resp.StatusCode, description: "unexpected result"}
		}
		return nil
	}
	result := &responseError{status: resp.StatusCode, description: c.clean(body.Description)}
	if len(result.description) > 200 {
		end := 200
		for !utf8.RuneStart(result.description[end]) {
			end--
		}
		result.description = result.description[:end]
	}
	if resp.StatusCode == http.StatusTooManyRequests && body.Parameters.RetryAfter > 0 {
		seconds := min(body.Parameters.RetryAfter, math.MaxInt64/int64(time.Second))
		result.retryAfter = time.Duration(seconds) * time.Second
	}
	return result
}
