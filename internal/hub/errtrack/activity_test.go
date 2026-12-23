package errtrack

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

const homeCounts = "SELECT COALESCE(sum(n),0) FROM error_project_counts_1h WHERE project_id='home'"

func TestS4_ISS_8_ProjectActivity(t *testing.T) {
	t.Parallel()
	f := ingestFixture(t)
	if n := scalar(t, f, "SELECT last_event_ms IS NULL FROM error_projects WHERE id='home'"); n != 1 {
		t.Fatal("a new project already has a last event")
	}
	// Two events of two issues in one envelope, sent twice: the resend is a duplicate and counts nothing.
	var body strings.Builder
	body.WriteString("{}\n")
	for i := 1; i <= 2; i++ {
		fmt.Fprintf(&body, "{\"type\":\"event\"}\n{\"event_id\":\"%032x\",\"fingerprint\":[\"issue-%d\"],\"timestamp\":1}\n", i, i)
	}
	first := f.clock.Now()
	for range 2 {
		if out := f.req("POST", "/api/1/envelope/?sentry_key="+testKey, strings.NewReader(body.String()), nil); out.Code != 200 {
			t.Fatal(out.Code, out.Body)
		}
		f.clock.Advance(time.Minute)
	}
	if n := scalar(t, f, homeCounts+" AND ts=?", first.Truncate(time.Hour).Unix()); n != 2 {
		t.Fatalf("hour of receipt counts %d events, want 2", n)
	}
	if n := scalar(t, f, "SELECT last_event_ms FROM error_projects WHERE id='home'"); n != first.UnixMilli() {
		t.Fatalf("last event = %d, want the receipt time %d", n, first.UnixMilli())
	}
	// A refused event changes nothing; one over the storage budget still counts.
	f.exec(t, "UPDATE error_projects SET paused=1 WHERE id='home'")
	if out := sendEvent(f, 1, 3, ""); out.Code != 429 {
		t.Fatal(out.Code)
	}
	if n := scalar(t, f, homeCounts); n != 2 {
		t.Fatalf("a paused project counted: %d", n)
	}
	f.exec(t, "UPDATE error_projects SET paused=0, stored_bytes=storage_budget_mb<<20 WHERE id='home'")
	f.clock.Advance(time.Hour)
	if out := sendEvent(f, 1, 4, ""); out.Code != 200 {
		t.Fatal(out.Code)
	}
	if n := scalar(t, f, homeCounts+" AND ts=?", f.clock.Now().Truncate(time.Hour).Unix()); n != 1 {
		t.Fatalf("an event over the budget counted %d times, want 1", n)
	}
	if n := scalar(t, f, "SELECT count(*) FROM error_project_counts_1h WHERE project_id<>'home'"); n != 0 {
		t.Fatal("another project counted")
	}
}

func TestS4_MNT_1_S4_MNT_4_S4_API_15_ActivityOutlivesIssues(t *testing.T) {
	t.Parallel()
	f := ingestFixture(t)
	ctx := t.Context()
	f.clock.Advance(90 * 24 * time.Hour)
	if out := sendEvent(f, 1, 1, ""); out.Code != 200 {
		t.Fatal(out.Code)
	}
	last := f.clock.Now().UnixMilli()
	var issue string
	if err := f.db.Reader().QueryRowContext(ctx, "SELECT id FROM error_issues").Scan(&issue); err != nil {
		t.Fatal(err)
	}
	if err := f.db.Write(ctx, func(tx *db.Tx) error { return f.service.DeleteIssue(ctx, tx, "home", "home", issue) }); err != nil {
		t.Fatal(err)
	}
	if n := scalar(t, f, homeCounts); n != 1 {
		t.Fatalf("deleting the issue left %d counted events, want 1", n)
	}
	f.clock.Advance(31 * 24 * time.Hour)
	if err := f.service.prune(ctx, f.clock.Now(), time.Time{}); err != nil {
		t.Fatal(err)
	}
	if n := scalar(t, f, homeCounts); n != 0 {
		t.Fatalf("retention left %d counted events", n)
	}
	p, err := f.service.ProjectDetail(ctx, nil, "home", "home")
	if err != nil || p.LastEvent == nil || *p.LastEvent != last {
		t.Fatalf("last event after retention = %v, want %d (%v)", p.LastEvent, last, err)
	}
}
