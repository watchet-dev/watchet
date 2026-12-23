//go:build egresstest

package egress

import (
	"context"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"testing"
)

func TestS2_EGR_4_TaggedWorkspaceHooks(t *testing.T) {
	t.Parallel()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/first" {
			http.Redirect(w, r, "/second", http.StatusFound)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	_, port, err := net.SplitHostPort(server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	s := New(func(_ context.Context, ws string) (bool, error) { return ws == "private", nil }, nil)
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	SetTestHooks(s, TestHooks{
		Loopback: true, Roots: roots,
		Hosts: map[string][]netip.Addr{"example.com": {netip.MustParseAddr("127.0.0.1")}},
	})
	if s.Allows(netip.MustParseAddr("127.0.0.1"), Policy{}) || !s.Allows(netip.MustParseAddr("127.0.0.1"), Policy{AllowPrivate: true}) {
		t.Fatal("test loopback did not use the workspace policy")
	}
	if s.RootCAs() != roots {
		t.Fatal("test root pool was not installed")
	}
	address := net.JoinHostPort("example.com", port)
	if c, err := s.DialWorkspace(t.Context(), "public", "tcp", address); !errors.Is(err, ErrNotAllowed) {
		if c != nil {
			_ = c.Close()
		}
		t.Fatalf("workspace dial with restricted policy: %v", err)
	}
	c, err := s.DialWorkspace(t.Context(), "private", "tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	_ = c.Close()

	client, err := s.Probe(t.Context(), "private", ProbeOptions{})
	if err != nil {
		t.Fatal(err)
	}
	response, err := client.Do(testRequest(t, "https://"+address+"/first"))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusFound {
		t.Fatalf("probe followed redirect: %d", response.StatusCode)
	}
}

// A connection that is kept between requests follows its workspace's policy: private addresses need the permission, and
// after a change of the policy nothing more is sent or read.
func TestS19_CON_1_SessionFollowsTheWorkspacePolicy(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	received := make(chan string, 4)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		for chunk := make([]byte, 16); ; {
			n, err := conn.Read(chunk)
			if err != nil {
				close(received)
				return
			}
			received <- string(chunk[:n])
			if _, err := conn.Write([]byte("ok")); err != nil {
				return
			}
		}
	}()
	s := New(func(_ context.Context, ws string) (bool, error) { return ws == "private", nil }, nil)
	SetTestHooks(s, TestHooks{Loopback: true, Hosts: map[string][]netip.Addr{"nas.example.com": {netip.MustParseAddr("127.0.0.1")}}})
	_, port, err := net.SplitHostPort(listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	address := net.JoinHostPort("nas.example.com", port)
	if conn, err := s.DialWorkspaceSession(t.Context(), "public", "tcp", address); !errors.Is(err, ErrNotAllowed) || conn != nil {
		t.Fatalf("a workspace without private targets: %v, %v", conn, err)
	}
	conn, err := s.DialWorkspaceSession(t.Context(), "private", "tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	answer := make([]byte, 2)
	if _, err := conn.Write([]byte("one")); err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(conn, answer); err != nil || <-received != "one" {
		t.Fatalf("before the change: %q, %v", answer, err)
	}
	s.Invalidate("private")
	if _, err := conn.Write([]byte("two")); !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("a write after the change: %v", err)
	}
	if _, err := conn.Read(answer); !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("a read after the change: %v", err)
	}
	if text, open := <-received; open {
		t.Fatalf("the server received %q after the change", text)
	}
}

func TestS2_EGR_2_S2_EGR_5_ProbeTLSModes(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	_, port, err := net.SplitHostPort(server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	portNumber, err := strconv.Atoi(port)
	if err != nil {
		t.Fatal(err)
	}
	s := New(func(_ context.Context, ws string) (bool, error) { return ws == "private", nil }, nil)
	SetTestHooks(s, TestHooks{
		Loopback: true, Roots: x509.NewCertPool(),
		Hosts: map[string][]netip.Addr{"fixture.test": {netip.MustParseAddr("127.0.0.1")}},
	})
	url := "https://" + net.JoinHostPort("fixture.test", port)
	for _, insecure := range []bool{false, true} {
		c, err := s.Probe(t.Context(), "private", ProbeOptions{InsecureTLS: insecure})
		if err != nil {
			t.Fatal(err)
		}
		r, err := c.Do(testRequest(t, url))
		if r != nil {
			_ = r.Body.Close()
		}
		if insecure != (err == nil) {
			t.Fatalf("insecure=%v: %v", insecure, err)
		}
	}
	if _, err := s.InspectTLS(t.Context(), "public", "fixture.test", portNumber); !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("restricted inspection: %v", err)
	}
	state, err := s.InspectTLS(t.Context(), "private", "fixture.test", portNumber)
	if err != nil || len(state.PeerCertificates) == 0 || state.ServerName != "fixture.test" {
		t.Fatalf("inspection state = %v, error = %v", state, err)
	}
	state, err = s.InspectTLS(t.Context(), "private", "127.0.0.1", portNumber)
	if err != nil || state.ServerName != "" {
		t.Fatalf("IP inspection state = %v, error = %v", state, err)
	}
}
