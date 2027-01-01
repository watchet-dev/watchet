package probe

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net"
	"net/netip"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
)

const (
	resolverBudget = 4 * time.Second
	// resolverHedge is how long the lookup of the target's own name may take before an unrelated name is asked too.
	resolverHedge = 2 * time.Second
	// unrelatedDomain is reserved and always there. The label in front of it is random, so no cache can answer.
	unrelatedDomain = ".example.com"
)

// LookupFailed reports whether a failure may come from looking up the name of the target.
func LookupFailed(text string) bool {
	switch text {
	case "timeout", dnsFailed.Error(), dnsServerNotFound.Error():
		return true
	}
	return false
}

// HubResolves reports whether the hub can look names up at all (S2-RUN-8). An answer for the name itself is enough,
// that it does not exist included. Without one an unrelated name decides, so a broken domain does not read as a
// problem of the hub. A server that only reports failures does not count: a forwarder such as Docker's says SERVFAIL
// when the servers behind it are silent. Its budget is real time, like a socket deadline.
func (p *DNS) HubResolves(ctx context.Context, name string) bool {
	ctx, cancel := clock.WithTimeout(ctx, clock.Real(), resolverBudget)
	defer cancel()
	servers := p.net.Resolvers()
	answers := make(chan bool, 1+len(servers))
	go func() { answers <- p.resolves(ctx, name) }()
	hedge := clock.Real().NewTimer(resolverHedge)
	defer hedge.Stop()
	for waiting, asked := 1, false; waiting > 0; {
		select {
		case answered := <-answers:
			if answered {
				return true
			}
			waiting--
		case <-hedge.C():
		case <-ctx.Done():
			return false
		}
		if !asked {
			asked = true
			waiting += p.askUnrelated(ctx, servers, answers)
		}
	}
	return false
}

// ServersAnswer asks the name servers for a name that no check has (S2-RUN-10).
func (p *DNS) ServersAnswer(ctx context.Context) bool { return p.HubResolves(ctx, unrelatedName()) }

func unrelatedName() string {
	var label [8]byte
	_, _ = rand.Read(label[:])
	return hex.EncodeToString(label[:]) + unrelatedDomain
}

func (p *DNS) resolves(ctx context.Context, name string) bool {
	_, err := p.net.LookupHost(ctx, name)
	var failure *net.DNSError
	return err == nil || errors.As(err, &failure) && failure.IsNotFound
}

// askUnrelated asks every server at once and returns how many answers will come.
func (p *DNS) askUnrelated(ctx context.Context, servers []netip.AddrPort, answers chan<- bool) int {
	query, err := newDNSQuery(unrelatedName(), recordA)
	if err != nil {
		return 0
	}
	for _, server := range servers {
		go func() {
			// One lost packet must not make an outage of a site look like the hub's: it is sent again within the time left.
			_, err := askServers(ctx, query, []netip.AddrPort{server}, p.net.HubDialContext)
			answers <- err == nil
		}()
	}
	return len(servers)
}
