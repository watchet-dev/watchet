package hostmetrics

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/db"
)

func storeDB(t *testing.T) *db.DB {
	t.Helper()
	dir := t.TempDir()
	d, err := db.Open(t.Context(), db.Options{Path: filepath.Join(dir, "watchet.db"), Clock: clock.NewFake(time.Unix(0, 0))})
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
	if err := d.Write(t.Context(), func(tx *db.Tx) error {
		_, err := tx.ExecContext(t.Context(), `INSERT INTO workspaces (id, name, slug, created, updated)
VALUES ('one','One','one',1,1), ('two','Two','two',1,1)`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return d
}

func addStoreServer(ctx context.Context, tx *db.Tx, scope serverScope) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO servers (id, workspace_id, name, created, updated) VALUES (?, ?, 'Example', 1, 1)", scope.id, scope.workspace)
	return err
}

func TestS3_DB_2_ScopedMetricsStores(t *testing.T) {
	t.Parallel()
	d := storeDB(t)
	ctx := t.Context()
	own := serverScope{workspace: "one", id: "server"}
	foreign := serverScope{workspace: "two", id: "server"}
	cfg := serverConfig{status: "online", statusSinceMS: ptr(int64(2)), lastSampleMS: ptr(int64(3)), graceUntilMS: ptr(int64(4))}
	disk := diskRow{ts: 3600, mount: "/", usedSum: 80, availSum: 20, totalMax: 100, pctMax: 80, n: 1}
	sample := metricRow{ts: 3600, cpu: ptr(20.0), n: 1}
	if err := d.Write(ctx, func(tx *db.Tx) error {
		if err := addStoreServer(ctx, tx, own); err != nil {
			return err
		}
		if err := setServerStatus(ctx, tx, own, cfg); err != nil {
			return err
		}
		for _, res := range []resolution{raw, minute, hour} {
			if _, err := putMetric(ctx, tx, own, res, sample); err != nil {
				return err
			}
		}
		for _, res := range []resolution{minute, hour} {
			if err := putDisk(ctx, tx, own, res, disk); err != nil {
				return err
			}
		}
		if err := putContainer(ctx, tx, own, containerRow{name: "web", image: "example.test/web", state: "running", seenRunning: true, updatedMS: 5}); err != nil {
			return err
		}
		if err := markDirty(ctx, tx, own, 3600); err != nil {
			return err
		}
		return saveState(ctx, tx, metricsState{minuteDone: 3600, rawPrunedBefore: 60})
	}); err != nil {
		t.Fatal(err)
	}
	q := d.Reader()
	got, err := readServer(ctx, q, own)
	if err != nil || got.status != "online" || got.sampleInterval != 10 || got.sendInterval != 30 || got.diskInterval != 60 ||
		got.statusSinceMS == nil || *got.statusSinceMS != 2 || got.lastSampleMS == nil || *got.lastSampleMS != 3 ||
		got.graceUntilMS == nil || *got.graceUntilMS != 4 {
		t.Fatalf("server config = %+v, %v", got, err)
	}
	if _, err := readServer(ctx, q, foreign); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("foreign server = %v", err)
	}
	for _, res := range []resolution{raw, minute, hour} {
		rows, err := readMetrics(ctx, q, own, res, 3600, 3601)
		if err != nil || len(rows) != 1 || rows[0].cpu == nil || *rows[0].cpu != 20 || rows[0].n != 1 {
			t.Errorf("%d own metric rows = %+v, %v", res, rows, err)
		}
		rows, err = readMetrics(ctx, q, foreign, res, 3600, 3601)
		if err != nil || len(rows) != 0 {
			t.Errorf("%d foreign metric rows = %+v, %v", res, rows, err)
		}
	}
	for _, res := range []resolution{minute, hour} {
		rows, err := readDisks(ctx, q, own, res, 3600, 3601)
		if err != nil || len(rows) != 1 || rows[0] != disk {
			t.Errorf("%d own disk rows = %+v, %v", res, rows, err)
		}
		rows, err = readDisks(ctx, q, foreign, res, 3600, 3601)
		if err != nil || len(rows) != 0 {
			t.Errorf("%d foreign disk rows = %+v, %v", res, rows, err)
		}
	}
	containers, err := readContainers(ctx, q, own)
	if err != nil || len(containers) != 1 || containers[0].name != "web" {
		t.Errorf("own containers = %+v, %v", containers, err)
	}
	containers, err = readContainers(ctx, q, foreign)
	if err != nil || len(containers) != 0 {
		t.Errorf("foreign containers = %+v, %v", containers, err)
	}
	state, err := readState(ctx, q)
	if err != nil || state != (metricsState{minuteDone: 3600, rawPrunedBefore: 60}) {
		t.Errorf("state = %+v, %v", state, err)
	}
	if err := d.Write(ctx, func(tx *db.Tx) error {
		count, err := putMetric(ctx, tx, foreign, raw, metricRow{ts: 3601})
		if err != nil {
			return err
		}
		if count {
			t.Error("foreign raw write inserted a row")
		}
		err = setServerStatus(ctx, tx, foreign, serverConfig{status: "offline"})
		if !errors.Is(err, db.ErrNotFound) {
			t.Errorf("foreign status write = %v", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func ptr[T any](v T) *T { return &v }
