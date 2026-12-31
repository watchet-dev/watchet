package selfbackup_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/app"
	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/jobs"
	"github.com/watchet-dev/watchet/internal/hub/selfbackup"
)

// firstArchive makes a self-backup and returns its path.
func firstArchive(t *testing.T, admin *apptest.Client, a *app.App) string {
	t.Helper()
	if r := admin.Do("POST", backups, nil); r.Status() != 201 {
		t.Fatalf("create: %d %s", r.Status(), r.Code())
	}
	items, err := a.SelfBackup.List()
	if err != nil || len(items) == 0 {
		t.Fatalf("backup list: %v %v", items, err)
	}
	return filepath.Join(a.Config.DataDir, "backups", items[0].Name)
}

// The case a restore exists for: the current database cannot be read. Its bytes stay under another name.
func TestS0_BAK_9_RestoreOverADamagedDatabase(t *testing.T) {
	h, a := fixture(t)
	archive := firstArchive(t, h.Login(apptest.AdminEmail, apptest.Password), a)
	intact := filepath.Join(t.TempDir(), "watchet.db")
	if err := a.DB.Snapshot(t.Context(), intact); err != nil {
		t.Fatal(err)
	}
	valid, err := os.ReadFile(intact)
	if err != nil {
		t.Fatal(err)
	}
	broken := bytes.Clone(valid)
	for i := 4096; i < len(broken); i++ {
		if i%4096 < 1024 {
			broken[i] = 0xa5
		}
	}
	for name, content := range map[string][]byte{
		"overwritten with zeros": make([]byte, len(valid)),
		"cut short":              valid[:len(valid)/2],
		"damaged pages":          broken,
	} {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "data")
			if err := os.Mkdir(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			current := filepath.Join(dir, "watchet.db")
			if err := os.WriteFile(current, content, 0o600); err != nil {
				t.Fatal(err)
			}
			var report strings.Builder
			if err := selfbackup.Restore(t.Context(), dir, archive, a.Keys, nil, &report); err != nil {
				t.Fatal(err)
			}
			kept, err := filepath.Glob(filepath.Join(dir, "pre-restore-*.db"))
			if err != nil || len(kept) != 1 || !strings.Contains(report.String(), filepath.Base(kept[0])) {
				t.Fatalf("kept databases %v (%v), report:\n%s", kept, err, &report)
			}
			if old, err := os.ReadFile(kept[0]); err != nil || !bytes.Equal(old, content) {
				t.Fatalf("the damaged database was not kept as it was: %d of %d bytes, %v", len(old), len(content), err)
			}
			if err := db.Inspect(t.Context(), current, db.QuickCheck); err != nil {
				t.Fatalf("restored database: %v", err)
			}
		})
	}
}

// The backup holds a workspace that was deleted when it was made and saved later. Its waiting time is long over when
// the hub starts from that backup.
func TestS0_BAK_8_RestoreHoldsWorkspacePurges(t *testing.T) {
	h, a := fixture(t)
	s := h.Seed()
	purge := time.Now().Add(-time.Hour).UnixMilli()
	h.Exec(t, "UPDATE workspaces SET status='deleted',purge_at=? WHERE id=?", purge, s.W.ID)
	archive := firstArchive(t, s.Adm, a)
	dir := filepath.Join(t.TempDir(), "data")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	var report strings.Builder
	before := time.Now()
	if err := selfbackup.Restore(t.Context(), dir, archive, a.Keys, nil, &report); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(report.String(), "("+s.W.Slug+")") {
		t.Fatalf("the report does not name the workspace:\n%s", &report)
	}
	if err := db.Inspect(t.Context(), filepath.Join(dir, "watchet.db"), func(ctx context.Context, q db.Querier) error {
		var at int64
		var purged *int64
		if err := q.QueryRowContext(ctx, "SELECT purge_at,purged_ms FROM workspaces WHERE id=?", s.W.ID).Scan(&at, &purged); err != nil {
			return err
		}
		if purged != nil || at < before.Add(7*24*time.Hour).UnixMilli() {
			t.Fatalf("purge at %s, purged %v", time.UnixMilli(at), purged)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// Many archives of one day push out no earlier day (S0-BAK-2); nothing that the newest keep archives cover goes either.
func TestS0_BAK_2_ArchivesAreKeptByDays(t *testing.T) {
	h, a := fixture(t)
	// The scheduled archive would run beside the ones made here.
	if err := a.Jobs.Reschedule("selfbackup", jobs.Every(365*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	h.Exec(t, "UPDATE settings SET self_backup_keep=3")
	for day := range 4 {
		if day > 0 {
			h.Clock().Advance(24 * time.Hour)
		}
		firstArchive(t, h.Login(apptest.AdminEmail, apptest.Password), a)
	}
	listed := func() []string {
		t.Helper()
		items, err := a.SelfBackup.List()
		if err != nil {
			t.Fatal(err)
		}
		names := make([]string, len(items))
		for i, item := range items {
			names[i] = item.Name
		}
		return names
	}
	daily := listed()
	if len(daily) != 3 {
		t.Fatalf("one archive a day, 3 days kept: %v", daily)
	}
	admin := h.Login(apptest.AdminEmail, apptest.Password)
	for range 6 {
		h.Clock().Advance(time.Minute)
		firstArchive(t, admin, a)
	}
	names := listed()
	// The 3 newest of today and the last archive of each of the 2 days before.
	if len(names) != 5 || names[3] != daily[1] || names[4] != daily[2] {
		t.Fatalf("after 6 more archives on one day: %v, before: %v", names, daily)
	}
}
