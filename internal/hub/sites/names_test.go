package sites

import (
	"context"
	"net"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/sites/probe"
)

// switchedNames is a hub whose name servers can be switched on and off.
type switchedNames struct {
	deadNames
	up atomic.Bool
}

func (n *switchedNames) LookupHost(ctx context.Context, name string) ([]netip.Addr, error) {
	if n.up.Load() {
		n.asked.Add(1)
		return nil, &net.DNSError{Err: "no such host", IsNotFound: true}
	}
	return n.deadNames.LookupHost(ctx, name)
}

func TestS2_RUN_10_SilentNameServersFailTheHealth(t *testing.T) {
	t.Parallel()
	c := clock.NewFake(time.Unix(1_800_000_000, 0))
	network := &switchedNames{}
	online := true
	s := Service{
		dns: probe.NewDNS(clock.Real(), network), names: nameServers{clock: c}, online: func() bool { return online },
		confirm: confirmation{confirm: func(context.Context) bool { return online }},
	}
	fail := func() {
		t.Helper()
		if !s.hubOffline(t.Context(), "timeout", "shop.example.net") {
			t.Fatal("the failed check counts")
		}
	}
	// pass runs the job every 30 seconds for the given time.
	pass := func(d time.Duration) {
		t.Helper()
		for range d / (30 * time.Second) {
			c.Advance(30 * time.Second)
			if err := s.askNameServers(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
	}
	want := func(when string, silent, healthy bool) {
		t.Helper()
		if got := s.names.check(t.Context()) == nil; got != healthy || s.NamesSilent() != silent {
			t.Fatalf("%s: healthy %v, silent %v", when, got, s.NamesSilent())
		}
	}

	pass(5 * time.Minute)
	if network.asked.Load() != 0 {
		t.Fatal("a hub without problems asks its name servers")
	}
	fail()
	pass(2 * time.Minute)
	want("two minutes of silence", true, true)
	pass(30 * time.Second)
	want("longer silence", true, false)

	network.up.Store(true)
	pass(time.Minute)
	want("the first answers", false, false)
	network.up.Store(false)
	pass(30 * time.Second)
	want("silent again", true, false)
	network.up.Store(true)
	pass(2 * time.Minute)
	want("answers for a minute and a half", false, false)
	pass(30 * time.Second)
	want("answers for two minutes", false, true)

	network.up.Store(false)
	fail()
	network.up.Store(true)
	pass(30 * time.Second)
	want("a short silence", false, true)

	network.up.Store(false)
	fail()
	pass(3 * time.Minute)
	online = false
	pass(30 * time.Second)
	want("no connection at all", false, true)
	fail()
	want("a check without a connection", false, true)
}
