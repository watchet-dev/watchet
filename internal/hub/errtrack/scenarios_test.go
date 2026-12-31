package errtrack

import (
	"fmt"
	"testing"
	"time"
)

func TestS4_A3_FloodAndCaps(t *testing.T) {
	f := alertFixture(t)
	f.exec(t, "UPDATE error_projects SET rate_limit_per_min=600")
	for n := 1; n <= 500; n++ {
		if out := sendEvent(f, 1, n, `,"fingerprint":["flood"]`); out.Code != 200 {
			t.Fatalf("flood event %d returned %d", n, out.Code)
		}
		if count := scalar(t, f, "SELECT count(*) FROM error_events"); count != int64(min(n, 50)) {
			t.Fatalf("flood event %d retained %d rows", n, count)
		}
	}
	if count := scalar(t, f, "SELECT event_count FROM error_issues"); count != 500 {
		t.Fatalf("aggregated %d events", count)
	}
	if drops := scalar(t, f, "SELECT dropped_flood FROM error_projects WHERE id='home'"); drops != 400 {
		t.Fatalf("dropped %d events during flood", drops)
	}
	f.clock.Advance(time.Hour)
	if out := sendEvent(f, 1, 501, `,"fingerprint":["flood"]`); out.Code != 200 ||
		scalar(t, f, "SELECT count(*) FROM error_events WHERE id=printf('%032x',501)") != 1 {
		t.Fatal("flood guard did not reset at the new hour")
	}

	f.exec(t, "UPDATE error_projects SET max_issues=10 WHERE id='separate'")
	f.exec(t, `INSERT INTO notification_channels (id,workspace_id,name,type,config,created,updated)
		VALUES ('caps-channel','separate','Ops','telegram','{}',1,1)`)
	for n := 1; n <= 11; n++ {
		if out := sendEvent(f, 2, n, fmt.Sprintf(`,"fingerprint":["cap-%d"]`, n)); out.Code != 200 {
			t.Fatalf("cap event %d returned %d", n, out.Code)
		}
	}
	if n := scalar(t, f, "SELECT count(*) FROM error_issues WHERE project_id='separate'"); n != 11 {
		t.Fatalf("cap produced %d issues", n)
	}
	if n := scalar(t, f, "SELECT event_count FROM error_issues WHERE project_id='separate' AND title='Too many issues'"); n != 1 {
		t.Fatalf("fallback counted %d events", n)
	}
	if n := scalar(t, f, "SELECT count(*) FROM notifications_log WHERE workspace_id='separate'"); n != 11 {
		t.Fatalf("cap queued %d notifications", n)
	}

	// Fill the project to its minimum configurable budget with fixture rows.
	// Their data is never read. The test checks the real byte accounting and cap.
	f.exec(t, `WITH RECURSIVE seq(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM seq WHERE i<160),
		ranked AS (SELECT id,row_number() OVER (ORDER BY id) AS r FROM error_issues WHERE project_id='separate')
		INSERT INTO error_events(project_id,id,issue_id,ts_ms,received_ms,level,size,data)
		SELECT 'separate',printf('%032x',3000+seq.i),ranked.id,0,0,'error',65536,zeroblob(65536)
		FROM seq JOIN ranked ON ranked.r=1+(seq.i-1)/40`)
	f.exec(t, `UPDATE error_projects SET storage_budget_mb=10,
		stored_bytes=(SELECT sum(size) FROM error_events WHERE project_id='separate') WHERE id='separate'`)
	if out := sendEvent(f, 2, 2500, `,"fingerprint":["cap-1"]`); out.Code != 200 {
		t.Fatalf("full project ingest returned %d", out.Code)
	}
	if scalar(t, f, "SELECT sum(event_count) FROM error_issues WHERE project_id='separate'") != 12 ||
		scalar(t, f, "SELECT dropped_budget FROM error_projects WHERE id='separate'") != 0 ||
		scalar(t, f, "SELECT count(*) FROM error_events WHERE project_id='separate' AND id=printf('%032x',2500)") != 1 ||
		scalar(t, f, `SELECT stored_bytes=(SELECT sum(size) FROM error_events WHERE project_id='separate') AND stored_bytes<=10<<20
			FROM error_projects WHERE id='separate'`) != 1 {
		t.Fatal("a project at its budget did not replace old events by the new one with consistent byte accounting")
	}
}
