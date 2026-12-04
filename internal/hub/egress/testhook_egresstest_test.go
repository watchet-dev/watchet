//go:build egresstest

package egress

import (
	"context"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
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
