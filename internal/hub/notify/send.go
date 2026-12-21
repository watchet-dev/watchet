package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"slices"
	"strings"

	"github.com/watchet-dev/watchet/internal/hub/alerttext"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
	"github.com/watchet-dev/watchet/internal/redact"
)

// TestResult is the response to a synchronous channel test.
type TestResult struct {
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

// TestSend creates and commits a test row before attempting one synchronous send.
// authorize, when provided, runs inside the insert transaction.
func (s *Sender) TestSend(ctx context.Context, workspaceID *string, channelID string, authorize func(*db.Tx) error) (TestResult, error) {
	state, release, err := s.acquire(ctx, channelID)
	if err != nil {
		return TestResult{}, err
	}
	defer release()
	d := delivery{id: db.NewID(s.clock), workspaceID: workspaceID, channelID: &channelID, event: "test"}
	err = s.db.Write(ctx, func(tx *db.Tx) error {
		if authorize != nil {
			if err := authorize(tx); err != nil {
				return err
			}
		}
		ch, err := readChannel(ctx, tx, workspaceID, channelID)
		if err != nil {
			return err
		}
		m, err := testMessage(ctx, tx, workspaceID, ch)
		if err != nil {
			return err
		}
		body, err := json.Marshal(m)
		if err != nil {
			return err
		}
		d.title, d.body = m.Title, string(body)
		return insertStandalone(ctx, tx, d, tx.Now())
	})
	if err != nil {
		return TestResult{}, err
	}
	result, err := s.process(ctx, state, d, true)
	if err != nil && ctx.Err() != nil {
		return s.skip(context.WithoutCancel(ctx), d, "test_interrupted")
	}
	return result, err
}

// testMessage is the channel's test notification in its language and time zone (S9-MSG-4).
func testMessage(ctx context.Context, tx *db.Tx, workspaceID *string, ch channel) (Message, error) {
	name := ""
	if workspaceID != nil {
		w, err := workspaces.ByID(ctx, tx, *workspaceID)
		if err != nil {
			return Message{}, err
		}
		name = w.Name
	}
	l := alerttext.New(ch.lang, ch.tz)
	title, body := l.Test(name, tx.Now())
	return Message{Event: "test", Title: title, Body: body, At: tx.Now(), Lang: l.Lang()}, nil
}

// SendDirect sends one hub-only message through the read pool without writing a log row.
func (s *Sender) SendDirect(ctx context.Context, channelID string, m Message) error {
	if !s.online() {
		return errOffline
	}
	state, release, err := s.acquire(ctx, channelID)
	if err != nil {
		return err
	}
	defer release()
	if _, _, err := s.notifier(ctx, nil, channelID); err != nil {
		return err
	}
	if !state.nextAvailable(s.clock.Now()).IsZero() {
		return errors.New("rate_limited")
	}
	attempt, err := s.send(ctx, state, nil, m, func(ctx context.Context) (Notifier, json.RawMessage, error) {
		return s.notifier(ctx, nil, channelID)
	})
	if err != nil {
		return err
	}
	if !attempt.ok {
		return errors.New(attempt.error)
	}
	return nil
}

func configRedactor(cfg json.RawMessage) func(string) string {
	var value any
	decoder := json.NewDecoder(bytes.NewReader(cfg))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err != nil {
		return redact.String
	}
	secrets := secretValues(nil, value)
	var masks []string
	for _, secret := range secrets {
		if secret != "" {
			masks = append(masks, secret, url.QueryEscape(secret), url.PathEscape(secret))
		}
	}
	slices.SortFunc(masks, func(a, b string) int { return len(b) - len(a) })

	// Config values are chosen by workspace members, so they stay out of the hub-wide registry:
	// each one is masked only in this call's error text.
	replacements := make([]string, 0, len(masks)*2)
	for _, mask := range masks {
		replacements = append(replacements, mask, "***")
	}
	local := strings.NewReplacer(replacements...)
	return func(detail string) string { return redact.String(local.Replace(detail)) }
}

func secretValues(values []string, value any) []string {
	switch v := value.(type) {
	case string:
		values = append(values, v)
	case json.Number:
		values = append(values, v.String())
	case map[string]any:
		for _, item := range v {
			values = secretValues(values, item)
		}
	case []any:
		for _, item := range v {
			values = secretValues(values, item)
		}
	}
	return values
}
