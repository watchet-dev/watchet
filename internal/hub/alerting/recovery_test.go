package alerting

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

// messages lists the queued messages as "channel event", in order.
func (f *muteFixture) messages(where string) []string {
	f.t.Helper()
	got, err := queryStrings(f.t.Context(), f.db.Reader(),
		"SELECT channel_id || ' ' || event FROM notifications_log WHERE "+where+" ORDER BY channel_id, created, id")
	if err != nil {
		f.t.Fatal(err)
	}
	return got
}

func (f *muteFixture) addChannel(id string, isDefault bool) {
	f.t.Helper()
	f.write(func(ctx context.Context, tx *db.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO notification_channels (id, workspace_id, name, type, is_default, config, created, updated)
			VALUES (?, 'one', ?, 'telegram', ?, 'fixture', 0, 0)`, id, id, isDefault)
		return err
	})
}

func (f *muteFixture) notify(kind string) {
	f.t.Helper()
	f.write(func(ctx context.Context, tx *db.Tx) error {
		return f.engine.Notify(ctx, tx, f.event(kind, Info, "something happened"))
	})
}

// TestS1_ENG_14_RecoveryFollowsAnyMessage: whoever was told about an incident by any of its messages, a summary
// included, hears that it is over; whoever got nothing hears nothing.
func TestS1_ENG_14_RecoveryFollowsAnyMessage(t *testing.T) {
	t.Parallel()
	const (
		collapsed = "state = 'skipped', error = 'collapsed', next_attempt_ms = NULL"
		failed    = "state = 'failed', error = 'refused', next_attempt_ms = NULL"
		limited   = "state = 'skipped', error = 'email_limit_workspace', next_attempt_ms = NULL"
	)
	for _, tc := range []struct {
		name, opened string
		remind       bool
		want         []string
	}{
		{"folded into a summary", collapsed, false, []string{"chat resolved"}},
		{"failed, then a reminder arrived, also on a new channel", failed, true, []string{"chat resolved", "new resolved"}},
		{"failed", failed, false, nil},
		{"over a limit", limited, false, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newMuteFixture(t)
			f.sql("UPDATE alert_rules SET repeat_s = 300 WHERE kind = 'test_down'")
			f.open(Warning, "down")
			f.sql("UPDATE notifications_log SET " + tc.opened)
			if tc.remind {
				f.addChannel("new", true)
				f.pass(5 * time.Minute)
				f.delivered()
			}
			f.clock.Advance(time.Second)
			f.resolve()
			if got := f.messages("event = 'resolved'"); !slices.Equal(got, tc.want) {
				t.Fatalf("recoveries = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestS1_ENG_14_NewAlertReplacesAWaitingRecovery: a recovery that waits for its retry is not sent after the message
// that the same object is down again; another object's recovery stays.
func TestS1_ENG_14_NewAlertReplacesAWaitingRecovery(t *testing.T) {
	t.Parallel()
	f := newMuteFixture(t)
	other := f.event("test_down", Warning, "down")
	other.SourceID = "other"
	both := func(change func(context.Context, *db.Tx, Event) error) {
		t.Helper()
		f.clock.Advance(time.Second)
		f.write(func(ctx context.Context, tx *db.Tx) error {
			return errors.Join(change(ctx, tx, f.event("test_down", Warning, "down")), change(ctx, tx, other))
		})
	}
	both(f.engine.Open)
	f.delivered()
	both(f.engine.Resolve)
	f.clock.Advance(time.Second)
	f.open(Warning, "down again")

	want := []string{"resolved of other", "opened of object"}
	got, err := queryStrings(t.Context(), f.db.Reader(), `SELECT n.event || ' of ' || CASE i.source_id WHEN 'other' THEN 'other' ELSE 'object' END
		FROM notifications_log n JOIN incidents i ON i.id = n.incident_id WHERE n.state = 'pending' ORDER BY n.created, n.id`)
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("waiting messages = %v, %v, want %v", got, err, want)
	}
	if n := f.count("source_id = 'other'"); n != 1 {
		t.Fatalf("incidents of the other object = %d", n)
	}
}

// TestS1_ENG_15_NoReminderBehindAWaitingMessage: while a channel still has an unsent message of the incident, as
// during hours without internet, reminders do not pile up behind it; the other channels get theirs.
func TestS1_ENG_15_NoReminderBehindAWaitingMessage(t *testing.T) {
	t.Parallel()
	f := newMuteFixture(t)
	f.addChannel("other", true)
	f.sql("UPDATE alert_rules SET repeat_s = 300 WHERE kind = 'test_down'")
	f.open(Warning, "down")
	f.sql("UPDATE notifications_log SET state = 'sent', sent_ms = created, next_attempt_ms = NULL WHERE channel_id = 'other'")
	for range 12 {
		f.pass(5 * time.Minute)
	}
	if got := f.messages("state = 'pending'"); !slices.Equal(got, []string{"chat opened", "other reminder"}) {
		t.Fatalf("waiting messages = %v", got)
	}
	// Once the waiting messages are out, the reminders go on at the rule's interval.
	f.delivered()
	f.pass(4 * time.Minute)
	if got := f.messages("state = 'pending'"); len(got) != 0 {
		t.Fatalf("reminders before the interval = %v", got)
	}
	f.pass(time.Minute)
	if got := f.messages("state = 'pending'"); !slices.Equal(got, []string{"chat reminder", "other reminder"}) {
		t.Fatalf("next reminders = %v", got)
	}
}

// TestS1_ENG_11_RequiredNoticeReachesTheDefaultChannels: a rule's or an object's own channels are added to the
// default ones for a mandatory kind and replace them for any other.
func TestS1_ENG_11_RequiredNoticeReachesTheDefaultChannels(t *testing.T) {
	t.Parallel()
	f := newMuteFixture(t)
	f.addChannel("own", false)
	f.addChannel("spare", false)
	f.sql(`INSERT INTO alert_rule_channels SELECT id, 'own' FROM alert_rules WHERE kind IN ('test_notice', 'test_required')`)
	f.notify("test_notice")
	if got := f.messages("1"); !slices.Equal(got, []string{"own point"}) {
		t.Fatalf("an ordinary notice went to %v", got)
	}
	f.sql("DELETE FROM notifications_log")
	f.notify("test_required")
	if got := f.messages("1"); !slices.Equal(got, []string{"chat point", "own point"}) {
		t.Fatalf("a mandatory notice went to %v", got)
	}
	f.sql("DELETE FROM notifications_log; DELETE FROM alert_rule_channels")
	f.resolver.routes = []string{"own"}
	f.notify("test_required")
	if got := f.messages("1"); !slices.Equal(got, []string{"chat point", "own point"}) {
		t.Fatalf("a mandatory notice of an object with its own channels went to %v", got)
	}
}
