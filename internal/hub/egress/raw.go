package egress

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"slices"
)

// ErrPingUnavailable means the hub cannot open an unprivileged ICMP socket (S11-EGR-4).
var ErrPingUnavailable = errors.New("egress: ping not available")

// ErrPingIPv6Unavailable means the hub opens IPv4 ICMP sockets but not IPv6 ones, such as with IPv6 turned off.
var ErrPingIPv6Unavailable = errors.New("egress: IPv6 ping not available")

// LookupHost resolves a name once without a policy check, for the save-time check of S11-VAL-4. Test hosts of
// S2-EGR-4 answer first. The caller checks every address with Allows.
func (s *Service) LookupHost(ctx context.Context, host string) ([]netip.Addr, error) {
	return s.lookupHost(ctx, host)
}

// ResolveWorkspace resolves host once and checks every address against the workspace's current policy
// (S11-EGR-3). One refused address refuses the target. TCP and ping checks use only the returned addresses.
func (s *Service) ResolveWorkspace(ctx context.Context, id, host string) ([]netip.Addr, error) {
	clients, err := s.clients(ctx, id)
	if err != nil {
		return nil, err
	}
	var resolved []netip.Addr
	if ip, parseErr := netip.ParseAddr(host); parseErr == nil {
		resolved = []netip.Addr{ip}
	} else if resolved, err = s.lookupHost(ctx, host); err != nil {
		return nil, err
	}
	var unknown error
	addrs := make([]netip.Addr, 0, len(resolved))
	for _, ip := range resolved {
		ip = ip.Unmap().WithZone("")
		if err := s.check(ip, clients.policy); errors.Is(err, ErrNotAllowed) {
			return nil, err
		} else if err != nil {
			unknown = err
		}
		if !slices.Contains(addrs, ip) {
			addrs = append(addrs, ip)
		}
	}
	if unknown != nil {
		return nil, unknown
	}
	if len(addrs) == 0 {
		return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
	}
	if clients.retired.Load() {
		return nil, ErrNotAllowed
	}
	return addrs, nil
}

// DialWorkspaceAddr connects over TCP to one address from ResolveWorkspace through the workspace dialer, whose
// Control hook checks it again. Only the caller's context bounds the connect (S11-EGR-4).
func (s *Service) DialWorkspaceAddr(ctx context.Context, id string, addr netip.AddrPort) (net.Conn, error) {
	clients, err := s.clients(ctx, id)
	if err != nil {
		return nil, err
	}
	dial := s.workspaceDialer(clients)
	dial.Timeout, dial.KeepAlive = 0, -1
	return s.dialCurrent(ctx, clients, dial, "tcp", addr.String())
}

// permit checks one address with the workspace's current policy right before a raw socket uses it.
func (s *Service) permit(ctx context.Context, id string, addr netip.Addr) (*workspaceClients, error) {
	clients, err := s.clients(ctx, id)
	if err != nil {
		return nil, err
	}
	if clients.retired.Load() {
		return nil, ErrNotAllowed
	}
	if err := s.check(addr, clients.policy); err != nil {
		return nil, err
	}
	return clients, nil
}

func (s *Service) clients(ctx context.Context, id string) (*workspaceClients, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.workspaceLocked(ctx, id)
}
