package probe

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"sync/atomic"
	"testing"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/watchet-dev/watchet/internal/clock"
)

func (f *fakeDNS) LookupHost(ctx context.Context, _ string) ([]netip.Addr, error) {
	if f.lookup == nil {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return f.lookup()
}

func TestS2_RUN_8_HubResolves(t *testing.T) {
	t.Parallel()
	found := func() ([]netip.Addr, error) { return []netip.Addr{netip.MustParseAddr("1.1.1.1")}, nil }
	missing := func() ([]netip.Addr, error) { return nil, &net.DNSError{Err: "no such host", IsNotFound: true} }
	broken := func() ([]netip.Addr, error) { return nil, &net.DNSError{Err: "server misbehaving", IsTemporary: true} }
	silent := func(string, []byte) [][]byte { return nil }
	failing := always(dnsmessage.Header{RecursionAvailable: true, RCode: dnsmessage.RCodeServerFailure})
	for name, tc := range map[string]struct {
		lookup  func() ([]netip.Addr, error)
		servers []func(string, []byte) [][]byte
		want    bool
	}{
		"the name has an address":                   {found, nil, true},
		"the name does not exist":                   {missing, nil, true},
		"one domain is broken":                      {broken, []func(string, []byte) [][]byte{always(dnsmessage.Header{RecursionAvailable: true, RCode: dnsmessage.RCodeNameError})}, true},
		"the lookup hangs, the second server works": {nil, []func(string, []byte) [][]byte{silent, always(recursive)}, true},
		"the first packet is lost":                  {broken, []func(string, []byte) [][]byte{lossy(always(recursive))}, true},
		"no server answers":                         {nil, []func(string, []byte) [][]byte{silent, silent}, false},
		"a forwarder with nothing behind it":        {broken, []func(string, []byte) [][]byte{failing}, false},
		"no server listens":                         {func() ([]netip.Addr, error) { return nil, errors.New("connection refused") }, nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			network := &fakeDNS{lookup: tc.lookup}
			for _, answer := range tc.servers {
				network.servers = append(network.servers, dnsServer(t, answer))
			}
			if got := NewDNS(clock.Real(), network).HubResolves(t.Context(), "shop.example.net"); got != tc.want {
				t.Errorf("resolves = %v, want %v", got, tc.want)
			}
		})
	}
}

// lossy drops the first query and answers later ones.
func lossy(answer func(string, []byte) [][]byte) func(string, []byte) [][]byte {
	var asked atomic.Int32
	return func(network string, query []byte) [][]byte {
		if asked.Add(1) == 1 {
			return nil
		}
		return answer(network, query)
	}
}
