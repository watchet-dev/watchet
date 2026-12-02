package egress

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// TestS1_A8_S1_7_WorkspaceEgress is the Block A egress scenario: hosts that resolve to private, CGNAT, metadata,
// loopback and the hub's own address are refused; after the workspace is allowed private targets the private
// and hub addresses pass the guard while loopback and metadata stay refused; a proxy from the environment is
// never used. The policy is flipped in memory here because the scenario needs an injected resolver; the
// confirmed admin route that flips it in the real app is covered by TestS1_API_8_InvalidateAfterCommit.
func TestS1_A8_S1_7_WorkspaceEgress(t *testing.T) {
	var proxied atomic.Int64
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		proxied.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer proxy.Close()
	t.Setenv("HTTP_PROXY", proxy.URL)
	t.Setenv("http_proxy", proxy.URL)

	var answer atomic.Value
	var allow atomic.Bool
	s := newService(func(context.Context, string) (bool, error) { return allow.Load(), nil }, nil, withNetwork(
		dnsResolver(func() [4]byte { return answer.Load().([4]byte) }),
		func() ([]net.Addr, error) {
			return []net.Addr{&net.IPNet{IP: net.ParseIP("203.0.113.42"), Mask: net.CIDRMask(24, 32)}}, nil
		},
	))
	if err := s.RefreshAddresses(context.Background()); err != nil {
		t.Fatal(err)
	}
	get := func(ip [4]byte) error {
		t.Helper()
		answer.Store(ip)
		client, err := s.Workspace(context.Background(), "w")
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://target.test:9/", nil)
		if err != nil {
			t.Fatal(err)
		}
		res, err := client.Do(req)
		if err == nil {
			_ = res.Body.Close()
		}
		return err
	}
	private := map[string][4]byte{"10.0.0.5": {10, 0, 0, 5}, "100.100.1.1": {100, 100, 1, 1}, "hub": {203, 0, 113, 42}}
	never := map[string][4]byte{"169.254.169.254": {169, 254, 169, 254}, "127.0.0.1": {127, 0, 0, 1}}
	for name, ip := range private {
		if err := get(ip); !errors.Is(err, ErrNotAllowed) {
			t.Errorf("%s before allow: %v", name, err)
		}
	}
	for name, ip := range never {
		if err := get(ip); !errors.Is(err, ErrNotAllowed) {
			t.Errorf("%s before allow: %v", name, err)
		}
	}
	client, err := s.Workspace(context.Background(), "w")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Get("http://[::ffff:127.0.0.1]:9/"); !errors.Is(err, ErrNotAllowed) {
		t.Errorf("mapped loopback literal: %v", err)
	}

	allow.Store(true)
	s.Invalidate("w")
	for name, ip := range private {
		if err := get(ip); errors.Is(err, ErrNotAllowed) {
			t.Errorf("%s after allow is still refused", name)
		}
	}
	for name, ip := range never {
		if err := get(ip); !errors.Is(err, ErrNotAllowed) {
			t.Errorf("%s after allow: %v", name, err)
		}
	}
	if n := proxied.Load(); n != 0 {
		t.Fatalf("the environment proxy saw %d requests", n)
	}
}
