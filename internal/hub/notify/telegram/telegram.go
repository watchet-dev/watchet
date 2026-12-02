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

// Notifier is a Telegram Bot API client.
type Notifier struct {
	baseURL string
	client  *http.Client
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

// Send posts one message to Telegram.
func (n *Notifier) Send(ctx context.Context, raw json.RawMessage, m notify.Message) error {
	cfg, err := parseConfig(raw)
	if err != nil {
		return err
	}
	payload, err := json.Marshal(struct {
		ChatID                any    `json:"chat_id"`
		Text                  string `json:"text"`
		ParseMode             string `json:"parse_mode"`
		DisableWebPagePreview bool   `json:"disable_web_page_preview"`
	}{cfg.chat, Render(m), "MarkdownV2", true})
	if err != nil {
		return errors.New("telegram: could not encode message")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, n.baseURL+"/bot"+cfg.token+"/sendMessage", bytes.NewReader(payload))
	if err != nil {
		return errors.New("telegram: could not create request")
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := n.client.Do(req)
	if err != nil {
		return cfg.transportError(err)
	}
	defer resp.Body.Close()
	return cfg.readResponse(resp)
}

func (c config) clean(s string) string {
	chat := fmt.Sprint(c.chat)
	s = strings.NewReplacer(c.token, "***", url.QueryEscape(c.token), "***", chat, "***").Replace(s)
	return redact.String(s)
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

func (c config) readResponse(resp *http.Response) error {
	var body struct {
		OK          bool   `json:"ok"`
		Description string `json:"description"`
		Parameters  struct {
			RetryAfter int64 `json:"retry_after"`
		} `json:"parameters"`
	}
	const maxResponse = 64 << 10
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil || len(data) > maxResponse || json.Unmarshal(data, &body) != nil {
		return &responseError{status: resp.StatusCode}
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 && body.OK {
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
