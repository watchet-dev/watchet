package probe

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/netip"
	"slices"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/egress"
)

// fakeNet resolves to fixed addresses and connects over loopback. Its ping "socket" is a UDP socket connected
// to a responder that plays the target, so every reply the probe reads can be scripted.
type fakeNet struct {
	addrs    []netip.Addr
	resolve  error
	dial     func(ctx context.Context, addr netip.AddrPort) (net.Conn, error)
	ping     func(addr netip.Addr) (*net.UDPConn, error)
	resolved atomic.Int32
}

func (f *fakeNet) ResolveWorkspace(context.Context, string, string) ([]netip.Addr, error) {
	f.resolved.Add(1)
	return f.addrs, f.resolve
}

func (f *fakeNet) DialWorkspaceAddr(ctx context.Context, _ string, addr netip.AddrPort) (net.Conn, error) {
	return f.dial(ctx, addr)
}

func (f *fakeNet) DialPing(_ context.Context, _ string, addr netip.Addr) (*net.UDPConn, error) {
	return f.ping(addr)
}

var rawClasses = []string{
	"timeout", "connect: refused", "connect: reset", "connect: unreachable", "connect: failed", "dns: no such host",
	"dns: lookup failed", "egress: address not allowed", "ping: no reply", "ping: failed", PingUnavailable,
	PingIPv6Unavailable, AddressesUnknown,
}

func dialLoopback(ctx context.Context, addr netip.AddrPort) (net.Conn, error) {
	var d net.Dialer
	return d.DialContext(ctx, "tcp", addr.String())
}

func TestS11_TCP_1_ConnectOnly(t *testing.T) {
	t.Parallel()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	received := make(chan int, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
		data, _ := io.ReadAll(conn)
		received <- len(data)
	}()
	port := listener.Addr().(*net.TCPAddr).AddrPort().Port()
	closed := closedPort(t)
	loopback := netip.MustParseAddr("127.0.0.1")
	network := &fakeNet{addrs: []netip.Addr{loopback, loopback}, dial: dialLoopback}
	p := NewTCP(clock.Real(), network)
	res := p.Check(t.Context(), Target{WorkspaceID: "w", Host: "db.example.test", Port: port, Timeout: 5 * time.Second})
	if !res.OK || res.Error != "" || res.StartMS == 0 {
		t.Fatalf("open port = %+v", res)
	}
	select {
	case n := <-received:
		if n != 0 {
			t.Fatalf("the check sent %d bytes", n)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the check kept the connection open")
	}
	// Each address in turn: a refused first address falls through to the open second one.
	refusedFirst := 0
	network.dial = func(ctx context.Context, addr netip.AddrPort) (net.Conn, error) {
		refusedFirst++
		if refusedFirst == 1 {
			return dialLoopback(ctx, netip.AddrPortFrom(addr.Addr(), closed))
		}
		return dialLoopback(ctx, addr)
	}
	if res := p.Check(t.Context(), Target{Host: "db.example.test", Port: port, Timeout: 5 * time.Second}); !res.OK || refusedFirst != 2 {
		t.Fatalf("second address = %+v after %d dials", res, refusedFirst)
	}
	network.dial = dialLoopback
	if res := p.Check(t.Context(), Target{Host: "db.example.test", Port: closed, Timeout: 5 * time.Second}); res.OK || res.Error != "connect: refused" {
		t.Fatalf("closed port = %+v", res)
	}
}

func closedPort(t *testing.T) uint16 {
	t.Helper()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).AddrPort().Port()
	_ = l.Close()
	return port
}

// TestS11_TCP_1_SharesTheTimeout gives a silent first address its share of the timeout, so the second still runs.
func TestS11_TCP_1_SharesTheTimeout(t *testing.T) {
	t.Parallel()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			_ = conn.Close()
		}
	}()
	loopback := netip.MustParseAddr("127.0.0.1")
	var attempts int
	network := &fakeNet{addrs: []netip.Addr{loopback, loopback}, dial: func(ctx context.Context, addr netip.AddrPort) (net.Conn, error) {
		attempts++
		if attempts == 1 {
			<-ctx.Done()
			return nil, ctx.Err()
		}
		return dialLoopback(ctx, addr)
	}}
	port := listener.Addr().(*net.TCPAddr).AddrPort().Port()
	res := NewTCP(clock.Real(), network).Check(t.Context(), Target{Host: "db.example.test", Port: port, Timeout: 5 * time.Second})
	if !res.OK || attempts != 2 {
		t.Fatalf("result %+v after %d attempts", res, attempts)
	}
	network.dial = func(ctx context.Context, _ netip.AddrPort) (net.Conn, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	if res := NewTCP(clock.Real(), network).Check(t.Context(), Target{Host: "db.example.test", Port: 1, Timeout: time.Second}); res.Error != "timeout" {
		t.Fatalf("silent target = %+v", res)
	}
}

func TestS11_ERR_1_ErrorClasses(t *testing.T) {
	t.Parallel()
	dnsMissing := &net.DNSError{Err: "no such host", Name: "internal.example.test", Server: "10.0.0.53:53", IsNotFound: true}
	dnsBroken := &net.DNSError{Err: "server misbehaving", Name: "internal.example.test", Server: "10.0.0.53:53"}
	leaky := &net.OpError{Op: "dial", Net: "tcp", Addr: &net.TCPAddr{IP: net.ParseIP("10.9.8.7"), Port: 22}, Err: errors.New("banner SSH-2.0-OpenSSH_9.6 10.9.8.7")}
	for _, tc := range []struct {
		name            string
		resolve, dial   error
		wantTCP, wantPg string
	}{
		{"guard", egress.ErrNotAllowed, nil, "egress: address not allowed", "egress: address not allowed"},
		{"dns missing", dnsMissing, nil, "dns: no such host", "dns: no such host"},
		{"dns failed", dnsBroken, nil, "dns: lookup failed", "dns: lookup failed"},
		{"refused by the dialer", nil, egress.ErrNotAllowed, "egress: address not allowed", "egress: address not allowed"},
		{"hub addresses unknown", egress.ErrAddressesUnknown, nil, AddressesUnknown, AddressesUnknown},
		{"refused", nil, &net.OpError{Op: "dial", Err: syscall.ECONNREFUSED}, "connect: refused", "connect: refused"},
		{"reset", nil, &net.OpError{Op: "read", Err: syscall.ECONNRESET}, "connect: reset", "connect: reset"},
		{"unreachable", nil, &net.OpError{Op: "dial", Err: syscall.EHOSTUNREACH}, "connect: unreachable", "connect: unreachable"},
		{"other text", nil, leaky, "connect: failed", "ping: failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			network := &fakeNet{
				addrs: []netip.Addr{netip.MustParseAddr("192.0.2.1")}, resolve: tc.resolve,
				dial: func(context.Context, netip.AddrPort) (net.Conn, error) { return nil, tc.dial },
				ping: func(netip.Addr) (*net.UDPConn, error) { return nil, tc.dial },
			}
			if tc.resolve != nil {
				network.addrs = nil
			}
			tcp := NewTCP(clock.Real(), network).Check(t.Context(), Target{Host: "h", Port: 22, Timeout: time.Second})
			ping := NewPing(clock.Real(), network).Check(t.Context(), Target{Host: "h", Timeout: time.Second})
			for _, got := range []struct {
				res  Result
				want string
			}{{tcp, tc.wantTCP}, {ping, tc.wantPg}} {
				if got.res.OK || got.res.Error != got.want || !slices.Contains(rawClasses, got.res.Error) {
					t.Fatalf("got %q, want %q", got.res.Error, got.want)
				}
			}
		})
	}
}

// responder plays a ping target on a UDP socket: script decides what to send back for each request.
type responder struct {
	conn   *net.UDPConn
	script func(req []byte, from netip.AddrPort, send func([]byte, *net.UDPConn))
}

func newResponder(t *testing.T, ip string, script func(req []byte, from netip.AddrPort, send func([]byte, *net.UDPConn))) *responder {
	t.Helper()
	conn, err := net.ListenUDP("udp", net.UDPAddrFromAddrPort(netip.AddrPortFrom(netip.MustParseAddr(ip), 0)))
	if err != nil {
		t.Fatal(err)
	}
	r := &responder{conn: conn, script: script}
	t.Cleanup(func() { _ = conn.Close() })
	go func() {
		buf := make([]byte, 2048)
		for {
			n, from, err := conn.ReadFromUDPAddrPort(buf)
			if err != nil {
				return
			}
			req := append([]byte(nil), buf[:n]...)
			r.script(req, from, func(reply []byte, via *net.UDPConn) {
				if via == nil {
					via = conn
				}
				_, _ = via.WriteToUDPAddrPort(reply, from)
			})
		}
	}()
	return r
}

// dial returns the probe's side: a UDP socket connected to the responder, as a ping socket is to its target.
func (r *responder) dial() func(netip.Addr) (*net.UDPConn, error) {
	return func(netip.Addr) (*net.UDPConn, error) {
		return net.DialUDP("udp", nil, r.conn.LocalAddr().(*net.UDPAddr))
	}
}

// reply turns a request into the reply a target sends, with the identifier the kernel gives the probe's socket.
func echoReplyTo(req []byte, port uint16) []byte {
	out := append([]byte(nil), req...)
	out[0] = echoReply4
	binary.BigEndian.PutUint16(out[4:], port)
	return out
}

func TestS11_PNG_1_PNG_2_MatchesReplies(t *testing.T) {
	t.Parallel()
	stranger, err := net.ListenUDP("udp", net.UDPAddrFromAddrPort(netip.MustParseAddrPort("127.0.0.2:0")))
	if err != nil {
		t.Skip("no second loopback address")
	}
	defer stranger.Close()
	var requests atomic.Int32
	r := newResponder(t, "127.0.0.1", func(req []byte, from netip.AddrPort, send func([]byte, *net.UDPConn)) {
		if requests.Add(1) != 2 {
			return // only the second request is answered, after every kind of reply that must be ignored
		}
		good := echoReplyTo(req, from.Port())
		wrongID := echoReplyTo(req, from.Port()+1)
		wrongSeq := echoReplyTo(req, from.Port())
		binary.BigEndian.PutUint16(wrongSeq[6:], binary.BigEndian.Uint16(req[6:])+7)
		wrongType := echoReplyTo(req, from.Port())
		wrongType[0] = echoReply6
		wrongPayload := echoReplyTo(req, from.Port())
		wrongPayload[len(wrongPayload)-1] ^= 1
		for _, bad := range [][]byte{wrongID, wrongSeq, wrongType, wrongPayload, good[:5], {}, append(good, 0)} {
			send(bad, nil)
		}
		send(good, stranger)
		send(good, nil)
		send(good, nil) // a duplicate counts once
	})
	network := &fakeNet{addrs: []netip.Addr{netip.MustParseAddr("127.0.0.1")}, ping: r.dial()}
	res := NewPing(clock.Real(), network).Check(t.Context(), Target{Host: "router.example.test", Timeout: 3 * time.Second})
	if !res.OK || res.Error != "" || requests.Load() != pingCount {
		t.Fatalf("result %+v after %d requests", res, requests.Load())
	}
	if res.LatencyMS > 1000 {
		t.Fatalf("latency %d ms is not the round trip of the reply", res.LatencyMS)
	}
}

func TestS11_PNG_1_NoReply(t *testing.T) {
	t.Parallel()
	r := newResponder(t, "127.0.0.1", func([]byte, netip.AddrPort, func([]byte, *net.UDPConn)) {})
	network := &fakeNet{addrs: []netip.Addr{netip.MustParseAddr("127.0.0.1")}, ping: r.dial()}
	start := time.Now()
	res := NewPing(clock.Real(), network).Check(t.Context(), Target{Host: "router.example.test", Timeout: time.Second})
	if res.OK || res.Error != "ping: no reply" || time.Since(start) > 5*time.Second {
		t.Fatalf("silent target = %+v", res)
	}
}

// TestS11_PNG_2_BoundedReads stops reading after pingDatagrams datagrams of noise and does not wait for the timeout.
func TestS11_PNG_2_BoundedReads(t *testing.T) {
	t.Parallel()
	r := newResponder(t, "127.0.0.1", func(req []byte, from netip.AddrPort, send func([]byte, *net.UDPConn)) {
		noise := echoReplyTo(req, from.Port()+1)
		for range 2 * pingDatagrams {
			send(noise, nil)
		}
	})
	network := &fakeNet{addrs: []netip.Addr{netip.MustParseAddr("127.0.0.1")}, ping: r.dial()}
	start := time.Now()
	res := NewPing(clock.Real(), network).Check(t.Context(), Target{Host: "router.example.test", Timeout: 20 * time.Second})
	if res.OK || res.Error != "ping: no reply" || time.Since(start) > 10*time.Second {
		t.Fatalf("flooded check = %+v after %s", res, time.Since(start))
	}
}

func TestS11_PNG_1_NextAddressWhenUnreachable(t *testing.T) {
	t.Parallel()
	r := newResponder(t, "127.0.0.1", func(req []byte, from netip.AddrPort, send func([]byte, *net.UDPConn)) {
		send(echoReplyTo(req, from.Port()), nil)
	})
	unreachableAddr := netip.MustParseAddr("2606:4700::1111")
	network := &fakeNet{addrs: []netip.Addr{unreachableAddr, netip.MustParseAddr("127.0.0.1")}}
	var tried []netip.Addr
	network.ping = func(addr netip.Addr) (*net.UDPConn, error) {
		tried = append(tried, addr)
		if addr == unreachableAddr {
			return nil, &net.OpError{Op: "connect", Err: syscall.ENETUNREACH}
		}
		return r.dial()(addr)
	}
	res := NewPing(clock.Real(), network).Check(t.Context(), Target{Host: "router.example.test", Timeout: 3 * time.Second})
	if !res.OK || len(tried) != 2 {
		t.Fatalf("result %+v after %v", res, tried)
	}
	network.ping = func(netip.Addr) (*net.UDPConn, error) { return nil, egress.ErrPingUnavailable }
	if res := NewPing(clock.Real(), network).Check(t.Context(), Target{Host: "router.example.test", Timeout: time.Second}); res.OK || res.Error != PingUnavailable {
		t.Fatalf("without ping sockets = %+v", res)
	}
}

func TestS11_PNG_3_IPv6UnavailableKeepsToIt(t *testing.T) {
	t.Parallel()
	v6 := netip.MustParseAddr("2606:4700::1111")
	network := &fakeNet{addrs: []netip.Addr{v6, netip.MustParseAddr("1.1.1.1")}}
	var tried []netip.Addr
	network.ping = func(addr netip.Addr) (*net.UDPConn, error) {
		tried = append(tried, addr)
		return nil, egress.ErrPingIPv6Unavailable
	}
	res := NewPing(clock.Real(), network).Check(t.Context(), Target{Host: "router.example.test", Timeout: time.Second})
	if res.OK || res.Error != PingIPv6Unavailable || len(tried) != 1 || tried[0] != v6 {
		t.Fatalf("result %+v after %v", res, tried)
	}
	if !Unavailable(AddressesUnknown) || Unavailable(egress.ErrNotAllowed.Error()) || !Unavailable(PingUnavailable) || !Unavailable(PingIPv6Unavailable) || Unavailable("ping: no reply") {
		t.Fatal("Unavailable classes")
	}
}
