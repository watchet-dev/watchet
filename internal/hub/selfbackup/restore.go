package selfbackup

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/auth"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/secrets"
	"github.com/watchet-dev/watchet/internal/hub/settings"
	"github.com/watchet-dev/watchet/internal/hub/settings/counters"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

// Restore restores an archive with the built-in recovery transition.
func Restore(ctx context.Context, dataDir, archive string, keys *secrets.Keyring, hooks []RestoreHook, out io.Writer) error {
	service := New(dataDir, nil, keys, clock.Real(), nil)
	service.hooks = slices.Clone(hooks)
	service.Freeze()
	return service.Restore(ctx, archive, out)
}

// Restore restores an archive with this service's registered recovery hooks.
func (s *Service) Restore(ctx context.Context, archive string, out io.Writer) (err error) {
	lock, err := db.LockDataDir(s.dir)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, lock.Close()) }()
	maintenance, err := db.LockMaintenance(s.dir, true)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, maintenance.Close()) }()
	if err := db.RemoveLeftovers(s.dir, ".restore-*"); err != nil {
		slog.WarnContext(ctx, "cannot remove the leftovers of an earlier restore", "error", err)
	}
	staging, err := os.MkdirTemp(s.dir, ".restore-")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(staging)) }()
	restored := filepath.Join(staging, "watchet.db")
	manifest, err := stageRestore(ctx, archive, restored)
	if err != nil {
		return err
	}
	if err := s.verifyRestore(ctx, restored, manifest); err != nil {
		return err
	}
	name := filepath.Base(archive)
	if !ValidName(name) {
		name = "watchet-" + time.UnixMilli(manifest.CreatedMS).UTC().Format(nameLayout) + ".tar.gz"
	}
	current := filepath.Join(s.dir, "watchet.db")
	latest, err := readCounters(ctx, current)
	damaged := db.Damaged(err)
	if err != nil && !damaged && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var report bytes.Buffer
	if err := s.transition(ctx, restored, name, manifest, latest, &report); err != nil {
		return err
	}
	if !damaged {
		err := s.keepPrevious(ctx, current)
		if damaged = db.Damaged(err); err != nil && !damaged {
			return err
		}
	}
	if damaged {
		if err := s.setDamagedAside(current, &report); err != nil {
			return err
		}
	}
	if err := s.setWALAside(current, &report); err != nil {
		return err
	}
	if err := os.Rename(restored, current); err != nil {
		return err
	}
	if err := syncDirectory(s.dir); err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "Restored %s\n%sAgent tokens and DSN keys rotated after this backup are valid again.\n", name, &report)
	return err
}

func stageRestore(ctx context.Context, archive, destination string) (manifest Manifest, err error) {
	from, err := os.OpenFile(archive, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return manifest, err
	}
	defer func() { err = errors.Join(err, from.Close()) }()
	sourceInfo, err := from.Stat()
	if err != nil {
		return manifest, err
	}
	if !sourceInfo.Mode().IsRegular() {
		return manifest, errors.New("backup source is not a regular file")
	}
	file, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return manifest, err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	manifest, err = extract(ctx, from, file)
	if err != nil {
		return manifest, err
	}
	return manifest, file.Sync()
}

func (s *Service) verifyRestore(ctx context.Context, path string, m Manifest) error {
	return db.Inspect(ctx, path, func(ctx context.Context, q db.Querier) error {
		if err := db.QuickCheck(ctx, q); err != nil {
			return err
		}
		version, err := db.MigrationVersion(ctx, q)
		if err != nil {
			return err
		}
		if version != m.LastMigration {
			return errors.New("backup schema version does not match manifest")
		}
		if version < 4 {
			return errors.New("backup schema predates the required restore audit table")
		}
		used, err := s.keys.UsedKeys(ctx, q)
		if err != nil {
			return err
		}
		ids := slices.Clone(m.KeyIDs)
		for _, row := range used {
			ids = append(ids, row.KID)
		}
		available := s.keys.KIDs()
		var missing []string
		for _, id := range ids {
			if !slices.Contains(available, id) && !slices.Contains(missing, id) {
				if !isKeyID(id) {
					return errors.New("invalid key id in backup")
				}
				missing = append(missing, id)
			}
		}
		if len(missing) > 0 {
			slices.Sort(missing)
			return fmt.Errorf("missing backup key ids: %s", strings.Join(missing, ", "))
		}
		values, err := settings.Get(ctx, q)
		if err != nil {
			return err
		}
		return s.keys.Verify(values.KeyCheck)
	})
}

func isKeyID(id string) bool {
	if len(id) != 16 {
		return false
	}
	for _, c := range id {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func (s *Service) transition(ctx context.Context, path, name string, m Manifest, latest map[string]int64, report io.Writer) (err error) {
	temp, err := db.Open(ctx, db.Options{Path: path, Clock: s.clock})
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, temp.Close(context.WithoutCancel(ctx))) }()
	return temp.Write(ctx, func(tx *db.Tx) error { return s.restoreRows(ctx, tx, name, m, latest, report) })
}

func (s *Service) restoreRows(ctx context.Context, tx *db.Tx, name string, m Manifest, latest map[string]int64, report io.Writer) error {
	if err := auth.ClearSessions(ctx, tx); err != nil {
		return err
	}
	if err := workspaces.RevokeOpenInvites(ctx, tx); err != nil {
		return err
	}
	if err := workspaces.HoldPurges(ctx, tx, report); err != nil {
		return err
	}
	for _, hook := range s.hooks {
		if err := hook(tx.Context(), tx, report); err != nil { //nolint:contextcheck // Tx.Context derives from ctx and marks nested writes.
			return err
		}
	}
	if err := counters.AdvanceAfterRestore(ctx, tx, latest); err != nil {
		return err
	}
	return access.Audit(ctx, tx, access.Entry{
		Actor: "cli", Action: "hub.restored", TargetType: "selfbackup", TargetID: name, Meta: struct {
			Name    string `json:"name"`
			Created int64  `json:"backup_created"`
			Version string `json:"backup_version"`
		}{name, m.CreatedMS, m.Version},
	})
}

func (s *Service) keepPrevious(ctx context.Context, current string) (err error) {
	if _, err := os.Stat(current); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	old, err := db.Open(ctx, db.Options{Path: current, Clock: s.clock})
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, old.Close(context.WithoutCancel(ctx))) }()
	snapshot, err := s.previousPath()
	if err != nil {
		return err
	}
	if err := old.Snapshot(ctx, snapshot); err != nil {
		return err
	}
	file, err := os.Open(snapshot)
	if err != nil {
		return err
	}
	return errors.Join(file.Sync(), file.Close(), syncDirectory(s.dir))
}

// previousPath returns a free name for a replaced database. A name with a WAL is taken too: SQLite would replay that
// WAL over a database of the same name.
func (s *Service) previousPath() (string, error) {
	base := filepath.Join(s.dir, "pre-restore-"+s.clock.Now().UTC().Format(nameLayout))
	for n := 1; ; n++ {
		path := base + ".db"
		if n > 1 {
			path = fmt.Sprintf("%s-%d.db", base, n)
		}
		_, dbErr := os.Lstat(path)
		_, walErr := os.Lstat(path + "-wal")
		if errors.Is(dbErr, os.ErrNotExist) && errors.Is(walErr, os.ErrNotExist) {
			return path, nil
		}
		for _, err := range []error{dbErr, walErr} {
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return "", err
			}
		}
	}
}

// setDamagedAside moves a database that cannot be read out of the way, with its WAL under the name SQLite pairs with
// it: something may still be recovered from both. The WAL goes first, so that a restore cut in between never leaves it
// beside a new database.
func (s *Service) setDamagedAside(current string, report io.Writer) error {
	kept, err := s.previousPath()
	if err != nil {
		return err
	}
	for _, suffix := range []string{"-wal", "-shm", ""} {
		if err := os.Rename(current+suffix, kept+suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if err := syncDirectory(s.dir); err != nil {
		return err
	}
	_, err = fmt.Fprintf(report, "The replaced watchet.db is damaged and was kept as it is: %s.\n", filepath.Base(kept))
	return err
}

// setWALAside clears the place of the restored database of the files SQLite would apply to it. keepPrevious leaves a
// WAL with content only when its database was moved away by hand; it is kept, because that database may need it.
func (s *Service) setWALAside(current string, report io.Writer) error {
	if err := os.Remove(current + "-shm"); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	wal := current + "-wal"
	info, err := os.Lstat(wal)
	if errors.Is(err, os.ErrNotExist) {
		return syncDirectory(s.dir)
	}
	if err != nil {
		return err
	}
	if info.Size() == 0 {
		return errors.Join(os.Remove(wal), syncDirectory(s.dir))
	}
	kept, err := s.previousPath()
	if err != nil {
		return err
	}
	if err := os.Rename(wal, kept+"-wal"); err != nil {
		return err
	}
	if err := syncDirectory(s.dir); err != nil {
		return err
	}
	_, err = fmt.Fprintf(report, "Found watchet.db-wal without its database and kept it as %s.\n", filepath.Base(kept)+"-wal")
	return err
}

func readCounters(ctx context.Context, path string) (map[string]int64, error) {
	if _, err := os.Stat(path); err != nil {
		return nil, err
	}
	var values map[string]int64
	err := db.Inspect(ctx, path, func(ctx context.Context, q db.Querier) error {
		exists, err := db.HasTable(ctx, q, "counters")
		if err != nil || !exists {
			return err
		}
		values, err = counters.Values(ctx, q)
		return err
	})
	return values, err
}
