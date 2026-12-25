package alerting

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

func (f *muteFixture) count(where string) int {
	f.t.Helper()
	ids, err := queryStrings(f.t.Context(), f.db.Reader(), "SELECT id FROM incidents WHERE "+where)
	if err != nil {
		f.t.Fatal(err)
	}
	return len(ids)
}

func (f *muteFixture) flap(times int) {
	f.t.Helper()
	for range times {
		f.clock.Advance(time.Second)
		f.open(Warning, "down")
		f.clock.Advance(time.Second)
		f.resolve()
		f.delivered()
	}
}

func TestS1_ENG_11_RuleWhoseChannelsAreOffUsesTheDefaults(t *testing.T) {
	t.Parallel()
	f := newMuteFixture(t)
	f.addChannel("own", false)
	f.sql(`INSERT INTO alert_rule_channels SELECT id, 'own' FROM alert_rules WHERE kind = 'test_down'`)
	f.open(Warning, "down")
	f.resolve()
	f.sql("UPDATE notification_channels SET enabled = 0 WHERE id = 'own'")
	f.open(Warning, "down")
	if got := f.messages("channel_id = 'chat' AND event = 'opened'"); len(got) != 1 {
		t.Fatalf("messages of the default channel: %v", got)
	}
}

func TestS1_ENG_19_FlappingOpensTheLastIncidentAgain(t *testing.T) {
	t.Parallel()
	f := newMuteFixture(t)
	f.flap(maxOpenings + 30)
	if got := f.count("true"); got != maxOpenings {
		t.Fatalf("%d incidents, want %d", got, maxOpenings)
	}
	if got := len(f.messages("true")); got != 2*maxOpenings {
		t.Fatalf("%d messages, want %d", got, 2*maxOpenings)
	}
	// An outage that lasts is announced within a minute, and so is its end.
	f.open(Critical, "down for good")
	f.open(Critical, "down for good")
	f.pass(time.Minute)
	f.delivered()
	if m := f.last(); m.Event != "opened" || m.Severity != Critical {
		t.Fatalf("after the hold: %+v", m)
	}
	f.resolve()
	if m := f.last(); m.Event != "resolved" {
		t.Fatalf("after the end: %+v", m)
	}
	f.clock.Advance(time.Hour)
	f.open(Warning, "down")
	if got := f.count("true"); got != maxOpenings+1 {
		t.Fatalf("%d incidents an hour later, want a new one", got)
	}
}

func TestS1_ENG_20_ManyIncidentsOfOneObjectAreCutOff(t *testing.T) {
	t.Parallel()
	f := newMuteFixture(t)
	for n := range maxIncidents + 5 {
		f.write(func(ctx context.Context, tx *db.Tx) error {
			event := f.event("test_down", Warning, "down")
			event.DetailID = fmt.Sprintf("mount-%d", n)
			return f.engine.Open(ctx, tx, event)
		})
	}
	if got := f.count("kind = 'test_down'"); got != maxIncidents {
		t.Fatalf("%d incidents, want %d", got, maxIncidents)
	}
	if got := f.count("kind = 'alert_flood' AND source_name = 'S'"); got != 1 {
		t.Fatalf("%d flood notices, want 1", got)
	}
	f.notify("test_required")
	f.notify("test_notice")
	if got := f.count("kind IN ('test_required', 'test_notice')"); got != 2 {
		t.Fatalf("%d of the other kinds recorded, want 2", got)
	}
}

func TestS1_ENG_20_FloodOfASilencedObjectIsNotTold(t *testing.T) {
	t.Parallel()
	for name, silence := range map[string]func(f *muteFixture){
		"mute":   func(f *muteFixture) { f.muteFor(24 * time.Hour) },
		"rule":   func(f *muteFixture) { f.sql("UPDATE alert_rules SET enabled = 0 WHERE kind = 'test_down'") },
		"window": func(f *muteFixture) { f.window("run", "s", time.Hour) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, _ := newWindowFixture(t)
			silence(f)
			for n := range maxIncidents + 5 {
				f.write(func(ctx context.Context, tx *db.Tx) error {
					event := f.event("test_down", Warning, "down")
					event.DetailID = fmt.Sprintf("mount-%d", n)
					return f.engine.Open(ctx, tx, event)
				})
			}
			if got := f.count("kind = 'test_down'"); got != maxIncidents {
				t.Errorf("%d incidents, want %d", got, maxIncidents)
			}
			if got := f.count("kind = 'alert_flood'"); got != 0 {
				t.Errorf("%d flood notices, want none", got)
			}
		})
	}
}

// The message after a window tells how many notices it held (S20-ALR-5).
func TestS1_ENG_20_NoticesInAWindowAreAllRecorded(t *testing.T) {
	t.Parallel()
	f, _ := newWindowFixture(t)
	f.window("run", "", time.Hour)
	for n := range maxIncidents + 5 {
		f.notice("test_notice", fmt.Sprintf("issue-%d", n))
	}
	if got := f.count("kind = 'test_notice'"); got != maxIncidents+5 {
		t.Fatalf("%d notices, want %d", got, maxIncidents+5)
	}
}

func TestS1_OUT_10_OneOtherChannelTellsAboutAFailingOne(t *testing.T) {
	t.Parallel()
	f := newMuteFixture(t)
	f.addChannel("a_spare", false)
	f.addChannel("b_broken", true)
	f.addChannel("c_default", true)
	f.sql("UPDATE notification_channels SET is_default = 0 WHERE id = 'chat'")
	one := "one"
	report := func(id string) {
		f.sql("UPDATE notification_channels SET last_status = 'failed' WHERE id = '" + id + "'")
		f.write(func(ctx context.Context, tx *db.Tx) error {
			return f.engine.ChannelFailed(ctx, tx, &one, id, "telegram: 403")
		})
	}
	told := func() []string {
		got, err := queryStrings(t.Context(), f.db.Reader(), "SELECT channel_id FROM notifications_log ORDER BY created, rowid")
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	report("b_broken")
	report("b_broken")
	if got := told(); !slices.Equal(got, []string{"c_default"}) {
		t.Fatalf("told %v, want the working default channel once", got)
	}
	f.delivered()
	f.clock.Advance(time.Second)
	report("c_default")
	if got := told(); !slices.Equal(got, []string{"c_default", "a_spare"}) {
		t.Fatalf("told %v, want any other working channel", got)
	}
	f.write(func(ctx context.Context, tx *db.Tx) error { return f.engine.ChannelWorks(ctx, tx, &one, "b_broken") })
	f.write(func(ctx context.Context, tx *db.Tx) error {
		return f.engine.ChannelClosed(ctx, tx, &one, "c_default", "channel deleted")
	})
	if got := f.count("state = 'open'"); got != 0 {
		t.Fatalf("%d incidents still open", got)
	}
}
