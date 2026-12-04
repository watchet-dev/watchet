package egress

import (
	"context"
	"errors"
	"maps"
	"net"
	"net/netip"
	"net/url"
	"syscall"
	"time"
)

var (
	anyNetwork = netip.MustParsePrefix("0.0.0.0/8")
	carrierNAT = netip.MustParsePrefix("100.64.0.0/10")
	broadcast  = netip.MustParseAddr("255.255.255.255")
	metadata   = netip.MustParseAddr("fd00:ec2::254")
)

type addressSnapshot struct {
	public, machine string
	addrs           map[netip.Addr]struct{}
}

// Dialer checks every resolved address immediately before connecting.
func (s *Service) Dialer(policy Policy) *net.Dialer {
	dialer := s.newDialer()
	dialer.Control = func(_, address string, _ syscall.RawConn) error {
		addrPort, err := netip.ParseAddrPort(address)
		if err != nil || !s.Allows(addrPort.Addr(), policy) {
			return ErrNotAllowed
		}
		return nil
	}
	return dialer
}

// Allows checks a single address against the workspace dial policy.
func (s *Service) Allows(ip netip.Addr, policy Policy) bool {
	ip = ip.Unmap().WithZone("")
	if ip.IsLoopback() {
		hooks := s.testHooks.Load()
		return hooks != nil && hooks.loopback && policy.AllowPrivate
	}
	if !ip.IsValid() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() || ip.IsMulticast() ||
		ip == broadcast || ip == metadata || anyNetwork.Contains(ip) {
		return false
	}
	if policy.AllowPrivate {
		return true
	}
	if ip.IsPrivate() || carrierNAT.Contains(ip) {
		return false
	}
	snapshot := s.addresses.Load()
	public, machine := s.origins()
	if snapshot == nil || snapshot.public != public || snapshot.machine != machine {
		return false
	}
	_, own := snapshot.addrs[ip]
	return !own
}

// RefreshAddresses updates the hub address set at startup, on origin changes,
// and periodically. A failed refresh prevents restricted clients from dialing.
func (s *Service) RefreshAddresses(ctx context.Context) error {
	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()
	public, machine := s.origins()
	addrs, err := s.hubAddresses(ctx, public, machine)
	var next *addressSnapshot
	if err == nil {
		next = &addressSnapshot{public: public, machine: machine, addrs: addrs}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	previous := s.addresses.Swap(next)
	if previous == nil || next == nil || previous.public != next.public || previous.machine != next.machine ||
		!maps.Equal(previous.addrs, next.addrs) {
		s.retireRestrictedLocked()
	}
	return err
}

// OriginsChanged runs right after the hub's public or machine URL changed. It retires the restricted transports
// at once, so no pooled connection to an address that just became the hub's own is reused, and refreshes the
// address set in the background. Until that refresh finishes, restricted dials are refused (see Allows).
func (s *Service) OriginsChanged(warn func(error)) {
	s.mu.Lock()
	s.retireRestrictedLocked()
	s.mu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := s.RefreshAddresses(ctx); err != nil && warn != nil {
			warn(err)
		}
	}()
}

func (s *Service) retireRestrictedLocked() {
	for id, clients := range s.workspaces {
		if !clients.policy.AllowPrivate {
			s.retireWorkspaceLocked(id)
		}
	}
}

func (s *Service) hubAddresses(ctx context.Context, public, machine string) (map[netip.Addr]struct{}, error) {
	interfaces, err := s.interfaces()
	if err != nil {
		return nil, errors.New("egress: could not read interface addresses")
	}
	addrs := make(map[netip.Addr]struct{})
	for _, iface := range interfaces {
		var ip net.IP
		switch a := iface.(type) {
		case *net.IPNet:
			ip = a.IP
		case *net.IPAddr:
			ip = a.IP
		}
		if addr, ok := netip.AddrFromSlice(ip); ok {
			addrs[addr.Unmap()] = struct{}{}
		}
	}
	seen := make(map[string]bool)
	for _, origin := range []string{public, machine} {
		if origin == "" {
			continue
		}
		u, err := url.Parse(origin)
		if err != nil || u.Hostname() == "" {
			return nil, errors.New("egress: invalid hub origin")
		}
		host := u.Hostname()
		if seen[host] {
			continue
		}
		seen[host] = true
		resolved, err := s.lookupHost(ctx, host)
		if err != nil {
			return nil, errors.New("egress: could not resolve hub origin")
		}
		for _, addr := range resolved {
			addrs[addr.Unmap().WithZone("")] = struct{}{}
		}
	}
	return addrs, nil
}
