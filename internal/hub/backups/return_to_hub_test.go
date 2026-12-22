package backups_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/watchet-dev/watchet/internal/hub/s3"
	"github.com/watchet-dev/watchet/internal/hub/s3/s3test"
)

// returnFixture is a workspace that starts in hub storage and moves to its own bucket and back.
type returnFixture struct{ targetFixture }

func newReturnFixture(t *testing.T) returnFixture {
	t.Helper()
	f := newTargetFixture(t)
	f.hub.Exec(t, "UPDATE workspaces SET allow_private_targets=1 WHERE id=?", f.seed.W.ID)
	return returnFixture{f}
}

func (f returnFixture) toOwnBucket(t *testing.T) {
	t.Helper()
	var own targetView
	f.propose(t, f.ownBucket(s3test.SecretKey), 201, "").Decode(&own)
	f.approveDue(t, own.ID)
	runHousekeeping(t, f.hub, "backups_targets")
}

func (f returnFixture) toHubDue(t *testing.T) string {
	t.Helper()
	var back targetView
	f.propose(t, map[string]any{"kind": "hub"}, 201, "").Decode(&back)
	f.approveDue(t, back.ID)
	return back.ID
}

func (f returnFixture) toHub(t *testing.T) {
	t.Helper()
	id := f.toHubDue(t)
	runHousekeeping(t, f.hub, "backups_targets")
	if state := f.state(t, id); state != "active" {
		t.Fatalf("the return to the hub = %v", state)
	}
}

func (f returnFixture) serves(t *testing.T, config string, keys ...string) {
	t.Helper()
	if raw, _ := f.do(t, "GET", "config", nil, 200); string(raw) != config {
		t.Fatalf("config = %q, want %q", raw, config)
	}
	if names := listNames(t, f.storageFixture, "keys"); len(names) != len(keys) {
		t.Fatalf("keys = %v, want those of %v", names, keys)
	}
	for _, key := range keys {
		f.do(t, "GET", "keys/"+nameOf(key), nil, 200)
	}
}

// The repository a server left in hub storage goes on with what its bucket repository had: a repository that setup
// initialized only in the bucket, or a password changed there, works after the return without a step on the server
// (S14-TGT-5).
func TestS14_TGT_5_ReturnToTheHubBringsConfigAndKeys(t *testing.T) {
	t.Run("never initialized in hub storage", func(t *testing.T) {
		f := newReturnFixture(t)
		f.do(t, "POST", "?create=true", nil, 200)
		f.toOwnBucket(t)
		f.initialize(t, f.storageFixture, "one")
		f.toHub(t)
		f.serves(t, "config one", "one")
		if rows := f.hub.Read(t, "SELECT initialized_ms FROM backup_repos WHERE archived_ms IS NULL"); rows[0]["initialized_ms"] == nil {
			t.Fatal("the hub repository is not marked initialized")
		}
	})
	t.Run("password changed in the bucket", func(t *testing.T) {
		f := newReturnFixture(t)
		f.initialize(t, f.storageFixture, "one")
		f.toOwnBucket(t)
		f.do(t, "POST", "keys/"+nameOf("two"), strings.NewReader("two"), 200)
		f.toHub(t)
		f.serves(t, "config one", "one", "two")
	})
	t.Run("another repository", func(t *testing.T) {
		f := newReturnFixture(t)
		f.initialize(t, f.storageFixture, "one")
		f.toOwnBucket(t)
		// The bucket repository was initialized on its own: its keys open nothing in the hub's.
		client, err := s3.New(f.m.s3.Config("own"), f.m.http, f.m.now)
		if err != nil {
			t.Fatal(err)
		}
		prefix := "client/dumps/" + fixtureRepo(t, f.storageFixture) + "/"
		putObject(t, client, prefix+"config", "config two")
		putObject(t, client, prefix+"keys/"+nameOf("two"), "two")
		f.toHub(t)
		f.serves(t, "config one", "one")
	})
}

// A repository in hub storage that lost its config, or that "dumps repo purge" began to remove, is not used again:
// the change waits with the reason (S14-TGT-5, S14-STO-9).
func TestS14_TGT_5_S14_STO_9_BrokenHubRepositoryIsNotReused(t *testing.T) {
	f := newReturnFixture(t)
	f.initialize(t, f.storageFixture, "one")
	repo := fixtureRepo(t, f.storageFixture)
	f.toOwnBucket(t)
	client := f.m.client(t)
	key := f.m.key(f.storageFixture, "config")
	if err := client.Delete(t.Context(), key, ""); err != nil {
		t.Fatal(err)
	}
	back := f.toHubDue(t)
	f.applyFails(t, back, "new_missing")
	putObject(t, client, key, "config one")

	f.m.s3.SetFail(func(r *http.Request) int {
		if r.Method == http.MethodDelete && strings.Contains(r.URL.Path, "/keys/") {
			return http.StatusForbidden
		}
		return 0
	})
	if err := f.m.storage.PurgeRepository(t.Context(), repo); err == nil {
		t.Fatal("the purge removed what the bucket refused to delete")
	}
	f.m.s3.SetFail(nil)
	putObject(t, client, key, "config one") // as a version under Object Lock stays
	f.applyFails(t, back, "new_missing")
	if err := f.m.storage.PurgeRepository(t.Context(), repo); err != nil {
		t.Fatal(err)
	}
	runHousekeeping(t, f.hub, "backups_targets")
	if state := f.state(t, back); state != "active" {
		t.Fatalf("the change after the purge ended = %v", state)
	}
	f.serves(t, "config one", "one")
}

// A brief failure of the hub storage says nothing about the old bucket, so the 24 hours it has been unreadable go on
// (S14-TGT-13).
func TestS14_TGT_13_FailingHubStorageKeepsTheWait(t *testing.T) {
	f := newReturnFixture(t)
	f.initialize(t, f.storageFixture, "one")
	f.toOwnBucket(t)
	id := f.toHubDue(t)
	f.refuse(http.StatusForbidden, "/own")
	f.applyFails(t, id, "old_denied")
	f.hoursPass(t, 23)
	f.refuse(http.StatusForbidden, "/own", "/hub")
	f.applyFails(t, id, "new_denied")
	f.refuse(http.StatusForbidden, "/own")
	f.hoursPass(t, 2)
	runHousekeeping(t, f.hub, "backups_targets")
	if state := f.state(t, id); state != "active" {
		t.Fatalf("change 25 hours after the bucket was lost = %v", state)
	}
}
