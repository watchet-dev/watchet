package errtrack

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// fullProject has one issue for each status, seen a minute apart in that order, and no place for another.
func fullProject(t *testing.T, statuses ...string) ingestTest {
	t.Helper()
	f := alertFixture(t)
	for i, status := range statuses {
		sendKind(t, f, i+1, fmt.Sprintf("issue%d", i+1))
		set := fmt.Sprintf("status='%s'", status)
		if status == "resolved" {
			set += ",resolved_ms=1"
		}
		f.exec(t, fmt.Sprintf("UPDATE error_issues SET %s WHERE id=(SELECT issue_id FROM error_events WHERE id=printf('%%032x',%d))", set, i+1))
		f.clock.Advance(time.Minute)
	}
	f.exec(t, fmt.Sprintf("PRAGMA ignore_check_constraints=ON; UPDATE error_projects SET max_issues=%d WHERE id='home'; PRAGMA ignore_check_constraints=OFF", len(statuses)))
	return f
}

func sendKind(t *testing.T, f ingestTest, n int, kind string) {
	t.Helper()
	if out := sendEvent(f, 1, n, fmt.Sprintf(`,"fingerprint":["%s"],"user":{"id":"synthetic"}`, kind)); out.Code != 200 {
		t.Fatalf("event %d returned %d", n, out.Code)
	}
}

// wantIssues names the events that must still be stored; the issue of each lives and dies with it.
func wantIssues(t *testing.T, f ingestTest, when string, events ...int) {
	t.Helper()
	for _, n := range events {
		if scalar(t, f, "SELECT count(*) FROM error_events WHERE id=printf('%032x',?)", n) != 1 {
			t.Errorf("%s: event %d is gone", when, n)
		}
	}
	if n := scalar(t, f, "SELECT count(*) FROM error_issues WHERE project_id='home'"); n != int64(len(events)) {
		t.Errorf("%s: %d issues, want %d", when, n, len(events))
	}
	if scalar(t, f, "SELECT stored_bytes=(SELECT sum(size) FROM error_events) FROM error_projects WHERE id='home'") != 1 ||
		scalar(t, f, "SELECT count(*) FROM error_counts_1h WHERE issue_id NOT IN (SELECT id FROM error_issues)") != 0 ||
		scalar(t, f, "SELECT count(*) FROM error_user_hashes WHERE issue_id NOT IN (SELECT id FROM error_issues)") != 0 {
		t.Errorf("%s: deleted issues left bytes or rows", when)
	}
}

func TestS4_ISS_9_FullProjectMakesRoom(t *testing.T) {
	t.Parallel()
	f := fullProject(t, "ignored", "unresolved", "resolved", "ignored", "resolved")
	alerts := scalar(t, f, "SELECT count(*) FROM incidents")

	sendKind(t, f, 6, "new6")
	wantIssues(t, f, "the oldest resolved issue goes first", 1, 2, 4, 5, 6)
	if n := scalar(t, f, "SELECT count(*) FROM incidents WHERE detail_id<>''"); n != alerts+1 {
		t.Fatalf("%d alerts after the new issue, want %d", n, alerts+1)
	}
	for range 2 {
		sendKind(t, f, 6, "new6")
		sendKind(t, f, 3, "issue3")
	}
	wantIssues(t, f, "repeated events delete nothing", 1, 2, 4, 5, 6)

	sendKind(t, f, 7, "new7")
	wantIssues(t, f, "then the other resolved one", 1, 2, 4, 6, 7)
	sendKind(t, f, 8, "new8")
	wantIssues(t, f, "then the oldest ignored one", 2, 4, 6, 7, 8)
	sendKind(t, f, 9, "new9")
	wantIssues(t, f, "then the last ignored one", 2, 6, 7, 8, 9)
	if n := scalar(t, f, "SELECT count(*) FROM error_issues WHERE title='Too many issues'"); n != 0 {
		t.Fatal("a project that could make room used the shared issue")
	}
	sendKind(t, f, 10, "new10")
	wantIssues(t, f, "open issues stay", 2, 6, 7, 8, 9, 10)
	if n := scalar(t, f, "SELECT count(*) FROM incidents WHERE cause LIKE 'The project reached its limit of 5 issues%'"); n != 1 {
		t.Fatalf("%d notices about the issue limit, want 1", n)
	}
}

func TestS4_ISS_9_KeepsIssuesInUse(t *testing.T) {
	t.Parallel()
	t.Run("an ignore that has ended", func(t *testing.T) {
		t.Parallel()
		f := fullProject(t, "ignored", "ignored")
		f.exec(t, fmt.Sprintf("UPDATE error_issues SET ignored_until_ms=%d WHERE first_seen_ms=(SELECT min(first_seen_ms) FROM error_issues)", f.clock.Now().UnixMilli()))
		sendKind(t, f, 3, "new3")
		wantIssues(t, f, "it counts as open", 1, 3)
	})
	t.Run("an issue of the same envelope", func(t *testing.T) {
		t.Parallel()
		f := fullProject(t, "ignored", "ignored")
		body := "{}\n" + item("event", `{"event_id":"00000000000000000000000000000003","fingerprint":["issue1"],"timestamp":1}`, false) +
			item("event", `{"event_id":"00000000000000000000000000000004","fingerprint":["new4"]}`, false)
		if out := f.req("POST", validPath, strings.NewReader(body), nil); out.Code != 200 {
			t.Fatal(out.Code)
		}
		if scalar(t, f, "SELECT count(*) FROM error_events WHERE id IN (printf('%032x',1),printf('%032x',3),printf('%032x',4))") != 3 {
			t.Fatal("an event deleted the issue another event of its envelope had just reached")
		}
	})
	t.Run("the shared issue", func(t *testing.T) {
		t.Parallel()
		f := fullProject(t, "unresolved")
		sendKind(t, f, 2, "new2")
		f.exec(t, "UPDATE error_issues SET status='ignored' WHERE title='Too many issues'")
		f.clock.Advance(time.Minute)
		sendKind(t, f, 3, "new3")
		if scalar(t, f, "SELECT event_count FROM error_issues WHERE title='Too many issues'") != 2 {
			t.Fatal("the shared issue was deleted, which frees no place")
		}
	})
}

func TestS4_ISS_9_DeletesOneChunkPerEnvelope(t *testing.T) {
	t.Parallel()
	f := fullProject(t, "resolved", "resolved", "resolved")
	f.exec(t, `WITH RECURSIVE seed(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM seed WHERE n<2160)
		INSERT INTO error_counts_1h SELECT i.id,n*3600,1 FROM error_issues i,seed`)
	f.exec(t, `WITH RECURSIVE seed(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM seed WHERE n<999)
		INSERT INTO error_user_hashes SELECT i.id,CAST(printf('%016d',n) AS BLOB) FROM error_issues i,seed`)
	body := "{}\n"
	for i := 4; i <= 5; i++ {
		body += item("event", fmt.Sprintf(`{"event_id":"%032x","fingerprint":["new%d"]}`, i, i), false)
	}
	if out := f.req("POST", validPath, strings.NewReader(body), nil); out.Code != 200 {
		t.Fatal(out.Code)
	}
	if ordinary := scalar(t, f, "SELECT count(*) FROM error_issues WHERE title<>'Too many issues'"); ordinary != 3 ||
		scalar(t, f, "SELECT count(*) FROM error_issues WHERE status='resolved'") != 2 ||
		scalar(t, f, "SELECT event_count FROM error_issues WHERE title='Too many issues'") != 1 {
		t.Fatal("one envelope deleted more rows than a retention chunk")
	}
	sendKind(t, f, 6, "new6")
	if scalar(t, f, "SELECT count(*) FROM error_issues WHERE status='resolved'") != 1 {
		t.Fatal("the next envelope made no room")
	}
}
