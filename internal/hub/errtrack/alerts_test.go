package errtrack

import (
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/alerting"
)

func alertFixture(t *testing.T) ingestTest {
	t.Helper()
	f := ingestFixture(t)
	engine := alerting.New(f.db, f.clock, slog.New(slog.DiscardHandler), func() string { return "https://hub.test" })
	if err := f.service.RegisterAlerts(engine); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"error_new_issue", "error_regression"} {
		kind, ok := engine.Kind(name)
		if !ok || !kind.Point || !kind.DefaultOn || kind.SourceType != "error_project" {
			t.Fatalf("kind %s was not registered with the expected defaults", name)
		}
	}
	f.exec(t, `INSERT INTO notification_channels (id,workspace_id,name,type,config,created,updated) VALUES ('channel','home','Ops','telegram','{}',1,1)`)
	return f
}

func TestS4_ALR_1_S4_ALR_2_S4_ALR_3_S4_ALR_4_Digest(t *testing.T) {
	t.Parallel()
	f := alertFixture(t)
	f.exec(t, `UPDATE error_projects SET alert_envs='["prod"]' WHERE id='home'`)
	for i, props := range []string{`,"environment":"prod","level":"warning"`, `,"environment":"test","level":"fatal"`} {
		if out := sendEvent(f, 1, i+1, props); out.Code != 200 {
			t.Fatal(out.Code)
		}
	}
	if scalar(t, f, "SELECT count(*) FROM incidents") != 0 || scalar(t, f, "SELECT digest_count FROM error_projects WHERE id='home'") != 0 {
		t.Fatal("filtered items changed alert state")
	}
	for i := 1; i <= 22; i++ {
		if out := sendEvent(f, 1, 100+i, fmt.Sprintf(`,"fingerprint":["fp%d"],"environment":"prod","level":"fatal"`, i)); out.Code != 200 {
			t.Fatalf("event %d returned %d", i, out.Code)
		}
	}
	if scalar(t, f, "SELECT count(*) FROM incidents WHERE severity='critical' AND kind='error_new_issue'") != 21 ||
		scalar(t, f, "SELECT count(*) FROM notifications_log") != 21 ||
		scalar(t, f, `SELECT count(*) FROM incidents WHERE detail_id='' AND url='/w/home/errors/home' AND cause LIKE 'More than 20%'`) != 1 {
		t.Fatal("digest failed to send twenty point alerts and one summary")
	}
	f.clock.Advance(10 * time.Minute)
	envelope := "{}\n" + item("event", `{"fingerprint":["new"],"environment":"prod"}`, false) + item("event", `{"fingerprint":["another"],"environment":"prod"}`, false)
	if out := f.req("POST", validPath, strings.NewReader(envelope), nil); out.Code != 200 {
		t.Fatal(out.Code)
	}
	if scalar(t, f, "SELECT count(*) FROM notifications_log") != 23 ||
		scalar(t, f, "SELECT digest_count FROM error_projects WHERE id='home'") != 2 {
		t.Fatal("new digest window did not allow multiple events from an envelope")
	}
}

func TestS4_ALR_8_IssueLimitIsReported(t *testing.T) {
	t.Parallel()
	f := alertFixture(t)
	f.exec(t, "UPDATE error_projects SET max_issues=25 WHERE id='home'")
	sent := 0
	send := func(n int) {
		t.Helper()
		for range n {
			sent++
			if out := sendEvent(f, 1, sent, fmt.Sprintf(`,"fingerprint":["kind%d"]`, sent)); out.Code != 200 {
				t.Fatalf("event %d returned %d", sent, out.Code)
			}
		}
	}
	notices := func(want int64) {
		t.Helper()
		got := scalar(t, f, `SELECT count(*) FROM incidents WHERE kind='error_new_issue' AND detail_id='' AND url='/w/home/errors/home'
			AND cause LIKE 'The project reached its limit of 25 issues%'`)
		if got != want {
			t.Fatalf("%d notices about the issue limit, want %d", got, want)
		}
	}
	// The burst is over the digest's 20 alerts when it reaches the limit.
	send(25)
	notices(0)
	send(5)
	notices(1)
	f.clock.Advance(24 * time.Hour)
	send(3)
	notices(2)
	f.exec(t, "UPDATE error_issues SET status='ignored' WHERE title='Too many issues'")
	f.clock.Advance(24 * time.Hour)
	send(1)
	notices(2)
}

func TestS4_ALR_4_S4_ALR_6_OverridesAndMute(t *testing.T) {
	t.Parallel()
	f := alertFixture(t)
	f.exec(t, `INSERT INTO alert_rules(id,workspace_id,name,kind,target_type,target_id,enabled,created,updated)
		VALUES ('override','home','Override','error_regression','error_project','home',0,1,1)`)
	if out := sendEvent(f, 1, 1, `,"fingerprint":["first"]`); out.Code != 200 {
		t.Fatal(out.Code)
	}
	f.exec(t, fmt.Sprintf("UPDATE error_issues SET status='resolved',resolved_ms=%d", f.clock.Now().UnixMilli()))
	if out := sendEvent(f, 1, 2, `,"fingerprint":["first"]`); out.Code != 200 {
		t.Fatal(out.Code)
	}
	if scalar(t, f, "SELECT count(*) FROM incidents WHERE kind='error_regression'") != 1 ||
		scalar(t, f, "SELECT count(*) FROM notifications_log") != 1 ||
		scalar(t, f, "SELECT digest_count FROM error_projects WHERE id='home'") != 1 {
		t.Fatal("disabled regression counted toward digest or notified")
	}
	f.exec(t, fmt.Sprintf("UPDATE error_projects SET muted_until_ms=%d WHERE id='home'", f.clock.Now().Add(time.Minute).UnixMilli()))
	if out := sendEvent(f, 1, 3, `,"fingerprint":["muted"]`); out.Code != 200 {
		t.Fatal(out.Code)
	}
	if scalar(t, f, "SELECT count(*) FROM incidents") != 3 || scalar(t, f, "SELECT count(*) FROM notifications_log") != 1 ||
		scalar(t, f, "SELECT digest_count FROM error_projects WHERE id='home'") != 1 {
		t.Fatal("mute counted toward digest or notified")
	}
	f.exec(t, `UPDATE workspaces SET status='suspended' WHERE id='home'`)
	if out := sendEvent(f, 1, 4, `,"fingerprint":["suspended"]`); out.Code != 403 {
		t.Fatal(out.Code)
	}
	if scalar(t, f, "SELECT count(*) FROM incidents") != 3 {
		t.Fatal("suspended workspace emitted alerts")
	}
}

func TestS4_ALR_7_FirstQualifyingEventAlerts(t *testing.T) {
	t.Parallel()
	f := alertFixture(t)
	f.exec(t, `UPDATE error_projects SET alert_envs='["production"]' WHERE id='home'`)
	n := 0
	send := func(fingerprint, props string) {
		t.Helper()
		n++
		if out := sendEvent(f, 1, n, `,"fingerprint":["`+fingerprint+`"]`+props); out.Code != 200 {
			t.Fatalf("event %d returned %d", n, out.Code)
		}
	}
	alerts := func(when string, newIssues, regressions int64) {
		t.Helper()
		gotNew := scalar(t, f, "SELECT count(*) FROM incidents WHERE kind='error_new_issue'")
		gotBack := scalar(t, f, "SELECT count(*) FROM incidents WHERE kind='error_regression'")
		if gotNew != newIssues || gotBack != regressions {
			t.Fatalf("%s: %d new and %d regression alerts, want %d and %d", when, gotNew, gotBack, newIssues, regressions)
		}
	}
	const staging, production = `,"environment":"staging"`, `,"environment":"production"`

	send("env", staging)
	alerts("seen only in staging", 0, 0)
	send("env", production)
	alerts("reached production", 1, 0)
	send("env", production)
	alerts("again in production", 1, 0)
	if cause := scalar(t, f, "SELECT count(*) FROM incidents WHERE cause LIKE '%production%'"); cause != 1 {
		t.Fatal("the alert does not name the environment that made it qualify")
	}

	f.exec(t, fmt.Sprintf("UPDATE error_issues SET status='resolved',resolved_ms=%d", f.clock.Now().UnixMilli()))
	send("env", staging)
	alerts("came back in staging", 1, 0)
	send("env", production)
	alerts("the regression reached production", 1, 1)
	send("env", production)
	alerts("the regression again", 1, 1)

	send("level", production+`,"level":"warning"`)
	alerts("below the lowest level", 1, 1)
	send("level", production)
	alerts("rose to error", 2, 1)

	send("ignored", staging)
	f.exec(t, "UPDATE error_issues SET status='ignored', ignore_until_count=event_count+2 WHERE last_env='staging'")
	send("ignored", production)
	alerts("ignored in production", 2, 1)
	send("ignored", production)
	alerts("the ignore ended", 3, 1)
	send("ignored", production)
	alerts("after the ignore", 3, 1)
}

func TestS4_ALR_5_IPLiteralURLReasonCanary(t *testing.T) {
	t.Parallel()
	const canary = "http://10.1.2.3/x?token=synthetic-query-canary#synthetic-fragment-canary"
	event := Event{
		Title: canary, Exceptions: []Exception{{Type: canary}},
		Culprit: canary, Environment: canary, Release: canary,
	}
	for _, includeMessage := range []bool{false, true} {
		reason := alertReason(event, includeMessage)
		if strings.Contains(reason, "canary") || strings.Count(reason, "http://<ip>/x") != 4 {
			t.Errorf("reason did not strip URL secrets in every part (include message %t): %q", includeMessage, reason)
		}
	}
}

func TestS4_ALR_5_IPv6ReasonPunctuation(t *testing.T) {
	t.Parallel()
	event := Event{Title: "2001:db8::1: [2001:db8::2], 2001:db8::3..."}
	if got := alertReason(event, true); got != "<ip>: [<ip>], <ip>..." {
		t.Errorf("IPv6 reason = %q", got)
	}
}

func TestS4_ALR_5_AlertReason(t *testing.T) {
	t.Parallel()
	event := Event{
		Exceptions:  []Exception{{Type: "Error a@example.test 192.0.2.3 4111-1111-1111-1111", Value: "unlisted-canary"}},
		Culprit:     "worker b@example.test 2001:db8::1 4111-1111-1111-1111",
		Environment: "test c@example.test 192.0.2.4 4111-1111-1111-1111",
		Release:     "r1 d@example.test 192.0.2.5 4111-1111-1111-1111",
		Title:       "Title e@example.test 192.0.2.6 4111-1111-1111-1111",
	}
	for _, enabled := range []bool{false, true} {
		got := alertReason(event, enabled)
		if strings.Contains(got, "@example.test") || strings.Contains(got, "192.0.2.") ||
			strings.Contains(got, "2001:db8") || strings.Contains(got, "4111") || strings.Contains(got, "unlisted-canary") {
			t.Fatal("outbound reason contains private data")
		}
		if strings.Count(got, "<email>") != 4 || strings.Count(got, "<ip>") != 4 || strings.Count(got, filtered) != 4 {
			t.Fatal("outbound filter did not apply to every part")
		}
		if strings.HasPrefix(got, "Title ") != enabled {
			t.Fatal("message was included with the wrong toggle")
		}
	}
	scrubValues(&event, false)
	if got := alertReason(event, true); strings.Count(got, "<ip>") != 4 || strings.Contains(got, "192.0.2.") {
		t.Fatal("stored value scrubbing prevented outbound IP masking")
	}
	if got := alertReason(Event{}, false); got != "Message" {
		t.Errorf("empty event reason = %q", got)
	}
	if got := alertReason(Event{Culprit: "place", Environment: "test", Release: "release"}, false); got != "Message at place · test · release" {
		t.Errorf("reason with optional parts = %q", got)
	}
}
