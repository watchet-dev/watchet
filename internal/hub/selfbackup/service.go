// Package selfbackup creates, verifies and restores local SQLite archives.
package selfbackup

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/secrets"
	"github.com/watchet-dev/watchet/internal/hub/settings"
	"github.com/watchet-dev/watchet/internal/version"
)

const nameLayout = "20060102T150405Z"

var (
	ErrRunning  = errors.New("backup already running")
	ErrTooLarge = errors.New("the database is larger than a restore accepts")
)

// Info describes one archive without exposing its contents over HTTP.
type Info struct {
	Name    string `json:"name"`
	Size    int64  `json:"size"`
	Created int64  `json:"created"`
}

// RestoreHook runs inside the restore transaction.
type RestoreHook func(context.Context, *db.Tx, io.Writer) error

// Service manages archive operations in one data directory.
type Service struct {
	dir    string
	db     *db.DB
	keys   *secrets.Keyring
	clock  clock.Clock
	access *access.Service
	hooks  []RestoreHook
	frozen bool
}

// New constructs the service shared by scheduled, HTTP and CLI operations.
func New(dir string, d *db.DB, keys *secrets.Keyring, c clock.Clock, policies *access.Service) *Service {
	return &Service{dir: dir, db: d, keys: keys, clock: c, access: policies}
}

// Freeze closes restore hook registration.
func (s *Service) Freeze() { s.frozen = true }

// RestoreHooks returns the hooks in registration order.
func (s *Service) RestoreHooks() []RestoreHook { return slices.Clone(s.hooks) }

// OnRestore registers one transactional restore hook before startup.
func (s *Service) OnRestore(fn RestoreHook) error {
	if s.frozen || fn == nil {
		return errors.New("invalid restore hook registration")
	}
	s.hooks = append(s.hooks, fn)
	return nil
}

func (s *Service) directory() string { return filepath.Join(s.dir, "backups") }

// ValidName reports whether name is a plain watchet archive filename.
func ValidName(name string) bool {
	_, _, ok := archiveOrder(name)
	return ok
}

func archiveOrder(name string) (time.Time, int, bool) {
	body, ok := strings.CutPrefix(name, "watchet-")
	if !ok {
		return time.Time{}, 0, false
	}
	body, ok = strings.CutSuffix(body, ".tar.gz")
	if !ok {
		return time.Time{}, 0, false
	}
	date, suffix, hasSuffix := strings.Cut(body, "-")
	ts, err := time.Parse(nameLayout, date)
	if err != nil || ts.Format(nameLayout) != date {
		return time.Time{}, 0, false
	}
	number := 1
	if hasSuffix {
		number, err = strconv.Atoi(suffix)
		if err != nil || number < 2 || strconv.Itoa(number) != suffix {
			return time.Time{}, 0, false
		}
	}
	return ts, number, true
}

// List returns stored archives in reverse creation order.
func (s *Service) List() ([]Info, error) {
	return listArchives(s.directory())
}

func listArchives(dir string) ([]Info, error) {
	records, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return []Info{}, nil
	}
	if err != nil {
		return nil, err
	}
	items := make([]Info, 0, len(records))
	for _, record := range records {
		if !record.Type().IsRegular() || !ValidName(record.Name()) {
			continue
		}
		meta, err := record.Info()
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		items = append(items, Info{record.Name(), meta.Size(), meta.ModTime().UnixMilli()})
	}
	slices.SortFunc(items, func(a, b Info) int {
		x, i, _ := archiveOrder(a.Name)
		y, j, _ := archiveOrder(b.Name)
		if cmp := y.Compare(x); cmp != 0 {
			return cmp
		}
		return j - i
	})
	return items, nil
}

func (s *Service) nextName(now time.Time) (string, error) {
	entries, err := os.ReadDir(s.directory())
	if err != nil {
		return "", err
	}
	stamp := now.UTC().Truncate(time.Second)
	base := "watchet-" + stamp.Format(nameLayout)
	number := 0
	for _, entry := range entries {
		at, n, ok := archiveOrder(entry.Name())
		if ok && at.Equal(stamp) {
			number = max(number, n)
		}
	}
	if number == 0 {
		return base + ".tar.gz", nil
	}
	if number == math.MaxInt {
		return "", errors.New("backup filename suffix exhausted")
	}
	return base + "-" + strconv.Itoa(number+1) + ".tar.gz", nil
}

// stagingPrefix names the folder in which an archive is made.
const stagingPrefix = ".backup-"

// RemoveLeftovers removes what a backup that was killed left, so that its space returns with the next start. A backup
// that the CLI runs meanwhile is left alone.
func (s *Service) RemoveLeftovers() (err error) {
	dir := s.directory()
	if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	lock, err := backupLock(dir)
	if errors.Is(err, ErrRunning) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, lock.Close()) }()
	return db.RemoveLeftovers(dir, stagingPrefix+"*")
}

func backupLock(dir string) (*os.File, error) {
	f, err := os.OpenFile(filepath.Join(dir, ".backup.lock"), os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, ErrRunning
		}
		return nil, err
	}
	return f, nil
}

// Create snapshots the live database and publishes a local archive atomically.
func (s *Service) Create(ctx context.Context, trigger string) (Info, error) {
	return s.create(ctx, trigger, nil)
}

// CreateExport creates and exports a CLI backup under the same backup lock.
func (s *Service) CreateExport(ctx context.Context, stage func(*os.File) (publish func() error, cleanup func() error, err error)) (Info, error) {
	return s.create(ctx, "cli", stage)
}

func (s *Service) create(ctx context.Context, trigger string, stage func(*os.File) (publish func() error, cleanup func() error, err error)) (info Info, err error) {
	switch trigger {
	case "api", "schedule", "cli":
	default:
		return info, errors.New("invalid backup trigger")
	}
	if err := s.db.CheckBackupSpace(); err != nil {
		return info, err
	}
	dir := s.directory()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return info, err
	}
	lock, err := backupLock(dir)
	if err != nil {
		return info, err
	}
	defer func() { err = errors.Join(err, lock.Close()) }()
	if err := db.RemoveLeftovers(dir, stagingPrefix+"*"); err != nil {
		slog.WarnContext(ctx, "cannot remove the leftovers of an earlier backup", "error", err)
	}
	if err := s.db.CheckBackupSpace(); err != nil {
		return info, err
	}
	now := s.clock.Now()
	name, err := s.nextName(now)
	if err != nil {
		return info, err
	}
	staging, err := os.MkdirTemp(dir, stagingPrefix)
	if err != nil {
		return info, err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(staging)) }()
	snapshot := filepath.Join(staging, "watchet.db")
	if err := s.db.Snapshot(ctx, snapshot); err != nil {
		return info, err
	}
	stat, err := os.Stat(snapshot)
	if err != nil {
		return info, err
	}
	if stat.Size() > databaseLimit {
		return info, fmt.Errorf("%w: %d bytes, limit %d", ErrTooLarge, stat.Size(), databaseLimit)
	}
	manifest, err := s.manifest(ctx, snapshot, now)
	if err != nil {
		return info, err
	}
	temp := filepath.Join(staging, "archive")
	size, err := buildArchive(ctx, temp, snapshot, manifest)
	if err != nil {
		return info, err
	}
	if err := os.Chtimes(temp, now, now); err != nil {
		return info, err
	}
	info = Info{name, size, manifest.CreatedMS}
	var publish func() error
	if stage != nil {
		source, openErr := os.Open(temp)
		if openErr != nil {
			return info, openErr
		}
		var cleanup func() error
		publish, cleanup, err = stage(source)
		if cleanup != nil {
			defer func() { err = errors.Join(err, cleanup()) }()
		}
		if err := errors.Join(err, source.Close()); err != nil {
			return info, err
		}
	}
	if err := s.auditAndPublish(ctx, trigger, info, temp); err != nil {
		return info, err
	}
	if publish != nil {
		return info, publish()
	}
	return info, err
}

func buildArchive(ctx context.Context, path, snapshot string, manifest Manifest) (int64, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return 0, err
	}
	if err := writeArchive(ctx, file, snapshot, manifest); err != nil {
		return 0, errors.Join(err, file.Close())
	}
	info, err := file.Stat()
	if err != nil {
		return 0, errors.Join(err, file.Close())
	}
	return info.Size(), errors.Join(file.Sync(), file.Close())
}

func (s *Service) auditAndPublish(ctx context.Context, trigger string, info Info, temp string) error {
	var publishErr error
	err := s.db.Write(ctx, func(tx *db.Tx) error {
		actor := trigger
		switch trigger {
		case "api":
			actor = ""
			if err := s.access.Require(ctx, tx, "selfbackup.create", ""); err != nil {
				return err
			}
		case "schedule":
			actor = "system"
		}
		values, err := settings.Get(ctx, tx)
		if err != nil {
			return err
		}
		if err := access.Audit(ctx, tx, access.Entry{
			Actor: actor, Action: "selfbackup.create", TargetType: "selfbackup", TargetID: info.Name,
			Meta: struct {
				Name    string `json:"name"`
				Size    int64  `json:"size"`
				Trigger string `json:"trigger"`
			}{info.Name, info.Size, trigger},
		}); err != nil {
			return err
		}
		tx.AfterCommit(func() {
			dir := s.directory()
			if err := os.Rename(temp, filepath.Join(dir, info.Name)); err != nil {
				publishErr = err
				return
			}
			publishErr = errors.Join(retain(dir, values.SelfBackupKeep), syncDirectory(dir))
		})
		return nil
	})
	return errors.Join(err, publishErr)
}

// retain keeps the newest archive of each of the newest keep days that have one, and the newest keep archives: many
// archives of one day never push out the days before it (S0-BAK-2).
func retain(dir string, keep int) error {
	items, err := listArchives(dir)
	if err != nil || len(items) <= keep {
		return err
	}
	days := map[string]bool{}
	for i, old := range items {
		at, _, _ := archiveOrder(old.Name)
		day := at.Format(time.DateOnly)
		newest := !days[day] && len(days) < keep
		if newest {
			days[day] = true
		}
		if newest || i < keep {
			continue
		}
		if removeErr := os.Remove(filepath.Join(dir, old.Name)); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			err = errors.Join(err, removeErr)
		}
	}
	return err
}

func syncDirectory(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(f.Sync(), f.Close())
}

func (s *Service) manifest(ctx context.Context, path string, now time.Time) (m Manifest, err error) {
	m = Manifest{Format: 1, Version: version.Version, Commit: version.Commit, CreatedMS: now.UnixMilli(), KeyID: s.keys.ActiveID(), KeyIDs: []string{}}
	err = db.Inspect(ctx, path, func(ctx context.Context, q db.Querier) error {
		if err := db.QuickCheck(ctx, q); err != nil {
			return err
		}
		var err error
		m.LastMigration, err = db.MigrationVersion(ctx, q)
		if err != nil {
			return err
		}
		m.SQLiteVersion, err = db.SQLiteVersion(ctx, q)
		if err != nil {
			return err
		}
		rows, err := s.keys.UsedKeys(ctx, q)
		if err != nil {
			return err
		}
		for _, row := range rows {
			m.KeyIDs = append(m.KeyIDs, row.KID)
		}
		slices.Sort(m.KeyIDs)
		m.KeyIDs = slices.Compact(m.KeyIDs)
		return nil
	})
	if err != nil {
		return m, err
	}
	file, err := os.Open(path)
	if err != nil {
		return m, err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	sum := sha256.New()
	size, err := copyContext(ctx, sum, file)
	m.DBSize = size
	m.DBSHA256 = fmt.Sprintf("%x", sum.Sum(nil))
	return m, err
}

// Open opens a regular local archive with a validated name.
func (s *Service) Open(name string) (*os.File, error) {
	if !ValidName(name) {
		return nil, errors.New("invalid backup name")
	}
	file, err := os.OpenFile(filepath.Join(s.directory(), name), os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil, errors.Join(errors.New("backup is not a regular file"), err, file.Close())
	}
	return file, nil
}
