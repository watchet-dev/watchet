package egress

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
)

// TestS12_SEC_1_PublicClientIgnoresWorkspacePolicy: hub lookups shared by every workspace reach only public
// addresses, even when every workspace may reach private ones, and an origin change retires the pooled client.
func TestS12_SEC_1_PublicClientIgnoresWorkspacePolicy(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	t.Cleanup(server.Close)
	s := newService(func(context.Context, string) (bool, error) { return true, nil }, nil,
		withNetwork(net.DefaultResolver, func() ([]net.Addr, error) { return nil, nil }))
	ctx := t.Context()
	if err := s.RefreshAddresses(ctx); err != nil {
		t.Fatal(err)
	}
	client := s.Public()
	if _, err := client.Get(server.URL); !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("public client reached loopback: %v", err)
	}
	for _, address := range []string{"127.0.0.1:43", "10.0.0.1:43", "169.254.169.254:43"} {
		if conn, err := s.DialPublic(ctx, "tcp", address); !errors.Is(err, ErrNotAllowed) {
			if conn != nil {
				_ = conn.Close()
			}
			t.Fatalf("public dial reached %s: %v", address, err)
		}
	}
	s.OriginsChanged(nil)
	if _, err := client.Get("http://example.test/"); !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("retired public client still used: %v", err)
	}
	if s.Public() == client {
		t.Fatal("public client was not replaced after the origin change")
	}
}

// TestS15_CH_3_PrivateClient checks the hub channels' client: private networks allowed, loopback refused.
func TestS15_CH_3_PrivateClient(t *testing.T) {
	t.Parallel()
	s := newService(nil, nil, withNetwork(net.DefaultResolver, func() ([]net.Addr, error) { return nil, nil }))
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer srv.Close()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Private().Do(req); !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("loopback = %v, want ErrNotAllowed", err)
	}
	if s.private == nil || !s.private.policy.AllowPrivate {
		t.Fatal("the private client does not allow private targets")
	}
	for _, ip := range []string{"10.1.2.3", "192.168.1.5", "100.64.0.7", "172.18.0.2"} {
		if !s.Allows(netip.MustParseAddr(ip), s.private.policy) {
			t.Errorf("%s refused", ip)
		}
	}
	for _, ip := range []string{"127.0.0.1", "169.254.169.254", "::1"} {
		if s.Allows(netip.MustParseAddr(ip), s.private.policy) {
			t.Errorf("%s allowed", ip)
		}
	}
}
