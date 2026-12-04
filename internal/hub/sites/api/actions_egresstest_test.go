//go:build egresstest

package api_test

import (
	"fmt"
	"net/http"
	"strings"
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
	if len(rows) != 1 || rows[0]["trigger"] != int64(0) || hits.Load() != 2 || len(h.Sites().Drift()) != 1 {
		t.Fatal("check-now did not share the scheduled observation")
	}
	go func() { out <- seed.Dev.Do("POST", path+"/"+site.ID+"/check-now", nil) }()
	h.Sites().WaitResults(t, "site:"+site.ID, 2)
	select {
	case r := <-out:
		expect(t, r, 200, "")
	case <-clock.Real().NewTimer(3 * time.Second).C():
		t.Fatal("new check-now did not return its observation")
	}
	rows = h.Read(t, "SELECT trigger FROM site_checks WHERE site_id=? ORDER BY ts_ms DESC", site.ID)
	if len(rows) != 2 || rows[0]["trigger"] != int64(2) || hits.Load() != 3 {
		t.Fatal("new check-now did not record the manual trigger")
	}
}

func TestS2_PRB_8_CheckCanaries(t *testing.T) {
	f := scenario(t, apptest.WithEnv(map[string]string{"WATCHET_LOG_LEVEL": "debug"}))
	const marker = "guarded-probe-canary"
	var fail atomic.Bool
	target := f.h.SiteHTTP(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if fail.Load() {
			w.WriteHeader(503)
		}
		_, _ = w.Write([]byte(marker))
	}))
	location := target + "?token=" + marker
	r := f.seed.Dev.Do("POST", f.root, map[string]any{
		"url": location, "method": "POST", "body": marker, "headers": map[string]string{"X-Fixture": marker},
	})
	expect(t, r, 201, "")
	var site siteView
	r.Decode(&site)
	path := f.root + "/" + site.ID
	for _, failure := range []bool{true, false} {
		fail.Store(failure)
		out := make(chan *apptest.Response, 1)
		go func() { out <- f.seed.Dev.Do("POST", path+"/check-now", nil) }()
		var result *apptest.Response
		f.advance(t, 12, func() bool {
			select {
			case result = <-out:
				return true
			default:
				return false
			}
		})
		expect(t, result, 200, "")
		var check struct{ OK bool }
		result.Decode(&check)
		if check.OK == failure || strings.Contains(string(result.Body()), marker) {
			t.Fatal("probe response had the wrong outcome or exposed its request")
		}
	}
	for _, value := range []string{
		f.h.Logs(),
		fmt.Sprint(f.h.Read(t, "SELECT * FROM site_checks WHERE site_id=?", site.ID)),
		fmt.Sprint(f.h.Read(t, "SELECT meta FROM audit_log WHERE target_id=?", site.ID)),
		string(f.seed.Mach.Do("GET", "/api/watchet/self/metrics", nil).Body()),
		string(f.seed.Dev.Do("GET", path+"/checks", nil).Body()),
	} {
		if strings.Contains(value, marker) {
			t.Fatal("canary appeared outside user configuration")
		}
	}
	r = f.seed.Dev.Do("GET", path, nil)
	var config struct {
		URL, Body string
		Headers   map[string]string
	}
	r.Decode(&config)
	if config.URL != location || config.Body != marker || config.Headers["X-Fixture"] != "••••" {
		t.Fatal("site view did not preserve URL and body with a masked header")
	}
}

func TestS2_RUN_5_CheckTimeoutResponse(t *testing.T) {
	f := scenario(t)
	began := make(chan struct{}, 1)
	release := make(chan struct{})
	defer close(release)
	target := f.h.SiteHTTP(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case began <- struct{}{}:
		default:
		}
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	r := f.seed.Dev.Do("POST", f.root, map[string]any{"url": target, "interval_s": 60, "timeout_ms": 10000})
	expect(t, r, 201, "")
	var site siteView
	r.Decode(&site)
	out := make(chan *apptest.Response, 1)
	go func() { out <- f.seed.Dev.Do("POST", f.root+"/"+site.ID+"/check-now", nil) }()
	select {
	case <-began:
	case <-clock.Real().NewTimer(2 * time.Second).C():
		t.Fatal("probe did not start")
	}
	var result *apptest.Response
	f.advance(t, 17, func() bool {
		select {
		case result = <-out:
			return true
		default:
			return false
		}
	})
	expect(t, result, 504, "check_timeout")
	var payload struct{ Details any }
	result.Decode(&payload)
	if payload.Details != nil {
		t.Fatal("timeout response has unexpected details")
	}
}
