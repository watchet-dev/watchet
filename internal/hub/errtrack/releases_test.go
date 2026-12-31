package errtrack

import (
	"fmt"
	"testing"
	"time"
)

func sendRelease(t *testing.T, f ingestTest, n int, kind, release string) {
	t.Helper()
	if out := sendEvent(f, 1, n, fmt.Sprintf(`,"fingerprint":[%q],"release":%q`, kind, release)); out.Code != 200 {
		t.Fatalf("event %d returned %d", n, out.Code)
	}
}

func TestS24_REL_1_EveryCountedEventRecordsItsRelease(t *testing.T) {
	t.Parallel()
	f := ingestFixture(t)
	first := f.clock.Now().UnixMilli()
	sendRelease(t, f, 1, "a", "r1")
	f.clock.Advance(time.Minute)
	sendRelease(t, f, 2, "a", "r2")
	sendRelease(t, f, 3, "b", "r1")
	sendRelease(t, f, 4, "b", "")
	last := f.clock.Now().UnixMilli()
	f.clock.Advance(time.Minute)
	sendRelease(t, f, 1, "a", "r1") // the same event again
	if n := scalar(t, f, "SELECT count(*) FROM error_issue_releases"); n != 3 {
		t.Fatalf("%d releases of issues, want 3", n)
	}
	if scalar(t, f, `SELECT count(*) FROM error_releases WHERE project_id='home' AND last_seen_ms=?
			AND first_seen_ms=CASE release WHEN 'r1' THEN ? WHEN 'r2' THEN ? END`, last, first, last) != 2 {
		t.Fatal("the project's releases do not say when they were seen")
	}
	f.exec(t, fmt.Sprintf("UPDATE error_counts_1h SET n=%d", floodThreshold))
	sendRelease(t, f, 5, "a", "r3")
	if scalar(t, f, "SELECT count(*) FROM error_events WHERE release='r3'") != 0 ||
		scalar(t, f, "SELECT count(*) FROM error_issue_releases WHERE release='r3'") != 1 {
		t.Fatal("an event that was only counted left no release")
	}
}

func TestS24_REL_2_Bounds(t *testing.T) {
	t.Parallel()
	f := ingestFixture(t)
	f.clock.Advance(time.Hour)
	sendRelease(t, f, 1, "a", "")
	f.exec(t, fmt.Sprintf(`WITH RECURSIVE seed(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM seed WHERE n<%d)
		INSERT INTO error_releases SELECT 'home',printf('old%%04d',n),n,n FROM seed`, releasesPerProject))
	f.exec(t, fmt.Sprintf(`WITH RECURSIVE seed(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM seed WHERE n<%d)
		INSERT INTO error_issue_releases SELECT i.id,printf('old%%04d',n),n FROM error_issues i,seed`, releasesPerIssue))
	sendRelease(t, f, 2, "a", "new")
	for table, limit := range map[string]int64{"error_releases": releasesPerProject, "error_issue_releases": releasesPerIssue} {
		if n := scalar(t, f, "SELECT count(*) FROM "+table); n != limit {
			t.Errorf("%s has %d rows, want %d", table, n, limit)
		}
		if scalar(t, f, "SELECT count(*) FROM "+table+" WHERE release='old0001'") != 0 ||
			scalar(t, f, "SELECT count(*) FROM "+table+" WHERE release IN ('old0002','new')") != 2 {
			t.Errorf("%s dropped another release than the oldest", table)
		}
	}
}

func TestS24_REL_2_ReleasesGoWithRetentionIssueAndProject(t *testing.T) {
	t.Parallel()
	f := ingestFixture(t)
	f.clock.Advance(90 * 24 * time.Hour)
	sendRelease(t, f, 1, "old", "r1")
	sendRelease(t, f, 2, "live", "r1")
	f.clock.Advance(31 * 24 * time.Hour) // retention is 30 days
	sendRelease(t, f, 3, "live", "r2")
	if err := f.service.prune(t.Context(), f.clock.Now(), time.Time{}); err != nil {
		t.Fatal(err)
	}
	if scalar(t, f, "SELECT count(*) FROM error_releases") != 1 || scalar(t, f, "SELECT count(*) FROM error_releases WHERE release='r2'") != 1 {
		t.Fatal("a release outside the retention stayed, or a recent one went")
	}
	if n := scalar(t, f, "SELECT count(*) FROM error_issue_releases"); n != 2 {
		t.Fatalf("%d releases of issues, want the two of the issue that is left", n)
	}
	f.exec(t, "UPDATE error_projects SET deleted_ms=1 WHERE id='home'")
	if err := f.service.prune(t.Context(), f.clock.Now(), time.Time{}); err != nil {
		t.Fatal(err)
	}
	if scalar(t, f, "SELECT count(*) FROM error_issue_releases") != 0 {
		t.Fatal("releases of a deleted project's issues stayed")
	}
}

func TestS24_REL_6_NextReleaseIsOneFirstSeenAfterTheResolve(t *testing.T) {
	t.Parallel()
	f := ingestFixture(t)
	regressions := func(want int64, when string) {
		t.Helper()
		if got := scalar(t, f, "SELECT regression_count FROM error_issues WHERE id=(SELECT min(id) FROM error_issues)"); got != want {
			t.Fatalf("%s: %d regressions, want %d", when, got, want)
		}
	}
	// Two releases run side by side; r1 reported another error of the project before the resolve.
	sendRelease(t, f, 1, "issue", "r2")
	f.clock.Advance(time.Minute)
	sendRelease(t, f, 2, "another", "r1")
	f.exec(t, fmt.Sprintf(`UPDATE error_issues SET status='resolved', resolved_ms=%d, resolved_in_release='r2'
		WHERE first_release='r2'`, f.clock.Now().UnixMilli()))
	f.clock.Advance(time.Minute)
	sendRelease(t, f, 3, "issue", "r2")
	sendRelease(t, f, 4, "issue", "")
	sendRelease(t, f, 5, "issue", "r1")
	regressions(0, "releases from before the resolve")
	// r1 is silent for longer than the project keeps its errors, while r2 goes on sending.
	f.clock.Advance(20 * 24 * time.Hour)
	sendRelease(t, f, 8, "issue", "r2")
	f.clock.Advance(20 * 24 * time.Hour)
	if err := f.service.prune(t.Context(), f.clock.Now(), time.Time{}); err != nil {
		t.Fatal(err)
	}
	sendRelease(t, f, 9, "issue", "r1")
	regressions(0, "a release from before the resolve after a long silence")
	sendRelease(t, f, 6, "another", "r3")
	sendRelease(t, f, 7, "issue", "r3")
	regressions(1, "a release first seen after the resolve")
}
