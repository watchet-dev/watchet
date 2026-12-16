package hostmetrics

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

func limitSample(t *testing.T, ts int64, mounts ...string) sample {
	t.Helper()
	disks := make([]string, 0, len(mounts))
	for _, mount := range mounts {
		disks = append(disks, fmt.Sprintf(`{"mount":%q,"used":1,"avail":1,"total":2}`, mount))
	}
	raw := fmt.Sprintf(`{"ts":%d}`, ts)
	if mounts != nil {
		raw = fmt.Sprintf(`{"ts":%d,"disks":[%s]}`, ts, strings.Join(disks, ","))
	}
	parsed, err := decodeMetrics(sampleJSON(raw))
	if err != nil {
		t.Fatal(err)
	}
	return parsed.samples[0]
}

func storedTimes(t *testing.T, d *db.DB, from, to int64) []int64 {
	t.Helper()
	rows, err := readMetrics(t.Context(), d.Reader(), serverScope{"one", "server"}, raw, from, to)
	if err != nil {
		t.Fatal(err)
	}
	times := make([]int64, 0, len(rows))
	for _, row := range rows {
		times = append(times, row.ts)
	}
	return times
}

func storedMounts(t *testing.T, d *db.DB) []string {
	t.Helper()
	rows, err := d.Reader().QueryContext(t.Context(), "SELECT DISTINCT mount FROM disk_metrics_1m WHERE server_id='server' ORDER BY mount")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var mounts []string
	for rows.Next() {
		var mount string
		if err := rows.Scan(&mount); err != nil {
			t.Fatal(err)
		}
		mounts = append(mounts, mount)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return mounts
}

func TestS3_ING_4_S3_ING_8_SampleSpacing(t *testing.T) {
	d, s, session, c := fixtureIngest(t, false)
	ctx := t.Context()
	// base is one second after a grid second of the 10 s interval, like an agent's first sample.
	base := (c.Now().Unix()-100)/10*10 + 1
	live := &ingestItem{session: session, peer: session.peer, receivedMS: c.Now().UnixMilli()}
	for ts := base; ts <= base+20; ts++ {
		live.samples = append(live.samples, limitSample(t, ts))
	}
	replay := &ingestItem{
		session: session, peer: session.peer, replay: true,
		samples: []sample{limitSample(t, base-9), limitSample(t, base-5), limitSample(t, base+25)},
	}
	for _, write := range []func(func(*db.Tx) error) error{
		func(f func(*db.Tx) error) error { return d.Write(ctx, f) },
		func(f func(*db.Tx) error) error { return d.WriteLow(ctx, f) },
	} {
		if err := write(func(tx *db.Tx) error { return s.write(tx, []*ingestItem{live}) }); err != nil {
			t.Fatal(err)
		}
	}
	if err := d.WriteLow(ctx, func(tx *db.Tx) error { return s.write(tx, []*ingestItem{replay}) }); err != nil {
		t.Fatal(err)
	}
	// base+18 is off the grid and 9 s after base+9; base+19 is on the grid: at most two samples in one interval.
	// On the resend base+18 counts as skipped, since base+19 is now stored next to it.
	want := []int64{base - 9, base, base + 9, base + 18, base + 19}
	if got := storedTimes(t, d, base-60, base+60); !slices.Equal(got, want) {
		t.Fatalf("stored %v, want %v", got, want)
	}
	if s.stored.Load() != 5 || s.duplicate.Load() != 3 || s.skipped.Load() != 17+18+2 {
		t.Fatal(s.stored.Load(), s.duplicate.Load(), s.skipped.Load())
	}
}

func TestS3_ING_8_GridSampleAfterAgentStart(t *testing.T) {
	d, s, session, c := fixtureIngest(t, false)
	ctx := t.Context()
	grid := (c.Now().Unix() - 100) / 10 * 10
	// The agent started at grid+3.5: its first sample is off the grid, then it samples on the grid.
	live := &ingestItem{
		session: session, peer: session.peer, receivedMS: c.Now().UnixMilli(),
		samples: []sample{limitSample(t, grid+4), limitSample(t, grid+10), limitSample(t, grid+20)},
	}
	if err := d.Write(ctx, func(tx *db.Tx) error { return s.write(tx, []*ingestItem{live}) }); err != nil {
		t.Fatal(err)
	}
	want := []int64{grid + 4, grid + 10, grid + 20}
	if got := storedTimes(t, d, grid-60, grid+60); !slices.Equal(got, want) {
		t.Fatalf("stored %v, want %v", got, want)
	}
}

func TestS3_ING_9_HubAppliesMountsExclude(t *testing.T) {
	d, s, session, c := fixtureIngest(t, false)
	ctx := t.Context()
	if err := d.Write(ctx, func(tx *db.Tx) error {
		_, err := tx.ExecContext(tx.Context(), `UPDATE servers SET mounts_exclude='["/mnt/*","/data"]' WHERE id='server'`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	item := &ingestItem{
		session: session, peer: session.peer, receivedMS: c.Now().UnixMilli(),
		samples: []sample{limitSample(t, c.Now().Unix(), "/", "/data", "/datax", "/mnt/a", "/mnt/a/b")},
	}
	if err := d.Write(ctx, func(tx *db.Tx) error { return s.write(tx, []*ingestItem{item}) }); err != nil {
		t.Fatal(err)
	}
	want := []string{"/", "/datax"}
	if got := storedMounts(t, d); !slices.Equal(got, want) {
		t.Fatalf("stored mounts %v, want %v", got, want)
	}
	var cached []string
	for _, disk := range s.latest["server"].disks {
		cached = append(cached, disk.Mount)
	}
	if !slices.Equal(cached, want) {
		t.Fatalf("latest mounts %v, want %v", cached, want)
	}
}

func TestS3_ING_10_MountCap(t *testing.T) {
	d, s, session, c := fixtureIngest(t, false)
	ctx := t.Context()
	full := make([]string, 0, maxTrackedMounts)
	for i := range maxTrackedMounts {
		full = append(full, fmt.Sprintf("/m%02d", i))
	}
	send := func(ts int64, mounts ...string) {
		t.Helper()
		item := &ingestItem{session: session, peer: session.peer, receivedMS: c.Now().UnixMilli(), samples: []sample{limitSample(t, ts, mounts...)}}
		writeEvaluationFixture(t, d, s, item)
	}
	now := c.Now().Unix()
	send(now-60, full...)
	send(now-30, "/m00", "/new")
	send(now, "/new")
	if got := storedMounts(t, d); !slices.Equal(got, full) {
		t.Fatalf("stored mounts %v, want only the first %d", got, maxTrackedMounts)
	}
	if disks := s.latest["server"].disks; len(disks) != 0 {
		t.Fatalf("latest disks %v, want none", disks)
	}
	if _, ok := s.warnings["mounts server"]; !ok {
		t.Fatalf("missing mount cap warning: %v", s.warnings)
	}
	// Prune removes a gone mount's last minute rows; its place frees once the tracked set is reloaded.
	if err := d.Write(ctx, func(tx *db.Tx) error {
		_, err := tx.ExecContext(tx.Context(), "DELETE FROM disk_metrics_1m WHERE server_id='server' AND mount='/m63'")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	c.Advance(time.Hour)
	send(c.Now().Unix(), "/m00", "/new")
	want := append(slices.Clone(full[:63]), "/new")
	if got := storedMounts(t, d); !slices.Equal(got, want) {
		t.Fatalf("stored mounts %v, want %v", got, want)
	}
}
