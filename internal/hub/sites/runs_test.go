package sites

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/sites/probe"
	"github.com/watchet-dev/watchet/internal/hub/sites/schedule"
)

// deadNames is a hub whose name servers do not answer.
type deadNames struct {
	probe.DNSNetwork
	asked atomic.Int32
}

func (*deadNames) Resolvers() []netip.AddrPort { return nil }

func (d *deadNames) LookupHost(context.Context, string) ([]netip.Addr, error) {
	d.asked.Add(1)
	return nil, &net.DNSError{Err: "server misbehaving", IsTemporary: true}
}

func TestS2_RUN_8_DeadNameServersAreTheHubsProblem(t *testing.T) {
	t.Parallel()
	http := func(url string) Site { return Site{Type: typeHTTP, URL: url} }
	for _, item := range []struct {
		site    Site
		failure string
		want    bool
	}{
		{http("https://shop.example.net/"), "timeout", true},
		{http("https://shop.example.net/"), "dns: lookup failed", true},
		{http("https://shop.example.net/"), "dns: no such host", false},
		{http("https://shop.example.net/"), "status 503", false},
		{http("https://shop.example.net/"), "connect: refused", false},
		{http("https://1.1.1.1/"), "timeout", false},
		{Site{Type: typeTCP, Host: "db.example.net"}, "timeout", true},
		{Site{Type: typePing, Host: "1.1.1.1"}, "timeout", false},
		{Site{Type: typeDNS, Host: "example.net"}, "connect: refused", true},
		{Site{Type: typeDNS, Host: "example.net", DNSServer: "ns1.example.net"}, "dns: server not found", true},
		{Site{Type: typeDNS, Host: "example.net", DNSServer: "9.9.9.9"}, "timeout", false},
		{Site{Type: typeDNS, Host: "example.net", DNSServer: "9.9.9.9"}, "connect: refused", false},
	} {
		names := &deadNames{}
		s := Service{dns: probe.NewDNS(clock.Real(), names), names: nameServers{clock: clock.Real()}, confirm: confirmation{confirm: func(context.Context) bool { return true }}}
		if got := s.hubOffline(t.Context(), item.failure, resolvedName(item.site, item.failure)); got != item.want {
			t.Errorf("%s %s%s after %q: hub offline = %v", item.site.Type, item.site.URL, item.site.Host, item.failure, got)
		}
		if asked := names.asked.Load() == 1; asked != item.want {
			t.Errorf("%q: name servers asked = %v", item.failure, asked)
		}
	}
}

func TestS2_RUN_2_ConfirmRetryEligibility(t *testing.T) {
	t.Parallel()
	for _, item := range []struct {
		trigger schedule.Trigger
		out     resultOutcome
		want    bool
	}{
		{schedule.Scheduled, resultOutcome{disposition: applied, status: unknown}, true},
		{schedule.Scheduled, resultOutcome{disposition: applied, status: degraded}, true},
		{schedule.Scheduled, resultOutcome{disposition: applied, status: down}, false},
		{schedule.Scheduled, resultOutcome{disposition: storedUncounted, status: up}, false},
		{schedule.Scheduled, resultOutcome{disposition: applied, status: up, check: Check{OK: true}}, false},
		{schedule.CheckNow, resultOutcome{disposition: applied, status: up}, false},
		{schedule.Retry, resultOutcome{disposition: applied, status: up}, false},
	} {
		if got := needsRetry(item.trigger, item.out); got != item.want {
			t.Errorf("retry for %+v = %v", item, got)
		}
	}
}

func TestS2_RUN_3_ConfirmShareAndCancellation(t *testing.T) {
	t.Parallel()
	var callCount atomic.Int64
	entered := make(chan struct{}, 2)
	allow := make(chan struct{})
	group := confirmation{confirm: func(ctx context.Context) bool {
		callCount.Add(1)
		entered <- struct{}{}
		select {
		case <-allow:
			return true
		case <-ctx.Done():
			return false
		}
	}}
	result := make(chan bool, 1)
	go func() { result <- group.online(t.Context()) }()
	<-entered
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if group.online(cancelled) || !errors.Is(cancelled.Err(), context.Canceled) {
		t.Fatal("cancelled waiter was counted as online")
	}
	close(allow)
	if !<-result || callCount.Load() != 1 {
		t.Fatal("in-flight probe did not supply the shared answer")
	}
}

func TestS2_HLT_1_CheckHealth(t *testing.T) {
	t.Parallel()
	c := clock.NewFake(time.Unix(3600, 0))
	s := Service{clock: c, lastScheduled: c.Now(), scopes: map[schedule.Key]checkScope{
		"site:s": {interval: 2 * time.Minute},
	}}
	c.Advance(4 * time.Minute)
	if err := s.checkHealth(t.Context()); err != nil {
		t.Fatal(err)
	}
	c.Advance(time.Millisecond)
	if err := s.checkHealth(t.Context()); err == nil {
		t.Fatal("no recent scheduled completion")
	}
	delete(s.scopes, "site:s")
	if err := s.checkHealth(t.Context()); err != nil {
		t.Fatal(err)
	}
}
