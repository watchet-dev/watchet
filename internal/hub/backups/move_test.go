package backups_test

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/backups"
	"github.com/watchet-dev/watchet/internal/hub/jobs"
	"github.com/watchet-dev/watchet/internal/hub/s3"
)

// diskRepository is a repository on the hub disk with a bucket set up for the next start.
func diskRepository(t *testing.T) (storageFixture, *bucketModule, string) {
	t.Helper()
	f, m := newBucketFixture(t, "", "Enabled", nil)
	f.do(t, "POST", "?create=true", nil, 200)
	f.do(t, "POST", "config", strings.NewReader("config"), 200)
	f.do(t, "POST", "data/"+nameOf("pack"), strings.NewReader("pack"), 200)
	return f, m, fixtureRepo(t, f)
}

func moveToBucket(t *testing.T, f storageFixture, repo string) {
	t.Helper()
	for range 3 {
		runHousekeeping(t, f.hub, "backups_move")
	}
	if rows := f.hub.Read(t, "SELECT storage FROM backup_repos WHERE id=?", repo); rows[0]["storage"] != "bucket" {
		t.Fatalf("the repository did not move: %v", rows)
	}
}

// deleteInBucket deletes the current version of a repository's file, as the maintenance of the bucket does.
func deleteInBucket(t *testing.T, m *bucketModule, path string) {
	t.Helper()
	client, err := s3.New(m.config("hub"), m.http, m.now)
	if err != nil {
		t.Fatal(err)
	}
	for _, object := range m.s3.Versions("hub", "") {
		if strings.HasSuffix(object.Key, path) {
			if err := client.Delete(t.Context(), object.Key, ""); err != nil {
				t.Fatal(err)
			}
			return
		}
	}
	t.Fatalf("no %s in the bucket", path)
}

// A hub that stopped between the switch and the removal leaves the directory; the next runs remove it.
func TestS14_MOV_5_LeftoverDirectoryIsRemoved(t *testing.T) {
	f, m, repo := diskRepository(t)
	m.bucket = "hub"
	f.hub.Restart()
	moveToBucket(t, f, repo)
	left := filepath.Join(f.root, "restic", f.server)
	if err := os.MkdirAll(filepath.Join(left, "data", "00"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(left, "config"), []byte("config"), 0o600); err != nil {
		t.Fatal(err)
	}
	runHousekeeping(t, f.hub, "backups_move")
	if _, err := os.Lstat(left); !os.IsNotExist(err) {
		t.Fatalf("the directory of the moved repository is still there: %v", err)
	}
	f.do(t, "GET", "config", nil, 200)
	f.do(t, "GET", "data/"+nameOf("pack"), nil, 200)

	// A file that maintenance has deleted in the bucket since was moved too; one that is not restic's is named.
	deleteInBucket(t, m, dataPath(nameOf("pack")))
	pack, stranger := filepath.Join(left, dataPath(nameOf("pack"))), filepath.Join(left, "data", ".pack.Xy12Zq")
	if err := os.MkdirAll(filepath.Dir(pack), 0o700); err != nil {
		t.Fatal(err)
	}
	for path, content := range map[string]string{pack: "pack", stranger: "half"} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := runMove(t, f); err == nil || !strings.Contains(err.Error(), ".pack.Xy12Zq") {
		t.Fatalf("a file that is not restic's: %v", err)
	}
	if _, err := os.Lstat(pack); err != nil {
		t.Fatalf("the directory was emptied: %v", err)
	}
	if err := os.Remove(stranger); err != nil {
		t.Fatal(err)
	}
	f.hub.Restart() // a refused directory is looked at again only after a while
	runHousekeeping(t, f.hub, "backups_move")
	if _, err := os.Lstat(left); !os.IsNotExist(err) {
		t.Fatalf("a directory whose files all moved is still there: %v", err)
	}

	// A pack that only the disk has, put back from the trash while the repository moved, keeps the directory.
	only := filepath.Join(left, dataPath(nameOf("only copy")))
	if err := os.MkdirAll(filepath.Dir(only), 0o700); err != nil {
		t.Fatal(err)
	}
	for path, content := range map[string]string{filepath.Join(left, "config"): "config", only: "only copy"} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		if err := runMove(t, f); err == nil || !strings.Contains(err.Error(), "1 files are not in the bucket") {
			t.Fatalf("a directory with a file of its own: %v", err)
		}
	}
	for _, path := range []string{filepath.Join(left, "config"), only} {
		if _, err := os.Lstat(path); err != nil {
			t.Fatalf("the directory was emptied: %v", err)
		}
	}
}

// runMove runs the job of the moves and returns its error.
func runMove(t *testing.T, f storageFixture) error {
	t.Helper()
	var err error
	waitPolicy(t, func() bool {
		err = f.hub.RunJob("backups_move")
		return err == nil || !strings.Contains(err.Error(), jobs.ErrRunning.Error())
	})
	return err
}

// A volume that is not mounted looks like an empty repository: its move would end with nothing in the bucket.
func TestS14_MOV_1_RepositoryWithoutItsFilesStays(t *testing.T) {
	f, m, repo := diskRepository(t)
	dir, away := filepath.Join(f.root, "restic", f.server), filepath.Join(f.root, "unmounted")
	if err := os.Rename(dir, away); err != nil {
		t.Fatal(err)
	}
	m.bucket = "hub"
	f.hub.Restart()
	for range 3 {
		if err := runMove(t, f); err == nil || !strings.Contains(err.Error(), "the repository is missing") {
			t.Fatalf("a repository without its files: %v", err)
		}
	}
	if row := f.hub.Read(t, "SELECT storage,move_state FROM backup_repos WHERE id=?", repo)[0]; row["storage"] != "disk" || row["move_state"] != nil {
		t.Fatalf("a repository without its files moved: %v", row)
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(away, dir); err != nil {
		t.Fatal(err)
	}
	moveToBucket(t, f, repo)
	f.do(t, "GET", "data/"+nameOf("pack"), nil, 200)
}

// The volume goes away while the move runs: what was copied by then must not become the repository.
func TestS14_MOV_1_S14_MOV_7_DirectoryLostDuringTheMove(t *testing.T) {
	f, m, repo := diskRepository(t)
	before := f.hub.Clock().Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(f.root, "restic", f.server, "config"), before, before); err != nil {
		t.Fatal(err)
	}
	m.bucket = "hub"
	m.s3.SetFail(func(r *http.Request) int {
		if r.Method == http.MethodPut && strings.Contains(r.URL.Path, "/data/") {
			return http.StatusServiceUnavailable
		}
		return 0
	})
	f.hub.Restart()
	if err := runMove(t, f); err == nil {
		t.Fatal("a move that cannot write to the bucket reports nothing")
	}
	dir, away := filepath.Join(f.root, "restic", f.server), filepath.Join(f.root, "unmounted")
	if err := os.Rename(dir, away); err != nil {
		t.Fatal(err)
	}
	m.s3.SetFail(nil)
	f.hub.Restart()
	for range 3 {
		if err := runMove(t, f); err == nil || !strings.Contains(err.Error(), "the repository is missing") {
			t.Fatalf("a move without its source: %v", err)
		}
	}
	if row := f.hub.Read(t, "SELECT storage,move_state FROM backup_repos WHERE id=?", repo)[0]; row["storage"] != "disk" {
		t.Fatalf("part of a repository became the whole: %v", row)
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(away, dir); err != nil {
		t.Fatal(err)
	}
	moveToBucket(t, f, repo)
	f.do(t, "GET", "data/"+nameOf("pack"), nil, 200)
}

// Too many files: the repository stays on the disk, where maintenance can still shrink it, and the next one moves.
func TestS14_MOV_1_LargeRepositoryStaysOnTheDisk(t *testing.T) {
	backups.SetMoveLimit(t, 2)
	f, m, large := diskRepository(t)
	f.do(t, "POST", "snapshots/"+nameOf("snapshot"), strings.NewReader("snapshot"), 200)
	other := f
	other.server, other.token = f.hub.Enroll(t, "matrix-w2")
	other.do(t, "POST", "?create=true", nil, 200)
	other.do(t, "POST", "config", strings.NewReader("config"), 200)
	m.bucket = "hub"
	f.hub.Restart()
	moveToBucket(t, other, fixtureRepo(t, other))
	if row := f.hub.Read(t, "SELECT storage,move_state FROM backup_repos WHERE id=?", large)[0]; row["storage"] != "disk" || row["move_state"] != nil {
		t.Fatalf("a repository over the limit: %v", row)
	}
	f.do(t, "GET", "data/"+nameOf("pack"), nil, 200)
}

// restic deletes its lock while the move copies it: the copy in flight must not bring it back.
func TestS14_MOV_3_DeletedLockStaysDeleted(t *testing.T) {
	f, m, repo := diskRepository(t)
	lock := nameOf("lock")
	f.do(t, "POST", "locks/"+lock, strings.NewReader("lock"), 200)
	m.bucket = "hub"
	f.hub.Restart()
	var once sync.Once
	deleted := make(chan int, 1)
	m.s3.SetFail(func(r *http.Request) int {
		if r.Method == http.MethodPut && strings.Contains(r.URL.Path, "/locks/") {
			once.Do(func() {
				answered := make(chan struct{})
				go func() {
					defer close(answered)
					deleted <- f.status(t, "DELETE", "locks/"+lock)
				}()
				// The delete either ends while the copy is in flight or waits for it.
				select {
				case <-answered:
				case <-time.After(500 * time.Millisecond):
				}
			})
		}
		return 0
	})
	moveToBucket(t, f, repo)
	select {
	case status := <-deleted:
		if status != http.StatusOK {
			t.Fatalf("lock delete = %d", status)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the lock was not copied or its delete did not end")
	}
	if object, there := m.s3.Current("hub", m.key(f, "locks/"+lock)); there {
		t.Fatalf("the deleted lock is back in the bucket: %+v", object)
	}
}

// S3 refuses to shorten a retention: after the trash days went down, the objects locked for longer are left alone and
// the new ones are locked all the same.
func TestS14_LCK_3_FewerTrashDaysKeepExtending(t *testing.T) {
	f, m := newBucketFixture(t, "hub", "Enabled", &s3.LockConfig{Enabled: true})
	f.do(t, "POST", "?create=true", nil, 200)
	repo := fixtureRepo(t, f)
	f.do(t, "POST", "config", strings.NewReader("config"), 200)
	until := func(path string) time.Time {
		t.Helper()
		object, there := m.s3.Current("hub", m.key(f, path))
		if !there || object.Lock == nil {
			t.Fatalf("%s has no lock: %+v", path, object)
		}
		return object.Lock.Until
	}
	long := until("config")
	m.trashDays = 1
	f.hub.Restart()
	pack := nameOf("pack")
	f.do(t, "POST", "data/"+pack, strings.NewReader("pack"), 200)
	short := until(dataPath(pack))
	if !short.Before(long) {
		t.Fatalf("fewer trash days lock until %s, before %s", short, long)
	}
	f.hub.Clock().Advance(time.Hour)
	f.hub.Exec(t, `UPDATE backup_repos SET lock_extended_ms=NULL WHERE id=?`, repo)
	runHousekeeping(t, f.hub, "backups_lock")
	if got := until("config"); !got.Equal(long) {
		t.Fatalf("the longer lock changed from %s to %s", long, got)
	}
	if got := until(dataPath(pack)); !got.After(short) {
		t.Fatalf("the newer object was not extended: %s", got)
	}
	if rows := f.hub.Read(t, `SELECT lock_extended_ms FROM backup_repos WHERE id=?`, repo); rows[0]["lock_extended_ms"] == nil {
		t.Fatal("the extension was not recorded")
	}
	// A key that may not read the dates: the hub says so and extends the others all the same.
	m.s3.HideRetention()
	short = until(dataPath(pack))
	f.hub.Clock().Advance(time.Hour)
	f.hub.Exec(t, `UPDATE backup_repos SET lock_extended_ms=NULL WHERE id=?`, repo)
	var err error
	waitPolicy(t, func() bool {
		err = f.hub.RunJob("backups_lock")
		return err == nil || !strings.Contains(err.Error(), jobs.ErrRunning.Error())
	})
	if err == nil || !strings.Contains(err.Error(), "s3:GetObjectRetention") {
		t.Fatalf("a lock whose end cannot be read: %v", err)
	}
	if got := until(dataPath(pack)); !got.After(short) {
		t.Fatalf("one object that refuses a new date held up the others: %s", got)
	}
}
