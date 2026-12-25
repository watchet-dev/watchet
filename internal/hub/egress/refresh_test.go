package egress

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/jobs"
)

// hubNetwork is a hub named hub.test at 9.9.9.9 whose DNS, interfaces and origin a test can change.
type hubNetwork struct {
	dnsDown, interfacesDown atomic.Bool
	lookups                 atomic.Int64
	local, origin           atomic.Value
}

func newHubNetwork() (*hubNetwork, *Service) {
	n := &hubNetwork{}
	n.local.Store("172.32.0.9")
	n.origin.Store("https://hub.test")
	working := dnsResolver(func() [4]byte { return [4]byte{9, 9, 9, 9} })
	resolver := &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
		if n.dnsDown.Load() {
			return nil, errors.New("dns down")
		}
		return working.Dial(ctx, network, address)
	}}
	s := newService(func(context.Context, string) (bool, error) { return false, nil },
		func() (string, string) { return n.origin.Load().(string), "" },
		withNetwork(resolver, func() ([]net.Addr, error) {
			n.lookups.Add(1)
			if n.interfacesDown.Load() {
				return nil, errors.New("no interfaces")
			}
			return []net.Addr{&net.IPNet{IP: net.ParseIP(n.local.Load().(string)), Mask: net.CIDRMask(24, 32)}}, nil
		}))
	return n, s
}

func dialError(s *Service, ip string) error {
	return s.Dialer(Policy{}).Control("tcp", net.JoinHostPort(ip, "443"), nil)
}

func TestS1_EGR_8_FailedRefreshKeepsTheLastSet(t *testing.T) {
	t.Parallel()
	n, s := newHubNetwork()
	if err := s.RefreshAddresses(t.Context()); err != nil {
		t.Fatal(err)
	}
	client, err := s.Workspace(t.Context(), "w")
	if err != nil {
		t.Fatal(err)
	}
	expect := func(step string, want map[string]error) {
		t.Helper()
		for ip, err := range want {
			if got := dialError(s, ip); !errors.Is(got, err) {
				t.Errorf("%s: %s = %v, want %v", step, ip, got, err)
			}
		}
	}

	n.dnsDown.Store(true)
	if err := s.RefreshAddresses(t.Context()); err == nil {
		t.Fatal("a refresh without DNS succeeded")
	}
	expect("DNS down", map[string]error{"1.1.1.1": nil, "9.9.9.9": ErrNotAllowed, "172.32.0.9": ErrNotAllowed})
	if same, err := s.Workspace(t.Context(), "w"); err != nil || same != client {
		t.Fatalf("an unchanged set replaced the workspace client: %v", err)
	}

	n.local.Store("172.32.1.9")
	if err := s.RefreshAddresses(t.Context()); err == nil {
		t.Fatal("a refresh without DNS succeeded")
	}
	expect("new interface address", map[string]error{
		"1.1.1.1": nil, "9.9.9.9": ErrNotAllowed, "172.32.0.9": nil, "172.32.1.9": ErrNotAllowed, "172.32.1.255": ErrNotAllowed,
	})

	n.interfacesDown.Store(true)
	n.dnsDown.Store(false)
	if err := s.RefreshAddresses(t.Context()); err == nil {
		t.Fatal("a refresh without interfaces succeeded")
	}
	expect("interfaces unreadable", map[string]error{"1.1.1.1": nil, "9.9.9.9": ErrNotAllowed, "172.32.1.9": ErrNotAllowed})

	n.origin.Store("https://renamed.test")
	expect("new origin", map[string]error{"1.1.1.1": ErrAddressesUnknown, "10.0.0.5": ErrNotAllowed})
	n.dnsDown.Store(true)
	if err := s.RefreshAddresses(t.Context()); err == nil {
		t.Fatal("a refresh without DNS succeeded")
	}
	expect("new origin unresolved", map[string]error{"1.1.1.1": ErrAddressesUnknown, "10.0.0.5": ErrNotAllowed})
}

func TestS1_EGR_10_UnknownSetFailsTheHealth(t *testing.T) {
	t.Parallel()
	n, s := newHubNetwork()
	n.dnsDown.Store(true)
	for i := range unknownFailures {
		if err := s.AddressesHealth(t.Context()); err != nil {
			t.Fatalf("health failed after %d refreshes: %v", i, err)
		}
		if err := s.RefreshAddresses(t.Context()); err == nil {
			t.Fatal("a refresh without DNS succeeded")
		}
	}
	if err := s.AddressesHealth(t.Context()); err == nil {
		t.Fatal("the health hides that every restricted dial is refused")
	}
	n.dnsDown.Store(false)
	if err := errors.Join(s.RefreshAddresses(t.Context()), s.AddressesHealth(t.Context())); err != nil {
		t.Fatal(err)
	}
}

func TestS1_EGR_8_UnknownSetIsItsOwnError(t *testing.T) {
	t.Parallel()
	n, s := newHubNetwork()
	n.dnsDown.Store(true)
	if err := s.RefreshAddresses(t.Context()); err == nil {
		t.Fatal("a refresh without DNS succeeded")
	}
	ctx := t.Context()
	client, err := s.Probe(ctx, "w", ProbeOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for host, want := range map[string]error{
		"1.1.1.1": ErrAddressesUnknown, "10.0.0.5": ErrNotAllowed, "127.0.0.1": ErrNotAllowed,
		"[64:ff9b::101:101]": ErrAddressesUnknown, "[64:ff9b::a00:5]": ErrNotAllowed,
	} {
		resp, err := client.Do(testRequest(t, "http://"+host+"/"))
		if err == nil {
			_ = resp.Body.Close()
		}
		if !errors.Is(err, want) {
			t.Errorf("request to %s = %v, want %v", host, err, want)
		}
		conn, err := s.DialWorkspace(ctx, "w", "tcp", host+":80")
		if err == nil {
			_ = conn.Close()
		}
		if !errors.Is(err, want) {
			t.Errorf("dial to %s = %v, want %v", host, err, want)
		}
	}
	for host, want := range map[string]error{"1.1.1.1": ErrAddressesUnknown, "10.0.0.5": ErrNotAllowed} {
		if _, err := s.ResolveWorkspace(ctx, "w", host); !errors.Is(err, want) {
			t.Errorf("resolve %s = %v, want %v", host, err, want)
		}
		if _, err := s.permit(ctx, "w", netip.MustParseAddr(host)); !errors.Is(err, want) {
			t.Errorf("permit %s = %v, want %v", host, err, want)
		}
	}
	if s.Allows(netip.MustParseAddr("1.1.1.1"), Policy{}) {
		t.Error("an address was allowed without a set to check it against")
	}

	// The first good set ends the refusals without retiring the clients: a check still in its DNS lookup would
	// fail as "not allowed" and be counted against its site.
	n.dnsDown.Store(false)
	if err := s.RefreshAddresses(ctx); err != nil {
		t.Fatal(err)
	}
	if err := dialError(s, "1.1.1.1"); err != nil {
		t.Fatalf("after a good refresh: %v", err)
	}
	var after *http.Client
	if after, err = s.Probe(ctx, "w", ProbeOptions{}); err != nil || after != client {
		t.Fatalf("the first good set retired the probe client: %v", err)
	}
}

func TestS1_EGR_8_RetriesWithinSeconds(t *testing.T) {
	t.Parallel()
	n, s := newHubNetwork()
	n.dnsDown.Store(true)
	c := clock.NewFake(time.Unix(1767225600, 0))
	runner := jobs.NewRunner(c, nil)
	if err := s.RegisterJobs(runner); err != nil {
		t.Fatal(err)
	}
	if err := s.RefreshAddresses(t.Context()); err == nil {
		t.Fatal("a refresh without DNS succeeded")
	}
	runner.Start(t.Context())
	defer func() { _ = runner.Stop(context.Background()) }()
	advance := func(seconds int, done func() bool) time.Duration {
		start := c.Now()
		for range seconds {
			if done() {
				break
			}
			c.Advance(time.Second)
			time.Sleep(5 * time.Millisecond)
		}
		return c.Now().Sub(start)
	}
	refused := func() bool { return dialError(s, "1.1.1.1") != nil }
	advance(120, func() bool { return false })
	if got := n.lookups.Load(); got < 6 || got > 20 {
		t.Fatalf("%d refreshes in 2 minutes without DNS", got)
	}
	n.dnsDown.Store(false)
	if took := advance(60, func() bool { return !refused() }); refused() || took > 20*time.Second {
		t.Fatalf("addresses allowed %s after DNS returned", took)
	}

	// A refresh that works returns to its 5 minutes; one failure after it is retried within seconds too.
	n.lookups.Store(0)
	advance(280, func() bool { return false })
	if got := n.lookups.Load(); got != 0 {
		t.Fatalf("%d refreshes in 280 s after a good one", got)
	}
	n.dnsDown.Store(true)
	advance(40, func() bool { return n.lookups.Load() >= 3 })
	if got := n.lookups.Load(); got < 3 || refused() {
		t.Fatalf("%d refreshes, refused %v after a failed one", got, refused())
	}
	if status := runner.Status()[0]; status.Schedule != "5m0s" {
		t.Fatalf("schedule = %q", status.Schedule)
	}
}
