package egress

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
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
