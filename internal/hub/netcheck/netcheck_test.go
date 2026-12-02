package netcheck_test

import (
	"context"
	"errors"
	"net"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/app"
	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/jobs"
	"github.com/watchet-dev/watchet/internal/hub/netcheck"
)

func TestS1_NET_1_ParallelTargetsAndTimeout(t *testing.T) {
	t.Parallel()
	c := clock.NewFake(time.Unix(1, 0))
	targets := []string{"up.test:443", "down.test:443"}
	started := make(chan string, len(targets))
	dial := func(ctx context.Context, network, target string) (net.Conn, error) {
		if deadline, ok := ctx.Deadline(); !ok || deadline.Sub(c.Now()) != 3*time.Second || network != "tcp" {
			t.Error("expected a three-second TCP probe")
		}
		started <- target
		if target == targets[0] {
			conn, peer := net.Pipe()
			_ = peer.Close()
			return conn, nil
		}
		<-ctx.Done()
		return nil, ctx.Err()
	}
	s := netcheck.New(c, func(context.Context) ([]string, error) { return targets, nil }, dial)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	done := make(chan bool, 1)
	go func() { done <- s.Confirm(ctx) }()
	seen := make(map[string]bool)
	for range targets {
		select {
		case target := <-started:
			seen[target] = true
		case <-ctx.Done():
			t.Fatal("both targets must start before either times out")
		}
	}
	c.Advance(3 * time.Second)
	select {
	case online := <-done:
		if len(seen) != 2 || !online || !s.Online() {
			t.Fatal("one successful target should make the hub online")
		}
	case <-ctx.Done():
		t.Fatal("probe did not finish after fake timeout")
	}
	status := s.Status()
	if status.CheckedMS != c.Now().UnixMilli() || len(status.Targets) != 2 ||
		!status.Targets[0].OK || status.Targets[1].OK || status.Targets[1].Error == "" {
		t.Fatalf("unexpected probe status: %+v", status)
	}
}

func TestS1_NET_1_S1_NET_2_S1_NET_3_StateAndRecovery(t *testing.T) {
	t.Parallel()
	c := clock.NewFake(time.Unix(1, 0))
	targets := []string{"target.test:443"}
	up := false
	dial := func(context.Context, string, string) (net.Conn, error) {
		if !up {
			return nil, errors.New("dial failed")
		}
		conn, peer := net.Pipe()
		_ = peer.Close()
		return conn, nil
	}
	s := netcheck.New(c, func(context.Context) ([]string, error) { return targets, nil }, dial)
	var callbacks atomic.Int64
	s.OnChange(func() {
		if !s.Online() || s.OnlineFor() != 0 {
			t.Error("recovery callback did not see recovered state")
		}
		callbacks.Add(1)
	})
	ctx := t.Context()
	if !s.Online() || s.Confirm(ctx) || s.OnlineFor() != 0 || callbacks.Load() != 0 {
		t.Fatal("expected initial online state followed by failure")
	}
	c.Advance(2 * time.Minute)
	if err := s.Check(ctx); err != nil {
		t.Fatalf("health failed too early: %v", err)
	}
	c.Advance(time.Second)
	if err := s.Check(ctx); err == nil {
		t.Fatal("network health did not fail after two minutes offline")
	}
	up = true
	if !s.Confirm(ctx) || callbacks.Load() != 1 || s.Check(ctx) != nil {
		t.Fatal("health or callback did not recover exactly once")
	}
	if !s.Confirm(ctx) || callbacks.Load() != 1 {
		t.Fatal("healthy probe repeated recovery callback")
	}
	c.Advance(17 * time.Second)
	if s.OnlineFor() != 17*time.Second || s.Status().OnlineForS != 17 {
		t.Fatal("online duration did not start on recovery")
	}
	up = false
	if s.Confirm(ctx) {
		t.Fatal("target unexpectedly healthy")
	}
	targets = nil
	if !s.Confirm(ctx) || callbacks.Load() != 2 || len(s.Status().Targets) != 0 {
		t.Fatal("removing all targets should recover and clear the probe results")
	}
}

type routeModule struct{ jobs *jobs.Runner }

func (*routeModule) Name() string                { return "netcheck-fixture" }
func (*routeModule) Start(context.Context) error { return nil }
func (*routeModule) Stop(context.Context) error  { return nil }

func (m *routeModule) Register(a *app.App, r *httpx.Router) error {
	m.jobs = a.Jobs
	for _, route := range r.Routes() {
		if route.Pattern == "GET /api/watchet/hub/netcheck" {
			return nil
		}
	}
	s := netcheck.New(a.Clock, func(context.Context) ([]string, error) { return nil, nil }, nil)
	return s.Register(r, a.Access, a.Health, a.Jobs)
}

func TestS1_NET_1_AdminStatusRoute(t *testing.T) {
	t.Parallel()
	module := &routeModule{}
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithModules(module))
	found := false
	for _, job := range module.jobs.Status() {
		if job.Name == "netcheck" {
			found = true
			if job.NextRun.Sub(h.Clock().Now()) != 30*time.Second {
				t.Fatalf("unexpected probe schedule: %+v", job)
			}
		}
	}
	if !found {
		t.Fatal("missing netcheck job")
	}
	actors := h.Seed()
	path := "/api/watchet/hub/netcheck"
	for _, tc := range []struct {
		client *apptest.Client
		status int
	}{
		{h.Anon(), http.StatusUnauthorized}, {actors.Dev, http.StatusForbidden}, {actors.Adm, http.StatusOK},
	} {
		res := tc.client.Do(http.MethodGet, path, nil)
		if res.Status() != tc.status {
			t.Fatalf("status %d, want %d", res.Status(), tc.status)
		}
		if tc.status == http.StatusOK {
			var status netcheck.Status
			res.Decode(&status)
			if !status.Online || status.Targets == nil {
				t.Fatalf("unexpected initial status: %+v", status)
			}
		}
	}
}
