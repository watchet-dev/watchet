package probe

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"slices"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/egress"
)

// dnsError is a failed lookup in the words of S22-ERR-1. A server that answered with one is not asked again.
type dnsError string

func (e dnsError) Error() string { return string(e) }

const (
	dnsFailed         dnsError = "dns: lookup failed"
	dnsRefused        dnsError = "dns: query refused"
	dnsAlias          dnsError = "dns: alias not resolved by this server"
	dnsServerNotFound dnsError = "dns: server not found"
)

const (
	// dnsRounds is how often each server may be asked within the timeout, dnsAttempts the least number of queries.
	dnsRounds   = 2
	dnsAttempts = 3
	dnsServers  = 3
	// MaxDNSRecords is how many records a check expects at most.
	MaxDNSRecords = 20
)

// DNSTarget is the validated configuration of one DNS check. An empty Server is the hub's resolver.
type DNSTarget struct {
	WorkspaceID string
	Name        string
	Type        string
	Mode        string
	Records     []string
	Server      string
	Port        uint16
	// Public reports whether a name belongs to the public DNS. The hub's resolver is asked for other names, and
	// followed to them through an alias, only for a workspace with private targets (S22-VAL-6).
	Public  func(name string) bool
	Timeout time.Duration
}

// DNSNetwork reaches the hub's name servers and, under a workspace's egress policy, the ones a user names.
type DNSNetwork interface {
	Resolvers() []netip.AddrPort
	LookupHost(ctx context.Context, host string) ([]netip.Addr, error)
	HubDialContext(ctx context.Context, network, address string) (net.Conn, error)
	AllowPrivate(ctx context.Context, workspaceID string) (bool, error)
	ResolveWorkspace(ctx context.Context, workspaceID, host string) ([]netip.Addr, error)
	DialWorkspace(ctx context.Context, workspaceID, network, address string) (net.Conn, error)
}

// DNS runs record checks.
type DNS struct {
	clock clock.Clock
	net   DNSNetwork
}

// NewDNS constructs a DNS probe.
func NewDNS(c clock.Clock, n DNSNetwork) *DNS { return &DNS{clock: c, net: n} }

// DNSRecords is what a name has now, for the form (S22-API-2). Omitted counts the records left out.
type DNSRecords struct {
	Records []string `json:"records"`
	Omitted int      `json:"omitted"`
	Error   string   `json:"error"`
}

// Check compares the records of a name with the expected ones.
func (p *DNS) Check(ctx context.Context, r DNSTarget) Result {
	start := p.clock.Now()
	result := Result{StartMS: start.UnixMilli()}
	ctx, cancel := context.WithTimeout(ctx, r.Timeout)
	defer cancel()
	records, hide, err := p.lookup(ctx, r)
	result.LatencyMS = latencySince(p.clock, start)
	if err != nil {
		result.Error = dnsErrorText(ctx, err)
		return result
	}
	result.Error = compareRecords(r.Type, r.Mode, r.Records, records, hide)
	result.OK = result.Error == ""
	return result
}

// Records returns the present records of a name that writable accepts as expected ones.
func (p *DNS) Records(ctx context.Context, r DNSTarget, writable func(record string) bool) DNSRecords {
	ctx, cancel := context.WithTimeout(ctx, r.Timeout)
	defer cancel()
	records, hide, err := p.lookup(ctx, r)
	if err != nil {
		return DNSRecords{Records: []string{}, Error: dnsErrorText(ctx, err)}
	}
	kept := slices.DeleteFunc(slices.Clone(records), func(record string) bool {
		return hide && hidden(r.Type, record) || !writable(record)
	})
	kept = kept[:min(len(kept), MaxDNSRecords)]
	return DNSRecords{Records: append([]string{}, kept...), Omitted: len(records) - len(kept)}
}

// dnsErrorText gives a failed lookup one of the classes of S22-ERR-1.
func dnsErrorText(ctx context.Context, err error) string {
	var failure dnsError
	if errors.As(err, &failure) {
		return failure.Error()
	}
	return rawError(ctx, err, dnsFailed.Error())
}

type dialDNS func(ctx context.Context, network, address string) (net.Conn, error)

// lookup returns the records and whether private addresses among them must stay hidden: the ones only the hub's own
// resolver knows, from a workspace that may not reach them.
func (p *DNS) lookup(ctx context.Context, r DNSTarget) ([]string, bool, error) {
	query, err := newDNSQuery(r.Name, r.Type)
	if err != nil {
		return nil, false, dnsFailed
	}
	if r.Server == "" {
		private, err := p.net.AllowPrivate(ctx, r.WorkspaceID)
		if err != nil {
			return nil, false, err
		}
		if !private {
			if !r.Public(r.Name) {
				return nil, false, egress.ErrNotAllowed
			}
			query.public = r.Public
		}
		records, err := askServers(ctx, query, p.net.Resolvers(), p.net.HubDialContext)
		return records, !private, err
	}
	addrs, err := p.net.ResolveWorkspace(ctx, r.WorkspaceID, r.Server)
	var missing *net.DNSError
	if errors.As(err, &missing) && !missing.IsTimeout {
		return nil, false, dnsServerNotFound
	}
	if err != nil {
		return nil, false, err
	}
	servers := make([]netip.AddrPort, 0, dnsServers)
	for _, addr := range addrs[:min(len(addrs), dnsServers)] {
		servers = append(servers, netip.AddrPortFrom(addr, r.Port))
	}
	records, err := askServers(ctx, query, servers, func(ctx context.Context, network, address string) (net.Conn, error) {
		return p.net.DialWorkspace(ctx, r.WorkspaceID, network, address)
	})
	return records, false, err
}

// askServers asks each server in turn, sharing the time left between the attempts (S22-QRY-2).
func askServers(ctx context.Context, query dnsQuery, servers []netip.AddrPort, dial dialDNS) ([]string, error) {
	var err error
	servers = slices.Clone(servers)
	for left := max(dnsAttempts, dnsRounds*len(servers)); left > 0 && len(servers) > 0 && ctx.Err() == nil; left-- {
		server := servers[0]
		servers = servers[1:]
		attempt, stop := attemptShare(ctx, left)
		var records []string
		records, err = query.ask(attempt, dial, server.String())
		stop()
		var failure dnsError
		switch {
		case err == nil:
			return records, nil
		case errors.Is(err, egress.ErrNotAllowed), errors.Is(err, egress.ErrAddressesUnknown):
			return nil, err
		case !errors.As(err, &failure):
			servers = append(servers, server)
		}
	}
	if err == nil {
		err = ctx.Err()
	}
	return nil, err
}

func attemptShare(ctx context.Context, attempts int) (context.Context, context.CancelFunc) {
	deadline, ok := ctx.Deadline()
	if !ok || attempts <= 1 {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, deadline.Sub(clock.Real().Now())/time.Duration(attempts))
}
