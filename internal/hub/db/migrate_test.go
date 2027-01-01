package db

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
)

// latestMigration is the newest embedded migration version, so an upgrade test does not change with each new one.
func latestMigration(t *testing.T) int64 {
	t.Helper()
	names, err := fs.Glob(migrationSources(), "*.sql")
	if err != nil || len(names) == 0 {
		t.Fatal("no migrations", err)
	}
	var latest int64
	for _, name := range names {
		var version int64
		if _, err := fmt.Sscanf(name, "%d_", &version); err != nil {
			t.Fatal(name, err)
		}
		latest = max(latest, version)
	}
	return latest
}

func migrationDB(t *testing.T, path string, logger *slog.Logger) *DB {
	t.Helper()
	d, err := Open(t.Context(), Options{Path: path, Clock: clock.NewFake(time.Unix(10, 0)), Log: logger})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		// A hang guard sized for -race on CI, where one second ran out.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), 30*time.Second)
		defer cancel()
		if err := d.Close(ctx); err != nil {
			t.Error(err)
		}
	})
	return d
}

// schemas holds the database file after each migration, from one run through all of them.
var schemas = sync.OnceValues(func() (files map[int64][]byte, err error) {
	dir, err := os.MkdirTemp("", "watchet-schemas-")
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(dir)) }()
	ctx := context.Background()
	path := filepath.Join(dir, "watchet.db")
	d, err := Open(ctx, Options{Path: path, Clock: clock.NewFake(time.Unix(10, 0))})
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, d.Close(ctx)) }()
	provider, err := newProvider(d.writer, migrationSources())
	if err != nil {
		return nil, err
	}
	files = make(map[int64][]byte)
	for _, source := range provider.ListSources() {
		if _, err := provider.UpTo(ctx, source.Version); err != nil {
			return nil, err
		}
		if _, err := d.writer.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
			return nil, err
		}
		if files[source.Version], err = os.ReadFile(path); err != nil {
			return nil, err
		}
	}
	return files, nil
})

// putSchema writes a database with the migrations up to version applied.
func putSchema(t *testing.T, path string, version int64) {
	t.Helper()
	files, err := schemas()
	if err != nil {
		t.Fatal(err)
	}
	if files[version] == nil {
		t.Fatalf("no migration %d", version)
	}
	if err := os.WriteFile(path, files[version], 0o600); err != nil {
		t.Fatal(err)
	}
}

// migratedDB opens a database with the migrations up to version applied, so a test runs only those it is about.
func migratedDB(t *testing.T, path string, version int64) *DB {
	t.Helper()
	putSchema(t, path, version)
	return migrationDB(t, path, nil)
}

func TestS0_MIG_1_S4_DB_0_S5_DB_0_FreshSchema(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	d := migrationDB(t, filepath.Join(dir, "watchet.db"), nil)
	// A guard against hangs, not a speed limit: under -race on CI the thirteen migrations outlast 5 s.
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	result, err := d.Migrate(ctx, dir, "test")
	if err != nil || result.From != 0 || result.To != latestMigration(t) || result.Snapshot != "" {
		t.Fatalf("migrate = %+v, %v", result, err)
	}
	rows, err := d.Reader().QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	if rows.Next() || rows.Err() != nil {
		t.Fatalf("foreign key check returned rows or error: %v", rows.Err())
	}
	assertGoldenSchema(ctx, t, d.Reader())
}

func assertGoldenSchema(ctx context.Context, t *testing.T, q Querier) {
	t.Helper()
	schema, err := q.QueryContext(ctx, "SELECT sql FROM sqlite_schema WHERE name NOT GLOB 'sqlite_*' ORDER BY type, name")
	if err != nil {
		t.Fatal(err)
	}
	defer schema.Close()
	var got strings.Builder
	for schema.Next() {
		var statement string
		if err := schema.Scan(&statement); err != nil {
			t.Fatal(err)
		}
		got.WriteString(statement)
		got.WriteString(";\n")
	}
	if err := schema.Err(); err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("testdata/schema.sql")
	if err != nil {
		t.Fatal(err)
	}
	if got.String() != string(want) {
		t.Fatalf("schema differs from golden:\n%s", got.String())
	}
}

func TestS0_MIG_2_SnapshotAndUpgrade(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	d := migratedDB(t, filepath.Join(dir, "watchet.db"), 3)
	ctx := t.Context()
	if err := d.Write(ctx, func(tx *Tx) error {
		return execSQL(ctx, tx, "INSERT INTO workspaces (id, name, slug, created, updated) VALUES ('preserved', 'Old', 'old', 1, 1)")
	}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"pre-a-from-v1.db", "pre-b-from-v2.db", "pre-c-from-v3.db", "pre-restore-20260102T000000Z.db"} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("fixture"), 0o600); err != nil {
			t.Fatal(err)
		}
		ts := time.Unix(int64(name[4]), 0)
		if err := os.Chtimes(path, ts, ts); err != nil {
			t.Fatal(err)
		}
	}
	snapshot := filepath.Join(dir, "pre-test-from-v3.db")
	if err := d.Snapshot(ctx, snapshot); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Write(ctx, func(tx *Tx) error {
		return execSQL(ctx, tx, "UPDATE workspaces SET name = 'New' WHERE id = 'preserved'")
	}); err != nil {
		t.Fatal(err)
	}
	result, err := d.Migrate(ctx, dir, "test")
	if err != nil || result.From != 3 || result.To != latestMigration(t) || !datedSnapshot.MatchString(result.Snapshot) {
		t.Fatalf("upgrade = %+v, %v", result, err)
	}
	after, err := os.ReadFile(result.Snapshot)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("snapshot changed on retry: %v", err)
	}
	var name string
	if err := d.Reader().QueryRowContext(ctx, "SELECT name FROM workspaces WHERE id = 'preserved'").Scan(&name); err != nil || name != "New" {
		t.Fatalf("seed row after upgrade = %q, %v", name, err)
	}
	for pattern, want := range map[string]int{
		"pre-a-from-v1*.db": 0, "pre-b-from-v2-*.db": 1, "pre-c-from-v3-*.db": 1, filepath.Base(result.Snapshot): 1, "pre-restore-20260102T000000Z.db": 1,
	} {
		if files, err := filepath.Glob(filepath.Join(dir, pattern)); err != nil || len(files) != want {
			t.Fatalf("%s: %v, %v, want %d", pattern, files, err, want)
		}
	}
}

// datedSnapshot is the name a snapshot gets once the upgrade it was taken for has finished.
var datedSnapshot = regexp.MustCompile(`/pre-test-from-v3-[0-9]{8}T[0-9]{6}Z\.db$`)

func TestS0_MIG_2_SecondUpgradeAfterRollbackTakesItsOwnSnapshot(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	first := migratedDB(t, filepath.Join(dir, "first.db"), 3)
	second := migratedDB(t, filepath.Join(dir, "second.db"), 3)
	ctx := t.Context()
	upgrade := func(d *DB, name string) string {
		if err := d.Write(ctx, func(tx *Tx) error {
			return execSQL(ctx, tx, "INSERT INTO workspaces (id, name, slug, created, updated) VALUES ('one', '"+name+"', 'one', 1, 1)")
		}); err != nil {
			t.Fatal(err)
		}
		result, err := d.Migrate(ctx, dir, "test")
		if err != nil || !datedSnapshot.MatchString(result.Snapshot) {
			t.Fatalf("upgrade = %+v, %v", result, err)
		}
		return result.Snapshot
	}
	upgrade(first, "Before the rollback")
	// The rollback put a database of the old schema back, and work went on in it.
	snapshot := upgrade(second, "After the rollback")
	image, err := sql.Open("sqlite", "file:"+snapshot+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer image.Close()
	var name string
	if err := image.QueryRowContext(ctx, "SELECT name FROM workspaces WHERE id='one'").Scan(&name); err != nil || name != "After the rollback" {
		t.Fatalf("the snapshot of the second upgrade holds %q, %v", name, err)
	}
	if left, err := filepath.Glob(filepath.Join(dir, "pre-test-from-v3.db")); err != nil || len(left) != 0 {
		t.Fatalf("snapshot of a finished upgrade under its plain name: %v, %v", left, err)
	}
}

// The old version that runs again after a failed upgrade ends that upgrade: the next try takes its own snapshot.
func TestS0_MIG_2_SnapshotOfAFailedUpgradeIsDated(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	failed := filepath.Join(dir, "pre-next-from-v3.db")
	if err := os.WriteFile(failed, []byte("before the failed upgrade"), 0o600); err != nil {
		t.Fatal(err)
	}
	d := migratedDB(t, filepath.Join(dir, "hub.db"), 3)
	for range 2 {
		if _, err := d.Migrate(t.Context(), dir, "test"); err != nil {
			t.Fatal(err)
		}
	}
	left, err := filepath.Glob(filepath.Join(dir, "pre-next-from-v3-*.db"))
	if _, plain := os.Lstat(failed); err != nil || len(left) != 1 || !os.IsNotExist(plain) {
		t.Fatalf("dated %v, plain name %v, %v", left, plain, err)
	}
}

func TestS0_MIG_3_FailureLeavesVersionAndSnapshot(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	var log bytes.Buffer
	putSchema(t, filepath.Join(dir, "watchet.db"), 4)
	d := migrationDB(t, filepath.Join(dir, "watchet.db"), slog.New(slog.NewTextHandler(&log, nil)))
	ctx := t.Context()
	source, succeeded, failing := failingSource(t)
	result, err := d.migrate(ctx, dir, "failtest", source)
	snapshot := filepath.Join(dir, "pre-failtest-from-v4.db")
	if err == nil || result.Snapshot != snapshot || !strings.Contains(log.String(), failing) || !strings.Contains(log.String(), snapshot) {
		t.Fatalf("failed upgrade = %+v, %v, log: %s", result, err, log.String())
	}
	if info, err := os.Stat(snapshot); err != nil || info.Size() == 0 {
		t.Fatalf("missing pre-migration image: %v", err)
	}
	var version, tables int
	if err := d.Reader().QueryRowContext(ctx, "SELECT max(version_id) FROM goose_db_version").Scan(&version); err != nil || version != succeeded {
		t.Fatalf("migration version after failure = %d, %v", version, err)
	}
	if err := d.Reader().QueryRowContext(ctx, "SELECT count(*) FROM sqlite_schema WHERE name = 'rolled_back'").Scan(&tables); err != nil || tables != 0 {
		t.Fatalf("partially migrated table = %d, %v", tables, err)
	}
}

// failingSource holds the released migrations, then one that succeeds and one that fails. It returns the version of
// the one that succeeds and the name of the one that fails: numbers follow the last released migration, since pinned
// ones collided with the migrations a release recorded.
func failingSource(t *testing.T) (fs.FS, int, string) {
	t.Helper()
	source := fstest.MapFS{}
	manifest, err := fs.ReadFile(migrationSources(), "released.sha256")
	if err != nil {
		t.Fatal(err)
	}
	last := 0
	for line := range strings.Lines(string(manifest)) {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			t.Fatalf("invalid manifest line %q", line)
		}
		name := fields[1]
		data, err := fs.ReadFile(migrationSources(), name)
		if err != nil {
			t.Fatal(err)
		}
		source[name] = &fstest.MapFile{Data: data}
		version, err := strconv.Atoi(strings.SplitN(name, "_", 2)[0])
		if err != nil {
			t.Fatalf("invalid migration name %q", name)
		}
		last = max(last, version)
	}
	failing := fmt.Sprintf("%04d_fail.sql", last+2)
	source[fmt.Sprintf("%04d_success.sql", last+1)] = &fstest.MapFile{Data: []byte("-- +goose Up\nCREATE TABLE kept (id INTEGER);\n")}
	source[failing] = &fstest.MapFile{Data: []byte("-- +goose Up\nCREATE TABLE rolled_back (id INTEGER);\nINSERT INTO missing_table VALUES (1);\n")}
	return source, last + 1, failing
}

func TestS0_MIG_2_SnapshotCutByCrashIsRetaken(t *testing.T) {
	const child = "WATCHET_TEST_SNAPSHOT_CRASH"
	if os.Getenv(child) != "" {
		// The child runs in the parent's directory and copies the database until the parent kills it.
		d := migrationDB(t, "watchet.db", nil)
		if err := d.Snapshot(t.Context(), "pre-crash-from-v3.db"); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Hour)
		return
	}
	t.Parallel()
	dir := t.TempDir()
	d := migratedDB(t, filepath.Join(dir, "watchet.db"), 3)
	ctx := t.Context()
	if err := d.Write(ctx, func(tx *Tx) error {
		return errors.Join(
			execSQL(ctx, tx, "INSERT INTO workspaces (id, name, slug, created, updated) VALUES ('preserved', 'Old', 'old', 1, 1)"),
			execSQL(ctx, tx, "CREATE TABLE ballast (data BLOB)"),
			execSQL(ctx, tx, "WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 4096) INSERT INTO ballast SELECT randomblob(4096) FROM n"),
		)
	}); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestS0_MIG_2_SnapshotCutByCrashIsRetaken$")
	cmd.Dir, cmd.Env = dir, append(os.Environ(), child+"=1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	// Kill the child as soon as its snapshot write shows up in the directory.
	for deadline := time.Now().Add(60 * time.Second); ; time.Sleep(100 * time.Microsecond) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		if slices.ContainsFunc(entries, func(e os.DirEntry) bool { return !strings.HasPrefix(e.Name(), "watchet.db") }) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("child wrote no snapshot")
		}
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()

	source, _, _ := failingSource(t)
	result, err := d.migrate(ctx, dir, "crash", source)
	snapshot := filepath.Join(dir, "pre-crash-from-v3.db")
	if !errors.Is(err, ErrMigrationFailed) || result.Snapshot != snapshot {
		t.Fatalf("failed upgrade = %+v, %v", result, err)
	}
	image, err := sql.Open("sqlite", "file:"+snapshot+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := image.Close(); err != nil {
			t.Error(err)
		}
	}()
	var name string
	if err := image.QueryRowContext(ctx, "SELECT name FROM workspaces WHERE id = 'preserved'").Scan(&name); err != nil || name != "Old" {
		t.Fatalf("snapshot row = %q, %v", name, err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".tmp") {
			t.Errorf("leftover temporary file %s", entry.Name())
		}
	}
}

// Goose writes the version of a NO TRANSACTION migration in a statement of its own, after the migration's COMMIT. The
// test puts back what a kill between the two leaves: the schema of the version, and only the version rows that the
// migration committed itself. The next start must go on from there.
func TestS0_MIG_7_KilledBeforeVersionRow(t *testing.T) {
	t.Parallel()
	source := migrationSources()
	names, err := fs.Glob(source, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	tested := 0
	for _, name := range names {
		data, err := fs.ReadFile(source, name)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), "+goose NO TRANSACTION") {
			continue
		}
		tested++
		var version int64
		if _, err := fmt.Sscanf(name, "%d_", &version); err != nil {
			t.Fatal(name, err)
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			d := migratedDB(t, filepath.Join(dir, "watchet.db"), version)
			ctx := t.Context()
			// Goose's row is always the last one.
			if err := d.Write(ctx, func(tx *Tx) error {
				_, err := tx.ExecContext(ctx, "DELETE FROM goose_db_version WHERE id = (SELECT max(id) FROM goose_db_version WHERE version_id = ?)", version)
				return err
			}); err != nil {
				t.Fatal(err)
			}
			result, err := d.Migrate(ctx, dir, "again")
			if err != nil || result.To != latestMigration(t) {
				t.Fatalf("start after the kill = %+v, %v", result, err)
			}
			assertGoldenSchema(ctx, t, d.Reader())
		})
	}
	if tested == 0 {
		t.Fatal("no NO TRANSACTION migration found")
	}
}

func TestS0_MIG_2_RetentionWarnsAndRetriesWithoutPendingMigrations(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	var log bytes.Buffer
	putSchema(t, filepath.Join(dir, "watchet.db"), latestMigration(t))
	d := migrationDB(t, filepath.Join(dir, "watchet.db"), slog.New(slog.NewTextHandler(&log, nil)))
	snapshots := filepath.Join(dir, "snapshots")
	if _, err := d.Migrate(t.Context(), snapshots, "test"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(log.String(), "level=WARN") {
		t.Error("cleanup failure was not warned")
	}
	if err := os.Mkdir(snapshots, 0o700); err != nil {
		t.Fatal(err)
	}
	for i := range 4 {
		path := filepath.Join(snapshots, fmt.Sprintf("pre-test-from-v%d.db", i))
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := d.Migrate(t.Context(), snapshots, "test"); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(snapshots)
	if err != nil || len(entries) != 3 {
		t.Fatalf("retained %d snapshots, error %v", len(entries), err)
	}
}

func TestS0_MIG_4_RejectNewerWithoutWriting(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "watchet.db")
	original, err := sql.Open("sqlite", sqliteDSN(path, ""))
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	_, err = original.ExecContext(ctx, "CREATE TABLE goose_db_version (version_id INTEGER, is_applied INTEGER); INSERT INTO goose_db_version VALUES (9999, 1)")
	if err := errors.Join(err, original.Close()); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	d, err := Open(ctx, Options{Path: path, Clock: clock.NewFake(time.Unix(0, 0))})
	if d != nil {
		if closeErr := d.Close(ctx); closeErr != nil {
			t.Error(closeErr)
		}
	}
	if err == nil || !strings.Contains(err.Error(), "9999") || !strings.Contains(err.Error(), fmt.Sprintf("binary version %d", latestMigration(t))) {
		t.Fatalf("newer database result = %v", err)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("newer DB changed: %v", err)
	}
}

func TestS0_MIG_5_ReleasedMigrations(t *testing.T) {
	t.Parallel()
	if err := checkReleased(migrationSources()); err != nil {
		t.Fatal(err)
	}
	mismatch := fstest.MapFS{
		"released.sha256": {Data: []byte(strings.Repeat("0", 64) + "  0001_edit.sql\n")},
		"0001_edit.sql":   {Data: []byte("changed")},
	}
	if err := checkReleased(mismatch); err == nil {
		t.Fatal("changed released migration accepted")
	}
}

func TestS0_STORE_5_Triggers(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	d := migratedDB(t, filepath.Join(dir, "watchet.db"), latestMigration(t))
	ctx := t.Context()
	if err := d.Write(ctx, func(tx *Tx) error {
		return execSQL(ctx, tx, `
			INSERT INTO workspaces (id, name, slug, created, updated) VALUES ('one', 'One', 'one', 1, 1);
			INSERT INTO counters VALUES ('one', 2);
			INSERT INTO audit_log (id, ts_ms, actor, action) VALUES
				(1, CAST(strftime('%s', 'now') AS INTEGER) * 1000, 'system', 'fixture.new'),
				(2, (CAST(strftime('%s', 'now') AS INTEGER) - 366 * 86400) * 1000, 'system', 'fixture.old');
		`)
	}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ statement, errorMessage string }{
		{"UPDATE workspaces SET slug = 'two' WHERE id = 'one'", "workspace slug is immutable"},
		{"DELETE FROM workspaces WHERE id = 'one'", "workspaces are never deleted"},
		{"DELETE FROM settings WHERE id = 'global'", "settings row is permanent"},
		{"UPDATE counters SET value = 1 WHERE name = 'one'", "counters only grow"},
		{"DELETE FROM counters WHERE name = 'one'", "counters are never deleted"},
		{"UPDATE audit_log SET actor = 'cli' WHERE id = 1", "audit_log is append-only"},
		{"DELETE FROM audit_log WHERE id = 1", "audit entries younger than 365 days cannot be deleted"},
	} {
		if err := d.Write(ctx, func(tx *Tx) error { return execSQL(ctx, tx, tc.statement) }); err == nil || !strings.Contains(err.Error(), tc.errorMessage) {
			t.Errorf("expected trigger %q: %v", tc.errorMessage, err)
		}
	}
	if err := d.Write(ctx, func(tx *Tx) error { return execSQL(ctx, tx, "DELETE FROM audit_log WHERE id = 2") }); err != nil {
		t.Fatal(err)
	}
}

func (d *DB) migrateTo(ctx context.Context, version int64) error {
	provider, err := newProvider(d.writer, migrationSources())
	if err != nil {
		return err
	}
	_, err = provider.UpTo(ctx, version)
	return err
}

func checkReleased(source fs.FS) error {
	manifest, err := fs.ReadFile(source, "released.sha256")
	if err != nil {
		return err
	}
	for _, row := range strings.Split(string(manifest), "\n") {
		fields := strings.Fields(row)
		if len(fields) == 0 {
			continue
		}
		if len(fields) != 2 || len(fields[0]) != 64 || filepath.Base(fields[1]) != fields[1] || !strings.HasSuffix(fields[1], ".sql") {
			return errors.New("invalid line in released migration checksums")
		}
		content, err := fs.ReadFile(source, fields[1])
		if err != nil {
			return err
		}
		if fmt.Sprintf("%x", sha256.Sum256(content)) != fields[0] {
			return fmt.Errorf("released migration %s has changed", fields[1])
		}
	}
	return nil
}

func TestS1_MNT_4_UpgradeDropsGroupsOfPurgedWorkspaces(t *testing.T) {
	t.Parallel()
	d := migratedDB(t, filepath.Join(t.TempDir(), "watchet.db"), 51)
	ctx := t.Context()
	if err := d.Write(ctx, func(tx *Tx) error {
		return execSQL(ctx, tx, `INSERT INTO workspaces (id, name, slug, status, purge_at, purged_ms, created, updated) VALUES
			('purged', 'Purged', 'purged', 'deleted', 1, 2, 1, 1), ('deleted', 'Deleted', 'deleted', 'deleted', 1, NULL, 1, 1),
			('live', 'Live', 'live', 'active', NULL, NULL, 1, 1);
			INSERT INTO item_groups (id, workspace_id, name, created, updated) VALUES
			('p', 'purged', 'Shops', 1, 1), ('d', 'deleted', 'Shops', 1, 1), ('l', 'live', 'Shops', 1, 1)`)
	}); err != nil {
		t.Fatal(err)
	}
	if err := d.migrateTo(ctx, 52); err != nil {
		t.Fatal(err)
	}
	var left string
	if err := d.Reader().QueryRowContext(ctx, "SELECT group_concat(id) FROM (SELECT id FROM item_groups ORDER BY id)").Scan(&left); err != nil || left != "d,l" {
		t.Fatalf("groups left: %q, %v", left, err)
	}
}
