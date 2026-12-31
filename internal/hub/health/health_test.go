package health

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
)

func TestS0_HLT_1_S0_HLT_2_S0_HLT_3_S0_HTTP_8_CachedHealth(t *testing.T) {
	t.Parallel()
	f := clock.NewFake(time.Unix(0, 0))
	d, err := db.Open(t.Context(), db.Options{Path: filepath.Join(t.TempDir(), "watchet.db"), Clock: f})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := d.Close(t.Context()); err != nil {
			t.Error(err)
		}
	}()
	r := New(f, d, "test")
	fail := true
	componentDone := make(chan struct{}, 1)
	if err := r.Register("disk", func(context.Context) error {
		if fail {
			componentDone <- struct{}{}
			return errors.New("wts_" + strings.Repeat("a", 43) + " " + strings.Repeat("z", 300))
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	r.Freeze()
	if err := r.Register("late", func(context.Context) error { return nil }); err == nil {
		t.Fatal("late component accepted")
	}
	block := make(chan struct{})
	active := make(chan error, 1)
	entered := make(chan struct{})
	go func() { active <- d.Write(t.Context(), func(*db.Tx) error { close(entered); <-block; return nil }) }()
	defer func() {
		select {
		case <-block:
		default:
			close(block)
		}
	}()
	<-entered
	probe := make(chan error, 1)
	router := httpx.NewRouter(httpx.RouterDeps{Clock: f})
	router.Handle("GET /api/watchet/health", access.Public, r.Handler(func(*http.Request) bool { return true }), httpx.Hosts(httpx.AnyHost))
	checkHTTP := func(want int) {
		t.Helper()
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/watchet/health", nil))
		if w.Code != want || w.Header().Get("Cache-Control") != "no-store" || !strings.Contains(w.Body.String(), `"version":"test"`) {
			t.Fatalf("health %d: %s", w.Code, w.Body)
		}
	}
	checkHTTP(200)
	for i := 1; i <= 3; i++ {
		go func() { probe <- r.Probe(t.Context()) }()
		deadline := time.Now().Add(2 * time.Second)
		for d.Stats().QueueNormal != 1 {
			if time.Now().After(deadline) {
				t.Fatal("not queued")
			}
			runtime.Gosched()
		}
		<-componentDone
		f.Advance(5 * time.Second)
		if err := <-probe; err != nil {
			t.Fatal(err)
		}
		if i < 3 {
			checkHTTP(200)
		} else {
			checkHTTP(503)
		}
	}
	detail := r.Snapshot().Components["disk"].Detail
	if len(detail) != 200 || !strings.HasPrefix(detail, "wts_*** ") {
		t.Fatalf("unexpected detail: %q", detail)
	}
	close(block)
	if err := <-active; err != nil {
		t.Fatal(err)
	}
	fail = false
	if err := r.Probe(t.Context()); err != nil {
		t.Fatal(err)
	}
	checkHTTP(200)
}

func TestS0_HLT_2_CheckThatNeverReturns(t *testing.T) {
	t.Parallel()
	d, err := db.Open(t.Context(), db.Options{Path: filepath.Join(t.TempDir(), "watchet.db"), Clock: clock.Real()})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := d.Close(context.WithoutCancel(t.Context())); err != nil {
			t.Error(err)
		}
	}()
	r := New(clock.Real(), d, "test")
	block := make(chan struct{})
	var calls atomic.Int32
	if err := r.Register("stalled", func(context.Context) error { calls.Add(1); <-block; return nil }); err != nil {
		t.Fatal(err)
	}
	r.Freeze()
	for range 3 {
		if err := r.Probe(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	got := r.Snapshot()
	if got.OK || !got.DBOK || got.Components["stalled"].OK || calls.Load() != 1 {
		t.Fatalf("snapshot behind a stalled check = %+v after %d calls", got, calls.Load())
	}
	close(block)
	for deadline := time.Now().Add(30 * time.Second); !r.Snapshot().OK; {
		if time.Now().After(deadline) {
			t.Fatal("the component did not recover")
		}
		if err := r.Probe(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
}
