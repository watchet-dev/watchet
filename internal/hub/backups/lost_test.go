package backups_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/backups"
	"github.com/watchet-dev/watchet/internal/hub/jobs"
)

// storedSnapshot records a snapshot as if a run had reported it age ago.
func storedSnapshot(t *testing.T, h *apptest.Hub, repo, id string, age time.Duration) {
	t.Helper()
	received := h.Clock().Now().Add(-age).UnixMilli()
	h.Exec(t, `INSERT INTO backup_snapshots(repo_id,snapshot_id,short_id,source_name,file_name,time_ms,received_ms,size_bytes,present)
VALUES (?,?,?,'db','db.sqlite',?,?,8,1)`, repo, id, id[:8], received, received)
}

func presentSnapshots(t *testing.T, h *apptest.Hub) int64 {
	t.Helper()
	return h.Read(t, `SELECT count(*) AS n FROM backup_snapshots WHERE present=1 AND absent_ms IS NULL`)[0]["n"].(int64)
}

// uploadedSnapshot puts a snapshot's file on the hub's disk, as the upload of a run does.
func uploadedSnapshot(t *testing.T, f storageFixture, content string) {
	t.Helper()
	file := filepath.Join(f.root, "restic", f.server, "snapshots", nameOf(content))
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// reconcileRepositories runs the hourly job and returns its error.
func reconcileRepositories(t *testing.T, h *apptest.Hub) error {
	t.Helper()
	var err error
	waitPolicy(t, func() bool {
		err = h.RunJob("backups_reconcile")
		return err == nil || !strings.Contains(err.Error(), jobs.ErrRunning.Error())
	})
	return err
}

// missingIncidents counts the open incidents about a repository that is not in its storage.
func missingIncidents(t *testing.T, h *apptest.Hub) int64 {
	t.Helper()
	return h.Read(t, `SELECT count(*) AS n FROM incidents WHERE kind='backup_repository_missing' AND state='open'`)[0]["n"].(int64)
}

// A NAS that restarted without its disk answers every request, but without the repository.
func TestS5_HK_5_S19_STO_10_StorageWithoutTheRepositoryIsNotEmpty(t *testing.T) {
	f := newServerFixture(t)
	f.m.spy.useEngine(f.m.app.Alerting)
	f.initialize(t, f.storageFixture, "one")
	f.move(t, f.onServer(nil))
	other := f.secondServer(t)
	repo := fixtureRepo(t, f.storageFixture)
	id := nameOf("dump")
	f.do(t, "POST", "snapshots/"+id, strings.NewReader("dump"), 200)
	storedSnapshot(t, f.hub, repo, id, time.Hour)
	if err := reconcileRepositories(t, f.hub); err != nil {
		t.Fatal(err)
	}
	used := func() any {
		return f.hub.Read(t, `SELECT used_bytes FROM backup_repos WHERE id=?`, repo)[0]["used_bytes"]
	}
	expect := func(step, card string, incidents int64) {
		t.Helper()
		if current, _ := f.targets(t, f.seed.Dev); current.Error != card {
			t.Fatalf("%s: storage card %+v, want %q", step, current, card)
		}
		if n := missingIncidents(t, f.hub); n != incidents || presentSnapshots(t, f.hub) != 1 {
			t.Fatalf("%s: %d incidents, want %d, and %d snapshots", step, n, incidents, presentSnapshots(t, f.hub))
		}
	}
	before := used()
	if before == int64(0) {
		t.Fatal("the repository on the server counts nothing")
	}
	expect("on the server", "", 0)
	away := f.file("unmounted")
	move := func(from, to string) {
		t.Helper()
		if err := os.Rename(from, to); err != nil {
			t.Fatal(err)
		}
	}
	move(f.file(repo), away)
	for range 2 {
		if err := reconcileRepositories(t, f.hub); err == nil || !strings.Contains(err.Error(), "the repository is missing") {
			t.Fatalf("reconcile of a missing repository: %v", err)
		}
	}
	if used() != before {
		t.Fatalf("a missing repository changed the hub's records: %v bytes", used())
	}
	f.do(t, "HEAD", "locks/"+nameOf("lock"), nil, 404)
	other.do(t, "GET", "config", nil, 200)
	expect("beside another server's repository", "missing", 1)

	agent := connectPolicyAgent(t, f.storageFixture, &f.m.policyModule)
	reportSources(t, f.storageFixture, agent, "app")
	job := f.hub.Read(t, `SELECT id FROM backup_jobs`)[0]["id"].(string)
	run, _, err := f.m.service.RunNow(t.Context(), f.seed.W.ID, job, nil)
	if err != nil {
		t.Fatal(err)
	}
	if frame, err := agent.Receive(t.Context()); err != nil || frame.ID != run.CommandID {
		t.Fatalf("run command %+v %v", frame, err)
	}
	f.do(t, "GET", "config", nil, 404)
	sendBackupResult(t, f.storageFixture, agent, run.CommandID, "backup.run", map[string]any{"ok": false, "error": "exit status 10"})
	got, err := backups.ReadRun(t.Context(), f.m.app.DB.Reader(), f.seed.W.ID, run.ID)
	if err != nil || got.Error != "the repository is not on the SFTP server: check that its disk is mounted" {
		t.Fatalf("a run without the repository: %+v %v", got, err)
	}

	move(away, f.file(repo))
	if err := reconcileRepositories(t, f.hub); err != nil {
		t.Fatal(err)
	}
	expect("the disk is back", "", 0)

	// The server is deleted and its folder too: the records stay, and nobody is told.
	move(f.file(repo), away)
	if err := reconcileRepositories(t, f.hub); err == nil {
		t.Fatal("a missing repository was reconciled")
	}
	expect("gone again", "missing", 1)
	archive := func(reason string) {
		f.hub.Exec(t, "UPDATE backup_repos SET archived_ms=1,archived_reason=? WHERE id=?", reason, repo)
	}
	archive("server_deleted")
	if err := reconcileRepositories(t, f.hub); err != nil {
		t.Fatal(err)
	}
	expect("of a deleted server", "", 0)
	// The old repository of a storage change holds the older dumps of a server that is there.
	archive("target_changed")
	if err := reconcileRepositories(t, f.hub); err == nil || !strings.Contains(err.Error(), "the repository is missing") {
		t.Fatalf("reconcile of a missing old repository: %v", err)
	}
	expect("of a storage change", "", 0)
}

// The bucket of a workspace answers, but holds no repository in the folder: the records stay for the same reason.
func TestS5_HK_5_EmptiedBucketKeepsTheRecords(t *testing.T) {
	f, _ := newOwnBucketFixture(t)
	f.m.spy.useEngine(f.m.app.Alerting)
	repo := fixtureRepo(t, f.storageFixture)
	storedSnapshot(t, f.hub, repo, nameOf("dump"), 0)
	f.hub.Exec(t, `UPDATE backup_repos SET location='emptied' WHERE id=?`, repo)
	if err := reconcileRepositories(t, f.hub); err == nil || presentSnapshots(t, f.hub) != 1 {
		t.Fatalf("an emptied bucket: %v, %d snapshots", err, presentSnapshots(t, f.hub))
	}
	if missingIncidents(t, f.hub) != 1 {
		t.Fatal("nobody is told that the bucket was emptied")
	}
}

func TestS5_HK_6_SnapshotsLostInsideTheFloorAreTold(t *testing.T) {
	f, m, repo := housekeepingFixture(t, true)
	const kind = "backup_unexpected_delete"
	young, old, kept := nameOf("young"), nameOf("old"), nameOf("kept")
	storedSnapshot(t, f.hub, repo, old, 20*24*time.Hour)
	f.do(t, "POST", "snapshots/"+kept, strings.NewReader("kept"), 200)
	storedSnapshot(t, f.hub, repo, kept, 24*time.Hour)
	if err := reconcileRepositories(t, f.hub); err != nil {
		t.Fatal(err)
	}
	if m.spy.count(kind) != 0 || presentSnapshots(t, f.hub) != 1 {
		t.Fatalf("a snapshot past the floor: %d alerts, %d present", m.spy.count(kind), presentSnapshots(t, f.hub))
	}
	storedSnapshot(t, f.hub, repo, young, 24*time.Hour)
	for range 2 {
		if err := reconcileRepositories(t, f.hub); err != nil {
			t.Fatal(err)
		}
	}
	if m.spy.count(kind) != 1 || !strings.HasSuffix(m.spy.reason(kind), "missing from the storage: 1") {
		t.Fatalf("a young snapshot is gone: %d alerts, %q", m.spy.count(kind), m.spy.reason(kind))
	}
}

// On its own disk the hub knows whether the reported snapshot arrived.
func TestS5_RES_1_RunWithoutItsSnapshotFails(t *testing.T) {
	f, m := schedulerFixture(t)
	agent := connectPolicyAgent(t, f, &m.policyModule)
	reportSources(t, f, agent, "app")
	f.hub.Exec(t, `UPDATE backup_jobs SET enabled=1,enabled_ms=1`)
	workspace := schedulerWorkspace(t, f)
	job := f.hub.Read(t, `SELECT id FROM backup_jobs`)[0]["id"].(string)
	id := nameOf("lost dump")
	report := func(step string) backups.Run {
		t.Helper()
		run, _, err := m.service.RunNow(t.Context(), workspace, job, nil)
		if err != nil {
			t.Fatal(err)
		}
		if frame, err := agent.Receive(t.Context()); err != nil || frame.ID != run.CommandID {
			t.Fatalf("%s: run command %+v %v", step, frame, err)
		}
		sendBackupResult(t, f, agent, run.CommandID, "backup.run", map[string]any{
			"ok": true, "dump_bytes": 9, "added_bytes": 9, "duration_ms": 1,
			"snapshot": map[string]any{"id": id, "short_id": id[:8], "file": "app.dump", "time": 1234, "size": 9},
		})
		got, err := backups.ReadRun(t.Context(), m.app.DB.Reader(), workspace, run.ID)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := report("without the file"); got.Status != "failed" || got.Error != "the snapshot is not in the hub's storage" {
		t.Fatalf("a run without its snapshot: %s %q", got.Status, got.Error)
	}
	if m.spy.count("backup_failed") != 1 || m.spy.count("resolved:backup_failed") != 0 {
		t.Fatal("the run without its snapshot raised no alert")
	}
	path := filepath.Join(f.root, "restic", f.server, "snapshots", id)
	if err := os.MkdirAll(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if got := report("with a directory in its place"); got.Status != "failed" {
		t.Fatalf("a directory was taken for a snapshot: %s", got.Status)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	uploadedSnapshot(t, f, "lost dump")
	if os.Geteuid() != 0 { // root reads everything
		dir := filepath.Dir(path)
		before, err := os.Stat(dir)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(dir, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(dir, before.Mode()) })
		if got := report("on a disk that does not answer"); got.Status != "success" {
			t.Fatalf("a disk error failed the run: %s %q", got.Status, got.Error)
		}
		if err := os.Chmod(dir, before.Mode()); err != nil {
			t.Fatal(err)
		}
	}
	if got := report("with the file"); got.Status != "success" {
		t.Fatalf("a run with its snapshot: %s %q", got.Status, got.Error)
	}
	if rows := f.hub.Read(t, `SELECT snapshot_id,present FROM backup_snapshots`); len(rows) != 1 || rows[0]["present"] != int64(1) {
		t.Fatalf("snapshots: %v", rows)
	}
}
