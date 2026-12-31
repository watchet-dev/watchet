package backups

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"math"
	"net/http"
	"sync"
	"syscall"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/gateway"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/jobs"
	"github.com/watchet-dev/watchet/internal/hub/selfbackup"
)

const (
	maintenanceCommand = "backup.maintain"
	windowLifetime     = 6 * time.Hour
	windowGrace        = 10 * time.Minute
	minimumBrakeBytes  = 100 << 20
	// minimumCleanupReserve is what a maintenance window may take over the workspace's storage limit (S5-BUD-7), at
	// least: one pack of the largest size.
	minimumCleanupReserve = maxObjectBytes
	// brakeRecent and brakeHistory are how far back the brake looks (S5-POL-5): a window a week before, and four weeks.
	brakeRecent  = 8 * 24 * time.Hour
	brakeHistory = 28 * 24 * time.Hour
)

type PolicyConfig struct {
	MinKeepDays int
	MinFreeGB   int64
	// Space samples free and total bytes, Inodes free and total inodes (total 0: the file system has no limit).
	// Tests may supply a deterministic filesystem.
	Space, Inodes func(string) (free, total int64, err error)
}

type storagePolicy struct {
	storage           *Storage
	config            PolicyConfig
	alerts            alerting.Opener
	mu                sync.Mutex
	flushMu           sync.Mutex
	repos             map[string]*repositoryState
	reserved          int64
	maintenanceResult func(context.Context, *db.Tx, gateway.Peer, gateway.CommandResult) error
}

type repositoryState struct {
	files                 repositoryLock
	repo                  policyRepo
	window                maintenanceWindow
	used, trash, reserved int64
	revision              uint64
	dirty                 bool
	refusal               storageRefusal
	missingMS             int64 // when the initialized repository was not on its SFTP server, 0 once it is there
	// landing holds bucket uploads stored but not yet counted; a rescan leaves them out (S14-STO-2).
	landing map[string]bool
}

type repositoryLock chan struct{}

func (l repositoryLock) Lock() { l <- struct{}{} }

func (l repositoryLock) LockContext(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case l <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (l repositoryLock) Unlock() { <-l }

type storageRefusal struct {
	at   int64
	code string
	// op is the request that a workspace's SFTP server failed.
	op string
}

type policyRepo struct {
	id, workspace, server, name, slug string
	purged                            bool
	place                             repoPlace
}

// repoPlace is where a repository's files are (S14-MIG-1).
type repoPlace struct {
	storage  string // disk or bucket, which also stands for an SFTP server (S19-MIG-1)
	target   string // the target id of the workspace's own storage; empty for the hub target
	location string
	// sftp is set for a repository on a workspace's SFTP server.
	sftp bool
	// moving is set while a disk repository moves to the hub bucket (S14-MOV-2).
	moving                 bool
	moveStartedMS, movedMS *int64
}

// ownBucket reports a repository in a workspace's own storage, a bucket or an SFTP server: outside the budget
// (S14-TGT-6, S19-STO-7).
func (p repoPlace) ownBucket() bool { return p.target != "" }

// onDisk reports a repository whose files are only on the hub disk.
func (p repoPlace) onDisk() bool { return p.storage != "bucket" && !p.moving }

type maintenanceWindow struct {
	command                  string
	openMS                   int64
	closeMS                  *int64
	startBytes, deletedBytes int64
	savedBytes               int64 // the deleted bytes that the database has
	allowed, held            bool
	// low is the smallest start of the recent windows, high the largest one of the last weeks, this window included.
	low, high int64
}

func (w maintenanceWindow) open(now int64) bool {
	return w.command != "" && now < w.openMS+windowLifetime.Milliseconds() && (w.closeMS == nil || now < *w.closeMS)
}

// overBrake reports that deleting size more bytes from a repository that holds used would go past the brake
// (S5-POL-5).
func (w maintenanceWindow) overBrake(used, size int64) bool {
	left := used - size
	return w.deletedBytes+size > max(w.low/2, minimumBrakeBytes) || left < w.high/2 && w.high-left > minimumBrakeBytes
}

func (w maintenanceWindow) closing(now int64) bool {
	return w.closeMS != nil && now < *w.closeMS
}

// RegisterPolicy installs backup admission, maintenance windows, alerts and counters.
func (s *Storage) RegisterPolicy(cfg PolicyConfig, engine *alerting.Engine, runner *jobs.Runner, restore *selfbackup.Service, opener alerting.Opener) error {
	if cfg.Space == nil {
		cfg.Space = filesystemSpace
	}
	if cfg.Inodes == nil {
		cfg.Inodes = filesystemInodes
	}
	if opener == nil {
		opener = engine
	}
	p := &storagePolicy{storage: s, config: cfg, alerts: opener, repos: make(map[string]*repositoryState)}
	s.policy = p
	if err := registerBackupAlerts(engine, s.db); err != nil {
		return err
	}
	if err := s.gateway.OnSent(maintenanceCommand, p.onSent); err != nil {
		return err
	}
	if err := s.gateway.OnResult(maintenanceCommand, p.onResult); err != nil {
		return err
	}
	if err := restore.OnRestore(p.restoreChanges); err != nil {
		return err
	}
	if err := restore.OnRestore(p.restoreWindows); err != nil {
		return err
	}
	for _, job := range []jobs.Job{
		{Name: "backups_flush", Schedule: jobs.Every(time.Minute), Timeout: 30 * time.Second, Run: p.flush},
		{Name: "backups_storage", Schedule: jobs.Every(time.Minute), Timeout: 30 * time.Second, Run: p.checkFreeSpace},
	} {
		if err := runner.Register(job); err != nil {
			return err
		}
	}
	return nil
}

func (p *storagePolicy) track(repo policyRepo) *repositoryState {
	p.mu.Lock()
	defer p.mu.Unlock()
	st := p.repos[repo.id]
	if st == nil {
		st = &repositoryState{repo: repo, files: make(repositoryLock, 1), landing: map[string]bool{}}
		p.repos[repo.id] = st
	}
	st.repo.place = repo.place
	return st
}

func (p *storagePolicy) markLanding(st *repositoryState, path string, on bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if on {
		st.landing[path] = true
	} else {
		delete(st.landing, path)
	}
}

func (p *storagePolicy) start(ctx context.Context) error {
	return p.scan(ctx, true)
}

// RescanStorage reconciles measured bytes with files on disk while preserving reservations.
func (s *Storage) RescanStorage(ctx context.Context) error {
	return s.policy.scan(ctx, false)
}

func (p *storagePolicy) scan(ctx context.Context, startup bool) error {
	if startup {
		if err := p.storage.db.Write(ctx, func(tx *db.Tx) error { return p.takeOverWindows(ctx, tx) }); err != nil {
			return err
		}
	}
	repos, err := p.knownRepos(ctx)
	if err != nil {
		return err
	}
	for _, record := range repos {
		if err := ctx.Err(); err != nil {
			return err
		}
		st := p.track(record.repo)
		if err := p.scanRepository(ctx, st, record, startup); err != nil {
			return err
		}
	}
	return nil
}

// takeOverWindows closes the windows that the last run of the hub left open, except those whose command still runs: they
// go on with their brake (S5-POL-6).
func (p *storagePolicy) takeOverWindows(ctx context.Context, tx *db.Tx) error {
	now := tx.Now().UnixMilli()
	records, err := policyRecords(ctx, tx, "WHERE r.window_open_ms IS NOT NULL AND (r.window_close_ms IS NULL OR r.window_close_ms>?)", now)
	if err != nil {
		return err
	}
	for _, record := range records {
		running, err := commandRunning(ctx, tx, p.storage.gateway, record.repo, record.window.command)
		if err != nil {
			return err
		}
		if !running {
			if err := closeWindow(ctx, tx, record.repo.id, record.window.command, now); err != nil {
				return err
			}
			continue
		}
		if err := readWindowLimits(ctx, tx, record.repo.id, &record.window); err != nil {
			return err
		}
		st := p.track(record.repo)
		tx.AfterCommit(func() {
			p.mu.Lock()
			defer p.mu.Unlock()
			st.window, st.window.savedBytes = record.window, record.window.deletedBytes
		})
	}
	return nil
}

// commandRunning tells whether a command to the server of a repository has not ended yet.
func commandRunning(ctx context.Context, tx *db.Tx, gate *gateway.Gateway, repo policyRepo, id string) (bool, error) {
	command, err := gate.GetCommand(ctx, tx, repo.workspace, repo.server, id)
	if errors.Is(err, db.ErrNotFound) {
		return false, nil
	}
	return command.State == "pending" || command.State == "sent" || command.State == "acked", err
}

// knownRepos reads every repository and forgets the counters of those that are gone: the hub command line purges
// them in another process (S5-BUD-5). What is tracked is read first, so one created meanwhile stays.
func (p *storagePolicy) knownRepos(ctx context.Context) ([]policyRecord, error) {
	p.mu.Lock()
	gone := maps.Clone(p.repos)
	p.mu.Unlock()
	repos, err := allPolicyRepos(ctx, p.storage.db.Reader())
	if err != nil {
		return nil, err
	}
	for _, record := range repos {
		delete(gone, record.repo.id)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for id, st := range gone {
		if p.repos[id] == st && st.reserved == 0 {
			delete(p.repos, id)
		}
	}
	return repos, nil
}

func (p *storagePolicy) scanRepository(ctx context.Context, st *repositoryState, record policyRecord, startup bool) error {
	st.files.Lock()
	defer st.files.Unlock()
	if startup && !record.repo.place.onDisk() {
		// A bucket is not listed at start, so a slow bucket cannot hold the hub up: its counters come from the
		// database until the hourly reconcile (S5-HK-2) measures it.
		p.mu.Lock()
		defer p.mu.Unlock()
		st.repo, st.used, st.trash = record.repo, record.used, record.trash
		return nil
	}
	err := p.measureRepository(ctx, st, record)
	if err == nil || !startup || ctx.Err() != nil {
		return err
	}
	// One unreadable repository must not keep the hub from starting: its counters come from the database until the
	// hourly reconcile measures it or reports the failure.
	slog.WarnContext(ctx, "backup repository was not measured at start", "repo_id", record.repo.id, "error", err)
	p.mu.Lock()
	defer p.mu.Unlock()
	st.repo, st.used, st.trash = record.repo, record.used, record.trash
	return nil
}

// measureRepository rescans a repository's counters; the caller holds its lock.
func (p *storagePolicy) measureRepository(ctx context.Context, st *repositoryState, record policyRecord) error {
	objects, err := p.storage.objects(ctx, record.repo)
	if err != nil {
		return err
	}
	p.mu.Lock()
	landing := maps.Clone(st.landing)
	p.mu.Unlock()
	used, trash, err := objects.measure(ctx, landing)
	if err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	st.repo = record.repo
	st.used, st.trash = used, trash
	st.change()
	return nil
}

func (st *repositoryState) change() {
	st.revision++
	st.dirty = true
}

type counterUpdate struct {
	repoID, command      string
	used, trash, deleted int64
	revision             uint64
}

func (p *storagePolicy) flush(ctx context.Context) error {
	p.flushMu.Lock()
	defer p.flushMu.Unlock()
	p.mu.Lock()
	var edits []counterUpdate
	for id, st := range p.repos {
		if st.dirty {
			edits = append(edits, counterUpdate{id, st.window.command, st.used, st.trash, st.window.deletedBytes, st.revision})
		}
	}
	p.mu.Unlock()
	if len(edits) == 0 {
		return nil
	}
	if err := p.storage.db.WriteLow(ctx, func(tx *db.Tx) error {
		for _, edit := range edits {
			if err := writeCounters(ctx, tx, edit); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, edit := range edits {
		st := p.repos[edit.repoID]
		if st == nil {
			continue
		}
		if st.window.command == edit.command {
			st.window.savedBytes = edit.deleted
		}
		if st.revision == edit.revision {
			st.dirty = false
		}
	}
	return nil
}

// cleanupKinds are what restic writes to clean a repository: its locks, new indexes and repacked data.
var cleanupKinds = map[string]bool{"locks": true, "index": true, "data": true}

type reservation struct {
	policy   *storagePolicy
	state    *repositoryState
	bytes    int64
	complete bool
}

func (p *storagePolicy) reserve(ctx context.Context, st *repositoryState, workspace, kind string, bytes int64) (*reservation, error) {
	limit, err := backupBudget(ctx, p.storage.db.Reader(), workspace)
	if err != nil {
		return nil, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if cleanupKinds[kind] && st.window.open(p.storage.clock.Now().UnixMilli()) {
		limit += max(minimumCleanupReserve, limit/10)
	}
	disk, err := p.diskRoom()
	if err != nil {
		return nil, err
	}
	if !st.repo.place.ownBucket() && bytes+p.workspaceBytes(workspace) > limit {
		st.refusal = storageRefusal{at: p.storage.clock.Now().UnixMilli(), code: "storage_quota"}
		return nil, &httpx.Error{Status: http.StatusInsufficientStorage, Code: "storage_quota", Message: "workspace backup storage limit reached"}
	}
	if disk.lowInodes() || disk.lowSpace() || p.reserved > disk.free-disk.reserve || bytes > disk.free-disk.reserve-p.reserved {
		st.refusal = storageRefusal{at: p.storage.clock.Now().UnixMilli(), code: "storage_reserve"}
		return nil, &httpx.Error{Status: http.StatusInsufficientStorage, Code: "storage_reserve", Message: "hub backup storage reserve reached"}
	}
	st.reserved += bytes
	p.reserved += bytes
	return &reservation{policy: p, state: st, bytes: bytes}, nil
}

// workspaceBytes is what a workspace holds against its backup storage quota; the caller holds p.mu.
func (p *storagePolicy) workspaceBytes(workspace string) int64 {
	var usage int64
	for _, repo := range p.repos {
		if repo.repo.workspace == workspace && !repo.repo.purged && !repo.repo.place.ownBucket() {
			usage += repo.used + repo.trash + repo.reserved
		}
	}
	return usage
}

func (r *reservation) finish(landed bool) {
	if r == nil || r.complete {
		return
	}
	p := r.policy
	p.mu.Lock()
	defer p.mu.Unlock()
	r.complete = true
	r.state.reserved -= r.bytes
	p.reserved -= r.bytes
	if landed {
		r.state.used += r.bytes
		r.state.change()
	}
}

// diskRoom is the data file system's free space and inodes and what of them the hub keeps free (S5-BUD-2).
type diskRoom struct {
	free, total, reserve               int64
	freeInodes, inodes, reservedInodes int64
}

func (r diskRoom) lowSpace() bool  { return r.free < r.reserve }
func (r diskRoom) lowInodes() bool { return r.inodes > 0 && r.freeInodes < r.reservedInodes }

func (p *storagePolicy) diskRoom() (diskRoom, error) {
	var r diskRoom
	var err error
	if r.free, r.total, err = p.config.Space(p.storage.base); err != nil {
		return r, err
	}
	r.reserve = max(p.config.MinFreeGB<<30, r.total/10)
	r.freeInodes, r.inodes, err = p.config.Inodes(p.storage.base)
	r.reservedInodes = r.inodes / 10
	return r, err
}

// filesystemInodes reports zeros for a file system without a fixed number of inodes, such as btrfs.
func filesystemInodes(dir string) (int64, int64, error) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(dir, &stat); err != nil {
		return 0, 0, err
	}
	free, total := stat.Ffree, stat.Files
	if free > math.MaxInt64 || total > math.MaxInt64 {
		return 0, 0, nil
	}
	return int64(free), int64(total), nil
}

func filesystemSpace(dir string) (int64, int64, error) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(dir, &stat); err != nil {
		return 0, 0, err
	}
	block := int64(stat.Bsize) // int64 on Linux, uint32 on Darwin
	freeBlocks, totalBlocks := stat.Bavail, stat.Blocks
	if freeBlocks > math.MaxInt64 || totalBlocks > math.MaxInt64 {
		return 0, 0, errors.New("invalid filesystem capacity")
	}
	free, total := int64(freeBlocks), int64(totalBlocks)
	if block <= 0 || free > math.MaxInt64/block || total > math.MaxInt64/block {
		return 0, 0, errors.New("invalid filesystem capacity")
	}
	return free * block, total * block, nil
}

func (p *storagePolicy) checkFreeSpace(ctx context.Context) error {
	disk, err := p.diskRoom()
	if err != nil {
		return err
	}
	reason := fmt.Sprintf("Backup storage has %d bytes free; reserve is %d bytes", disk.free, disk.reserve)
	if disk.lowInodes() && !disk.lowSpace() {
		reason = fmt.Sprintf("Backup storage has %d inodes free; reserve is %d inodes", disk.freeInodes, disk.reservedInodes)
	}
	e := alerting.Event{
		SourceType: "hub", SourceID: "hub", SourceName: "Backup storage", Kind: "backup_storage_low",
		Severity: alerting.Critical, URL: "/admin/settings", Reason: reason,
	}
	return p.storage.db.Write(ctx, func(tx *db.Tx) error {
		e.At = tx.Now()
		if disk.lowSpace() || disk.lowInodes() {
			return p.alerts.Open(ctx, tx, e)
		}
		return p.alerts.Resolve(ctx, tx, e)
	})
}

func (p *storagePolicy) onSent(ctx context.Context, tx *db.Tx, peer gateway.Peer, command string) error {
	record, err := policyRepoForServer(ctx, tx, peer.WorkspaceID, peer.ServerID)
	if errors.Is(err, db.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	now := tx.Now().UnixMilli()
	if record.window.command == command {
		return nil
	}
	if record.window.open(now) || record.window.closing(now) {
		return errBackupRunning
	}
	st := p.track(record.repo)
	p.mu.Lock()
	used := st.used
	p.mu.Unlock()
	window, opened, err := openWindow(ctx, tx, record.repo.id, command, used)
	if err != nil || !opened {
		return err
	}
	tx.AfterCommit(func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		st.window = window
		st.change()
	})
	return nil
}

var errBackupRunning = &httpx.Error{Status: http.StatusConflict, Code: "backup_running", Message: "backup maintenance is active"}

func (p *storagePolicy) onResult(ctx context.Context, tx *db.Tx, peer gateway.Peer, result gateway.CommandResult) error {
	if err := p.closeResultWindow(ctx, tx, peer, result); err != nil {
		return err
	}
	if p.maintenanceResult != nil {
		return p.maintenanceResult(ctx, tx, peer, result)
	}
	return nil
}

func (p *storagePolicy) closeResultWindow(ctx context.Context, tx *db.Tx, peer gateway.Peer, result gateway.CommandResult) error {
	record, err := policyRepoForServer(ctx, tx, peer.WorkspaceID, peer.ServerID)
	if errors.Is(err, db.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if record.window.command != result.ID {
		return nil
	}
	closeMS := min(tx.Now().Add(windowGrace).UnixMilli(), record.window.openMS+windowLifetime.Milliseconds())
	if record.window.closeMS != nil {
		closeMS = min(closeMS, *record.window.closeMS)
	}
	if err := closeWindow(ctx, tx, record.repo.id, result.ID, closeMS); err != nil {
		return err
	}
	st := p.track(record.repo)
	tx.AfterCommit(func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		if st.window.command == result.ID {
			st.window.closeMS = &closeMS
		}
	})
	return nil
}

func (p *storagePolicy) restoreWindows(ctx context.Context, tx *db.Tx, report io.Writer) error {
	exists, err := db.HasTable(ctx, tx, "backup_repos")
	if err != nil || !exists {
		return err
	}
	count, err := closeEveryWindow(ctx, tx)
	if err != nil {
		return err
	}
	now := tx.Now().UnixMilli()
	tx.AfterCommit(func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		for _, st := range p.repos {
			if st.window.command != "" && (st.window.closeMS == nil || *st.window.closeMS > now) {
				st.window.closeMS = &now
			}
		}
	})
	noun := "windows"
	if count == 1 {
		noun = "window"
	}
	_, err = fmt.Fprintf(report, "%d backup maintenance %s closed\n", count, noun)
	return err
}
