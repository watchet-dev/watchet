package maintenance

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/jobs"
)

func setup(t *testing.T) (*Service, *db.DB, *clock.Fake) {
	t.Helper()
	start := time.Date(2026, 1, 1, 12, 5, 0, 0, time.UTC)
	c := clock.NewFake(start)
	dir := t.TempDir()
	d, err := db.Open(t.Context(), db.Options{Path: filepath.Join(dir, "watchet.db"), Clock: c})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := d.Close(context.WithoutCancel(t.Context())); err != nil {
			t.Error(err)
		}
	})
	if _, err := d.Migrate(t.Context(), dir, "test"); err != nil {
		t.Fatal(err)
	}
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
