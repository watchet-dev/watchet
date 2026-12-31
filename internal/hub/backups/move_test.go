package backups_test

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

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
}
