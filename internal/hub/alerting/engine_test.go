package alerting

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

func fixture(t *testing.T) (*Engine, *db.DB, *clock.Fake) {
	t.Helper()
	c := clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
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
	e := New(d, c, nil, func() string { return "https://hub.test" })
	return e, d, c
}

func TestS1_ENG_1_S1_ENG_2_Registration(t *testing.T) {
	t.Parallel()
	e, _, _ := fixture(t)
	if err := e.RegisterSource("hub", nil); err == nil {
		t.Fatal("duplicate platform source accepted")
	}
	if err := e.RegisterSource("test", nil); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []KindSpec{
		{Name: "X", SourceType: "test", Severity: Info},
		{Name: "test_bad", SourceType: "unknown", Severity: Info},
		{Name: "test_bad", SourceType: "test", Severity: "bad"},
		{Name: "test_bad", SourceType: "test", Severity: Info, HubLevel: true},
		{Name: "test_bad", SourceType: "test", Severity: Info, Mandatory: true},
	} {
		if err := e.RegisterKind(bad); err == nil {
			t.Errorf("registered invalid kind %+v", bad)
		}
	}
	e.Freeze()
	if e.RegisterSource("late", nil) == nil || e.RegisterKind(KindSpec{Name: "late", SourceType: "test", Severity: Info}) == nil {
		t.Fatal("registration accepted after freeze")
	}
}

func TestS1_ENG_3_S1_ENG_4_S1_ENG_5_S1_ENG_6_S1_ENG_7_S1_ENG_8_S1_ENG_9_S1_ENG_16_AtomicLifecycle(t *testing.T) {
	t.Parallel()
	e, d, c := fixture(t)
	ctx := t.Context()
	write := func(f func(*db.Tx) error) {
		t.Helper()
		if err := d.Write(ctx, f); err != nil {
			t.Fatal(err)
		}
	}
	write(func(tx *db.Tx) error {
		return workspaces.Create(ctx, tx, "workspace", "Workspace", "workspace")
	})
	if err := e.Seed(ctx); err != nil {
		t.Fatal(err)
	}
	write(func(tx *db.Tx) error {
		_, err := tx.ExecContext(ctx, "UPDATE alert_rules SET enabled = 0 WHERE kind = 'hub_health'")
		return err
	})
	if err := e.Seed(ctx); err != nil {
		t.Fatal(err)
	}
	var enabled bool
	if err := d.Reader().QueryRowContext(ctx, "SELECT enabled FROM alert_rules WHERE kind = 'hub_health'").Scan(&enabled); err != nil || enabled {
		t.Fatalf("reseed changed hub rule: enabled = %v, err = %v", enabled, err)
	}
	event := Event{SourceType: "hub", SourceID: "hub", Kind: "hub_health", Severity: Warning, URL: "/admin/system"}
	bad := event
	bad.URL = "/admin/../w/workspace/home"
	if err := d.Write(ctx, func(tx *db.Tx) error { return e.Open(ctx, tx, bad) }); !errors.Is(err, ErrInvalidEvent) {
		t.Fatalf("invalid URL returned %v", err)
	}
	rollback := errors.New("fixture rollback")
	if err := d.Write(ctx, func(tx *db.Tx) error {
		if err := e.Open(ctx, tx, event); err != nil {
			return err
		}
		return rollback
	}); !errors.Is(err, rollback) {
		t.Fatal(err)
	}
	count := func(where string) int {
		t.Helper()
		var n int
		if err := d.Reader().QueryRowContext(ctx, "SELECT count(*) FROM incidents WHERE "+where).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := count("1"); n != 0 {
		t.Fatalf("rollback left %d incidents", n)
	}
	write(func(tx *db.Tx) error { return e.Open(ctx, tx, event) })
	e = New(d, c, nil, nil)
	event.Severity = Critical
	write(func(tx *db.Tx) error { return e.Open(ctx, tx, event) })
	if n := count("state = 'open' AND severity = 'critical' AND event_count = 2"); n != 1 {
		t.Fatalf("open incident after restart and escalation: %d", n)
	}
	write(func(tx *db.Tx) error { return e.ResolveAll(ctx, tx, "hub", "hub", "healthy") })
	if n := count("state = 'resolved' AND last_reason = 'healthy'"); n != 1 {
		t.Fatalf("resolved incident count = %d", n)
	}
	point := Event{WorkspaceID: "workspace", SourceType: "workspace", SourceID: "workspace", Kind: "workspace_admin_joined", Severity: Info, URL: "/w/workspace/members"}
	write(func(tx *db.Tx) error {
		if err := e.Notify(ctx, tx, point); err != nil {
			return err
		}
		return e.Notify(ctx, tx, point)
	})
	// A mandatory notice still reaches a suspended workspace (S6-ADM-3, S6-ADM-5); a deleted one records nothing.
	write(func(tx *db.Tx) error { return workspaces.SetStatus(ctx, tx, "workspace", workspaces.Suspended) })
	write(func(tx *db.Tx) error { return e.Notify(ctx, tx, point) })
	if n := count("point = 1 AND state = 'resolved'"); n != 3 {
		t.Fatalf("point incident count in a suspended workspace = %d", n)
	}
	write(func(tx *db.Tx) error { return workspaces.SetStatus(ctx, tx, "workspace", workspaces.Deleted) })
	write(func(tx *db.Tx) error { return e.Notify(ctx, tx, point) })
	if n := count("point = 1 AND state = 'resolved'"); n != 3 {
		t.Fatalf("point incident count in a deleted workspace = %d", n)
	}
}
