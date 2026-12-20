package egress

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

func TestS1_EGR_2_S1_EGR_3_S1_EGR_4_S1_EGR_7_AddressPolicy(t *testing.T) {
	t.Parallel()
	s := newService(nil, func() (string, string) { return "", "" }, withNetwork(
		net.DefaultResolver,
		func() ([]net.Addr, error) {
			return []net.Addr{&net.IPNet{IP: net.ParseIP("9.9.9.9"), Mask: net.CIDRMask(24, 32)}}, nil
		},
	))
	ctx := context.Background()
	if err := s.RefreshAddresses(ctx); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		addresses []string
		public    bool
		private   bool
	}{
		{addresses: []string{
			"127.1.2.3", "::1", "::ffff:127.0.0.1", "169.254.169.254", "fe80::1%eth0", "fd00:ec2::254",
			"fd20:ce::254", "100.100.100.200", "fd00:c1::a9fe:a9fe", "fd00:a9fe:a9fe::1", "fd00:42::42", "168.63.129.16",
			"0.0.0.0", "0.1.2.3", "::", "224.0.1.1", "ff02::1", "255.255.255.255",
		}},
		{addresses: []string{
			"10.1.1.1", "172.31.0.1", "192.168.1.1", "fc00::1", "fd12::1", "100.100.1.1",
			"::ffff:10.1.1.1", "9.9.9.9",
		}, private: true},
		{addresses: []string{"1.1.1.1", "2606:4700:4700::1111", "172.32.0.1", "100.128.0.1"}, public: true, private: true},
	}
	for _, tc := range cases {
		for _, addr := range tc.addresses {
			t.Run(addr, func(t *testing.T) {
				for allowPrivate, wantAllowed := range map[bool]bool{false: tc.public, true: tc.private} {
					control := s.Dialer(Policy{AllowPrivate: allowPrivate}).Control
					err := control("tcp", net.JoinHostPort(addr, "80"), nil)
					if wantAllowed && err != nil {
						t.Fatalf("allowPrivate=%v: %v", allowPrivate, err)
					}
					if !wantAllowed && (!errors.Is(err, ErrNotAllowed) || err.Error() != "egress: address not allowed") {
						t.Fatalf("allowPrivate=%v: got %v", allowPrivate, err)
					}
				}
			})
		}
	}
}

func TestS1_EGR_3_RefreshOrigins(t *testing.T) {
	t.Parallel()
	public := "https://[2606:4700:4700::1111]"
	s := newService(nil, func() (string, string) { return public, "https://machine.test" }, withNetwork(
		dnsResolver(func() [4]byte { return [4]byte{9, 9, 9, 9} }),
		func() ([]net.Addr, error) { return nil, nil },
	))
	ctx := context.Background()
	refresh := func() {
		t.Helper()
		if err := s.RefreshAddresses(ctx); err != nil {
			t.Fatal(err)
		}
	}
	blocked := func(addr string) bool {
		return errors.Is(s.Dialer(Policy{}).Control("tcp", net.JoinHostPort(addr, "80"), nil), ErrNotAllowed)
	}
	refresh()
	if !blocked("2606:4700:4700::1111") || !blocked("9.9.9.9") || blocked("2606:4700:4700::1001") {
		t.Fatal("initial origins were not reflected in address policy")
	}
	public = "https://[2606:4700:4700::1001]"
	refresh()
	if blocked("2606:4700:4700::1111") || !blocked("2606:4700:4700::1001") {
		t.Fatal("updated origins were not reflected in address policy")
	}
}

// TestS1_EGR_3_OriginsChangedRetiresAtOnce: a URL change retires pooled restricted transports before the
// address refresh finishes, and restricted dials to the new hub address are refused while it runs.
func TestS1_EGR_3_OriginsChangedRetiresAtOnce(t *testing.T) {
	t.Parallel()
	var public atomic.Value
	public.Store("https://[2606:4700:4700::1111]")
	gate := make(chan struct{})
	var paused atomic.Bool
	s := newService(func(context.Context, string) (bool, error) { return false, nil },
		func() (string, string) { return public.Load().(string), "https://machine.test" }, withNetwork(
			dnsResolver(func() [4]byte {
				if paused.Load() {
					<-gate
				}
				return [4]byte{9, 9, 9, 9}
			}),
			func() ([]net.Addr, error) { return nil, nil },
		))
	ctx := context.Background()
	if err := s.RefreshAddresses(ctx); err != nil {
		t.Fatal(err)
	}
	before, err := s.Workspace(ctx, "w")
	if err != nil {
		t.Fatal(err)
	}
	blocked := func(addr string) bool {
		return errors.Is(s.Dialer(Policy{}).Control("tcp", net.JoinHostPort(addr, "80"), nil), ErrNotAllowed)
	}
	paused.Store(true)
	public.Store("https://[2606:4700:4700::1001]")
	done := make(chan error, 1)
	s.OriginsChanged(func(err error) { done <- err })
	if _, err := before.Get("http://example.test/"); !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("pooled transport still used after the URL change: %v", err)
	}
	if after, err := s.Workspace(ctx, "w"); err != nil || after == before {
		t.Fatalf("restricted client not replaced: %v", err)
	}
	if !blocked("2606:4700:4700::1001") {
		t.Fatal("the new hub address was dialable while the refresh ran")
	}
	paused.Store(false)
	close(gate)
	deadline := time.Now().Add(5 * time.Second)
	for blocked("2606:4700:4700::1111") {
		if time.Now().After(deadline) {
			t.Fatal("refresh did not finish")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !blocked("2606:4700:4700::1001") {
		t.Fatal("the new hub address is dialable after the refresh")
	}
	select {
	case err := <-done:
		t.Fatalf("refresh warned: %v", err)
	default:
	}
}

func TestS1_EGR_1_WorkspaceRedirectsCheckConnection(t *testing.T) {
	t.Parallel()
	s := newService(func(context.Context, string) (bool, error) { return false, nil }, nil, withNetwork(
		dnsResolver(func() [4]byte { return [4]byte{10, 0, 0, 5} }),
		func() ([]net.Addr, error) { return nil, nil },
	))
	if err := s.RefreshAddresses(t.Context()); err != nil {
		t.Fatal(err)
	}
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(receiver.Close)
	port := receiver.Listener.Addr().(*net.TCPAddr).Port
	for _, addr := range []string{"127.0.0.1", "::ffff:127.0.0.1"} {
		conn, err := s.Dialer(Policy{AllowPrivate: true}).DialContext(context.Background(), "tcp", netip.AddrPortFrom(netip.MustParseAddr(addr), uint16(port)).String())
		if conn != nil {
			_ = conn.Close()
		}
		if !errors.Is(err, ErrNotAllowed) {
			t.Fatalf("expected connection refusal, got %v", err)
		}
	}
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://blocked.test:"+strconv.Itoa(port), http.StatusFound)
	}))
	t.Cleanup(redirect.Close)
	origin, err := url.Parse(redirect.URL)
	if err != nil {
		t.Fatal(err)
	}
	client, err := s.Workspace(t.Context(), "w")
	if err != nil {
		t.Fatal(err)
	}
	guard := client.Transport
	client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == "initial.test" {
			local := r.Clone(r.Context())
			local.URL.Host = origin.Host
			return s.Hub().Transport.RoundTrip(local)
		}
		return guard.RoundTrip(r)
	})
	resp, err := client.Get("http://initial.test/")
	if resp != nil {
		_ = resp.Body.Close()
	}
	if !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("expected redirect refusal, got %v", err)
	}
	var wrapper *url.Error
	if !errors.As(err, &wrapper) || wrapper.Err.Error() != "egress: address not allowed" {
		t.Fatalf("refusal cause was not sanitized: %v", err)
	}
}

func TestS1_EGR_1_S1_EGR_7_RebindingChecksEachResolvedAddress(t *testing.T) {
	t.Parallel()
	var rebound atomic.Bool
	resolver := dnsResolver(func() [4]byte {
		if rebound.Load() {
			return [4]byte{10, 0, 0, 5}
		}
		return [4]byte{1, 1, 1, 1}
	})
	s := newService(nil, nil, withNetwork(resolver, func() ([]net.Addr, error) { return nil, nil }))
	ctx := context.Background()
	if err := s.RefreshAddresses(ctx); err != nil {
		t.Fatal(err)
	}
	dialer := s.Dialer(Policy{})
	control := dialer.Control
	allowed := errors.New("test stopped permitted dial")
	dialer.Control = func(network, address string, conn syscall.RawConn) error {
		if err := control(network, address, conn); err != nil {
			return err
		}
		if address != "1.1.1.1:443" {
			t.Errorf("unexpected allowed address %s", address)
		}
		return allowed
	}
	for _, want := range []error{allowed, ErrNotAllowed} {
		conn, err := dialer.DialContext(ctx, "tcp4", "rebind.test:443")
		if conn != nil {
			_ = conn.Close()
		}
		if !errors.Is(err, want) {
			t.Fatalf("got %v, want %v", err, want)
		}
		rebound.Store(true)
	}
}

func dnsResolver(answer func() [4]byte) *net.Resolver {
	return &net.Resolver{PreferGo: true, Dial: func(context.Context, string, string) (net.Conn, error) {
		client, server := net.Pipe()
		go func() {
			defer server.Close()
			var size [2]byte
			if _, err := io.ReadFull(server, size[:]); err != nil {
				return
			}
			query := make([]byte, binary.BigEndian.Uint16(size[:]))
			if _, err := io.ReadFull(server, query); err != nil {
				return
			}
			end := 12
			for query[end] != 0 {
				end += 1 + int(query[end])
			}
			end += 5
			response := query[:end:end]
			response[2], response[3] = 0x81, 0x80
			response[10], response[11] = 0, 0
			if binary.BigEndian.Uint16(response[end-4:]) == 1 {
				response[7] = 1
				ip := answer()
				response = append(response, 0xc0, 0x0c, 0, 1, 0, 1, 0, 0, 0, 0, 0, 4)
				response = append(response, ip[:]...)
			}
			binary.BigEndian.PutUint16(size[:], uint16(len(response)))
			_, _ = server.Write(append(size[:], response...))
		}()
		return client, nil
	}}
}

func TestS1_EGR_5_ProxyLimitsAndInvalidate_S1_EGR_6_Hub(t *testing.T) {
	var proxyCalls atomic.Int64
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		proxyCalls.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(proxy.Close)
	t.Setenv("HTTP_PROXY", proxy.URL)
	t.Setenv("NO_PROXY", "")
	states := make(chan http.ConnState, 16)
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	server.Config.ConnState = func(_ net.Conn, state http.ConnState) { states <- state }
	server.Start()
	t.Cleanup(server.Close)
	s := newService(func(context.Context, string) (bool, error) { return false, nil }, nil, withNetwork(
		dnsResolver(func() [4]byte { return [4]byte{10, 0, 0, 5} }),
		func() ([]net.Addr, error) { return nil, nil },
	))
	client, err := s.Workspace(context.Background(), "w")
	if err != nil {
		t.Fatal(err)
	}
	transport := client.Transport.(*workspaceTransport)
	if transport.Proxy != nil || transport.TLSHandshakeTimeout != 5*time.Second ||
		s.Dialer(Policy{}).Timeout != 5*time.Second {
		t.Fatal("workspace transport settings do not match policy")
	}
	if err := client.CheckRedirect(nil, make([]*http.Request, 10)); err != nil {
		t.Fatalf("tenth redirect: %v", err)
	}
	if err := client.CheckRedirect(nil, make([]*http.Request, 11)); err == nil {
		t.Fatal("eleventh redirect permitted")
	}
	if _, err := transport.RoundTrip(testRequest(t, "http://private.test")); !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("workspace reached private address: %v", err)
	}
	if proxyCalls.Load() != 0 {
		t.Fatalf("proxy saw %d requests", proxyCalls.Load())
	}
	resp, err := s.Hub().Get(proxy.URL)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	// Map the permitted test target to the local server to exercise pooling
	// without requiring a globally routed interface on the test machine.
	transport.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return s.HubDialContext(ctx, network, server.Listener.Addr().String())
	}
	resp, err = client.Get("http://permitted.test")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	waitForState(t, states, http.StateIdle)
	s.Invalidate("w")
	waitForState(t, states, http.StateClosed)
	next, err := s.Workspace(context.Background(), "w")
	if err != nil || next == client {
		t.Fatalf("did not replace workspace client: %v", err)
	}
	if _, err := transport.RoundTrip(testRequest(t, "http://example.test")); !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("old transport still usable: %v", err)
	}
}

func waitForState(t *testing.T, states <-chan http.ConnState, want http.ConnState) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	for {
		select {
		case state := <-states:
			if state == want {
				return
			}
		case <-ctx.Done():
			t.Fatalf("connection did not reach %s", want)
		}
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func testRequest(t *testing.T, url string) *http.Request {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	return req
}

func TestS1_EGR_5_InvalidateDuringResolveRefusesDial(t *testing.T) {
	t.Parallel()
	resolving, proceed := make(chan struct{}), make(chan struct{})
	var once sync.Once
	resolver := dnsResolver(func() [4]byte {
		once.Do(func() { close(resolving) })
		<-proceed
		return [4]byte{10, 0, 0, 5}
	})
	policy := func(context.Context, string) (bool, error) { return true, nil }
	s := newService(policy, nil, withNetwork(resolver, func() ([]net.Addr, error) { return nil, nil }))
	client, err := s.Workspace(t.Context(), "w")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	go func() {
		<-resolving
		s.Invalidate("w")
		close(proceed)
	}()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://private.test/", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Do(req)
	if resp != nil {
		_ = resp.Body.Close()
	}
	if !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("got %v, want ErrNotAllowed", err)
	}
}
