//go:build egresstest

package api_test

import (
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/apptest"
)

func TestS2_RUN_1_S2_RUN_5_S2_RUN_6_RunAndDraft(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithFakeNet(true), apptest.WithSiteTargets())
	seed := h.Seed()
	expect(t, seed.Adm.Do("PATCH", "/api/watchet/workspaces/"+seed.W.ID+"/limits", map[string]bool{"allow_private_targets": true},
		apptest.Confirm("workspace.limits", seed.W.ID)), 200, "")
	path := "/api/watchet/w/" + seed.W.Slug + "/sites"
	started, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	var hits atomic.Int32
	target := h.SiteHTTP(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/scheduled" {
			once.Do(func() { close(started) })
			<-release
		}
		hits.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()

	var draft struct {
		OK bool
	}
	r := seed.Dev.Do("POST", path+"/test", map[string]any{"url": target + "/draft"})
	expect(t, r, 200, "")
	r.Decode(&draft)
	if !draft.OK || hits.Load() != 1 || len(h.Read(t, "SELECT id FROM sites")) != 0 {
		t.Fatal("draft did not produce one successful unsaved check")
	}

	r = seed.Dev.Do("POST", path, map[string]any{"url": target + "/scheduled", "interval_s": 30, "timeout_ms": 5000})
	expect(t, r, 201, "")
	var site siteView
	r.Decode(&site)
	for range 100 {
		h.Clock().Advance(time.Second)
		select {
		case <-started:
			goto checking
		case <-clock.Real().NewTimer(5 * time.Millisecond).C():
		}
	}
	t.Fatal("scheduled check did not start")

checking:
	out := make(chan *apptest.Response, 1)
	go func() { out <- seed.Dev.Do("POST", path+"/"+site.ID+"/check-now", nil) }()
	if err := clock.Real().Sleep(t.Context(), 30*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	close(release)
	h.Sites().WaitResults(t, "site:"+site.ID, 1)
	select {
	case r := <-out:
		expect(t, r, 200, "")
	case <-clock.Real().NewTimer(3 * time.Second).C():
		t.Fatal("joined check did not return the committed outcome")
	}
	rows := h.Read(t, "SELECT trigger FROM site_checks WHERE site_id=?", site.ID)
	if len(rows) != 1 || rows[0]["trigger"] != int64(0) || hits.Load() != 2 {
		t.Fatal("check-now did not share the scheduled observation")
	}
}
