package sites

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/sites/schedule"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

func TestS2_MNT_1_RollupMatchesLiveAndReruns(t *testing.T) {
	d, writer := fixtureWriter(t)
	s := &Service{db: d, clock: writer.clock}
	ctx := t.Context()
	start := writer.clock.Now().Truncate(time.Hour)
	if err := d.Write(ctx, func(tx *db.Tx) error {
		check := Check{TSMS: start.Add(time.Second).UnixMilli(), IntervalS: 30, OK: true, LatencyMS: 42}
		if err := insertCheck(ctx, tx, "one", "site", check); err != nil {
			return err
		}
		_, err := appendStatus(ctx, tx, "one", "site", up)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	site, err := readSite(ctx, d.Reader(), "one", "site")
	if err != nil {
		t.Fatal(err)
	}
	want, err := computeHour(ctx, d.Reader(), "one", site, start, start.Add(time.Hour), nil)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := d.WriteLow(ctx, func(tx *db.Tx) error { return s.rollup(ctx, tx, start) }); err != nil {
			t.Fatal(err)
		}
		rows, err := readHours(ctx, d.Reader(), "one", "site", start.Unix(), start.Unix()+hourS)
		if err != nil || len(rows) != 1 || !reflect.DeepEqual(rows[0], want) || want.Checks != 1 {
			t.Fatalf("rollup = %+v, want %+v, error %v", rows, want, err)
		}
	}
	if err := d.Write(ctx, func(tx *db.Tx) error {
		return insertCheck(ctx, tx, "one", "site", Check{TSMS: start.Add(2 * time.Second).UnixMilli(), IntervalS: 30})
	}); err != nil {
		t.Fatal(err)
	}
	rows, err := readHours(ctx, d.Reader(), "one", "site", start.Unix(), start.Unix()+hourS)
	if err != nil || len(rows) != 1 || !reflect.DeepEqual(rows[0], want) {
		t.Fatalf("late observation changed rollup: %+v, %v", rows, err)
	}
}

func TestS2_MNT_2_PruneBoundaries(t *testing.T) {
	d, writer := fixtureWriter(t)
	s := &Service{db: d, clock: writer.clock}
	ctx := t.Context()
	now := writer.clock.Now().Add(400 * 24 * time.Hour)
	mark := now.Add(-20 * 24 * time.Hour)
	rawCutoff := mark.Add(-48 * time.Hour).UnixMilli()
	historyCutoff := now.Add(-365 * 24 * time.Hour).UnixMilli()
	if err := d.Write(ctx, func(tx *db.Tx) error {
		for _, ts := range []int64{rawCutoff - 1, rawCutoff, rawCutoff + 1} {
			if err := insertCheck(ctx, tx, "one", "site", Check{TSMS: ts, IntervalS: 30}); err != nil {
				return err
			}
		}
		for _, ts := range []int64{historyCutoff - 2, historyCutoff - 1, historyCutoff} {
			if _, err := tx.ExecContext(ctx, "INSERT INTO site_status_log (site_id,ts_ms,status) VALUES ('site',?,'up')", ts); err != nil {
				return err
			}
		}
		for _, ts := range []int64{historyCutoff/1000 - hourS, historyCutoff / 1000} {
			if err := putHour(ctx, tx, "one", "site", Hour{TS: ts}); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.prune(ctx, now, mark); err != nil {
		t.Fatal(err)
	}
	checks, err := readChecks(ctx, d.Reader(), "one", "site", 0, now.UnixMilli())
	if err != nil || len(checks) != 2 || checks[0].TSMS != rawCutoff {
		t.Fatalf("checks: %v, %v", checks, err)
	}
	statuses, err := readStatuses(ctx, d.Reader(), "one", "site", 0, now.UnixMilli())
	if err != nil || len(statuses) != 2 || statuses[0].TSMS != historyCutoff-1 {
		t.Fatalf("status log: %v, %v", statuses, err)
	}
	hours, err := readHours(ctx, d.Reader(), "one", "site", 0, now.Unix())
	if err != nil || len(hours) != 1 || hours[0].TS != historyCutoff/1000 {
		t.Fatalf("hour history: %v, %v", hours, err)
	}
}

func TestS2_MNT_3_PurgeChunks(t *testing.T) {
	d, writer := fixtureWriter(t)
	s := &Service{db: d, clock: writer.clock}
	ctx := t.Context()
	if err := d.Write(ctx, func(tx *db.Tx) error {
		if err := insertSite(ctx, tx, "two", testSite("other")); err != nil {
			return err
		}
		if err := insertTarget(ctx, tx, "one", SSLTarget{ID: "target", Host: "example.test", Port: 443, Enabled: true}); err != nil {
			return err
		}
		if err := insertLink(ctx, tx, "one", "target", "site"); err != nil {
			return err
		}
		if err := putHour(ctx, tx, "one", "site", Hour{TS: 3600}); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `WITH RECURSIVE seq(x) AS (VALUES(1) UNION ALL SELECT x+1 FROM seq WHERE x < 5001)
 INSERT INTO site_checks (site_id,ts_ms,trigger,interval_s,ok,latency_ms) SELECT 'site',x,0,30,1,0 FROM seq`); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "UPDATE workspaces SET status='deleted',purge_at=0 WHERE id='one'")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	commits := d.Stats().Commits
	for range 2 {
		if err := s.purgeWorkspace(ctx, "one"); err != nil {
			t.Fatal(err)
		}
	}
	if d.Stats().Commits < commits+2 {
		t.Fatal("purge did not commit deletion in chunks")
	}
	for _, table := range []string{"site_checks", "site_checks_1h", "ssl_targets", "ssl_target_sites"} {
		var count int
		if err := d.Reader().QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&count); err != nil || count != 0 {
			t.Fatalf("%s: %d, %v", table, count, err)
		}
	}
	if _, err := readSite(ctx, d.Reader(), "two", "other"); err != nil {
		t.Fatal(err)
	}
}

func TestS2_REV_1_S2_SCH_8_WorkspaceLifecycle(t *testing.T) {
	d, writer := fixtureWriter(t)
	s := &Service{
		db: d, clock: writer.clock, scopes: make(map[schedule.Key]checkScope),
		scheduler: schedule.New(writer.clock, 1, func(context.Context, schedule.Key, schedule.Trigger) (any, error) { return nil, nil }, func(int64) int64 { return 0 }),
	}
	s.scheduler.Start(t.Context())
	t.Cleanup(func() {
		if err := s.scheduler.Stop(context.WithoutCancel(t.Context())); err != nil {
			t.Error(err)
		}
	})
	ctx := t.Context()
	key := schedule.Key("site:site")
	for i, state := range []workspaces.Status{workspaces.Suspended, workspaces.Active} {
		if err := d.Write(ctx, func(tx *db.Tx) error {
			if err := workspaces.SetStatus(ctx, tx, "one", state); err != nil {
				return err
			}
			ws, err := workspaces.ByID(ctx, tx, "one")
			if err != nil {
				return err
			}
			return s.workspaceChanged(ctx, tx, ws, "", state)
		}); err != nil {
			t.Fatal(err)
		}
		plan := s.scope(key)
		if plan.rev != int64(i+2) || (plan.interval > 0) != (state == workspaces.Active) {
			t.Fatalf("scope after %s = %+v", state, plan)
		}
	}
}

func TestS2_RUN_9_NoCheckInASuspendedWorkspace(t *testing.T) {
	t.Parallel()
	d, writer := fixtureWriter(t)
	if err := d.Write(t.Context(), func(tx *db.Tx) error {
		_, err := tx.ExecContext(tx.Context(), "INSERT INTO ssl_targets (id,workspace_id,host,port,auto_created,created,updated) VALUES ('target','one','shop.example.net',443,0,0,0)")
		return errors.Join(err, workspaces.SetStatus(tx.Context(), tx, "one", workspaces.Suspended))
	}); err != nil {
		t.Fatal(err)
	}
	// The scopes still hold what they held before the suspension; without probes a check would panic.
	s := &Service{db: d, clock: writer.clock, writer: writer, scopes: map[schedule.Key]checkScope{
		"site:site":  {workspace: "one", interval: time.Minute},
		"ssl:target": {workspace: "one", interval: time.Hour},
	}}
	for key := range s.scopes {
		if out, err := s.run(t.Context(), key, schedule.Scheduled); err != nil || out.(resultOutcome).disposition != resultDropped {
			t.Errorf("%s: %+v, %v", key, out, err)
		}
	}
}

// BenchmarkS2_MNT_5_Rollup measures one hourly rollup and commit against a populated lookback.
func BenchmarkS2_MNT_5_Rollup(b *testing.B) {
	d := testDB(b)
	s := &Service{db: d}
	ctx := b.Context()
	start := time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC)
	if err := d.WriteLow(ctx, func(tx *db.Tx) error {
		_, err := tx.ExecContext(ctx, `WITH RECURSIVE seq(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM seq WHERE i<1000)
 INSERT INTO sites (id,workspace_id,name,url,interval_s,check_ssl,created,updated)
 SELECT printf('site-%04d',i),'one',printf('Site %04d',i),'http://example.test/',30,0,?,? FROM seq`,
			start.Add(-historyLookback).UnixMilli(), start.Add(-historyLookback).UnixMilli())
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO site_status_log (site_id,ts_ms,status)
 SELECT id,created,'up' FROM sites WHERE workspace_id='one'`)
		return err
	}); err != nil {
		b.Fatal(err)
	}
	for hour := start.Add(-historyLookback); !hour.After(start); hour = hour.Add(time.Hour) {
		if err := d.WriteLow(ctx, func(tx *db.Tx) error {
			_, err := tx.ExecContext(ctx, `WITH RECURSIVE slots(x) AS (VALUES(0) UNION ALL SELECT x+1 FROM slots WHERE x<119)
 INSERT INTO site_checks (site_id,ts_ms,trigger,interval_s,ok,status_code,latency_ms)
 SELECT id,?+x*30000,0,30,1,200,42 FROM sites CROSS JOIN slots WHERE workspace_id='one'`, hour.UnixMilli())
			return err
		}); err != nil {
			b.Fatal(err)
		}
	}
	for b.Loop() {
		if err := d.WriteLow(ctx, func(tx *db.Tx) error { return s.rollup(ctx, tx, start) }); err != nil {
			b.Fatal(err)
		}
	}
}

func TestS2_SCH_6_CertificatePlansTrackLinkedSites(t *testing.T) {
	d, writer := fixtureWriter(t)
	ctx := t.Context()
	last := writer.clock.Now().UnixMilli()
	if err := d.Write(ctx, func(tx *db.Tx) error {
		for _, target := range []SSLTarget{
			{ID: "enabled", Host: "enabled.test", Port: 443, Enabled: true},
			{ID: "disabled", Host: "disabled.test", Port: 443},
			{ID: "linked", Host: "linked.test", Port: 443, Enabled: true},
		} {
			if err := insertTarget(ctx, tx, "one", target); err != nil {
				return err
			}
		}
		if err := insertLink(ctx, tx, "one", "linked", "site"); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "UPDATE ssl_targets SET last_checked_ms=? WHERE workspace_id=?", last, "one")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	assert := func(active bool, keys ...schedule.Key) {
		t.Helper()
		plans, err := workspaceTLSScopes(ctx, d.Reader(), "one", "", active)
		if err != nil || len(plans) != 3 {
			t.Fatalf("plans %v, error %v", plans, err)
		}
		var got []schedule.Key
		for _, plan := range plans {
			if plan.scope.interval == 0 {
				continue
			}
			if plan.scope.interval != 12*time.Hour || !plan.first.Equal(time.UnixMilli(last).Add(12*time.Hour)) {
				t.Fatalf("bad plan: %+v", plan)
			}
			got = append(got, plan.key)
		}
		if !slices.Equal(got, keys) {
			t.Fatalf("scheduled %v, want %v", got, keys)
		}
	}
	assert(true, "ssl:enabled", "ssl:linked")
	if err := d.Write(ctx, func(tx *db.Tx) error { return setPauseFlag(ctx, tx, "one", "site", true) }); err != nil {
		t.Fatal(err)
	}
	assert(true, "ssl:enabled")
	assert(false)
}

// S2-LNK-4: a certificate whose sites are all paused opens no alert, also when it is checked by hand.
func TestS2_LNK_4_TargetIsWatchedWhileASiteIs(t *testing.T) {
	t.Parallel()
	d, _ := fixtureWriter(t)
	ctx := t.Context()
	watched := func(step string, want bool) {
		t.Helper()
		if got, err := targetWatched(ctx, d.Reader(), "one", "target"); err != nil || got != want {
			t.Fatalf("%s: watched = %v, %v", step, got, err)
		}
	}
	run := func(query string) {
		t.Helper()
		if err := d.Write(ctx, func(tx *db.Tx) error {
			_, err := tx.ExecContext(ctx, query)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	run("INSERT INTO ssl_targets (id,workspace_id,host,port,auto_created,created,updated) VALUES ('target','one','shop.example.net',443,0,0,0)")
	watched("a target without sites", true)
	run("INSERT INTO ssl_target_sites (ssl_target_id,site_id) VALUES ('target','site')")
	watched("its site is checked", true)
	run("UPDATE sites SET paused=1 WHERE id='site'")
	watched("its site is paused", false)
}
