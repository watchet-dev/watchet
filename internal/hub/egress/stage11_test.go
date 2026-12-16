package egress

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"slices"
	"testing"
	"time"
)

// stage11Ranges holds one address in each range S11-EGR-1 adds, and IPv4 carried by the IPv4-translated prefix.
var stage11Ranges = []string{
	"192.0.0.9", "192.0.2.1", "192.88.99.1", "198.18.0.1", "198.19.255.254", "198.51.100.7", "203.0.113.9",
	"240.0.0.1", "255.255.255.254", "100::1", "2001:2::1", "2001:10::1", "2001:20::1", "2001:db8::1",
	"3fff::1", "5f00::1", "fec0::1", "::ffff:0:a00:5", "::ffff:0:c000:201",
}

func TestS11_EGR_1_ReservedRanges(t *testing.T) {
	t.Parallel()
	s := newService(nil, nil, withNetwork(net.DefaultResolver, func() ([]net.Addr, error) { return nil, nil }))
	if err := s.RefreshAddresses(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, text := range stage11Ranges {
		ip := netip.MustParseAddr(text)
		// The dialer's Control hook, used by HTTP checks and certificate targets, applies the same rule.
		control := func(policy Policy) error {
			return s.Dialer(policy).Control("tcp", netip.AddrPortFrom(ip, 80).String(), nil)
		}
		if s.Allows(ip, Policy{}) || !errors.Is(control(Policy{}), ErrNotAllowed) {
			t.Errorf("%s allowed without private targets", ip)
		}
		if !s.Allows(ip, Policy{AllowPrivate: true}) || control(Policy{AllowPrivate: true}) != nil {
			t.Errorf("%s refused with private targets", ip)
		}
	}
	for _, text := range []string{"1.1.1.1", "198.17.255.255", "198.20.0.0", "2001:3::1", "2606:4700::1111", "::ffff:0:101:101"} {
		if ip := netip.MustParseAddr(text); !s.Allows(ip, Policy{}) {
			t.Errorf("public %s refused", ip)
		}
	}
}

func TestS11_EGR_2_SubnetBroadcast(t *testing.T) {
	t.Parallel()
	s := newService(nil, nil, withNetwork(net.DefaultResolver, func() ([]net.Addr, error) {
		return []net.Addr{
			&net.IPNet{IP: net.ParseIP("192.168.1.10"), Mask: net.CIDRMask(24, 32)},
			&net.IPNet{IP: net.ParseIP("9.9.9.9"), Mask: net.CIDRMask(29, 32)},
			&net.IPNet{IP: net.ParseIP("10.1.2.2"), Mask: net.CIDRMask(31, 32)},
			&net.IPNet{IP: net.ParseIP("2606:4700::1"), Mask: net.CIDRMask(64, 128)},
		}, nil
	}))
	if err := s.RefreshAddresses(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"192.168.1.255", "9.9.9.15"} {
		ip := netip.MustParseAddr(text)
		if s.Allows(ip, Policy{}) || s.Allows(ip, Policy{AllowPrivate: true}) {
			t.Errorf("subnet broadcast %s allowed", ip)
		}
	}
	for _, text := range []string{"192.168.1.254", "10.1.2.3", "9.9.9.16"} {
		if ip := netip.MustParseAddr(text); !s.Allows(ip, Policy{AllowPrivate: true}) {
			t.Errorf("%s refused as a broadcast address", ip)
		}
	}
}

func TestS11_EGR_3_ResolveWorkspace(t *testing.T) {
	t.Parallel()
	var private bool
	var s *Service
	s = newService(func(context.Context, string) (bool, error) { return private, nil }, nil, withNetwork(
		dnsResolver(func() [4]byte {
			s.Invalidate("w")
			return [4]byte{1, 1, 1, 1}
		}),
		func() ([]net.Addr, error) {
			return []net.Addr{&net.IPNet{IP: net.ParseIP("9.9.9.9"), Mask: net.CIDRMask(32, 32)}}, nil
		},
	))
	if err := s.RefreshAddresses(t.Context()); err != nil {
		t.Fatal(err)
	}
	s.testHooks.Store(&resolverOverrides{hosts: map[string][]netip.Addr{
		"public.test": {netip.MustParseAddr("1.1.1.1"), netip.MustParseAddr("::ffff:1.1.1.1"), netip.MustParseAddr("2606:4700::1111")},
		"mixed.test":  {netip.MustParseAddr("1.1.1.1"), netip.MustParseAddr("10.0.0.5")},
		"hub.test":    {netip.MustParseAddr("1.1.1.1"), netip.MustParseAddr("9.9.9.9")},
	}})
	resolve := func(host string) ([]netip.Addr, error) {
		t.Helper()
		s.Invalidate("w")
		return s.ResolveWorkspace(t.Context(), "w", host)
	}
	addrs, err := resolve("public.test")
	if err != nil || !slices.Equal(addrs, []netip.Addr{netip.MustParseAddr("1.1.1.1"), netip.MustParseAddr("2606:4700::1111")}) {
		t.Fatalf("public = %v, %v", addrs, err)
	}
	for _, host := range []string{"mixed.test", "hub.test", "10.0.0.5", "::ffff:10.0.0.5", "127.0.0.1", "169.254.169.254"} {
		if addrs, err := resolve(host); !errors.Is(err, ErrNotAllowed) || addrs != nil {
			t.Errorf("%s = %v, %v", host, addrs, err)
		}
	}
	private = true
	if addrs, err := resolve("mixed.test"); err != nil || len(addrs) != 2 {
		t.Errorf("mixed with private targets = %v, %v", addrs, err)
	}
	if addrs, err := resolve("127.0.0.1"); !errors.Is(err, ErrNotAllowed) {
		t.Errorf("loopback with private targets = %v, %v", addrs, err)
	}
	// The resolver retires the workspace's clients while it answers: a policy change during DNS refuses.
	if addrs, err := resolve("retired.test"); !errors.Is(err, ErrNotAllowed) {
		t.Errorf("retired during resolution = %v, %v", addrs, err)
	}
}

func TestS11_EGR_4_DialWorkspaceAddr(t *testing.T) {
	t.Parallel()
	var private bool
	s := newService(func(context.Context, string) (bool, error) { return private, nil }, nil,
		withNetwork(net.DefaultResolver, func() ([]net.Addr, error) { return nil, nil }))
	s.testHooks.Store(&resolverOverrides{loopback: true})
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	accepted := make(chan struct{}, 2)
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			accepted <- struct{}{}
			_ = conn.Close()
		}
	}()
	target := listener.Addr().(*net.TCPAddr).AddrPort()
	if conn, err := s.DialWorkspaceAddr(t.Context(), "w", target); !errors.Is(err, ErrNotAllowed) || conn != nil {
		t.Fatalf("loopback without private targets: %v", err)
	}
	private = true
	s.Invalidate("w")
	conn, err := s.DialWorkspaceAddr(t.Context(), "w", target)
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.Close()
	select {
	case <-accepted:
	case <-time.After(10 * time.Second):
		t.Fatal("the permitted connection did not arrive")
	}
	select {
	case <-accepted:
		t.Fatal("the refused dial reached the listener")
	default:
	}
}
