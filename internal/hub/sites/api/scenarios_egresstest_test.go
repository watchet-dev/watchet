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

type fixture struct {
	h    *apptest.Hub
	seed apptest.Seed
	root string
}

// scenario is newScenario with private targets allowed: the loopback seam makes every test target private-class.
func scenario(t *testing.T, extra ...apptest.Option) fixture {
	t.Helper()
	f := newScenario(t, extra...)
	f.allowPrivate(t)
	return f
}

func newScenario(t *testing.T, extra ...apptest.Option) fixture {
	t.Helper()
	h := apptest.New(t, append([]apptest.Option{apptest.WithAdmin(), apptest.WithFakeNet(true), apptest.WithSiteTargets()}, extra...)...)
	seed := h.Seed()
	return fixture{h: h, seed: seed, root: "/api/watchet/w/" + seed.W.Slug + "/sites"}
}

func (f fixture) allowPrivate(t *testing.T) {
	t.Helper()
	expect(t, f.seed.Adm.Do("PATCH", "/api/watchet/workspaces/"+f.seed.W.ID+"/limits", map[string]bool{"allow_private_targets": true},
		apptest.Confirm("workspace.limits", f.seed.W.ID)), 200, "")
}

func (f fixture) create(t *testing.T, url string) siteView {
	t.Helper()
	response := f.seed.Dev.Do("POST", f.root, map[string]any{"url": url, "interval_s": 30, "fail_threshold": 1})
	expect(t, response, 201, "")
	var item siteView
	response.Decode(&item)
	return item
}

// advance moves the fake clock by up to steps seconds until ready holds. A request may reach the hub only after
// the last step (slow under -race on CI) and then wait for the clock, for example for the scheduler's start
// spacing, so for up to 5 more seconds the fake clock keeps pace with the real one.
func (f fixture) advance(t *testing.T, steps int, ready func() bool) {
	t.Helper()
	for range steps {
		if ready() {
			return
		}
		f.h.Clock().Advance(time.Second)
		if err := clock.Real().Sleep(t.Context(), 10*time.Millisecond); err != nil {
			t.Fatal(err)
		}
	}
	for range 500 {
		if ready() {
			return
		}
		f.h.Clock().Advance(10 * time.Millisecond)
		if err := clock.Real().Sleep(t.Context(), 10*time.Millisecond); err != nil {
			t.Fatal(err)
		}
	}
	if !ready() {
		t.Fatal("fixture condition was not reached")
	}
}

func (f fixture) status(t *testing.T, id string) string {
	t.Helper()
	var item siteView
	f.seed.Dev.Do("GET", f.root+"/"+id, nil).Decode(&item)
	return item.Status
}

func (f fixture) transition(t *testing.T, action string) {
	t.Helper()
	ws := f.seed.W.ID
	expect(t, f.seed.Adm.Do("POST", "/api/watchet/workspaces/"+ws+"/"+action, nil,
		apptest.Confirm("workspace."+action, ws)), 200, "")
}

func TestS2_A5_OfflineChecksDoNotCount(t *testing.T) {
	f := scenario(t)
	var (
		mu     sync.Mutex
		fail   bool
		served int // 503 answers given
	)
	target := f.h.SiteHTTP(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		failing := fail
		if failing {
			served++
		}
		mu.Unlock()
		if failing {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	setFail := func(on bool) int {
		mu.Lock()
		defer mu.Unlock()
		fail = on
		return served
	}
	site := f.create(t, target)
	f.advance(t, 40, func() bool { return f.status(t, site.ID) == "up" })
	lastOnline := f.h.Read(t, "SELECT MAX(ts_ms) AS last FROM site_checks WHERE site_id=? AND trigger=0", site.ID)[0]["last"].(int64)
	f.h.SetOnline(false)
	setFail(true)
	f.advance(t, 160, func() bool {
		return len(f.h.Read(t, "SELECT 1 FROM site_checks WHERE site_id=? AND trigger=3", site.ID)) >= 3
	})
	wrong := f.h.Read(t, "SELECT 1 FROM site_checks WHERE site_id=? AND trigger=3 AND error<>'hub offline'", site.ID)
	if len(wrong) > 0 || f.status(t, site.ID) != "up" || len(f.h.Read(t, "SELECT 1 FROM incidents WHERE source_id=?", site.ID)) != 0 {
		t.Fatal("the outage changed site state or stored a counted error")
	}
	f.advance(t, 220, func() bool {
		return len(f.h.Read(t, "SELECT 1 FROM incidents WHERE kind='hub_health' AND state='open'")) != 0
	})
	// S2-A5 brings the hub back with the target healthy. A check that got a 503 confirms the network only afterwards,
	// so the network returns once every 503 is stored as offline: a confirmation still running would see it online
	// and count the failure.
	failures := setFail(false)
	f.advance(t, 30, func() bool {
		return len(f.h.Read(t, "SELECT 1 FROM site_checks WHERE site_id=? AND error='hub offline'", site.ID)) >= failures
	})
	f.h.SetOnline(true)
	count := len(f.h.Read(t, "SELECT 1 FROM site_checks WHERE site_id=? AND trigger=0", site.ID))
	f.advance(t, 45, func() bool {
		return len(f.h.Read(t, "SELECT 1 FROM site_checks WHERE site_id=? AND trigger=0", site.ID)) > count
	})
	if f.status(t, site.ID) != "up" {
		t.Fatal("site did not remain up on hub recovery")
	}
	recovered := f.h.Read(t, `SELECT MIN(ts_ms) AS first FROM site_checks
 WHERE site_id=? AND trigger=0 AND ok=1 AND ts_ms>?`, site.ID, lastOnline)[0]["first"].(int64)
	gap := (recovered - lastOnline - 60000) / 1000
	if gap <= 0 {
		t.Fatal("test did not cover an outage longer than two intervals")
	}
	now := f.h.Clock().Now()
	f.h.Clock().Advance(now.Truncate(time.Hour).Add(time.Hour + 5*time.Minute).Sub(now))
	f.advance(t, 30, func() bool {
		rows := f.h.Read(t, "SELECT unknown_s FROM site_checks_1h WHERE site_id=?", site.ID)
		return len(rows) > 0 && rows[0]["unknown_s"].(int64) >= gap
	})
}

func TestS2_A8_SiteAndWorkspaceLifecycle(t *testing.T) {
	f := scenario(t)
	var fail, hold atomic.Bool
	var once sync.Once
	started, release := make(chan struct{}), make(chan struct{})
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	now := clock.Real().Now()
	target := f.h.SiteTLS(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hold.Load() {
			once.Do(func() { close(started) })
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
		}
		if fail.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	}), now.Add(-time.Hour), now.Add(24*time.Hour), apptest.SiteHost)
	fail.Store(true)
	site := f.create(t, target)
	f.advance(t, 40, func() bool { return f.status(t, site.ID) == "down" })
	itemPath := f.root + "/" + site.ID
	expect(t, f.seed.Dev.Do("POST", itemPath+"/pause", nil), 200, "")
	if len(f.h.Read(t, "SELECT 1 FROM incidents WHERE source_id=? AND state='open'", site.ID)) != 0 {
		t.Fatal("pause did not resolve the down incident")
	}
	beforePause := len(f.h.Read(t, "SELECT 1 FROM site_checks WHERE site_id=?", site.ID))
	f.h.Clock().Advance(time.Minute)
	if len(f.h.Read(t, "SELECT 1 FROM site_checks WHERE site_id=?", site.ID)) != beforePause {
		t.Fatal("a paused site recorded a check")
	}
	fail.Store(false)
	expect(t, f.seed.Dev.Do("POST", itemPath+"/resume", nil), 200, "")
	if f.status(t, site.ID) != "unknown" {
		t.Fatal("resume did not reset status")
	}
	f.advance(t, 40, func() bool { return f.status(t, site.ID) == "up" })
	hold.Store(true)
	f.advance(t, 40, func() bool {
		select {
		case <-started:
			return true
		default:
			return false
		}
	})
	expect(t, f.seed.Dev.Do("PATCH", itemPath, map[string]string{"name": "Changed while running"}), 200, "")
	hold.Store(false)
	close(release)
	f.advance(t, 10, func() bool {
		return len(f.h.Read(t, "SELECT 1 FROM site_checks WHERE site_id=? AND trigger=3", site.ID)) == 1
	})

	if site.SSLTargetID == nil {
		t.Fatal("site did not create a target")
	}
	expect(t, f.seed.Dev.Do("DELETE", itemPath, nil), 204, "")
	if len(f.h.Read(t, "SELECT 1 FROM site_checks WHERE site_id=?", site.ID)) != 0 ||
		len(f.h.Read(t, "SELECT 1 FROM ssl_targets WHERE id=?", *site.SSLTargetID)) != 0 {
		t.Fatal("delete left checks or an automatic target")
	}

	second := f.create(t, target)
	f.advance(t, 40, func() bool { return f.status(t, second.ID) == "up" })
	f.transition(t, "suspend")
	beforeSuspend := len(f.h.Read(t, "SELECT 1 FROM site_checks WHERE site_id=?", second.ID))
	f.h.Clock().Advance(time.Minute)
	if len(f.h.Read(t, "SELECT 1 FROM site_checks WHERE site_id=?", second.ID)) != beforeSuspend {
		t.Fatal("suspended workspace recorded another check")
	}
	f.transition(t, "resume")
	f.advance(t, 40, func() bool {
		return len(f.h.Read(t, "SELECT 1 FROM site_checks WHERE site_id=?", second.ID)) > beforeSuspend
	})
	f.transition(t, "delete")
	f.h.Exec(t, "UPDATE workspaces SET purge_at=? WHERE id=?", f.h.Clock().Now().UnixMilli(), f.seed.W.ID)
	now = f.h.Clock().Now()
	f.h.Clock().Advance(now.Truncate(time.Hour).Add(time.Hour + 5*time.Minute).Sub(now))
	f.advance(t, 30, func() bool {
		return len(f.h.Read(t, "SELECT id FROM workspaces WHERE id=? AND purged_ms IS NOT NULL", f.seed.W.ID)) != 0
	})
	for _, table := range []string{"sites", "site_checks", "site_state", "site_checks_1h", "site_status_log", "ssl_targets", "ssl_target_sites"} {
		if len(f.h.Read(t, "SELECT 1 FROM "+table)) != 0 {
			t.Fatalf("purged workspace retained rows in %s", table)
		}
	}
}
