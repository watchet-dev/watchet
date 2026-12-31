package errtrack

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

func TestS24_SPK_2_LastHourAgainstTheDayBefore(t *testing.T) {
	t.Parallel()
	hour := time.Unix(100*3600, 0)
	for _, tc := range []struct {
		name        string
		minute      int
		h           issueHours
		last, usual int64
		want        bool
	}{
		{"floor", 0, issueHours{previous: 50, day: 50}, 50, 0, true},
		{"below the floor", 0, issueHours{previous: 49, day: 49}, 49, 0, false},
		{"ten times the average", 0, issueHours{previous: 100, day: 340}, 100, 10, true},
		{"below ten times", 0, issueHours{previous: 99, day: 339}, 99, 10, false},
		{"the oldest hour counts at the start of an hour", 0, issueHours{previous: 100, day: 340, oldest: 24}, 100, 11, false},
		{"half of the hour before", 30, issueHours{current: 30, previous: 40, day: 40}, 50, 1, true},
		{"half is not enough", 30, issueHours{current: 30, previous: 38, day: 38}, 49, 1, false},
		{"a steady stream", 30, issueHours{current: 500, previous: 1000, day: 24000, oldest: 1000}, 1000, 1000, false},
		{"the end of the hour", 59, issueHours{current: 49, previous: 60, day: 60}, 50, 2, true},
	} {
		last, usual, got := tc.h.spike(hour.Add(time.Duration(tc.minute) * time.Minute))
		if last != tc.last || usual != tc.usual || got != tc.want {
			t.Errorf("%s: last %d, usual %d, spike %v; want %d, %d, %v", tc.name, last, usual, got, tc.last, tc.usual, tc.want)
		}
	}
}

// spikeTest has the spike alert turned on for project home.
type spikeTest struct {
	ingestTest
	sent int
}

func spikeFixture(t *testing.T) *spikeTest {
	t.Helper()
	f := &spikeTest{ingestTest: alertFixture(t)}
	f.clock.Advance(100 * time.Hour)
	f.exec(t, `INSERT INTO alert_rules(id,workspace_id,name,kind,target_type,target_id,enabled,created,updated)
		VALUES ('spikes','home','Spikes','error_spike','error_project','home',1,1,1)`)
	return f
}

// burst sends an event of the kind and counts n in the running hour.
func (f *spikeTest) burst(t *testing.T, kind string, n int, props string) {
	t.Helper()
	f.sent++
	if out := sendEvent(f.ingestTest, 1, f.sent, fmt.Sprintf(`,"message":%q,"fingerprint":[%q]%s`, kind, kind, props)); out.Code != 200 {
		t.Fatalf("event %d returned %d", f.sent, out.Code)
	}
	f.exec(t, fmt.Sprintf(`UPDATE error_counts_1h SET n=%d WHERE ts=%d AND issue_id=(SELECT id FROM error_issues WHERE title='%s')`,
		n, f.clock.Now().Truncate(time.Hour).Unix(), kind))
}

func (f *spikeTest) check(t *testing.T) {
	t.Helper()
	if err := f.service.checkSpikes(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// want compares the spike incidents: all of them, the open ones, and their messages.
func (f *spikeTest) want(t *testing.T, when string, all, open, messages int64) {
	t.Helper()
	const spikes = " FROM incidents WHERE kind='error_spike'"
	got := [3]int64{
		scalar(t, f.ingestTest, "SELECT count(*)"+spikes),
		scalar(t, f.ingestTest, "SELECT count(*)"+spikes+" AND state='open'"),
		scalar(t, f.ingestTest, "SELECT count(*) FROM notifications_log WHERE incident_id IN (SELECT id"+spikes+")"),
	}
	if got != [3]int64{all, open, messages} {
		t.Fatalf("%s: %d spike alerts, %d open, %d messages; want %d, %d, %d", when, got[0], got[1], got[2], all, open, messages)
	}
}

func TestS24_SPK_1_OffUntilTheProjectTurnsItOn(t *testing.T) {
	t.Parallel()
	f := spikeFixture(t)
	if kind, ok := f.service.alerts.Kind(alertSpike); !ok || kind.Point || kind.DefaultOn || kind.SourceType != alertSource {
		t.Fatalf("kind = %+v, %v", kind, ok)
	}
	f.exec(t, "DELETE FROM alert_rules")
	f.burst(t, "boom", 80, "")
	f.check(t)
	f.want(t, "off by default", 0, 0, 0)
}

func TestS24_SPK_3_S24_SPK_4_S24_SPK_7_OpensResolvesAndPauses(t *testing.T) {
	t.Parallel()
	f := spikeFixture(t)
	f.burst(t, "boom", 49, "")
	f.check(t)
	f.want(t, "below the floor", 0, 0, 0)
	f.burst(t, "boom", 80, "")
	f.check(t)
	f.check(t)
	f.want(t, "a spike", 1, 1, 1)
	if scalar(t, f.ingestTest, `SELECT count(*) FROM incidents WHERE kind='error_spike' AND value=80 AND severity='warning'
		AND cause LIKE '80 events in the last hour, about 0 an hour before%' AND cause NOT LIKE '%boom%'
		AND url='/w/home/errors/issues/'||detail_id AND detail_id=(SELECT id FROM error_issues)`) != 1 {
		t.Fatal("the alert does not describe the spike")
	}
	f.clock.Advance(2 * time.Hour)
	f.check(t)
	f.want(t, "the spike is over", 1, 0, 2)
	if scalar(t, f.ingestTest, "SELECT count(*) FROM incidents WHERE kind='error_spike' AND last_reason='back to normal'") != 1 {
		t.Fatal("the recovery gives another reason")
	}
	f.burst(t, "boom", 90, "")
	f.check(t)
	f.want(t, "again within 6 hours", 1, 0, 2)
	f.clock.Advance(4 * time.Hour)
	f.burst(t, "boom", 100, "")
	f.check(t)
	f.want(t, "again after 6 hours", 2, 1, 3)
}

func TestS24_SPK_3_ClosesWithTheIssueTheRuleAndTheProject(t *testing.T) {
	t.Parallel()
	f := spikeFixture(t)
	for i, tc := range []struct{ stmt, reason string }{
		{"UPDATE error_issues SET status='ignored'", "issue closed"},
		{"DELETE FROM error_issues", "issue closed"},
		{"UPDATE alert_rules SET enabled=0", "rule disabled"},
	} {
		f.exec(t, "UPDATE alert_rules SET enabled=1")
		f.burst(t, fmt.Sprintf("boom%d", i), 80, "")
		f.check(t)
		f.want(t, "before "+tc.stmt, int64(i+1), 1, int64(2*i+1))
		f.exec(t, tc.stmt)
		f.check(t)
		if n := scalar(t, f.ingestTest, "SELECT count(*) FROM incidents WHERE kind='error_spike' AND state='open'"); n != 0 {
			t.Fatalf("%s: %d alerts still open", tc.stmt, n)
		}
		if scalar(t, f.ingestTest, `SELECT count(*) FROM incidents WHERE kind='error_spike' AND last_reason=? AND resolved_ms=?`,
			tc.reason, f.clock.Now().UnixMilli()) == 0 {
			t.Fatalf("%s: closed with another reason", tc.stmt)
		}
		f.clock.Advance(time.Minute)
	}
	f.exec(t, "UPDATE alert_rules SET enabled=1")
	f.burst(t, "boom", 80, "")
	f.check(t)
	if err := f.db.Write(t.Context(), func(tx *db.Tx) error {
		return f.service.DeleteProject(t.Context(), tx, "home", "home")
	}); err != nil {
		t.Fatal(err)
	}
	if scalar(t, f.ingestTest, "SELECT count(*) FROM incidents WHERE kind='error_spike' AND state='open'") != 0 ||
		scalar(t, f.ingestTest, "SELECT count(*) FROM incidents WHERE kind='error_spike' AND last_reason='deleted'") != 1 {
		t.Fatal("the alert of a deleted project stayed open")
	}
	f.check(t)
}

func TestS24_SPK_5_AtMostTwentyPerProjectAndQuietWhenMuted(t *testing.T) {
	t.Parallel()
	f := spikeFixture(t)
	f.exec(t, fmt.Sprintf("UPDATE error_projects SET muted_until_ms=%d WHERE id='home'", f.clock.Now().Add(30*time.Minute).UnixMilli()))
	for i := range 23 {
		f.burst(t, fmt.Sprintf("boom%02d", i), 100+i, "")
	}
	f.check(t)
	f.want(t, "a bad deploy in a muted project", 20, 20, 0)
	if scalar(t, f.ingestTest, "SELECT min(value) FROM incidents WHERE kind='error_spike'") != 103 {
		t.Fatal("the issues with the most events did not come first")
	}
	f.exec(t, "UPDATE error_issues SET status='resolved', resolved_ms=1 WHERE title IN ('boom22','boom21')")
	f.check(t)
	f.want(t, "two of them resolved", 22, 20, 0)
}

func TestS24_SPK_6_ProjectFiltersAndTheFallbackIssue(t *testing.T) {
	t.Parallel()
	f := spikeFixture(t)
	f.burst(t, "boom", 80, `,"level":"warning","environment":"stage"`)
	f.exec(t, "UPDATE error_projects SET min_alert_level='error' WHERE id='home'")
	f.check(t)
	f.want(t, "a lower level", 0, 0, 0)
	f.exec(t, `UPDATE error_projects SET min_alert_level='warning', alert_envs='["prod"]' WHERE id='home'`)
	f.check(t)
	f.want(t, "another environment", 0, 0, 0)
	f.exec(t, fmt.Sprintf(`UPDATE error_projects SET alert_envs='["prod","stage"]' WHERE id='home';
		UPDATE error_issues SET fingerprint='%s'`, fallbackFingerprint))
	f.check(t)
	f.want(t, "the fallback issue", 0, 0, 0)
	f.exec(t, "UPDATE error_issues SET fingerprint='"+strings.Repeat("a", 64)+"'")
	f.check(t)
	f.want(t, "a matching issue", 1, 1, 1)
}

func TestS24_SPK_7_TitleOnlyWhenTheProjectSendsErrorTexts(t *testing.T) {
	t.Parallel()
	for include, want := range map[bool]string{
		false: "80 events in the last hour, about 2 an hour before · cart.php",
		true:  "80 events in the last hour, about 2 an hour before · Boom · cart.php",
	} {
		got := spikeReason(projectRow{alertIncludeMessage: include}, issueHours{title: "Boom", culprit: "cart.php"}, 80, 2)
		if got != want {
			t.Errorf("include %v: %q, want %q", include, got, want)
		}
	}
}
