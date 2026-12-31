package errtrack

import (
	"context"
	"fmt"
	"net/netip"
	"path/filepath"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

func TestS4_MNT_1_S4_DB_5_PruneAndReceiptTime(t *testing.T) {
	t.Parallel()
	f := ingestFixture(t)
	f.clock.Advance(90 * 24 * time.Hour)
	if out := sendEvent(f, 1, 1, `,"fingerprint":["expired"]`); out.Code != 200 {
		t.Fatal(out.Code)
	}
	f.clock.Advance(31 * 24 * time.Hour)
	now := f.clock.Now()
	if out := sendEvent(f, 1, 2, fmt.Sprintf(`,"fingerprint":["fresh"],"timestamp":%d`, now.Add(-40*24*time.Hour).Unix())); out.Code != 200 {
		t.Fatal(out.Code)
	}
	f.exec(t, fmt.Sprintf(`WITH RECURSIVE seed(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM seed WHERE n<5001)
		INSERT INTO error_event_ids SELECT 'home',printf('old%%029d',n),%d FROM seed`, now.Add(-26*time.Hour).UnixMilli()))
	// Hourly counts of the last 40 days: the 30 days of retention keep 720 of them.
	f.exec(t, fmt.Sprintf(`WITH RECURSIVE seed(n) AS (SELECT 0 UNION ALL SELECT n+1 FROM seed WHERE n<959)
		INSERT INTO error_project_counts_1h SELECT 'home',%d-n*3600,1 FROM seed WHERE true ON CONFLICT DO NOTHING`, now.Truncate(time.Hour).Unix()))
	if err := f.service.prune(t.Context(), now, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if scalar(t, f, "SELECT count(*) FROM error_event_ids") != 1 ||
		scalar(t, f, "SELECT count(*) FROM error_issues") != 1 ||
		scalar(t, f, "SELECT count(*) FROM error_counts_1h") != 1 ||
		scalar(t, f, "SELECT count(*) FROM error_events WHERE id=printf('%032x',2)") != 1 {
		t.Fatal("retention did not prune old rows or pruned a newly received event")
	}
	if n := scalar(t, f, "SELECT count(*) FROM error_project_counts_1h"); n != 30*24 {
		t.Fatalf("retention kept %d hourly project counts, want %d", n, 30*24)
	}
	if scalar(t, f, "SELECT stored_bytes=(SELECT sum(size) FROM error_events) FROM error_projects WHERE id='home'") != 1 {
		t.Fatal("retention did not keep exact bytes")
	}
}

func TestS4_MNT_1_S4_ISS_8_OutOfOrderReceipts(t *testing.T) {
	t.Parallel()
	f := ingestFixture(t)
	ctx := t.Context()
	scope := projectScope{"home", "home"}
	project, err := readProject(ctx, f.db.Reader(), scope)
	if err != nil {
		t.Fatal(err)
	}
	auth := authenticatedProject{project, f.clock.Now()}
	payload := []byte(`{"event_id":"00000000000000000000000000000001","fingerprint":["same"]}`)
	older, err := f.service.prepare(payload, "", auth, netip.Addr{})
	if err != nil {
		t.Fatal(err)
	}
	f.clock.Advance(48 * time.Hour)
	if out := sendEvent(f, 1, 2, `,"fingerprint":["same"]`); out.Code != 200 {
		t.Fatal(out.Code)
	}
	issue, err := f.service.commit(ctx, auth, []preparedEvent{older}, dropCounts{})
	if err != nil {
		t.Fatal(err)
	}
	if n := scalar(t, f, "SELECT last_event_ms FROM error_projects WHERE id='home'"); n != f.clock.Now().UnixMilli() {
		t.Fatalf("an older receipt moved the last event to %d", n)
	}
	f.clock.Advance(29 * 24 * time.Hour)
	if err := f.service.prune(ctx, f.clock.Now(), time.Time{}); err != nil {
		t.Fatal(err)
	}
	if n := scalar(t, f, "SELECT count(*) FROM error_issues WHERE id=?", issue); n != 1 {
		t.Fatalf("retention kept %d issues with an in-retention event, want 1", n)
	}
	if n := scalar(t, f, "SELECT count(*) FROM error_events WHERE issue_id=? AND id=printf('%032x',2)", issue); n != 1 {
		t.Fatalf("retention kept %d recent events, want 1", n)
	}
	if n := scalar(t, f, "SELECT count(*) FROM error_events WHERE issue_id=? AND id=printf('%032x',1)", issue); n != 0 {
		t.Fatalf("retention kept %d expired events, want 0", n)
	}
}

func TestS4_MNT_1_PruneBatchCascadeBudget(t *testing.T) {
	t.Parallel()
	f := ingestFixture(t)
	for i := 1; i <= 3; i++ {
		if out := sendEvent(f, 1, i, fmt.Sprintf(`,"fingerprint":["issue-%d"]`, i)); out.Code != 200 {
			t.Fatal(out.Code)
		}
	}
	f.exec(t, `WITH RECURSIVE seed(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM seed WHERE n<2161)
		INSERT INTO error_counts_1h SELECT i.id,n*3600,1 FROM error_issues i,seed`)
	f.exec(t, `WITH RECURSIVE seed(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM seed WHERE n<1000)
		INSERT INTO error_user_hashes SELECT i.id,CAST(printf('%016d',n) AS BLOB) FROM error_issues i,seed`)
	scope := projectScope{"home", "home"}
	if err := f.db.Write(t.Context(), func(tx *db.Tx) error {
		n, err := pruneIssueChunk(t.Context(), tx, scope, tx.Now().UnixMilli()+1, false)
		if err == nil && n != 1 {
			return fmt.Errorf("deleted %d issues, expected one", n)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if scalar(t, f, "SELECT count(*) FROM error_counts_1h") != 4324 ||
		scalar(t, f, "SELECT count(*) FROM error_user_hashes") != 2000 ||
		scalar(t, f, "SELECT stored_bytes=(SELECT sum(size) FROM error_events) FROM error_projects WHERE id='home'") != 1 {
		t.Fatal("cascade deleted too many rows or did not account for stored bytes")
	}
}

func TestS4_DB_5_GlobalLedgerAtDelayedPruneBound(t *testing.T) {
	t.Parallel()
	f := ingestFixture(t)
	f.clock.Advance(26 * time.Hour)
	now := f.clock.Now()
	// Oldest first, as the rows arrive: SQLite then appends to the index on received_ms instead of splitting its first page.
	f.exec(t, fmt.Sprintf(`WITH RECURSIVE seed(n) AS (SELECT 0 UNION ALL SELECT n+1 FROM seed WHERE n<936599)
		INSERT INTO error_event_ids SELECT 'home',printf('%%032x',n),%d-((936599-n)/600)*60000 FROM seed`, now.UnixMilli()))
	if scalar(t, f, "SELECT count(*) FROM error_event_ids") != 936600 {
		t.Fatal("fixture did not fill the delayed prune window")
	}
	if err := f.service.prune(t.Context(), now, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if n := scalar(t, f, "SELECT count(*) FROM error_event_ids"); n != 864600 {
		t.Fatalf("24 hour ledger after delayed prune has %d rows, want 864600", n)
	}
}

func TestS4_MNT_1_PruneResumesAfterFailure(t *testing.T) {
	t.Parallel()
	f := ingestFixture(t)
	if out := sendEvent(f, 1, 1, `,"fingerprint":["issue"]`); out.Code != 200 {
		t.Fatal(out.Code)
	}
	f.exec(t, `CREATE TRIGGER fixture_fail_prune BEFORE DELETE ON error_events BEGIN SELECT RAISE(ABORT,'test failure'); END`)
	f.clock.Advance(31 * 24 * time.Hour)
	if err := f.service.prune(t.Context(), f.clock.Now(), time.Time{}); err == nil {
		t.Fatal("injected failure did not stop the task")
	}
	if scalar(t, f, "SELECT count(*) FROM error_event_ids") != 0 || scalar(t, f, "SELECT count(*) FROM error_events") != 1 {
		t.Fatal("earlier chunks did not survive or the failed chunk changed the database")
	}
	f.exec(t, "DROP TRIGGER fixture_fail_prune")
	if err := f.service.prune(t.Context(), f.clock.Now(), time.Time{}); err != nil {
		t.Fatal(err)
	}
	if scalar(t, f, "SELECT count(*) FROM error_issues") != 0 {
		t.Fatal("prune did not resume")
	}
}

func TestS4_MNT_2_S4_MNT_3_S4_MNT_4_DeleteAndPurge(t *testing.T) {
	t.Parallel()
	f := ingestFixture(t)
	ctx := t.Context()
	scope := projectScope{"home", "home"}
	if out := sendEvent(f, 1, 1, `,"fingerprint":["issue"],"user":{"id":"synthetic"}`); out.Code != 200 {
		t.Fatal(out.Code)
	}
	var issue string
	if err := f.db.Reader().QueryRowContext(ctx, "SELECT id FROM error_issues").Scan(&issue); err != nil {
		t.Fatal(err)
	}
	if err := f.db.Write(ctx, func(tx *db.Tx) error { return f.service.DeleteIssue(ctx, tx, scope.workspace, scope.project, issue) }); err != nil {
		t.Fatal(err)
	}
	if scalar(t, f, "SELECT stored_bytes FROM error_projects WHERE id='home'") != 0 ||
		scalar(t, f, "SELECT count(*) FROM error_counts_1h") != 0 ||
		scalar(t, f, "SELECT count(*) FROM error_user_hashes") != 0 {
		t.Fatal("issue delete left rows or bytes")
	}
	if out := sendEvent(f, 1, 2, `,"fingerprint":["issue"]`); out.Code != 200 {
		t.Fatal(out.Code)
	}
	if err := f.db.Write(ctx, func(tx *db.Tx) error { return f.service.DeleteProject(ctx, tx, scope.workspace, scope.project) }); err != nil {
		t.Fatal(err)
	}
	if out := sendEvent(f, 1, 3, ""); out.Code != 403 {
		t.Fatal(out.Code)
	}
	if scalar(t, f, "SELECT count(*) FROM error_projects WHERE id='home' AND deleted_ms IS NOT NULL") != 1 {
		t.Fatal("delete did not mark the row for maintenance")
	}
	if err := f.service.prune(ctx, f.clock.Now(), time.Time{}); err != nil {
		t.Fatal(err)
	}
	if scalar(t, f, "SELECT count(*) FROM error_projects") != 1 || scalar(t, f, "SELECT count(*) FROM error_event_ids") != 0 {
		t.Fatal("prune left rows of a deleted project")
	}
	if out := sendEvent(f, 2, 4, `,"user":{"id":"synthetic"}`); out.Code != 200 {
		t.Fatal(out.Code)
	}
	f.exec(t, `INSERT INTO error_projects(id,workspace_id,int_id,name,public_key,user_hash_key,created,updated)
		VALUES ('extra','separate',3,'Extra','00000000000000000000000000000003','fixture',1,1)`)
	f.exec(t, "UPDATE workspaces SET status='deleted', purge_at=1 WHERE id='separate'")
	for range 2 {
		if err := f.service.purgeWorkspace(ctx, "separate"); err != nil {
			t.Fatal(err)
		}
	}
	for _, table := range []string{"error_projects", "error_issues", "error_events", "error_event_ids", "error_counts_1h", "error_user_hashes", "error_project_counts_1h"} {
		if scalar(t, f, "SELECT count(*) FROM "+table) != 0 {
			t.Errorf("workspace purge left %s rows", table)
		}
	}
}

func TestS4_MNT_5_RestoredPruneResumesFromDatabase(t *testing.T) {
	t.Parallel()
	f := ingestFixture(t)
	ctx := t.Context()
	if out := sendEvent(f, 1, 1, ""); out.Code != 200 {
		t.Fatal(out.Code)
	}
	if err := f.db.Write(ctx, func(tx *db.Tx) error { return f.service.DeleteProject(ctx, tx, "home", "home") }); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "restored.db")
	if err := f.db.Snapshot(ctx, path); err != nil {
		t.Fatal(err)
	}
	restored, err := db.Open(ctx, db.Options{Path: path, Clock: f.clock})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := restored.Close(context.WithoutCancel(ctx)); err != nil {
			t.Error(err)
		}
	})
	f.db = restored
	f.service = New(restored, f.clock, f.service.keys)
	if err := f.service.prune(ctx, f.clock.Now(), time.Time{}); err != nil {
		t.Fatal(err)
	}
	if scalar(t, f, "SELECT count(*) FROM error_projects WHERE id='home'") != 0 ||
		scalar(t, f, "SELECT count(*) FROM error_events") != 0 {
		t.Fatal("restored project purge did not continue")
	}
}
