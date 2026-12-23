package alerting

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/windows"
)

// windowSource adds the optional resolver methods of maintenance windows to the test source.
type windowSource struct {
	*routeFixture
	checked bool
	asked   int
	gone    bool
}

func (s *windowSource) Exists(context.Context, db.Querier, string, string) (bool, error) {
	return !s.gone, nil
}

func (*windowSource) Covering(_ context.Context, _ db.Querier, _, id string) ([]windows.Object, error) {
	return []windows.Object{{Type: windows.Site, ID: id}}, nil
}

func (s *windowSource) Recheck(context.Context, *db.Tx, string, string, time.Time) (bool, error) {
	s.asked++
	return s.checked, nil
}

type digestSource struct{ *windowSource }

func (digestSource) Digest(_ context.Context, _ db.Querier, held []Event) (Event, error) {
	digest := held[0]
	digest.DetailID, digest.Reason = "", fmt.Sprintf("%d new or returning errors during maintenance", len(held))
	return digest, nil
}

func newWindowFixture(t *testing.T) (*muteFixture, *windowSource) {
	t.Helper()
	f := newMuteFixture(t)
	source := &windowSource{routeFixture: f.resolver, checked: true}
	f.engine.sources["test"] = source
	return f, source
}

// window runs from now for a time; without an object it covers the whole workspace.
func (f *muteFixture) window(id, object string, d time.Duration) {
	f.t.Helper()
	now := f.clock.Now()
	all := 0
	if object == "" {
		all = 1
	}
	f.sql(fmt.Sprintf(`INSERT INTO maintenance_runs (id, workspace_id, window_id, name, all_objects, start_ms, end_ms)
		VALUES ('%s', 'one', '%s', 'Window', %d, %d, %d)`, id, id, all, now.UnixMilli(), now.Add(d).UnixMilli()))
	if object != "" {
		f.sql(fmt.Sprintf(`INSERT INTO maintenance_run_items (run_id, object_type, object_id) VALUES ('%s', 'site', '%s')`, id, object))
	}
}

func (f *muteFixture) notice(kind, detail string) {
	f.t.Helper()
	f.write(func(ctx context.Context, tx *db.Tx) error {
		event := f.event(kind, Info, "notice "+detail)
		event.DetailID = detail
		return f.engine.Notify(ctx, tx, event)
	})
}

func TestS20_ALR_1_AlertWaitsForTheEndOfTheWindow(t *testing.T) {
	t.Parallel()
	for _, object := range []string{"", "s"} {
		t.Run("object "+object, func(t *testing.T) {
			f, _ := newWindowFixture(t)
			f.sql("UPDATE alert_rules SET repeat_s = 600 WHERE kind = 'test_down'")
			f.window("w", object, time.Hour)
			f.open(Warning, "first")
			f.pass(20 * time.Minute)
			f.open(Critical, "worse")
			f.pass(39 * time.Minute)
			f.sent("inside the window")
			f.pass(2 * time.Minute)
			f.sent("after the window", "opened")
			if m := f.last(); m.Severity != Critical {
				t.Fatalf("sent with severity %s", m.Severity)
			}
			f.pass(time.Minute)
			f.sent("a minute later", "opened")
		})
	}
}

func TestS20_ALR_1_ResolvedInsideTheWindowStaysSilent(t *testing.T) {
	t.Parallel()
	f, _ := newWindowFixture(t)
	f.window("w", "s", time.Hour)
	f.open(Critical, "down")
	f.resolve()
	f.pass(2 * time.Hour)
	f.sent("after the window")
}

func TestS20_ALR_1_AnotherObjectAndMandatoryKindsAreSent(t *testing.T) {
	t.Parallel()
	f, _ := newWindowFixture(t)
	f.window("other", "x", time.Hour)
	f.open(Warning, "down")
	f.sent("a window of another object", "opened")
	f.clock.Advance(time.Minute)
	f.window("all", "", time.Hour)
	f.notice("test_required", "a")
	f.sent("a mandatory notice in a window of the workspace", "opened", "point")
}

func TestS20_ALR_3_RecoveryOfAnAnnouncedIncidentIsSentAtOnce(t *testing.T) {
	t.Parallel()
	f, _ := newWindowFixture(t)
	f.open(Warning, "down")
	f.delivered()
	f.clock.Advance(time.Minute)
	f.window("w", "s", time.Hour)
	f.resolve()
	f.sent("inside the window", "opened", "resolved")
}

func TestS20_ALR_4_HeldAlertWaitsForAFreshCheck(t *testing.T) {
	t.Parallel()
	f, source := newWindowFixture(t)
	source.checked = false
	f.window("w", "s", time.Hour)
	f.open(Critical, "down")
	f.pass(time.Hour + time.Minute)
	f.sent("no check since the end")
	if source.asked != 1 {
		t.Fatalf("asked for %d checks, want 1", source.asked)
	}
	source.checked = true
	f.pass(time.Minute)
	f.sent("the check still found the problem", "opened")
}

func TestS20_ALR_4_WithoutACheckTheAlertGoesOutAfterThreeMinutes(t *testing.T) {
	t.Parallel()
	f, source := newWindowFixture(t)
	source.checked = false
	f.window("w", "s", time.Hour)
	f.open(Critical, "down")
	f.pass(time.Hour + 2*time.Minute)
	f.sent("2 minutes after the end")
	f.pass(2 * time.Minute)
	f.sent("4 minutes after the end", "opened")
}

func TestS20_ALR_5_NoticesHeldByAWindow(t *testing.T) {
	t.Parallel()
	t.Run("one source, one message", func(t *testing.T) {
		f, source := newWindowFixture(t)
		f.engine.sources["test"] = digestSource{source}
		f.window("w", "", time.Hour)
		for _, detail := range []string{"a", "b", "c"} {
			f.notice("test_notice", detail)
		}
		f.pass(59 * time.Minute)
		f.sent("inside the window")
		f.pass(2 * time.Minute)
		f.sent("after the window", "point")
		if m := f.last(); m.Incident == nil || m.Incident.Kind != "test_notice" || !strings.Contains(m.Body, "3 new or returning errors") {
			t.Fatalf("digest = %+v", m)
		}
		f.pass(time.Minute)
		f.sent("a repeated run of the job", "point")
	})
	t.Run("other notices as they were", func(t *testing.T) {
		f, _ := newWindowFixture(t)
		f.window("w", "", time.Hour)
		f.notice("test_notice", "a")
		f.notice("test_notice", "b")
		f.pass(time.Hour + time.Minute)
		f.sent("after the window", "point", "point")
	})
	t.Run("a mute still drops them", func(t *testing.T) {
		f, _ := newWindowFixture(t)
		f.window("w", "", time.Hour)
		f.muteFor(30 * time.Minute)
		f.notice("test_notice", "a")
		f.pass(2 * time.Hour)
		f.sent("after both")
	})
}

func TestS20_ALR_1_AnnouncedIncidentIsQuietInsideTheWindow(t *testing.T) {
	t.Parallel()
	f, _ := newWindowFixture(t)
	f.sql("UPDATE alert_rules SET repeat_s = 600 WHERE kind = 'test_down'")
	f.open(Warning, "down")
	f.delivered()
	f.clock.Advance(time.Minute)
	f.window("w", "s", time.Hour)
	f.pass(20 * time.Minute)
	f.sent("no reminder", "opened")
	f.open(Critical, "worse")
	f.pass(39 * time.Minute)
	f.sent("no escalation", "opened")
	f.pass(2 * time.Minute)
	f.sent("after the window", "opened", "escalated")
}

func TestS20_ALR_4_CheckBegunInsideTheWindowIsNotEnough(t *testing.T) {
	t.Parallel()
	f, source := newWindowFixture(t)
	source.checked = false
	f.window("w", "s", time.Hour)
	// The incident opens after the end, from a check that began before it.
	f.clock.Advance(time.Hour + 10*time.Second)
	f.open(Critical, "down")
	f.sent("no check since the end")
	source.checked = true
	f.pass(time.Minute)
	f.sent("the check still found the problem", "opened")
}

// kinds holds two notices of each point kind that has a rule, sets the rules up and lets the window end.
func (f *muteFixture) kinds(rules string) {
	f.t.Helper()
	f.sql(`INSERT INTO notification_channels (id, workspace_id, name, type, config, is_default, created, updated)
		VALUES ('mail', 'one', 'Mail', 'telegram', 'fixture', 0, 0, 0)`)
	f.window("w", "", time.Hour)
	for _, kind := range []string{"test_notice", "test_return"} {
		f.notice(kind, "a")
		f.notice(kind, "b")
	}
	if rules != "" {
		f.sql(rules)
	}
	f.pass(time.Hour + time.Minute)
}

func TestS20_ALR_5_KindsOfOneSource(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, rules string
		want        []string // the channel and the number of each message
	}{
		{"the same channels", "", []string{"chat 4"}},
		{
			"different channels",
			`INSERT INTO alert_rule_channels (rule_id, channel_id) SELECT id, 'mail' FROM alert_rules WHERE kind = 'test_return'`,
			[]string{"chat 2", "mail 2"},
		},
		{"one kind off", "UPDATE alert_rules SET enabled = 0 WHERE kind = 'test_notice'", []string{"chat 2"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f, source := newWindowFixture(t)
			f.engine.sources["test"] = digestSource{source}
			f.kinds(tc.rules)
			got, err := queryStrings(t.Context(), f.db.Reader(), `SELECT n.channel_id || ' ' || substr(i.last_reason, 1, 1)
				FROM notifications_log n JOIN incidents i ON i.id = n.incident_id ORDER BY n.channel_id`)
			if err != nil || !slices.Equal(got, tc.want) {
				t.Fatalf("messages = %v, %v; want %v", got, err, tc.want)
			}
			if held, err := heldNotices(t.Context(), f.db.Reader()); err != nil || len(held) != 0 {
				t.Fatalf("still held: %v, %v", held, err)
			}
		})
	}
}

func TestS20_ALR_5_SourceDeletedDuringTheWindow(t *testing.T) {
	t.Parallel()
	f, source := newWindowFixture(t)
	f.engine.sources["test"] = digestSource{source}
	source.gone = true
	f.kinds("")
	f.sent("after the window")
	source.gone = false
	f.pass(time.Minute)
	f.sent("the marks are gone too")
}
