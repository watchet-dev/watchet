package sites

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/db"
)

func testDB(t testing.TB) *db.DB {
	t.Helper()
	dir := t.TempDir()
	d, err := db.Open(t.Context(), db.Options{Path: filepath.Join(dir, "watchet.db"), Clock: clock.NewFake(time.Unix(3600, 0))})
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
		_, err := tx.ExecContext(tx.Context(), "INSERT INTO workspaces(id,slug,name,created,updated) VALUES ('one','one','One',0,0),('two','two','Two',0,0)")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return d
}

func testSite(id string) Site {
	return Site{
		ID: id, Name: "Example", Type: typeHTTP, URL: "https://example.test", Method: "GET",
		IntervalS: 60, TimeoutMS: 10000, ExpectedStatus: "200-399", KeywordMode: "contains",
		FollowRedirects: true, FailThreshold: 2, CheckSSL: true, CheckDomain: true,
	}
}

func TestS2_DB_3_S2_DB_5_ScopedStores(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	d := testDB(t)
	if err := d.Write(ctx, func(tx *db.Tx) error {
		if err := insertSite(ctx, tx, "one", testSite("site")); err != nil {
			return err
		}
		if err := insertTarget(ctx, tx, "one", SSLTarget{ID: "target", Host: "example.test", Port: 443, Enabled: true}); err != nil {
			return err
		}
		if err := insertLink(ctx, tx, "two", "target", "site"); !errors.Is(err, db.ErrNotFound) {
			return fmt.Errorf("foreign link: %w", err)
		}
		if err := insertLink(ctx, tx, "one", "target", "site"); err != nil {
			return err
		}
		if err := insertCheck(ctx, tx, "one", "site", Check{TSMS: 3600000, IntervalS: 60, OK: true}); err != nil {
			return err
		}
		return putHour(ctx, tx, "one", "site", Hour{TS: 3600, Checks: 1})
	}); err != nil {
		t.Fatal(err)
	}
	q := d.Reader()
	site, err := readSite(ctx, q, "one", "site")
	if err != nil || site.Status != "unknown" || site.StatusSinceMS != 3600000 || site.SSLTargetID == nil || *site.SSLTargetID != "target" {
		t.Fatalf("created site state: %s, %d, %v", site.Status, site.StatusSinceMS, err)
	}
	rows, err := readStatuses(ctx, q, "one", "site", 0, 3600001)
	if err != nil || len(rows) != 1 || rows[0] != (StatusRow{3600000, "unknown"}) {
		t.Fatalf("initial status log: %v, %v", rows, err)
	}
	if _, err := readSite(ctx, q, "two", "site"); !errors.Is(err, db.ErrNotFound) {
		t.Errorf("site exposed across workspace: %v", err)
	}
	if _, err := readTarget(ctx, q, "two", "target"); !errors.Is(err, db.ErrNotFound) {
		t.Errorf("target exposed across workspace: %v", err)
	}
	checks, err := readChecks(ctx, q, "two", "site", 0, 3600001)
	if err != nil || len(checks) != 0 {
		t.Errorf("checks exposed across workspace: %v", err)
	}
	rows, err = readStatuses(ctx, q, "two", "site", 0, 3600001)
	if err != nil || len(rows) != 0 {
		t.Errorf("status log exposed across workspace: %v", err)
	}
	hours, err := readHours(ctx, q, "two", "site", 0, 7200)
	if err != nil || len(hours) != 0 {
		t.Errorf("hourly results exposed across workspace: %v", err)
	}
}

func TestS2_DB_7_S2_4_StoragePages(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	d := testDB(t)
	first := fmt.Sprintf("%026d", 0)
	for n := range 20 {
		id := fmt.Sprintf("%026d", n)
		if err := d.Write(ctx, func(tx *db.Tx) error {
			if err := insertSite(ctx, tx, "one", testSite(id)); err != nil {
				return err
			}
			if id != first {
				// The first site's rows over the columns the store writes: the same volume as writing them again.
				for _, query := range []string{
					"INSERT INTO site_checks (site_id," + checkColumns + ") SELECT ?," + checkColumns + " FROM site_checks WHERE site_id=?",
					"INSERT INTO site_checks_1h (site_id," + hourColumns + ") SELECT ?," + hourColumns + " FROM site_checks_1h WHERE site_id=?",
				} {
					if _, err := tx.ExecContext(ctx, query, id, first); err != nil {
						return err
					}
				}
				return nil
			}
			for minute := range 7 * 24 * 60 {
				failed := minute%50 == 0
				c := Check{TSMS: 1767225600000 + int64(minute)*60000, IntervalS: 60, OK: !failed, StatusCode: 200, LatencyMS: 98}
				if failed {
					c.StatusCode, c.Error = 503, "status 503"
				}
				if err := insertCheck(ctx, tx, "one", id, c); err != nil {
					return err
				}
			}
			for hour := range 365 * 24 {
				r := Hour{TS: 1767225600 + int64(hour)*3600, Checks: 60, Fails: 1, AvgMS: 98, P95MS: 110, MaxMS: 130}
				if err := putHour(ctx, tx, "one", id, r); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	for table, limit := range map[string]int64{"site_checks": 40000000, "site_checks_1h": 12000000} {
		var size int64
		err := d.Reader().QueryRowContext(ctx, "SELECT sum(pgsize) FROM dbstat WHERE name=?", table).Scan(&size)
		if err != nil || size > limit || size <= 0 {
			t.Errorf("%s: %d bytes, want at most %d: %v", table, size, limit, err)
		}
	}
}
