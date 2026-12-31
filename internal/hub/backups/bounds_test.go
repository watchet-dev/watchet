package backups_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/gateway"
	"github.com/watchet-dev/watchet/internal/hub/s3"
	"github.com/watchet-dev/watchet/internal/hub/s3/s3test"
)

func TestS14_TGT_2_ProbeReadsFewListingPages(t *testing.T) {
	f := newTargetFixture(t)
	f.hub.Exec(t, "UPDATE workspaces SET allow_private_targets=1 WHERE id=?", f.seed.W.ID)
	bucket, err := url.Parse(f.m.s3.URL)
	if err != nil {
		t.Fatal(err)
	}
	proxy := httputil.NewSingleHostReverseProxy(bucket)
	proxy.Transport = f.m.s3.Client().Transport
	var pages atomic.Int64
	endless := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("list-type") == "" {
			proxy.ServeHTTP(w, r)
			return
		}
		n := pages.Add(1)
		if n > 50 {
			http.Error(w, "", http.StatusInternalServerError)
			return
		}
		_, _ = fmt.Fprintf(w, "<r><IsTruncated>true</IsTruncated><NextContinuationToken>%d</NextContinuationToken></r>", n)
	}))
	defer endless.Close()
	body := f.ownBucket(s3test.SecretKey)
	body["endpoint"] = endless.URL
	if response := f.propose(t, body, 422, "probe_failed"); !strings.Contains(string(response.Body()), "list") {
		t.Fatalf("probe failure = %s", response.Body())
	}
	if got := pages.Load(); got > 3 {
		t.Fatalf("the probe read %d pages", got)
	}
}

// chargedCounters are the stored byte counters after a flush.
func chargedCounters(t *testing.T, f storageFixture) (used, trash any) {
	t.Helper()
	runHousekeeping(t, f.hub, "backups_flush")
	row := f.hub.Read(t, "SELECT used_bytes,trash_bytes FROM backup_repos WHERE server_id=?", f.server)[0]
	return row["used_bytes"], row["trash_bytes"]
}

func TestS5_BUD_6_TinyObjectsCountABlock(t *testing.T) {
	const block = 4096
	f, m := newPolicyFixture(t)
	expect := func(step string, used, trash int64) {
		t.Helper()
		if u, tr := chargedCounters(t, f); u != used || tr != trash {
			t.Fatalf("%s: used %v, trash %v, want %d and %d", step, u, tr, used, trash)
		}
		if err := m.storage.RescanStorage(t.Context()); err != nil {
			t.Fatal(err)
		}
		if u, tr := chargedCounters(t, f); u != used || tr != trash {
			t.Fatalf("%s, rescanned: used %v, trash %v, want %d and %d", step, u, tr, used, trash)
		}
	}
	large := strings.Repeat("l", 5000)
	f.do(t, "POST", "index/"+nameOf("i"), strings.NewReader("i"), 200)
	f.do(t, "POST", "locks/"+nameOf("k"), strings.NewReader("k"), 200)
	f.do(t, "POST", "data/"+nameOf(large), strings.NewReader(large), 200)
	expect("uploads", 2*block+5000, 0)
	f.do(t, "DELETE", "locks/"+nameOf("k"), nil, 200)
	expect("lock deleted", block+5000, 0)
	agent := connectPolicyAgent(t, f, m)
	if _, err := m.app.Gateway.Send(t.Context(), f.server, maintenanceCommand, struct{}{}, gateway.SendOpts{Redeliver: true}); err != nil {
		t.Fatal(err)
	}
	f.do(t, "DELETE", "index/"+nameOf("i"), nil, 200)
	expect("index deleted", 5000, block)
	// The same name again: the older copy in the trash stays, the trash does not grow.
	f.do(t, "POST", "index/"+nameOf("i"), strings.NewReader("i"), 200)
	f.do(t, "DELETE", "index/"+nameOf("i"), nil, 200)
	expect("index deleted twice", 5000, block)
	agent.Disconnect()
	f.hub.Restart()
	expect("restarted", 5000, block)

	// What restic reads stays the real size.
	raw, _ := f.do(t, "GET", "data/", nil, 200, "Accept", "application/vnd.x.restic.rest.v2")
	if !strings.Contains(string(raw), `"size":5000`) {
		t.Fatalf("listed sizes: %s", raw)
	}
}

// The bucket's own default rule locks restic's locks too: a deleted one stays in the bucket and in the budget.
func TestS5_BUD_6_ObjectsInTheHubBucketCountABlock(t *testing.T) {
	const block = 4096
	f, m := newBucketFixture(t, "hub", "Enabled", &s3.LockConfig{Enabled: true, Mode: "GOVERNANCE", Days: 30})
	f.do(t, "POST", "?create=true", nil, 200)
	expect := func(step string, used, trash int64) {
		t.Helper()
		if u, tr := chargedCounters(t, f); u != used || tr != trash {
			t.Fatalf("%s: used %v, trash %v, want %d and %d", step, u, tr, used, trash)
		}
		runHousekeeping(t, f.hub, "backups_reconcile")
		if u, tr := chargedCounters(t, f); u != used || tr != trash {
			t.Fatalf("%s, reconciled: used %v, trash %v, want %d and %d", step, u, tr, used, trash)
		}
	}
	f.do(t, "POST", "config", strings.NewReader("config"), 200)
	large := strings.Repeat("l", 5000)
	f.do(t, "POST", "locks/"+nameOf("k"), strings.NewReader("k"), 200)
	f.do(t, "POST", "locks/"+nameOf(large), strings.NewReader(large), 200)
	f.do(t, "POST", "index/"+nameOf("i"), strings.NewReader("i"), 200)
	expect("uploads", 3*block+5000, 0)
	f.do(t, "DELETE", "locks/"+nameOf("k"), nil, 200)
	f.do(t, "DELETE", "locks/"+nameOf(large), nil, 200)
	expect("locks deleted", 2*block, block+5000)
	openWindow(t, f, m)
	f.do(t, "DELETE", "index/"+nameOf("i"), nil, 200)
	expect("index deleted", block, 2*block+5000)
}

func TestS5_RST_5_LargeLockIsRefused(t *testing.T) {
	f := newStorageFixture(t)
	f.do(t, "POST", "?create=true", nil, 200)
	large := strings.Repeat("l", 1<<20+1)
	f.do(t, "POST", "locks/"+nameOf(large), strings.NewReader(large), 413)
	f.do(t, "POST", "locks/"+nameOf(large[1:]), strings.NewReader(large[1:]), 200)
	f.do(t, "POST", "data/"+nameOf(large), strings.NewReader(large), 200)
}

func TestS5_BUD_6_TinyObjectsReachTheQuota(t *testing.T) {
	const block = 4096
	f, m := newPolicyFixture(t)
	f.hub.Exec(t, "UPDATE workspaces SET limit_backup_gb=1 WHERE slug='matrix-w'")
	stored := filepath.Join(f.root, "restic", f.server, "index", nameOf("stored"))
	if err := os.WriteFile(stored, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(stored, 1<<30-2*block); err != nil {
		t.Fatal(err)
	}
	if err := m.storage.RescanStorage(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a", "b"} {
		f.do(t, "POST", "index/"+nameOf(name), strings.NewReader(name), 200)
	}
	if raw, _ := f.do(t, "POST", "index/"+nameOf("c"), strings.NewReader("c"), 507); !strings.Contains(string(raw), "storage_quota") {
		t.Fatalf("quota response = %s", raw)
	}
}

func TestS5_BUD_2_LowInodesRefuseUploads(t *testing.T) {
	f, m := newPolicyFixture(t)
	upload := func(name string, status int) {
		t.Helper()
		if raw, _ := f.do(t, "POST", "index/"+nameOf(name), strings.NewReader(name), status); status == 507 && !strings.Contains(string(raw), "storage_reserve") {
			t.Fatalf("response = %s", raw)
		}
	}
	m.inodes.Store(1000)
	m.freeInodes.Store(100)
	upload("at the reserve", 200)
	m.freeInodes.Store(99)
	upload("below the reserve", 507)
	runHousekeeping(t, f.hub, "backups_storage")
	if got := m.spy.reason("backup_storage_low"); got != "Backup storage has 99 inodes free; reserve is 100 inodes" {
		t.Fatalf("alert reason = %q", got)
	}
	m.freeInodes.Store(100)
	resolved := m.spy.count("resolved:backup_storage_low")
	runHousekeeping(t, f.hub, "backups_storage")
	if m.spy.count("resolved:backup_storage_low") <= resolved {
		t.Fatal("the alert did not resolve")
	}
	// A file system without a fixed number of inodes reports none.
	m.inodes.Store(0)
	m.freeInodes.Store(0)
	upload("no inode limit", 200)
	f.hub.Clock().Advance(time.Minute)
	runHousekeeping(t, f.hub, "backups_storage")
	if m.spy.count("backup_storage_low") != 1 {
		t.Fatal("no inode limit opened the alert")
	}
}
