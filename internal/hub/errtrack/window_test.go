package errtrack

import (
	"fmt"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/alerting"
)

func TestS20_ALR_5_ErrorsOfAWindowAreOneMessage(t *testing.T) {
	t.Parallel()
	f := ingestFixture(t)
	held := func(kind, issue string, severity alerting.Severity) alerting.Event {
		return alerting.Event{
			WorkspaceID: "home", SourceType: alertSource, SourceID: "home", SourceName: "Shop", DetailID: issue,
			Kind: kind, Severity: severity, Reason: "TypeError", Value: 3, URL: "/w/home/errors/issues/" + issue,
		}
	}
	// Issue b came as new and returned later, so it counts once.
	got, err := alertProjectResolver{db: f.db}.Digest(t.Context(), f.db.Reader(), []alerting.Event{
		held(alertNewIssue, "a", alerting.Warning), held(alertNewIssue, "b", alerting.Critical), held(alertRegression, "b", alerting.Warning),
	})
	if err != nil {
		t.Fatal(err)
	}
	want := alerting.Event{
		WorkspaceID: "home", SourceType: alertSource, SourceID: "home", SourceName: "Shop",
		Kind: alertNewIssue, Severity: alerting.Critical,
		Reason: "2 new or returning errors during maintenance", URL: "/w/home/errors/home",
	}
	if got != want {
		t.Fatalf("digest = %+v, want %+v", got, want)
	}
}

func TestS20_ALR_5_AWindowCountsEveryError(t *testing.T) {
	t.Parallel()
	f := alertFixture(t)
	now := f.clock.Now()
	f.exec(t, fmt.Sprintf(`INSERT INTO maintenance_runs (id,workspace_id,window_id,name,all_objects,start_ms,end_ms)
		VALUES ('run','home','window','Deploy',1,%d,%d)`, now.UnixMilli(), now.Add(time.Hour).UnixMilli()))
	// More than the 20 an ordinary 10 minutes would announce one by one.
	for i := range 25 {
		if out := sendEvent(f, 1, i+1, fmt.Sprintf(`,"fingerprint":["fp%d"]`, i)); out.Code != 200 {
			t.Fatalf("event %d returned %d", i, out.Code)
		}
	}
	if scalar(t, f, "SELECT count(DISTINCT detail_id) FROM incidents WHERE point=1 AND held<>''") != 25 ||
		scalar(t, f, "SELECT count(*) FROM notifications_log") != 0 ||
		scalar(t, f, "SELECT digest_count FROM error_projects WHERE id='home'") != 0 {
		t.Fatal("a window did not hold every error, or counted them toward the 10-minute limit")
	}
}
