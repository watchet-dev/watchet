package egress

import (
	"bufio"
	"context"
	"net/netip"
	"os"
	"strings"
)

const (
	resolvConf = "/etc/resolv.conf"
	// maxResolvers is how many name servers of resolv.conf are used, as in the C library.
	maxResolvers = 3
	dnsPort      = 53
)

// Resolvers returns the hub's own name servers, read again on each call so a change of the network is picked up
// (S22-QRY-1). They are the hub's configuration, not a workspace target: reach them with HubDialContext.
func (*Service) Resolvers() []netip.AddrPort {
	return readResolvers(resolvConf)
}

// readResolvers reads the nameserver lines of a resolv.conf; without any, the local host answers, as it does for
// Go's own resolver.
func readResolvers(path string) []netip.AddrPort {
	var servers []netip.AddrPort
	if file, err := os.Open(path); err == nil { // #nosec G304 -- A fixed system path; tests pass their own file.
		defer func() { _ = file.Close() }()
		for lines := bufio.NewScanner(file); lines.Scan() && len(servers) < maxResolvers; {
			fields := strings.Fields(lines.Text())
			if len(fields) < 2 || fields[0] != "nameserver" {
				continue
			}
			if ip, err := netip.ParseAddr(fields[1]); err == nil {
				servers = append(servers, netip.AddrPortFrom(ip, dnsPort))
			}
		}
	}
	if len(servers) == 0 {
		servers = []netip.AddrPort{netip.AddrPortFrom(netip.AddrFrom4([4]byte{127, 0, 0, 1}), dnsPort)}
	}
	return servers
}

// AllowPrivate reports whether the workspace may reach private targets under its current policy.
func (s *Service) AllowPrivate(ctx context.Context, id string) (bool, error) {
	clients, err := s.clients(ctx, id)
	if err != nil {
		return false, err
	}
	return clients.policy.AllowPrivate, nil
}
