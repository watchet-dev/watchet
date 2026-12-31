package alerting

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/db"
)

// muteFixture is a workspace with one default channel and a kind whose object can be muted.
type muteFixture struct {
	t        *testing.T
	engine   *Engine
	db       *db.DB
	clock    *clock.Fake
	resolver *routeFixture
}

func newMuteFixture(t *testing.T) *muteFixture {
	t.Helper()
	e, d, c := fixture(t)
	f := &muteFixture{t: t, db: d, clock: c, resolver: new(routeFixture)}
	f.sql(`INSERT INTO workspaces (id, name, slug, created, updated) VALUES ('one', 'One', 'one', 0, 0);
		INSERT INTO notification_channels (id, workspace_id, name, type, config, created, updated)
		VALUES ('chat', 'one', 'Chat', 'telegram', 'fixture', 0, 0)`)
	f.start(e)
	return f
}

// start registers the kinds on an engine, as a starting hub does.
func (f *muteFixture) start(e *Engine) {
	f.t.Helper()
	if err := e.RegisterSource("test", f.resolver); err != nil {
		f.t.Fatal(err)
	}
	for _, k := range []KindSpec{
		{Name: "test_down", SourceType: "test", Severity: Warning, DefaultOn: true},
		{Name: "test_notice", SourceType: "test", Severity: Info, Point: true, DefaultOn: true},
		{Name: "test_return", SourceType: "test", Severity: Info, Point: true, DefaultOn: true},
		{Name: "test_required", SourceType: "test", Severity: Info, Point: true, DefaultOn: true, Mandatory: true},
	} {
		if err := e.RegisterKind(k); err != nil {
			f.t.Fatal(err)
		}
	}
	if err := e.Seed(f.t.Context()); err != nil {
		f.t.Fatal(err)
	}
	f.engine = e
}

func (f *muteFixture) write(fn func(ctx context.Context, tx *db.Tx) error) {
	f.t.Helper()
	ctx := f.t.Context()
	if err := f.db.Write(ctx, func(tx *db.Tx) error { return fn(ctx, tx) }); err != nil {
		f.t.Fatal(err)
	}
}

func (f *muteFixture) sql(query string) {
	f.t.Helper()
	f.write(func(ctx context.Context, tx *db.Tx) error {
		_, err := tx.ExecContext(ctx, query)
		return err
	})
}

func (f *muteFixture) event(kind string, severity Severity, reason string) Event {
	return Event{
		WorkspaceID: "one", SourceType: "test", SourceID: "s", SourceName: "S", Kind: kind, Severity: severity,
		Reason: reason, URL: "/w/one/test",
	}
}

func (f *muteFixture) open(severity Severity, reason string) {
	f.t.Helper()
	f.write(func(ctx context.Context, tx *db.Tx) error {
		return f.engine.Open(ctx, tx, f.event("test_down", severity, reason))
	})
}

func (f *muteFixture) resolve() {
	f.t.Helper()
	f.write(func(ctx context.Context, tx *db.Tx) error {
		return f.engine.Resolve(ctx, tx, f.event("test_down", Warning, "recovered"))
	})
}

func (f *muteFixture) muteFor(d time.Duration) { f.resolver.mute = f.clock.Now().Add(d) }

// pass moves the clock and runs the minute job at its end.
func (f *muteFixture) pass(d time.Duration) {
	f.t.Helper()
	f.clock.Advance(d)
	if err := f.engine.remind(f.t.Context()); err != nil {
		f.t.Fatal(err)
	}
}

func (f *muteFixture) sent(step string, want ...string) {
	f.t.Helper()
	got, err := queryStrings(f.t.Context(), f.db.Reader(), "SELECT event FROM notifications_log ORDER BY created, rowid")
	if err != nil {
		f.t.Fatal(err)
	}
	if !slices.Equal(got, want) {
		f.t.Fatalf("%s: messages %v, want %v", step, got, want)
	}
}

func (f *muteFixture) last() Message {
	f.t.Helper()
	bodies, err := queryStrings(f.t.Context(), f.db.Reader(), "SELECT body FROM notifications_log ORDER BY created DESC, rowid DESC LIMIT 1")
	if err != nil || len(bodies) != 1 {
		f.t.Fatalf("last message: %v, %v", bodies, err)
	}
	var m Message
	if err := json.Unmarshal([]byte(bodies[0]), &m); err != nil {
		f.t.Fatal(err)
	}
	return m
}

func (f *muteFixture) delivered() {
	f.t.Helper()
	f.sql("UPDATE notifications_log SET state = 'sent', sent_ms = created, next_attempt_ms = NULL WHERE state = 'pending'")
}

func TestS1_ENG_12_HeldAlertIsSentWhenTheMuteEnds(t *testing.T) {
	t.Parallel()
	f := newMuteFixture(t)
	f.sql("UPDATE alert_rules SET repeat_s = 600 WHERE kind = 'test_down'")
	f.muteFor(2 * time.Hour)
	f.open(Warning, "status 502")
	f.pass(2*time.Hour - time.Minute)
	f.sent("muted")
	f.pass(time.Minute)
	f.sent("the mute ended", "opened")
	if m := f.last(); m.Body != "Workspace: One\nReason: HTTP 502\nSince 00:00 (2 h)" {
		t.Errorf("held alert says %q", m.Body)
	}
	f.delivered()
	f.pass(time.Minute)
	f.sent("a minute later", "opened")
	f.pass(9 * time.Minute)
	f.sent("the reminder is due", "opened", "reminder")
	f.delivered()
	f.resolve()
	f.sent("recovered", "opened", "reminder", "resolved")
}

func TestS1_ENG_12_HeldAlertFollowsTheMute(t *testing.T) {
	t.Parallel()
	f := newMuteFixture(t)
	f.muteFor(time.Hour)
	f.open(Warning, "")
	f.pass(30 * time.Minute)
	f.muteFor(3 * time.Hour)
	f.pass(time.Hour)
	f.sent("the mute was extended")
	f.resolver.mute = time.Time{}
	f.pass(time.Minute)
	f.sent("the mute was lifted by hand", "opened")
	f.muteFor(time.Hour)
	f.pass(2 * time.Hour)
	f.sent("an announced incident is not announced again after another mute", "opened")
}

func TestS1_ENG_12_HeldAlertSurvivesARestart(t *testing.T) {
	t.Parallel()
	f := newMuteFixture(t)
	f.muteFor(time.Hour)
	f.open(Warning, "")
	f.start(New(f.db, f.clock, nil, func() string { return "https://hub.test" }))
	f.pass(time.Hour)
	f.sent("after a restart", "opened")
}

func TestS1_ENG_12_ResolvedDuringTheMuteStaysSilent(t *testing.T) {
	t.Parallel()
	for name, end := range map[string]func(context.Context, *Engine, *db.Tx, Event) error{
		"recovered": func(ctx context.Context, e *Engine, tx *db.Tx, event Event) error { return e.Resolve(ctx, tx, event) },
		"paused or deleted": func(ctx context.Context, e *Engine, tx *db.Tx, event Event) error {
			return e.ResolveAll(ctx, tx, event.SourceType, event.SourceID, "paused")
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newMuteFixture(t)
			f.muteFor(time.Hour)
			f.open(Warning, "")
			f.write(func(ctx context.Context, tx *db.Tx) error {
				return end(ctx, f.engine, tx, f.event("test_down", Warning, ""))
			})
			f.pass(2 * time.Hour)
			f.sent("after the mute")
		})
	}
}

func TestS1_ENG_12_HeldEscalation(t *testing.T) {
	t.Parallel()
	t.Run("of an announced incident", func(t *testing.T) {
		t.Parallel()
		f := newMuteFixture(t)
		f.open(Warning, "")
		f.delivered()
		f.muteFor(time.Hour)
		f.open(Critical, "")
		f.pass(30 * time.Minute)
		f.sent("muted", "opened")
		f.pass(30 * time.Minute)
		f.sent("the mute ended", "opened", "escalated")
		if m := f.last(); m.Severity != Critical || m.Body != "Workspace: One\nSeverity raised to critical\nSince 00:00 (1 h)" {
			t.Errorf("held escalation says %q, severity %s", m.Body, m.Severity)
		}
		f.delivered()
		f.resolve()
		f.sent("recovered", "opened", "escalated", "resolved")
	})
	t.Run("of an incident opened during the mute", func(t *testing.T) {
		t.Parallel()
		f := newMuteFixture(t)
		f.muteFor(time.Hour)
		f.open(Warning, "")
		f.open(Critical, "")
		f.pass(time.Hour)
		f.sent("the mute ended", "opened")
		if m := f.last(); m.Severity != Critical {
			t.Errorf("severity %s, want the current one", m.Severity)
		}
	})
	t.Run("between the end of the mute and the job", func(t *testing.T) {
		t.Parallel()
		f := newMuteFixture(t)
		f.muteFor(time.Hour)
		f.open(Warning, "")
		f.clock.Advance(time.Hour)
		f.open(Critical, "")
		f.sent("the first message opens the incident", "opened")
		f.pass(time.Minute)
		f.sent("the job adds nothing", "opened")
	})
}

// Only a mute holds a message back: an incident nobody would have heard of stays unannounced.
func TestS1_ENG_12_OtherSilencesAreNotHeld(t *testing.T) {
	t.Parallel()
	const (
		channelOff = "UPDATE notification_channels SET enabled = 0"
		channelOn  = "UPDATE notification_channels SET enabled = 1"
		ruleOff    = "UPDATE alert_rules SET enabled = 0 WHERE kind = 'test_down'"
		ruleOn     = "UPDATE alert_rules SET enabled = 1 WHERE kind = 'test_down'"
	)
	for _, tc := range []struct {
		name, before, atEnd, after string
		mute                       time.Duration
	}{
		{name: "no channel, not muted", before: channelOff, after: channelOn},
		{name: "rule disabled, not muted", before: ruleOff, after: ruleOn},
		{name: "no channel when it opened", before: channelOff, after: channelOn, mute: time.Hour},
		{name: "rule disabled when it opened", before: ruleOff, after: ruleOn, mute: time.Hour},
		{name: "no channel when the mute ended", atEnd: channelOff, after: channelOn, mute: time.Hour},
		{name: "rule disabled when the mute ended", atEnd: ruleOff, after: ruleOn, mute: time.Hour},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newMuteFixture(t)
			step := func(query string) {
				if query != "" {
					f.sql(query)
				}
			}
			step(tc.before)
			f.muteFor(tc.mute)
			f.open(Warning, "")
			f.pass(30 * time.Minute)
			step(tc.atEnd)
			f.pass(time.Hour)
			step(tc.after)
			f.pass(time.Hour)
			f.sent("in the end")
		})
	}
}

func TestS1_ENG_12_HeldAlertWaitsForASuspendedWorkspace(t *testing.T) {
	t.Parallel()
	f := newMuteFixture(t)
	f.muteFor(time.Hour)
	f.open(Warning, "")
	f.sql("UPDATE workspaces SET status = 'suspended'")
	f.pass(2 * time.Hour)
	f.sent("suspended")
	f.sql("UPDATE workspaces SET status = 'active'")
	f.pass(time.Minute)
	f.sent("active again", "opened")
}

func TestS1_ENG_12_NoticesAreNotHeld(t *testing.T) {
	t.Parallel()
	f := newMuteFixture(t)
	f.muteFor(time.Hour)
	f.write(func(ctx context.Context, tx *db.Tx) error {
		if err := f.engine.Notify(ctx, tx, f.event("test_notice", Info, "")); err != nil {
			return err
		}
		return f.engine.Notify(ctx, tx, f.event("test_required", Info, ""))
	})
	f.sent("a mandatory notice passes the mute", "point")
	f.pass(2 * time.Hour)
	f.sent("the other one is dropped", "point")
}

// TestS1_ENG_15_OneFailingIncidentHoldsNobodyBack: held alerts, reminders and held notices of other objects go out when
// one object cannot be written.
func TestS1_ENG_15_OneFailingIncidentHoldsNobodyBack(t *testing.T) {
	t.Parallel()
	f := newMuteFixture(t)
	f.sql("UPDATE alert_rules SET repeat_s = 300 WHERE kind = 'test_down'")
	for _, id := range []string{"a", "b"} {
		f.write(func(ctx context.Context, tx *db.Tx) error {
			event := f.event("test_down", Warning, "down")
			event.SourceID = id
			if err := f.engine.Open(ctx, tx, event); err != nil {
				return err
			}
			event.Kind, event.Severity = "test_notice", Info
			return f.engine.Notify(ctx, tx, event)
		})
	}
	f.sql(`DELETE FROM notifications_log; UPDATE incidents SET held = 'opened'`)
	f.sql(`CREATE TRIGGER refuse_one BEFORE INSERT ON notifications_log
		WHEN (SELECT source_id FROM incidents WHERE id = NEW.incident_id) = 'a'
		BEGIN SELECT RAISE(ABORT, 'fixture failure'); END`)
	minute := func(step string, want ...string) {
		t.Helper()
		if err := f.engine.remind(t.Context()); err == nil {
			t.Fatalf("%s: the failure of one object is hidden", step)
		}
		got, err := queryStrings(t.Context(), f.db.Reader(), `SELECT i.source_id || ' ' || n.event FROM notifications_log n
			JOIN incidents i ON i.id = n.incident_id ORDER BY n.created, n.event`)
		if err != nil || !slices.Equal(got, want) {
			t.Fatalf("%s: messages %v, %v, want %v", step, got, err, want)
		}
		f.delivered()
	}
	minute("held", "b opened", "b point")
	f.clock.Advance(5 * time.Minute)
	f.sql(`UPDATE incidents SET held = '', last_notified_ms = 1 WHERE source_id = 'a' AND point = 0`)
	minute("reminders", "b opened", "b point", "b reminder")
}
