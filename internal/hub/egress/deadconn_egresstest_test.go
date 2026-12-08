//go:build egresstest

package egress

import (
	"context"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// silentProxy forwards TCP to target. After stall, connections already open stop
// carrying bytes in both directions but stay open, like a path whose NAT entry vanished
// without a reset; connections accepted later work normally.
type silentProxy struct {
	listener net.Listener
	target   string
	gen      atomic.Int64
	mu       sync.Mutex
	conns    []net.Conn
}

func newSilentProxy(t *testing.T, target string) *silentProxy {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := &silentProxy{listener: l, target: target}
	t.Cleanup(p.close)
	go p.serve()
	return p
}

func (p *silentProxy) serve() {
	for {
		client, err := p.listener.Accept()
		if err != nil {
			return
		}
		backend, err := net.Dial("tcp", p.target)
		if err != nil {
			_ = client.Close()
			continue
		}
		p.mu.Lock()
		p.conns = append(p.conns, client, backend)
		p.mu.Unlock()
		gen := p.gen.Load()
		go p.pipe(backend, client, gen)
		go p.pipe(client, backend, gen)
	}
}

func (p *silentProxy) pipe(dst, src net.Conn, gen int64) {
	buf := make([]byte, 32<<10)
	for {
		n, err := src.Read(buf)
		if n > 0 && p.gen.Load() == gen {
			if _, werr := dst.Write(buf[:n]); werr != nil {
				return
			}
		}
		if err != nil {
			return
		}
	}
}

func (p *silentProxy) stall() { p.gen.Add(1) }

func (p *silentProxy) close() {
	_ = p.listener.Close()
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, c := range p.conns {
		_ = c.Close()
	}
}

// Not parallel: it shortens the package-wide HTTP/2 health-check timings.
func TestProbeRecoversFromSilentHTTP2Connection(t *testing.T) {
	after, timeout := h2PingAfter, h2PingTimeout
	h2PingAfter, h2PingTimeout = 200*time.Millisecond, 200*time.Millisecond
	t.Cleanup(func() { h2PingAfter, h2PingTimeout = after, timeout })
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	server.EnableHTTP2 = true
	server.StartTLS()
	defer server.Close()
	proxy := newSilentProxy(t, server.Listener.Addr().String())
	_, port, err := net.SplitHostPort(proxy.listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	s := New(func(context.Context, string) (bool, error) { return true, nil }, nil)
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	SetTestHooks(s, TestHooks{
		Loopback: true, Roots: roots,
		Hosts: map[string][]netip.Addr{"example.com": {netip.MustParseAddr("127.0.0.1")}},
	})
	client, err := s.Probe(t.Context(), "w", ProbeOptions{})
	if err != nil {
		t.Fatal(err)
	}
	url := "https://" + net.JoinHostPort("example.com", port)
	check := func() error {
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			t.Fatal(err)
		}
		r, err := client.Transport.RoundTrip(req)
		if err != nil {
			return err
		}
		defer r.Body.Close()
		_, _ = io.Copy(io.Discard, r.Body)
		if r.ProtoMajor != 2 {
			t.Fatalf("fixture did not use HTTP/2: %s", r.Proto)
		}
		return nil
	}
	if err := check(); err != nil {
		t.Fatal(err)
	}
	proxy.stall()
	if err := check(); err == nil {
		t.Fatal("check on the silent connection succeeded")
	}
	if err := check(); err != nil {
		t.Fatalf("check after a timeout reused the silent connection: %v", err)
	}
}
