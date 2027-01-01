package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/secrets"
	"github.com/watchet-dev/watchet/internal/redact"
	"github.com/watchet-dev/watchet/test/migrated"
)

type fakeNotifier func(context.Context, json.RawMessage, Message) error

func (fakeNotifier) Kind() string { return "telegram" }

func (f fakeNotifier) Send(ctx context.Context, cfg json.RawMessage, m Message) error {
	return f(ctx, cfg, m)
}

type fixture struct {
	t     *testing.T
	db    *db.DB
	clock *clock.Fake
	keys  *secrets.Keyring
}

func setup(t *testing.T) fixture {
	t.Helper()
	dir := t.TempDir()
	c := clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	d := migrated.Open(t, db.Options{Path: filepath.Join(dir, "watchet.db"), Clock: c, MinFreeBytes: 1})
	keys, err := secrets.Load(dir, "", "", "", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	if err := RegisterSecrets(keys); err != nil {
		t.Fatal(err)
	}
	keys.Freeze()
	return fixture{t: t, db: d, clock: c, keys: keys}
}

func (f fixture) sender(n fakeNotifier, net Network) *Sender {
	f.t.Helper()
	s := New(f.db, f.keys, f.clock, nil, net)
	if err := s.Register(n); err != nil {
		f.t.Fatal(err)
	}
	s.Freeze()
	return s
}

func (f fixture) write(fn func(*db.Tx) error) {
	f.t.Helper()
	if err := f.db.Write(f.t.Context(), fn); err != nil {
		f.t.Fatal(err)
	}
}

func (f fixture) channel(id string, enabled bool, config string) {
	f.t.Helper()
	envelope, err := f.keys.Seal("notification_channels", "config", id, []byte(config))
	if err != nil {
		f.t.Fatal(err)
	}
	f.write(func(tx *db.Tx) error {
		ms := tx.Now().UnixMilli()
		_, err := tx.ExecContext(f.t.Context(), `INSERT INTO notification_channels
			(id, name, type, enabled, config, created, updated) VALUES (?, ?, 'telegram', ?, ?, ?, ?)`,
			id, id, enabled, envelope, ms, ms)
		return err
	})
}

func (f fixture) incident(id string) {
	f.t.Helper()
	f.write(func(tx *db.Tx) error {
		ms := tx.Now().UnixMilli()
		_, err := tx.ExecContext(f.t.Context(), `INSERT INTO incidents
			(id, source_type, source_id, kind, severity, state, dedupe_key, url, started_ms, last_seen_ms, created, updated)
			VALUES (?, 'hub', 'hub', 'test_kind', 'info', 'open', ?, '/admin/system', ?, ?, ?, ?)`, id, id, ms, ms, ms, ms)
		return err
	})
}

func (f fixture) queue(id string, incident *string, channelID, event string, delay time.Duration) {
	f.t.Helper()
	body, err := json.Marshal(Message{Event: event, Title: id, Body: "Original", URL: "https://watchet.test/admin/system", At: f.clock.Now()})
	if err != nil {
		f.t.Fatal(err)
	}
	f.write(func(tx *db.Tx) error {
		ms := tx.Now().UnixMilli()
		_, err := tx.ExecContext(f.t.Context(), `INSERT INTO notifications_log
			(id, incident_id, channel_id, event, state, next_attempt_ms, title, body, created, updated)
			VALUES (?, ?, ?, ?, 'pending', ?, ?, ?, ?, ?)`, id, incident, channelID, event, ms+delay.Milliseconds(), id, string(body), ms, ms)
		return err
	})
}

type deliveryState struct {
	state, detail string
	attempts      int
	next          int64
}

func (f fixture) status(id string) deliveryState {
	f.t.Helper()
	var r deliveryState
	err := f.db.Reader().QueryRowContext(f.t.Context(), `SELECT state, error, attempts, coalesce(next_attempt_ms, 0)
		FROM notifications_log WHERE id = ?`, id).Scan(&r.state, &r.detail, &r.attempts, &r.next)
	if err != nil {
		f.t.Fatal(err)
	}
	return r
}

func TestS1_OUT_1_BacklogOfReportsHoldsBackNoAlert(t *testing.T) {
	t.Parallel()
	f := setup(t)
	f.channel("reports", true, `{}`)
	f.channel("hub", true, `{}`)
	for i := range 160 {
		f.queue(fmt.Sprintf("report-%03d", i), nil, "reports", reportEvent, 0)
	}
	s := f.sender(func(context.Context, json.RawMessage, Message) error { return nil }, Network{})
	for range 3 {
		s.pass(t.Context())
		f.clock.Advance(time.Second)
	}
	f.queue("critical", nil, "hub", "opened", 0)
	s.pass(t.Context())
	if got := f.status("critical"); got.state != "sent" {
		t.Fatalf("an alert behind a backlog of reports: %+v", got)
	}
	f.clock.Advance(time.Minute)
	s.pass(t.Context())
	if got := f.status("report-020"); got.state != "sent" {
		t.Fatalf("a report over the limit after its wait: %+v", got)
	}
}

func TestS1_OUT_1_OrderAndParallelChannels(t *testing.T) {
	t.Parallel()
	f := setup(t)
	incident := "incident"
	f.incident(incident)
	for _, id := range []string{"a", "b", "c", "d", "e"} {
		f.channel(id, true, `{}`)
	}
	f.queue("a-first", &incident, "a", "opened", time.Second)
	f.queue("a-next", &incident, "a", "escalated", 0)
	for _, id := range []string{"b", "c", "d", "e"} {
		f.queue(id, nil, id, "opened", 0)
	}
	entered := make(chan string, 8)
	release := make(chan struct{})
	s := f.sender(func(ctx context.Context, _ json.RawMessage, m Message) error {
		entered <- m.Title
		select {
		case <-release:
		case <-ctx.Done():
		}
		return nil
	}, Network{})
	done := make(chan struct{})
	go func() {
		s.pass(t.Context())
		close(done)
	}()
	got := map[string]bool{}
	for range 4 {
		select {
		case title := <-entered:
			got[title] = true
		case <-time.After(5 * time.Second):
			close(release)
			t.Fatal("four independent channels did not enter in parallel")
		}
	}
	close(release)
	<-done
	for _, id := range []string{"b", "c", "d", "e"} {
		if !got[id] {
			t.Errorf("expected %s in the first pass", id)
		}
	}
	if r := f.status("a-next"); r.state != "pending" || r.attempts != 0 {
		t.Fatalf("later row bypassed its pending predecessor: %+v", r)
	}
	f.clock.Advance(time.Second)
	s.pass(t.Context())
	s.pass(t.Context())
	if first, next := <-entered, <-entered; first != "a-first" || next != "a-next" {
		t.Fatalf("incident order = %s, %s", first, next)
	}
}

func TestS1_OUT_2_StoredMessage(t *testing.T) {
	t.Parallel()
	f := setup(t)
	f.channel("a", true, `{}`)
	f.queue("queue-id", nil, "a", "opened", 0)
	f.write(func(tx *db.Tx) error {
		_, err := tx.ExecContext(t.Context(), "UPDATE notifications_log SET title = 'Later title' WHERE id = 'queue-id'")
		return err
	})
	var sent Message
	s := f.sender(func(_ context.Context, _ json.RawMessage, m Message) error { sent = m; return nil }, Network{})
	s.pass(t.Context())
	if sent.Title != "queue-id" || sent.Body != "Original" || sent.URL != "https://watchet.test/admin/system" {
		t.Fatal("sender did not use the stored snapshot")
	}
}

func TestS1_OUT_3_RetryAndChannelStatus(t *testing.T) {
	t.Parallel()
	f := setup(t)
	f.channel("a", true, `{}`)
	f.queue("row", nil, "a", "opened", 0)
	s := f.sender(func(ctx context.Context, _ json.RawMessage, _ Message) error {
		deadline, ok := ctx.Deadline()
		if !ok || deadline != f.clock.Now().Add(15*time.Second) {
			t.Error("send deadline must be 15s")
		}
		return errors.New("remote error")
	}, Network{})
	for attempt, delay := range []time.Duration{10 * time.Second, time.Minute, 5 * time.Minute} {
		s.pass(t.Context())
		r := f.status("row")
		if r.state != "pending" || r.attempts != attempt+1 || r.next != f.clock.Now().Add(delay).UnixMilli() || r.detail != "remote error" {
			t.Fatalf("attempt %d: %+v", attempt+1, r)
		}
		s.pass(t.Context())
		if got := f.status("row"); got != r {
			t.Fatal("attempt ran early")
		}
		f.clock.Advance(delay)
	}
	s.pass(t.Context())
	if r := f.status("row"); r.state != "failed" || r.attempts != 4 || r.next != 0 {
		t.Fatalf("final result: %+v", r)
	}
	var status, detail string
	err := f.db.Reader().QueryRowContext(t.Context(), "SELECT last_status, last_error FROM notification_channels WHERE id = 'a'").Scan(&status, &detail)
	if err != nil || status != "failed" || detail != "remote error" {
		t.Fatalf("channel result: %s %s %v", status, detail, err)
	}
}

type channelHealth []string

func (h *channelHealth) ChannelFailed(_ context.Context, _ *db.Tx, _ *string, id, reason string) error {
	*h = append(*h, id+" failed: "+reason)
	return nil
}

func (h *channelHealth) ChannelWorks(_ context.Context, _ *db.Tx, _ *string, id string) error {
	*h = append(*h, id+" works")
	return nil
}

func TestS1_OUT_10_ResultsReportTheChannel(t *testing.T) {
	t.Parallel()
	f := setup(t)
	f.channel("a", true, `{}`)
	var health channelHealth
	answer := errors.New("remote error")
	s := f.sender(func(context.Context, json.RawMessage, Message) error { return answer }, Network{})
	s.SetChannelHealth(&health)
	f.queue("lost", nil, "a", "opened", 0)
	for _, delay := range append(slices.Clone(retryDelays[:]), 0) {
		if len(health) != 0 {
			t.Fatalf("reported before the last attempt: %v", health)
		}
		s.pass(t.Context())
		f.clock.Advance(delay)
	}
	answer = nil
	f.queue("sent", nil, "a", "opened", 0)
	s.pass(t.Context())
	if want := []string{"a failed: remote error", "a works"}; !slices.Equal(health, want) {
		t.Fatalf("reported %v, want %v", health, want)
	}
}

func TestS1_OUT_3_SkipWinsAgainstLateSuccess(t *testing.T) {
	t.Parallel()
	f := setup(t)
	f.channel("a", true, `{}`)
	f.queue("row", nil, "a", "opened", 0)
	s := f.sender(func(ctx context.Context, _ json.RawMessage, _ Message) error {
		return f.db.Write(ctx, func(tx *db.Tx) error {
			_, err := tx.ExecContext(ctx, `UPDATE notifications_log SET state = 'skipped',
				error = 'superseded', next_attempt_ms = NULL WHERE id = 'row'`)
			return err
		})
	}, Network{})
	s.pass(t.Context())
	if r := f.status("row"); r.state != "skipped" || r.detail != "superseded" || r.attempts != 0 {
		t.Fatalf("late result overwrote skip: %+v", r)
	}
	var status string
	if err := f.db.Reader().QueryRowContext(t.Context(), "SELECT last_status FROM notification_channels WHERE id = 'a'").Scan(&status); err != nil || status != "" {
		t.Fatalf("late result changed channel status: %q %v", status, err)
	}
}

func TestS1_OUT_4_InterruptedAttemptResumesOnStart(t *testing.T) {
	t.Parallel()
	f := setup(t)
	f.channel("a", true, `{}`)
	f.queue("row", nil, "a", "opened", 0)
	s := f.sender(func(ctx context.Context, _ json.RawMessage, m Message) error {
		if m.Fields["delivery_id"] != "row" {
			t.Error("incorrect delivery id on first send")
		}
		// Fail the result transaction by simulating shutdown before the notifier returns.
		<-ctx.Done()
		return ctx.Err()
	}, Network{})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	started := make(chan struct{})
	if err := s.Register(nil); err == nil {
		t.Fatal("freeze must prevent registration")
	}
	first := f.sender(func(ctx context.Context, cfg json.RawMessage, m Message) error {
		close(started)
		return s.notifiers["telegram"].Send(ctx, cfg, m)
	}, Network{})
	if err := first.Start(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("sender did not process pending row on start")
	}
	cancel()
	if err := first.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	if r := f.status("row"); r.state != "pending" || r.attempts != 0 {
		t.Fatalf("interrupted attempt result: %+v", r)
	}
	sent := make(chan string, 1)
	resumed := f.sender(func(_ context.Context, _ json.RawMessage, m Message) error {
		sent <- m.Fields["delivery_id"]
		return nil
	}, Network{})
	if err := resumed.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	select {
	case id := <-sent:
		if id != "row" {
			t.Fatalf("delivery id changed to %q", id)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("sender did not resume the pending row")
	}
	// A second pass cannot acquire the channel until the startup attempt has recorded its result.
	resumed.pass(t.Context())
	if err := resumed.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	if r := f.status("row"); r.state != "sent" || r.attempts != 1 {
		t.Fatalf("resumed result: %+v", r)
	}
}

func TestS1_OUT_5_UnavailableChannel(t *testing.T) {
	t.Parallel()
	f := setup(t)
	f.channel("deleted", true, `{}`)
	f.channel("disabled", false, `{}`)
	f.channel("tampered", true, `{}`)
	for _, id := range []string{"deleted", "disabled", "tampered"} {
		f.queue(id, nil, id, "opened", 0)
	}
	f.write(func(tx *db.Tx) error {
		if _, err := tx.ExecContext(t.Context(), "DELETE FROM notification_channels WHERE id = 'deleted'"); err != nil {
			return err
		}
		_, err := tx.ExecContext(t.Context(), "UPDATE notification_channels SET config = 'invalid' WHERE id = 'tampered'")
		return err
	})
	s := f.sender(func(context.Context, json.RawMessage, Message) error {
		t.Error("unavailable channel was called")
		return nil
	}, Network{})
	s.pass(t.Context())
	for _, id := range []string{"deleted", "disabled", "tampered"} {
		if r := f.status(id); r.state != "skipped" || r.detail != "channel_unavailable" || r.attempts != 0 {
			t.Fatalf("%s result: %+v", id, r)
		}
	}
}

func TestS1_OUT_6_RollingWindowAndSummary(t *testing.T) {
	t.Parallel()
	f := setup(t)
	f.channel("a", true, `{}`)
	var sent []Message
	s := f.sender(func(_ context.Context, _ json.RawMessage, m Message) error {
		sent = append(sent, m)
		return nil
	}, Network{})
	for i := range 32 {
		f.queue(fmt.Sprintf("row %02d", i), nil, "a", "opened", 0)
	}
	s.pass(t.Context())
	if len(sent) != 20 || sent[0].Title != "row 00" || sent[19].Title != "row 19" {
		t.Fatal("the first twenty due rows should be sent in order")
	}
	f.clock.Advance(59 * time.Second)
	f.queue("extra", nil, "a", "opened", 0)
	s.pass(t.Context())
	if len(sent) != 20 {
		t.Fatal("rolling window allowed an early send")
	}
	f.clock.Advance(time.Second)
	s.pass(t.Context())
	if len(sent) != 21 || sent[20].Event != "summary" || sent[20].Body != "13 more alerts: row 20, row 21, row 22, row 23, row 24, row 25, row 26, row 27, row 28, row 29 (+3)" {
		t.Fatal("expected one summary with the first ten titles and the remainder count")
	}
	if r := f.status("extra"); r.state != "skipped" || r.detail != "collapsed" || r.attempts != 0 {
		t.Fatalf("collapsed result: %+v", r)
	}
}

// exemptNotifier asks for every recovery to go out over the rate limit.
type exemptNotifier struct{ fakeNotifier }

func (exemptNotifier) RateExempt(_ json.RawMessage, m Message) bool { return m.Event == "resolved" }

func TestS16_PO_4_ExemptRowIsNotCollapsed(t *testing.T) {
	t.Parallel()
	f := setup(t)
	f.channel("a", true, `{}`)
	var sent []string
	s := New(f.db, f.keys, f.clock, nil, Network{})
	if err := s.Register(exemptNotifier{func(_ context.Context, _ json.RawMessage, m Message) error {
		sent = append(sent, m.Title)
		return nil
	}}); err != nil {
		t.Fatal(err)
	}
	s.Freeze()
	for i := range 21 {
		f.queue(fmt.Sprintf("row %02d", i), nil, "a", "opened", 0)
	}
	f.queue("x recovery", nil, "a", "resolved", 0)
	s.pass(t.Context())
	if r := f.status("row 20"); r.state != "skipped" || r.detail != "collapsed" {
		t.Fatalf("row over the limit: %+v", r)
	}
	if r := f.status("x recovery"); r.state != "sent" || len(sent) != 21 || sent[20] != "x recovery" {
		t.Fatalf("exempt row: %+v, sent %v", r, sent)
	}
}

func TestS1_OUT_7_OnlineTransitionWakesSender(t *testing.T) {
	t.Parallel()
	f := setup(t)
	f.channel("a", true, `{}`)
	f.queue("row", nil, "a", "opened", 0)
	var online atomic.Bool
	var wake func()
	entered := make(chan struct{}, 1)
	s := f.sender(func(context.Context, json.RawMessage, Message) error {
		entered <- struct{}{}
		return nil
	}, Network{Online: online.Load, OnOnline: func(fn func()) { wake = fn }})
	s.pass(t.Context())
	if r := f.status("row"); r.state != "pending" || r.attempts != 0 {
		t.Fatalf("offline row: %+v", r)
	}
	if err := s.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Stop(context.Background()) })
	online.Store(true)
	wake()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("transition did not wake the sender without a clock tick")
	}
}

func TestS1_OUT_11_SilentNameServersCostNoAttempt(t *testing.T) {
	t.Parallel()
	f := setup(t)
	f.channel("a", true, `{}`)
	f.queue("row", nil, "a", "opened", 0)
	var silent atomic.Bool
	failure := errors.New("dial: lookup failed")
	s := f.sender(func(context.Context, json.RawMessage, Message) error { return failure }, Network{NamesSilent: silent.Load})
	s.pass(t.Context())
	silent.Store(true)
	f.clock.Advance(10 * time.Second)
	for range 10 {
		s.pass(t.Context())
		if r := f.status("row"); r.state != "pending" || r.attempts != 1 || r.next != f.clock.Now().Add(time.Minute).UnixMilli() {
			t.Fatalf("attempt without name servers: %+v", r)
		}
		f.clock.Advance(time.Minute)
	}
	failure = throttleError{}
	s.pass(t.Context())
	if r := f.status("row"); r.attempts != 2 || r.next != f.clock.Now().Add(90*time.Second).UnixMilli() {
		t.Fatalf("an answer of the receiver: %+v", r)
	}
	silent.Store(false)
	failure = nil
	f.clock.Advance(90 * time.Second)
	s.pass(t.Context())
	if r := f.status("row"); r.state != "sent" || r.attempts != 3 {
		t.Fatalf("after the recovery: %+v", r)
	}
}

func TestS1_OUT_8_SynchronousFailureDoesNotRetry(t *testing.T) {
	t.Parallel()
	f := setup(t)
	f.channel("a", true, `{}`)
	var calls atomic.Int32
	s := f.sender(func(ctx context.Context, _ json.RawMessage, m Message) error {
		calls.Add(1)
		var event string
		err := f.db.Reader().QueryRowContext(ctx, "SELECT event FROM notifications_log WHERE id = ?", m.Fields["delivery_id"]).Scan(&event)
		if err != nil || event != "test" {
			t.Error("test notification was not committed before send")
		}
		return errors.New("remote error")
	}, Network{})
	result, err := s.TestSend(t.Context(), nil, "a", nil)
	if err != nil || result.OK || result.Error != "remote error" {
		t.Fatalf("test result: %+v %v", result, err)
	}
	f.clock.Advance(time.Hour)
	s.pass(t.Context())
	var deliveries int
	err = f.db.Reader().QueryRowContext(t.Context(), `SELECT count(*) FROM notifications_log
		WHERE event = 'test' AND state = 'failed' AND attempts = 1 AND incident_id IS NULL`).Scan(&deliveries)
	if err != nil || calls.Load() != 1 || deliveries != 1 {
		t.Fatalf("expected one attempted and failed test with no retry: %v", err)
	}
}

func TestS1_OUT_9_SecretsAreRedactedBeforeStorage(t *testing.T) {
	t.Parallel()
	const secret = "private-sample-value"
	f := setup(t)
	f.channel("a", true, `{"bot_token":"`+secret+`","chat_id":123}`)
	s := f.sender(func(context.Context, json.RawMessage, Message) error {
		return errors.New(secret + " / 123 / " + strings.Repeat("界", 500))
	}, Network{})
	result, err := s.TestSend(t.Context(), nil, "a", nil)
	if err != nil || strings.Contains(result.Error, secret) || strings.Contains(result.Error, "123") || len(result.Error) > 500 || !utf8.ValidString(result.Error) {
		t.Fatal("test send did not return a bounded and redacted error")
	}
	var detail string
	if err := f.db.Reader().QueryRowContext(t.Context(), "SELECT error FROM notifications_log WHERE event = 'test'").Scan(&detail); err != nil || detail != result.Error {
		t.Fatal("stored error must match the returned redacted error")
	}
}

func TestS1_OUT_9_ChannelValuesStayOutOfHubRedaction(t *testing.T) {
	t.Parallel()
	const token, chat = "sample-token-kept-local", "@sample_handle_local"
	f := setup(t)
	f.channel("a", true, `{"bot_token":"`+token+`","chat_id":"`+chat+`"}`)
	s := f.sender(func(context.Context, json.RawMessage, Message) error {
		return errors.New(token + " " + chat)
	}, Network{})
	result, err := s.TestSend(t.Context(), nil, "a", nil)
	if err != nil || strings.Contains(result.Error, token) || strings.Contains(result.Error, chat) {
		t.Fatalf("test send did not mask the channel values: %+v %v", result, err)
	}
	if got := redact.String(token + " " + chat); got != token+" "+chat {
		t.Fatalf("channel values reached the hub-wide redaction list: %q", got)
	}
}

func TestS1_DB_2_S1_DB_5_ChannelSecretAndDeletion(t *testing.T) {
	t.Parallel()
	const secret = "fixture-token-private"
	f := setup(t)
	f.channel("a", true, `{"bot_token":"`+secret+`"}`)
	var envelope string
	if err := f.db.Reader().QueryRowContext(t.Context(), "SELECT config FROM notification_channels WHERE id = 'a'").Scan(&envelope); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(envelope, "v1:") || strings.Contains(envelope, secret) {
		t.Fatal("channel configuration was not encrypted")
	}
	if _, err := f.keys.Open("notification_channels", "config", "other", envelope); err == nil {
		t.Fatal("encrypted config was not bound to the channel id")
	}
	f.queue("row", nil, "a", "opened", 0)
	f.write(func(tx *db.Tx) error {
		_, err := DeleteChannel(t.Context(), tx, nil, "a")
		return err
	})
	var dropped bool
	err := f.db.Reader().QueryRowContext(t.Context(), "SELECT channel_id IS NULL FROM notifications_log WHERE id = 'row'").Scan(&dropped)
	if r := f.status("row"); err != nil || !dropped || r.state != "skipped" || r.detail != "channel_deleted" {
		t.Fatalf("deletion history: %+v %v", r, err)
	}
}

func TestRegistryFreezeAndDuplicate(t *testing.T) {
	t.Parallel()
	s := New(nil, nil, nil, nil, Network{})
	n := fakeNotifier(func(context.Context, json.RawMessage, Message) error { return nil })
	if err := s.Register(n); err != nil {
		t.Fatal(err)
	}
	if err := s.Register(n); err == nil {
		t.Fatal("duplicate notifier registration succeeded")
	}
	s.Freeze()
	if err := s.Register(n); err == nil {
		t.Fatal("registration after freeze succeeded")
	}
}

func TestS1_TG_4_UsesRetryAfter(t *testing.T) {
	t.Parallel()
	f := setup(t)
	f.channel("a", true, `{}`)
	f.queue("row", nil, "a", "opened", 0)
	s := f.sender(func(context.Context, json.RawMessage, Message) error {
		return throttleError{}
	}, Network{})
	s.pass(t.Context())
	if r := f.status("row"); r.next != f.clock.Now().Add(90*time.Second).UnixMilli() {
		t.Fatalf("retry_after result: %+v", r)
	}
}

type throttleError struct{}

func (throttleError) Error() string             { return "throttled" }
func (throttleError) RetryAfter() time.Duration { return 90 * time.Second }

func TestS1_A3_SupersededWhileWaitingForSlotIsNotSent(t *testing.T) {
	t.Parallel()
	f := setup(t)
	f.channel("a", true, `{}`)
	f.queue("row", nil, "a", "opened", 0)
	var sent atomic.Int32
	s := f.sender(func(context.Context, json.RawMessage, Message) error {
		sent.Add(1)
		return nil
	}, Network{})
	release := fillSlots(s)
	done := make(chan struct{})
	go func() {
		s.pass(t.Context())
		close(done)
	}()
	time.Sleep(200 * time.Millisecond)
	f.write(func(tx *db.Tx) error {
		_, err := tx.ExecContext(t.Context(), `UPDATE notifications_log SET state = 'skipped',
			error = 'superseded', next_attempt_ms = NULL WHERE id = 'row'`)
		return err
	})
	release()
	<-done
	if n := sent.Load(); n != 0 {
		t.Fatalf("superseded row was sent %d times", n)
	}
	if r := f.status("row"); r.state != "skipped" || r.detail != "superseded" || r.attempts != 0 {
		t.Fatalf("row changed: %+v", r)
	}
}

// TestS1_1_SlowChannelDoesNotDelayOthers: a hung delivery on one channel must not hold back a later wake for
// another channel (the 10 s bound of S1-1).
func TestS1_1_SlowChannelDoesNotDelayOthers(t *testing.T) {
	t.Parallel()
	f := setup(t)
	f.channel("slow", true, `{}`)
	f.channel("fast", true, `{}`)
	f.queue("slow-row", nil, "slow", "opened", 0)
	entered := make(chan string, 4)
	release := make(chan struct{})
	s := f.sender(func(ctx context.Context, _ json.RawMessage, m Message) error {
		entered <- m.Title
		if m.Title == "slow-row" {
			select {
			case <-release:
			case <-ctx.Done():
			}
		}
		return nil
	}, Network{})
	defer func() {
		close(release)
		s.inflight.Wait()
	}()
	s.dispatch(t.Context())
	if got := <-entered; got != "slow-row" {
		t.Fatalf("first send = %s", got)
	}
	// A backlog on the busy channel larger than one page must not hide the other channel's row.
	for i := range 100 {
		f.queue(fmt.Sprintf("backlog-%03d", i), nil, "slow", "opened", 0)
	}
	f.queue("fast-row", nil, "fast", "opened", 0)
	s.dispatch(t.Context())
	select {
	case got := <-entered:
		if got != "fast-row" {
			t.Fatalf("second send = %s", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a hung channel blocked delivery to another channel")
	}
	s.dispatch(t.Context())
	select {
	case got := <-entered:
		t.Fatalf("busy channel got a second worker: %s", got)
	case <-time.After(100 * time.Millisecond):
	}
}

// fillSlots holds every send slot of the hub's channels until the returned release is called.
func fillSlots(s *Sender) func() {
	for range cap(s.hubSlots) {
		s.hubSlots <- struct{}{}
	}
	return func() {
		for range cap(s.hubSlots) {
			<-s.hubSlots
		}
	}
}

func TestS1_OUT_3_ConfigEditedWhileWaitingForSlot(t *testing.T) {
	t.Parallel()
	f := setup(t)
	f.channel("a", true, `{"chat_id":1}`)
	f.queue("row", nil, "a", "opened", 0)
	got := make(chan string, 1)
	s := f.sender(func(_ context.Context, cfg json.RawMessage, _ Message) error {
		got <- string(cfg)
		return nil
	}, Network{})
	release := fillSlots(s)
	done := make(chan struct{})
	go func() {
		s.pass(t.Context())
		close(done)
	}()
	time.Sleep(200 * time.Millisecond)
	envelope, err := f.keys.Seal("notification_channels", "config", "a", []byte(`{"chat_id":2}`))
	if err != nil {
		t.Fatal(err)
	}
	f.write(func(tx *db.Tx) error {
		_, err := tx.ExecContext(t.Context(), "UPDATE notification_channels SET config = ? WHERE id = 'a'", envelope)
		return err
	})
	release()
	<-done
	if cfg := <-got; cfg != `{"chat_id":2}` {
		t.Fatalf("sent with config %s, want the edited one", cfg)
	}
}

func TestS1_OUT_5_TestSendChannelDisabledWhileWaiting(t *testing.T) {
	t.Parallel()
	f := setup(t)
	f.channel("a", true, `{}`)
	s := f.sender(func(context.Context, json.RawMessage, Message) error {
		t.Error("a disabled channel was called")
		return nil
	}, Network{})
	release := fillSlots(s)
	type outcome struct {
		result TestResult
		err    error
	}
	done := make(chan outcome, 1)
	go func() {
		r, err := s.TestSend(t.Context(), nil, "a", nil)
		done <- outcome{r, err}
	}()
	time.Sleep(200 * time.Millisecond)
	f.write(func(tx *db.Tx) error {
		_, err := tx.ExecContext(t.Context(), "UPDATE notification_channels SET enabled = 0 WHERE id = 'a'")
		return err
	})
	release()
	out := <-done
	if out.err != nil || out.result.Error != "channel_unavailable" {
		t.Fatalf("test send = %+v, %v", out.result, out.err)
	}
	var state, detail string
	if err := f.db.Reader().QueryRowContext(t.Context(), `SELECT state, error FROM notifications_log WHERE event = 'test'`).Scan(&state, &detail); err != nil {
		t.Fatal(err)
	}
	if state != "skipped" || detail != "channel_unavailable" {
		t.Fatalf("test row left %s %q", state, detail)
	}
}
