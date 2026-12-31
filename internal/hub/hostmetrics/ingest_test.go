package hostmetrics

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/gateway"
	"github.com/watchet-dev/watchet/internal/proto"
	"github.com/watchet-dev/watchet/test/migrated"
)

func fixtureIngest(t *testing.T, low bool) (*db.DB, *Service, metricsSessionFake, *clock.Fake) {
	t.Helper()
	dir := t.TempDir()
	c := clock.NewFake(time.Unix(1800230417, 0))
	var minimum uint64
	if low {
		minimum = ^uint64(0)
	}
	d := migrated.Open(t, db.Options{Path: filepath.Join(dir, "test.db"), Clock: c, MinFreeBytes: minimum})
	scope := serverScope{"one", "server"}
	if err := d.Write(t.Context(), func(tx *db.Tx) error {
		if _, err := tx.ExecContext(tx.Context(), `INSERT INTO workspaces (id,name,slug,created,updated) VALUES ('one','One','one',1,1)`); err != nil {
			return err
		}
		return addStoreServer(tx.Context(), tx, scope)
	}); err != nil {
		t.Fatal(err)
	}
	engine := alerting.New(d, c, nil, func() string { return "" })
	if err := engine.RegisterSource("server", nil); err != nil {
		t.Fatal(err)
	}
	s := New(d, c, engine)
	if err := s.registerMetricKinds(); err != nil {
		t.Fatal(err)
	}
	if err := s.registerOfflineKind(); err != nil {
		t.Fatal(err)
	}
	if low {
		if err := d.CheckDisk(t.Context()); err == nil || !d.DiskLow() {
			t.Fatal("disk guard", err)
		}
	}
	return d, s, metricsSessionFake{peer: gateway.Peer{WorkspaceID: "one", ServerID: "server"}}, c
}

func TestS3_ING_3_S3_MSG_4_QueueAnswers(t *testing.T) {
	_, s, session, c := fixtureIngest(t, false)
	frame := proto.Envelope{Type: "metrics", Data: sampleJSON(`{"ts":1800230417,"cpu":1.5}`)}
	completed := make(chan error, 101)
	for range 101 {
		if err := s.handleMetrics(t.Context(), session, frame, func(err error) { completed <- err }); err != nil {
			t.Fatal(err)
		}
	}
	if err := <-completed; !errors.Is(err, db.ErrBusy) {
		t.Fatal(err)
	}
	select {
	case err := <-completed:
		t.Fatalf("answered before flush: %v", err)
	default:
	}
	if err := s.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	for range 100 {
		if err := <-completed; err != nil {
			t.Fatal(err)
		}
	}
	if got := s.latest[session.peer.ServerID]; got.sample.ts != c.Now().Unix() {
		t.Fatal(got)
	}
	if err := s.handleMetrics(t.Context(), session, frame, func(err error) { completed <- err }); err != nil {
		t.Fatal(err)
	}
	if err := <-completed; !errors.Is(err, db.ErrClosed) {
		t.Fatal(err)
	}
}

func TestS3_ING_3_S3_ING_7_S3_LAT_1_S3_LAT_2_IngestAndDedupe(t *testing.T) {
	for _, low := range []bool{false, true} {
		d, s, session, c := fixtureIngest(t, low)
		now := c.Now().Unix()
		scope := serverScope{"one", "server"}
		const diskSample = `[{"mount":"/","used":75,"avail":25,"total":120}]`
		live := &ingestItem{session: session, peer: session.peer, receivedMS: c.Now().UnixMilli()}
		for i := range int64(60) {
			m := sampleJSON(fmt.Sprintf(`{"ts":%d,"cpu":1.5,"mem":{"used":2,"total":4,"cached":0},"disks":%s}`, now-590+10*i, diskSample))
			parsed, err := decodeMetrics(m)
			if err != nil {
				t.Fatal(err)
			}
			live.samples = append(live.samples, parsed.samples[0])
		}
		replay := &ingestItem{session: session, peer: session.peer, replay: true, samples: []sample{{metricRow: metricRow{ts: now + 10}}}}
		ctx := t.Context()
		if err := d.Write(ctx, func(tx *db.Tx) error { return s.write(tx, []*ingestItem{live, live, live}) }); err != nil {
			t.Fatal(err)
		}
		if !low {
			if err := d.WriteLow(ctx, func(tx *db.Tx) error { return s.write(tx, []*ingestItem{replay}) }); err != nil {
				t.Fatal(err)
			}
		}
		rows, err := readMetrics(ctx, d.Reader(), scope, raw, now-600, now+11)
		cfg, readErr := readServer(ctx, d.Reader(), scope)
		if err != nil || readErr != nil || cfg.status != "online" || cfg.lastSampleMS == nil || *cfg.lastSampleMS != live.receivedMS {
			t.Fatal(cfg, err, readErr)
		}
		cache := s.latest[scope.id]
		if low {
			if len(rows) != 0 || cache.sample.ts != now || *cache.diskMaxPct() != 75 || s.skipped.Load() != 180 {
				t.Fatal(len(rows), cache, s.skipped.Load())
			}
		} else if len(rows) != 61 || s.duplicate.Load() != 120 || cache.sample.ts != now || *cache.memPct() != 50 || *cache.diskMaxPct() != 75 {
			t.Fatal(len(rows), s.duplicate.Load(), cache)
		}
	}
}

func TestS3_ING_3_BatchIsBoundByRows(t *testing.T) {
	_, s, session, c := fixtureIngest(t, false)
	ctx := t.Context()
	big := sample{disks: make([]observedDisk, 64), temps: make([]observedTemp, 64)}
	batches := make(map[*db.Tx]int)
	// A revoked item writes nothing, but it is weighed like any other.
	session.verify = func(_ context.Context, tx *db.Tx) error { batches[tx]++; return gateway.ErrRevoked }
	done := make(chan error, 8)
	for range 8 {
		item := &ingestItem{session: session, peer: session.peer, samples: slices.Repeat([]sample{big}, 10), receivedMS: c.Now().UnixMilli()}
		if err := s.live.Add(item, func(err error) { done <- err }); err != nil {
			t.Fatal(err)
		}
	}
	c.Advance(5 * time.Second)
	s.live.Start(ctx)
	if err := s.live.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	for range 8 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	if got := slices.Sorted(maps.Values(batches)); !slices.Equal(got, []int{2, 3, 3}) {
		t.Fatalf("messages of 1290 rows per transaction = %v", got)
	}
}

func TestS3_ING_6_CommitPublishesWorkingCopy(t *testing.T) {
	d, s, session, c := fixtureIngest(t, false)
	ctx := t.Context()
	a := &ingestItem{session: session, peer: session.peer, receivedMS: c.Now().UnixMilli(), samples: []sample{{metricRow: metricRow{ts: c.Now().Unix()}, disks: []observedDisk{{Mount: "/", Used: ptr(int64(0)), Avail: ptr(int64(0)), Total: ptr(int64(0))}}}}}
	b := &ingestItem{session: session, peer: session.peer, receivedMS: a.receivedMS, samples: []sample{{metricRow: metricRow{ts: c.Now().Unix() + 10}}}}
	forced := errors.New("rollback")
	if err := d.Write(ctx, func(tx *db.Tx) error {
		if err := s.write(tx, []*ingestItem{a, b}); err != nil {
			return err
		}
		return forced
	}); !errors.Is(err, forced) || len(s.latest) != 0 || s.stored.Load() != 0 {
		t.Fatal(err, s.latest)
	}
	if err := d.Write(ctx, func(tx *db.Tx) error { return s.write(tx, []*ingestItem{a, b}) }); err != nil {
		t.Fatal(err)
	}
	got := s.latest[session.peer.ServerID]
	if got.sample.ts != b.samples[0].ts || len(got.disks) != 1 {
		t.Fatal(got)
	}
}

func TestS3_GW_3_RevokedItemDoesNotWrite(t *testing.T) {
	d, s, session, c := fixtureIngest(t, false)
	session.verify = func(context.Context, *db.Tx) error { return gateway.ErrRevoked }
	item := &ingestItem{session: session, peer: session.peer, receivedMS: c.Now().UnixMilli(), samples: []sample{{metricRow: metricRow{ts: c.Now().Unix()}}}}
	if err := d.Write(t.Context(), func(tx *db.Tx) error { return s.write(tx, []*ingestItem{item}) }); err != nil || !item.revoked || s.stored.Load() != 0 || len(s.latest) != 0 {
		t.Fatal(err, item, s.latest)
	}
}

func TestS3_ING_6_BatchFallbackPublishesOnlyCommittedRows(t *testing.T) {
	_, s, session, c := fixtureIngest(t, false)
	done := make(chan error, 3)
	for i := range 3 {
		peer := session
		if i == 1 {
			peer.verify = func(context.Context, *db.Tx) error { return errors.New("failed item") }
		}
		data := sampleJSON(fmt.Sprintf(`{"ts":%d}`, c.Now().Unix()+10*int64(i)))
		if err := s.handleMetrics(t.Context(), peer, proto.Envelope{Data: data}, func(err error) { done <- err }); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		if err := <-done; (err != nil) != (i == 1) {
			t.Fatal(i, err)
		}
	}
	if s.stored.Load() != 2 || s.latest[session.peer.ServerID].sample.ts != c.Now().Unix()+20 {
		t.Fatal(s.stored.Load(), s.latest)
	}
}

func TestS3_ING_3_ReplayGetsBusyUnderDiskGuard(t *testing.T) {
	_, s, session, c := fixtureIngest(t, true)
	done := make(chan error, 1)
	data := json.RawMessage(fmt.Sprintf(`{"replay":true,"samples":[{"ts":%d}]}`, c.Now().Unix()))
	if err := s.handleMetrics(t.Context(), session, proto.Envelope{Data: data}, func(err error) { done <- err }); err != nil {
		t.Fatal(err)
	}
	if err := s.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, db.ErrDiskLow) || s.busyReplay.Load() != 1 {
		t.Fatal(err, s.busyReplay.Load())
	}
}

func TestS3_ING_2_AdmissionInsideWrite(t *testing.T) {
	d, s, session, c := fixtureIngest(t, false)
	ctx := t.Context()
	scope := serverScope{"one", "server"}
	pruned := c.Now().Add(-2 * time.Hour).Truncate(time.Minute).Add(time.Minute).Unix()
	for _, test := range []struct {
		retention int
		boundary  int64
		times     []int64
	}{
		{2, 0, []int64{pruned - 1, pruned}},
		{24, pruned, []int64{pruned - 2, pruned - 1, pruned}},
	} {
		if err := d.Write(ctx, func(tx *db.Tx) error {
			if _, err := tx.ExecContext(tx.Context(), `UPDATE settings SET retention_raw_h=? WHERE id='global'`, test.retention); err != nil {
				return err
			}
			return saveState(tx.Context(), tx, metricsState{rawPrunedBefore: test.boundary})
		}); err != nil {
			t.Fatal(err)
		}
		item := &ingestItem{session: session, peer: session.peer, replay: true}
		for _, ts := range test.times {
			item.samples = append(item.samples, sample{metricRow: metricRow{ts: ts}})
		}
		if err := d.WriteLow(ctx, func(tx *db.Tx) error { return s.write(tx, []*ingestItem{item}) }); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := readMetrics(ctx, d.Reader(), scope, raw, pruned-2, pruned+1)
	if err != nil || len(rows) != 1 || rows[0].ts != pruned || s.skipped.Load() != 3 || s.duplicate.Load() != 1 {
		t.Fatal(rows, err, s.skipped.Load(), s.duplicate.Load())
	}
}

func TestS3_ING_11_WrongClockIsReported(t *testing.T) {
	d, s, session, c := fixtureIngest(t, false)
	ctx := t.Context()
	scope := serverScope{"one", "server"}
	send := func(replay bool, offsets ...time.Duration) {
		t.Helper()
		item := &ingestItem{session: session, peer: session.peer, replay: replay, receivedMS: c.Now().UnixMilli()}
		for _, offset := range offsets {
			item.samples = append(item.samples, sample{metricRow: metricRow{ts: c.Now().Add(offset).Unix()}})
		}
		if err := d.Write(t.Context(), func(tx *db.Tx) error { return s.write(tx, []*ingestItem{item}) }); err != nil {
			t.Fatal(err)
		}
	}
	skew := func(want *int64) {
		t.Helper()
		latest, err := s.Latest(ctx, scope.workspace, scope.id)
		if err != nil {
			t.Fatal(err)
		}
		live, err := s.Live(ctx, scope.workspace)
		if err != nil {
			t.Fatal(err)
		}
		for _, got := range []*int64{latest.ClockSkew, live.Servers[scope.id].ClockSkew} {
			if (got == nil) != (want == nil) || got != nil && *got != *want {
				t.Fatalf("clock skew = %v, want %v", got, want)
			}
		}
	}
	skew(nil)
	send(false, 2*time.Hour-30*time.Second, 2*time.Hour)
	testStatus(t, d, scope, "online")
	ahead := int64(7200)
	skew(&ahead)
	c.Advance(time.Minute)
	send(true, -time.Hour)
	skew(&ahead)
	send(false, -48*time.Hour)
	behind := int64(-48 * 3600)
	skew(&behind)
	// One sample inside the window shows a clock that was corrected.
	send(false, -48*time.Hour, 0)
	skew(nil)
	send(false, time.Hour)
	if err := d.Write(ctx, func(tx *db.Tx) error { return s.rotateToken(tx.Context(), tx, scope.id) }); err != nil {
		t.Fatal(err)
	}
	skew(nil)
}
