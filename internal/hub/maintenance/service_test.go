package maintenance

import (
	"bytes"
	"context"
	"errors"
	"math"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/jobs"
	"github.com/watchet-dev/watchet/test/migrated"
)

func setup(t *testing.T) (*Service, *db.DB, *clock.Fake) {
	t.Helper()
	return setupDisk(t, 0)
}

// setupDisk is setup with a floor of free disk space.
func setupDisk(t *testing.T, minFree uint64) (*Service, *db.DB, *clock.Fake) {
	t.Helper()
	start := time.Date(2026, 1, 1, 12, 5, 0, 0, time.UTC)
	c := clock.NewFake(start)
	dir := t.TempDir()
	d := migrated.Open(t, db.Options{Path: filepath.Join(dir, "watchet.db"), Clock: c, MinFreeBytes: minFree})
	return New(d, c, nil), d, c
}

func TestS1_MNT_1_S1_MNT_3_S1_MNT_5_WatermarkAndHealth(t *testing.T) {
	t.Parallel()
	s, d, c := setup(t)
	ctx := t.Context()
	var visited []int
	failure := errors.New("fixture rollup failure")
	fail := true
	if err := s.Register(Task{
		Name: "fixture",
		Rollup: func(ctx context.Context, tx *db.Tx, hour time.Time) error {
			visited = append(visited, hour.Hour())
			if _, err := tx.ExecContext(ctx, "INSERT INTO counters (name, value) VALUES (?, 1)", hour.Format(time.RFC3339)); err != nil {
				return err
			}
			if fail && hour.Hour() == 12 {
				return failure
			}
			return nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	runner := jobs.NewRunner(c, s.log)
	if err := s.RegisterJobs(runner); err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"cron:5 * * * *", "cron:15 4 * * *", "cron:30 4 * * 0"} {
		if got := runner.Status()[i].Schedule; got != want && !strings.Contains(got, strings.TrimPrefix(want, "cron:")) {
			t.Fatalf("schedule %d = %q, want %q", i, got, want)
		}
	}
	s.Start()
	s.Freeze()
	if err := s.Register(Task{Name: "late"}); err == nil || s.RegisterPurge("late", func(context.Context, string) error { return nil }) == nil {
		t.Fatal("maintenance registered work after freeze")
	}
	if err := s.hourly(ctx); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(visited, []int{11}) {
		t.Fatalf("initial rollups = %v", visited)
	}
	c.Advance(5 * time.Hour)
	if err := s.hourly(ctx); !errors.Is(err, failure) || s.health(ctx) == nil {
		t.Fatalf("failed rollup or overdue maintenance was not reported: %v", err)
	}
	var rolledBack int
	if err := d.Reader().QueryRowContext(ctx, "SELECT count(*) FROM counters WHERE name = '2026-01-01T12:00:00Z'").Scan(&rolledBack); err != nil || rolledBack != 0 {
		t.Fatalf("failed rollup left %d rows, err = %v", rolledBack, err)
	}
	fail = false
	if err := s.hourly(ctx); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(visited, []int{11, 12, 12, 13, 14, 15, 16}) || s.health(ctx) != nil {
		t.Fatalf("catch-up rollups = %v, health = %v", visited, s.health(ctx))
	}
	if err := s.weekly(ctx); err != nil || s.integrity(ctx) != nil {
		t.Fatalf("integrity after quick_check = %v, %v", err, s.integrity(ctx))
	}
}

func TestS1_MNT_2_S1_MNT_4_S1_MNT_6_PrunePurgeRestore(t *testing.T) {
	t.Parallel()
	s, d, c := setup(t)
	ctx := t.Context()
	now := c.Now().UnixMilli()
	if err := d.Write(ctx, func(tx *db.Tx) error {
		_, err := tx.ExecContext(ctx, `
		INSERT INTO workspaces (id, name, slug, status, purge_at, created, updated)
		VALUES ('old', 'Old', 'old', 'deleted', ?, 0, 0), ('active', 'Active', 'active', 'active', NULL, 0, 0);
		INSERT INTO incidents (id, workspace_id, source_type, source_id, kind, severity, state, dedupe_key, url, started_ms, resolved_ms, last_seen_ms, created, updated) VALUES
		('resolved', 'active', 'test', 'test', 'test', 'info', 'resolved', 'old', '/w/active/test', 0, 1, 0, 0, 0),
		('open', 'active', 'test', 'test', 'test', 'info', 'open', 'open', '/w/active/test', 0, NULL, 0, 0, 0);
		INSERT INTO notifications_log (id, workspace_id, event, state, next_attempt_ms, title, body, created, updated) VALUES
		('pending', 'active', 'opened', 'pending', 0, 'Fixture', '{}', 0, 0),
		('boundary', 'active', 'opened', 'failed', NULL, 'Fixture', '{}', ?, 0),
		('purge', 'old', 'opened', 'pending', 0, 'Fixture', '{}', 0, 0);
		INSERT INTO audit_log (ts_ms, actor, workspace_id, action) VALUES (?, 'system', 'old', 'fixture.audit')`,
			now, c.Now().Truncate(time.Hour).Add(-time.Hour).UnixMilli(), now)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var order []string
	fail := true
	failure := errors.New("fixture purge failure")
	if err := s.RegisterPurge("one", func(_ context.Context, id string) error {
		order = append(order, id+" one")
		if fail {
			return failure
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.RegisterPurge("two", func(_ context.Context, id string) error {
		order = append(order, id+" two")
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.hourly(ctx); !errors.Is(err, failure) {
		t.Fatalf("failed purge = %v", err)
	}
	fail = false
	for range 2 {
		if err := s.hourly(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if !reflect.DeepEqual(order, []string{"old one", "old one", "old two"}) {
		t.Fatalf("purge hooks = %v", order)
	}
	for _, q := range []string{
		"SELECT count(*) FROM incidents WHERE id = 'open' AND (SELECT count(*) FROM incidents) = 1",
		"SELECT count(*) FROM notifications_log WHERE id = 'pending' AND state = 'pending'",
		"SELECT count(*) FROM notifications_log WHERE id = 'boundary'",
		"SELECT count(*) FROM workspaces WHERE id = 'old' AND status = 'deleted' AND purged_ms IS NOT NULL",
		"SELECT count(*) FROM audit_log WHERE workspace_id = 'old' AND action = 'fixture.audit'",
		"SELECT count(*) FROM audit_log WHERE workspace_id = 'old' AND action = 'workspace.purged'",
	} {
		var n int
		if err := d.Reader().QueryRowContext(ctx, q).Scan(&n); err != nil || n != 1 {
			t.Errorf("%s = %d, %v", q, n, err)
		}
	}
	var report bytes.Buffer
	if err := d.Write(ctx, func(tx *db.Tx) error { return SkipRestored(ctx, tx, &report) }); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(report.String(), "1 pending notification skipped") {
		t.Fatalf("restore report = %q", report.String())
	}
}

func TestS1_MNT_1_LowDiskReturnsEveryFreePage(t *testing.T) {
	for _, low := range []bool{false, true} {
		var minFree uint64
		if low {
			minFree = math.MaxUint64
		}
		s, d, _ := setupDisk(t, minFree)
		ctx := t.Context()
		if err := d.CheckDisk(ctx); (err != nil) != low {
			t.Fatalf("disk check with a floor of %d bytes = %v", minFree, err)
		}
		for _, query := range []string{
			`CREATE TABLE filler (data BLOB)`, `INSERT INTO filler VALUES (zeroblob(12000000))`, `DROP TABLE filler`,
		} {
			if err := d.Write(ctx, func(tx *db.Tx) error {
				_, err := tx.ExecContext(ctx, query)
				return err
			}); err != nil {
				t.Fatal(err)
			}
		}
		if err := s.hourly(ctx); err != nil {
			t.Fatal(err)
		}
		var free int
		if err := d.Reader().QueryRowContext(ctx, "PRAGMA freelist_count").Scan(&free); err != nil || (free == 0) != low {
			t.Fatalf("free pages after the hourly run with low disk %t = %d, %v", low, free, err)
		}
	}
}

// TestS1_MNT_2_PruneBoundaries checks the watermark bound on its own: the watermark is older than every
// retention cutoff, so only rows strictly before it may go. Rows of an open incident stay until it resolves.
func TestS1_MNT_2_PruneBoundaries(t *testing.T) {
	t.Parallel()
	s, d, c := setup(t)
	ctx := t.Context()
	now := c.Now()
	mark := now.AddDate(0, 0, -400).Truncate(time.Hour)
	at := func(offset time.Duration) int64 { return mark.Add(offset).UnixMilli() }
	exec := func(query string, args ...any) {
		t.Helper()
		if err := d.Write(ctx, func(tx *db.Tx) error { _, err := tx.ExecContext(ctx, query, args...); return err }); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO workspaces (id, name, slug, status, created, updated) VALUES ('w', 'W', 'ww', 'active', 0, 0)`)
	exec(`INSERT INTO incidents (id, workspace_id, source_type, source_id, kind, severity, state, dedupe_key, url,
		started_ms, resolved_ms, last_seen_ms, created, updated) VALUES
		('open', 'w', 'test', 'a', 'test', 'info', 'open', 'a', '/w/ww/test', 0, NULL, 0, 0, 0),
		('done', 'w', 'test', 'b', 'test', 'info', 'resolved', 'b', '/w/ww/test', 0, ?, 0, 0, 0)`, at(-time.Hour))
	for id, row := range map[string]struct {
		incident any
		created  int64
	}{
		"before": {nil, at(-time.Millisecond)}, "at": {nil, at(0)}, "after": {nil, at(time.Millisecond)},
		"open-opened": {"open", at(-time.Hour)}, "done-opened": {"done", at(-time.Hour)},
	} {
		exec(`INSERT INTO notifications_log (id, workspace_id, incident_id, event, state, sent_ms, title, body, created, updated)
			VALUES (?, 'w', ?, 'opened', 'sent', 1, 'Fixture', '{}', ?, 0)`, id, row.incident, row.created)
	}
	if err := s.prune(ctx, now, mark); err != nil {
		t.Fatal(err)
	}
	rows, err := d.Reader().QueryContext(ctx, "SELECT id FROM notifications_log ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var kept []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		kept = append(kept, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if want := []string{"after", "at", "open-opened"}; !reflect.DeepEqual(kept, want) {
		t.Fatalf("kept %v, want %v", kept, want)
	}
}

// TestS1_DSH_3_PruneKeepsNotices: a short incident retention must not drop a notice before its 30 days.
func TestS1_DSH_3_PruneKeepsNotices(t *testing.T) {
	t.Parallel()
	s, d, c := setup(t)
	ctx := t.Context()
	now := c.Now()
	day := func(n int) int64 { return now.AddDate(0, 0, -n).UnixMilli() }
	if err := d.Write(ctx, func(tx *db.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE settings SET retention_incidents_d = 1`); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO workspaces (id, name, slug, status, created, updated)
			VALUES ('w', 'W', 'ww', 'active', 0, 0)`); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO incidents (id, workspace_id, source_type, source_id, kind, severity,
			state, point, dedupe_key, url, started_ms, resolved_ms, last_seen_ms, delivered_ms, created, updated) VALUES
			('notice-new', 'w', 'test', 'a', 'test', 'info', 'resolved', 1, 'a', '/', ?1, ?1, ?1, NULL, 0, 0),
			('notice-old', 'w', 'test', 'b', 'test', 'info', 'resolved', 1, 'b', '/', ?2, ?2, ?2, NULL, 0, 0),
			('notified', 'w', 'test', 'c', 'test', 'info', 'resolved', 1, 'c', '/', ?1, ?1, ?1, ?1, 0, 0),
			('hub-point', NULL, 'hub', 'hub', 'test', 'info', 'resolved', 1, 'd', '/', ?1, ?1, ?1, NULL, 0, 0)`, day(5), day(40))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	// Pruning twice keeps the same notice: a repeated run changes nothing.
	for range 2 {
		if err := s.prune(ctx, now, now); err != nil {
			t.Fatal(err)
		}
	}
	var kept []string
	rows, err := d.Reader().QueryContext(ctx, "SELECT id FROM incidents ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		kept = append(kept, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if want := []string{"notice-new"}; !reflect.DeepEqual(kept, want) {
		t.Fatalf("kept %v, want %v", kept, want)
	}
}

// TestS1_MNT_7_OldInvitesGo checks both ends of the 30 days: an open invite stays however old it is.
func TestS1_MNT_7_OldInvitesGo(t *testing.T) {
	t.Parallel()
	s, d, c := setup(t)
	ctx := t.Context()
	cutoff := c.Now().Truncate(time.Hour).Add(-time.Hour).AddDate(0, 0, -40)
	old, recent, future := cutoff.UnixMilli(), c.Now().AddDate(0, 0, -29).UnixMilli(), c.Now().AddDate(0, 0, 1).UnixMilli()
	if err := d.Write(ctx, func(tx *db.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO users (id, email, name, password_hash, created, updated)
			VALUES ('u', 'admin@example.com', 'Admin', '$argon2id$x', 0, 0)`); err != nil {
			return err
		}
		for i, invite := range []struct {
			id                string
			expires           int64
			accepted, revoked any
		}{
			{"open", future, nil, nil},
			{"expired-old", old, nil, nil},
			{"expired-recent", recent, nil, nil},
			{"accepted-old", future, old, nil},
			{"accepted-recent", old, recent, nil},
			{"revoked-old", old, nil, old},
			{"revoked-not-expired", future, nil, old},
		} {
			var by any
			if invite.accepted != nil {
				by = "u"
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO invites (id, kind, email, role, token_hash, created_by, created_ms, expires_ms, accepted_ms, accepted_by, revoked_ms)
				VALUES (?, 'new_workspace', ?, 'owner', ?, 'u', 0, ?, ?, ?, ?)`,
				invite.id, invite.id+"@example.com", bytes.Repeat([]byte{byte(i + 1)}, 32), invite.expires, invite.accepted, by, invite.revoked); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := s.hourly(ctx); err != nil {
			t.Fatal(err)
		}
	}
	var left string
	if err := d.Reader().QueryRowContext(ctx, "SELECT group_concat(id, ' ') FROM (SELECT id FROM invites ORDER BY id)").Scan(&left); err != nil {
		t.Fatal(err)
	}
	if want := "accepted-recent expired-recent open revoked-not-expired"; left != want {
		t.Fatalf("invites left: %q, want %q", left, want)
	}
}
