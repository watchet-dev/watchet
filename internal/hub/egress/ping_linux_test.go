//go:build linux

package egress

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"syscall"
	"testing"
)

// TestS11_EGR_4_DialPing opens only an unprivileged ICMP datagram socket without SO_BROADCAST, connected to a
// permitted address; a refused address gets no socket.
func TestS11_EGR_4_DialPing(t *testing.T) {
	t.Parallel()
	var private bool
	s := newService(func(context.Context, string) (bool, error) { return private, nil }, nil,
		withNetwork(net.DefaultResolver, func() ([]net.Addr, error) { return nil, nil }))
	s.testHooks.Store(&resolverOverrides{loopback: true})
	for _, refused := range []string{"127.0.0.1", "10.0.0.5", "192.0.2.1", "169.254.169.254", "255.255.255.255"} {
		if conn, err := s.DialPing(t.Context(), "w", netip.MustParseAddr(refused)); !errors.Is(err, ErrNotAllowed) && !errors.Is(err, ErrPingUnavailable) || conn != nil {
			t.Fatalf("%s: %v", refused, err)
		}
	}
	if !PingAvailable() {
		t.Skip("this machine has no unprivileged ICMP sockets (net.ipv4.ping_group_range)")
	}
	private = true
	s.Invalidate("w")
	for _, target := range []string{"127.0.0.1", "::1"} {
		conn, err := s.DialPing(t.Context(), "w", netip.MustParseAddr(target))
		if err != nil {
			t.Fatalf("%s: %v", target, err)
		}
		raw, err := conn.SyscallConn()
		if err != nil {
			t.Fatal(err)
		}
		var kind, protocol, broadcast int
		if err := raw.Control(func(fd uintptr) {
			kind, _ = syscall.GetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_TYPE)
			protocol, _ = syscall.GetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_PROTOCOL)
			broadcast, _ = syscall.GetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_BROADCAST)
		}); err != nil {
			t.Fatal(err)
		}
		wantProtocol := syscall.IPPROTO_ICMP
		if netip.MustParseAddr(target).Is6() {
			wantProtocol = syscall.IPPROTO_ICMPV6
		}
		// The kernel reports no peer for a connected ping socket (its port is 0); the identifier is the local port.
		local, _ := conn.LocalAddr().(*net.UDPAddr)
		if kind != syscall.SOCK_DGRAM || protocol != wantProtocol || broadcast != 0 || local == nil || local.Port == 0 {
			t.Errorf("%s: socket type %d protocol %d broadcast %d local %v", target, kind, protocol, broadcast, local)
		}
		_ = conn.Close()
	}
}

// TestS11_PNG_3_PingSocketErrors tells a hub without ping sockets from one without IPv6 ping sockets.
func TestS11_PNG_3_PingSocketErrors(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		err      error
		v6, v4ok bool
		want     error
	}{
		{syscall.EACCES, false, false, ErrPingUnavailable},
		{syscall.EACCES, true, false, ErrPingUnavailable},
		{syscall.EAFNOSUPPORT, true, true, ErrPingIPv6Unavailable},
		{syscall.EPROTONOSUPPORT, true, true, ErrPingIPv6Unavailable},
		{syscall.EAFNOSUPPORT, false, true, ErrPingUnavailable},
		{syscall.EMFILE, true, true, syscall.EMFILE},
	} {
		if got := pingSocketError(tc.err, tc.v6, func() bool { return tc.v4ok }); !errors.Is(got, tc.want) {
			t.Errorf("%v v6=%v v4=%v: %v, want %v", tc.err, tc.v6, tc.v4ok, got, tc.want)
		}
	}
}
