package db

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/pressly/goose/v3"
)

//go:embed migrations/*.sql migrations/released.sha256
var embeddedMigrations embed.FS

// ErrMigrationFailed indicates a migration failure already reported by the DB logger.
var ErrMigrationFailed = errors.New("migration failed")

// MigrateResult records the schema versions before and after the attempt.
type MigrateResult struct {
	From, To int64
	Snapshot string
}

func migrationSources() fs.FS {
	source, err := fs.Sub(embeddedMigrations, "migrations")
	if err != nil {
		panic(err)
	}
	return withFailMigration(source)
}

func newProvider(conn *sql.DB, source fs.FS) (*goose.Provider, error) {
	return goose.NewProvider(goose.DialectSQLite3, conn, source, goose.WithDisableGlobalRegistry(true))
}

func newestVersion(provider *goose.Provider) int64 {
	var version int64
	for _, source := range provider.ListSources() {
		version = max(version, source.Version)
	}
	return version
}

func currentVersion(ctx context.Context, q Querier) (int64, error) {
	var exists bool
	if err := q.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'goose_db_version')").Scan(&exists); err != nil {
		return 0, fmt.Errorf("read migration table: %w", err)
	}
	if !exists {
		return 0, nil
	}
	var version int64
	err := q.QueryRowContext(ctx, "SELECT coalesce(max(version_id), 0) FROM goose_db_version WHERE is_applied = 1").Scan(&version)
	return version, err
}

func checkVersion(current, newest int64) error {
	if current > newest {
		return fmt.Errorf("database migration version %d is newer than binary version %d", current, newest)
	}
	return nil
}

// Refuse an unknown schema before opening any write connection or setting WAL.
func checkOpenedVersion(ctx context.Context, path string) (err error) {
	conn, err := sql.Open("sqlite", sqliteDSN(path, "")+"&mode=ro")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, conn.Close()) }()
	return checkConnectionVersion(ctx, conn)
}

func checkConnectionVersion(ctx context.Context, conn *sql.DB) error {
	provider, err := newProvider(conn, migrationSources())
	if err != nil {
		return err
	}
	version, err := currentVersion(ctx, conn)
	if err != nil {
		return err
	}
	return checkVersion(version, newestVersion(provider))
}

// Migrate applies pending migrations. Call it during startup before serving writes.
func (d *DB) Migrate(ctx context.Context, snapshotDir, binVersion string) (MigrateResult, error) {
	return d.migrate(ctx, snapshotDir, binVersion, migrationSources())
}

func (d *DB) migrate(ctx context.Context, snapshotDir, binVersion string, source fs.FS) (MigrateResult, error) {
	if d.isClosing() {
		return MigrateResult{}, ErrClosed
	}
	provider, err := newProvider(d.writer, source)
	if err != nil {
		return MigrateResult{}, err
	}
	current, err := currentVersion(ctx, d.reader)
	if err != nil {
		return MigrateResult{}, err
	}
	result := MigrateResult{From: current, To: current}
	newest := newestVersion(provider)
	if err := checkVersion(current, newest); err != nil {
		return result, err
	}

	pending, err := provider.HasPending(ctx)
	if err != nil {
		return result, err
	}
	if !pending {
		if err := checkForeignKeys(ctx, d.reader); err != nil {
			return result, err
		}
		d.settleMigrationSnapshots(ctx, snapshotDir, binVersion, &result)
		return result, nil
	}
	var size int64
	if info, err := os.Stat(d.path); err == nil {
		size = info.Size()
	}
	d.log.InfoContext(ctx, "migrating the database, a large one takes a while", "from", current, "to", newest, "bytes", size)
	if current > 0 {
		if binVersion == "" || filepath.Base(binVersion) != binVersion {
			return result, errors.New("invalid version for migration snapshot")
		}
		result.Snapshot = filepath.Join(snapshotDir, fmt.Sprintf("pre-%s-from-v%d.db", binVersion, current))
		if err := d.Snapshot(ctx, result.Snapshot); err != nil && !errors.Is(err, fs.ErrExist) {
			return result, fmt.Errorf("create pre-migration snapshot: %w", err)
		}
	}
	applied, err := provider.Up(ctx)
	if err != nil {
		file := ""
		var failure *goose.PartialError
		if errors.As(err, &failure) {
			file = filepath.Base(failure.Failed.Source.Path)
			applied = failure.Applied
		}
		result.To = lastApplied(applied, result.To)
		d.log.ErrorContext(ctx, "migration failed", "migration", file, "snapshot", result.Snapshot)
		return result, fmt.Errorf("%w: %s (snapshot %s): %w", ErrMigrationFailed, file, result.Snapshot, err)
	}
	result.To = lastApplied(applied, result.To)
	if err := checkForeignKeys(ctx, d.reader); err != nil {
		return result, err
	}
	d.settleMigrationSnapshots(ctx, snapshotDir, binVersion, &result)
	return result, nil
}

// settleMigrationSnapshots runs once the schema is current: it dates the snapshots of this version's upgrade and drops
// the old ones.
func (d *DB) settleMigrationSnapshots(ctx context.Context, dir, binVersion string, result *MigrateResult) {
	if err := errors.Join(dateMigrationSnapshots(dir, binVersion, result), retainMigrationSnapshots(dir)); err != nil {
		d.log.WarnContext(ctx, "migration snapshot cleanup failed; will retry on next start", "error", err)
	}
}

func lastApplied(results []*goose.MigrationResult, previous int64) int64 {
	for _, applied := range results {
		previous = max(previous, applied.Source.Version)
	}
	return previous
}

func checkForeignKeys(ctx context.Context, q Querier) (err error) {
	rows, err := q.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	if rows.Next() {
		return errors.New("foreign_key_check found inconsistent rows")
	}
	return rows.Err()
}

var migrationSnapshotName = regexp.MustCompile(`^pre-.+-from-v[0-9]+(-[0-9]{8}T[0-9]{6}Z)?\.db$`)

// dateMigrationSnapshots adds the time to the names of the snapshots a finished upgrade to binVersion took. A retried
// upgrade finds its first snapshot under the plain name, while a second upgrade to the same version, after a rollback,
// must take one of its own (S0-MIG-2).
func dateMigrationSnapshots(dir, binVersion string, result *MigrateResult) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		from, ours := strings.CutPrefix(entry.Name(), "pre-"+binVersion+"-from-v")
		number, plain := strings.CutSuffix(from, ".db")
		if _, err := strconv.ParseUint(number, 10, 64); !ours || !plain || err != nil || !entry.Type().IsRegular() {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		path := filepath.Join(dir, entry.Name())
		dated := strings.TrimSuffix(path, ".db") + "-" + info.ModTime().UTC().Format("20060102T150405Z") + ".db"
		if err := os.Rename(path, dated); err != nil {
			return err
		}
		if result.Snapshot == path {
			result.Snapshot = dated
		}
	}
	return nil
}

func retainMigrationSnapshots(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var snapshots []fs.FileInfo
	for _, entry := range entries {
		if !entry.Type().IsRegular() || !migrationSnapshotName.MatchString(entry.Name()) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		snapshots = append(snapshots, info)
	}
	slices.SortFunc(snapshots, func(a, b fs.FileInfo) int {
		if byTime := b.ModTime().Compare(a.ModTime()); byTime != 0 {
			return byTime
		}
		return strings.Compare(b.Name(), a.Name())
	})
	for _, snapshot := range snapshots[min(len(snapshots), 3):] {
		if err := os.Remove(filepath.Join(dir, snapshot.Name())); err != nil {
			return err
		}
	}
	return nil
}
