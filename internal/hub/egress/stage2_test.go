package egress

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"testing"
	"time"
)

func TestS2_EGR_1_Allows(t *testing.T) {
	t.Parallel()
	s := New(nil, nil)
	if err := s.RefreshAddresses(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		ip              string
		public, private bool
	}{
		{"::ffff:127.0.0.1", false, false},
		{"169.254.169.254", false, false},
		{"fd00:ec2::254", false, false},
		{"224.0.0.1", false, false},
		{"0.1.2.3", false, false},
		{"255.255.255.255", false, false},
		{"::", false, false},
		{"10.0.0.1", false, true},
		{"172.16.0.1", false, true},
		{"192.168.0.1", false, true},
		{"fc00::2", false, true},
		{"100.64.0.1", false, true},
		{"203.0.113.17", true, true},
	} {
		ip := netip.MustParseAddr(test.ip)
		if s.Allows(ip, Policy{}) != test.public || s.Allows(ip, Policy{AllowPrivate: true}) != test.private {
			t.Errorf("incorrect policy for %s", ip)
		}
	}
}

func TestS2_EGR_1_EmbeddedIPv4(t *testing.T) {
	t.Parallel()
	s := New(nil, nil)
	if err := s.RefreshAddresses(t.Context()); err != nil {
		t.Fatal(err)
	}
	// 10.0.0.5 = a00:5, 203.0.113.17 = cb00:7111, 169.254.169.254 = a9fe:a9fe, 127.0.0.1 = 7f00:1.
	// Teredo stores the client inverted: ^10.0.0.5 = f5ff:fffa, ^198.51.100.9 = 39cc:9bf6.
	for _, test := range []struct {
		ip              string
		public, private bool
	}{
		{"64:ff9b::a00:5", false, true},
		{"64:ff9b::cb00:7111", true, true},
		{"64:ff9b::a9fe:a9fe", false, false},
		{"64:ff9b:1::a00:5", false, true},
		{"64:ff9b:1:abcd::a00:5", false, true},
		{"64:ff9b:1::cb00:7111", true, true},
		{"2002:a00:5::1", false, true},
		{"2002:cb00:7111::1", true, true},
		{"2002:7f00:1::1", false, false},
		{"::a00:5", false, true},
		{"::cb00:7111", true, true},
		{"::7f00:1", false, false},
		{"2001:0:cb00:7111::f5ff:fffa", false, true},
		{"2001:0:a00:5::39cc:9bf6", false, true},
		{"2001:0:cb00:7111::39cc:9bf6", true, true},
		{"2001:0:a9fe:a9fe::39cc:9bf6", false, false},
		{"2001:db8::1", true, true},
		{"2606:4700::1111", true, true},
		{"203.0.113.17", true, true},
	} {
		ip := netip.MustParseAddr(test.ip)
		if s.Allows(ip, Policy{}) != test.public || s.Allows(ip, Policy{AllowPrivate: true}) != test.private {
			t.Errorf("incorrect policy for %s", ip)
		}
	}
}

func TestS2_EGR_2_ProbeTransportRetirement(t *testing.T) {
	t.Parallel()
	s := New(func(context.Context, string) (bool, error) { return false, nil }, nil)
	for _, retire := range []struct {
		name string
		fn   func()
	}{
		{"invalidate", func() { s.Invalidate("w") }},
		{"close", s.CloseIdleConnections},
		{"origins", func() { s.OriginsChanged(nil) }},
	} {
		t.Run(retire.name, func(t *testing.T) {
			client, err := s.Probe(t.Context(), "w", ProbeOptions{})
			if err != nil {
				t.Fatal(err)
			}
			transport := client.Transport.(*workspaceTransport)
			if !errors.Is(client.CheckRedirect(nil, nil), http.ErrUseLastResponse) || transport.MaxIdleConnsPerHost != 1 ||
				transport.IdleConnTimeout != 30*time.Second || transport.Proxy != nil {
				t.Fatal("incorrect probe transport")
			}
			same, err := s.Probe(t.Context(), "w", ProbeOptions{})
			if err != nil || same != client {
				t.Fatalf("client is not cached: %v", err)
			}
			insecure, err := s.Probe(t.Context(), "w", ProbeOptions{InsecureTLS: true})
			if err != nil || insecure == client {
				t.Fatalf("missing separate insecure client: %v", err)
			}
			retire.fn()
			for _, retired := range []*http.Client{client, insecure} {
				if _, err := retired.Do(testRequest(t, "http://example.test")); !errors.Is(err, ErrNotAllowed) {
					t.Fatalf("retired client: %v", err)
				}
			}
		})
	}
}

func TestS2_EGR_3_DialWorkspaceRefusesPrivate(t *testing.T) {
	t.Parallel()
	s := New(func(context.Context, string) (bool, error) { return false, nil }, nil)
	c, err := s.DialWorkspace(t.Context(), "w", "tcp", "192.168.1.11:443")
	if c != nil {
		_ = c.Close()
		t.Error("private connection returned")
	}
	if !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("expected refusal, got %v", err)
	}
}
