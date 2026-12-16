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
	nat64      = netip.MustParsePrefix("64:ff9b::/96")
	nat64Local = netip.MustParsePrefix("64:ff9b:1::/48")
	sixToFour  = netip.MustParsePrefix("2002::/16")
	teredo     = netip.MustParsePrefix("2001::/32")
	compatible = netip.MustParsePrefix("::/96")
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

// Allows checks a single address against the workspace dial policy. An IPv6 address that carries an IPv4
// address (NAT64, 6to4, Teredo, IPv4-compatible) is allowed only if each carried IPv4 address is allowed too.
func (s *Service) Allows(ip netip.Addr, policy Policy) bool {
	ip = ip.Unmap().WithZone("")
	for _, embedded := range embeddedIPv4(ip) {
		if !s.Allows(embedded, policy) {
			return false
		}
	}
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

// embeddedIPv4 returns the IPv4 addresses a translator or tunnel would reach for ip. In the local-use NAT64
// prefix the IPv4 address is assumed in the last 32 bits, as in the /96 layout of RFC 6052; a translator
// configured with a shorter prefix places it elsewhere.
func embeddedIPv4(ip netip.Addr) []netip.Addr {
	if !ip.Is6() {
		return nil
	}
	b := ip.As16()
	last := netip.AddrFrom4([4]byte(b[12:16]))
	switch {
	case nat64.Contains(ip), nat64Local.Contains(ip):
		return []netip.Addr{last}
	case sixToFour.Contains(ip):
		return []netip.Addr{netip.AddrFrom4([4]byte(b[2:6]))}
	case teredo.Contains(ip):
		client := [4]byte{^b[12], ^b[13], ^b[14], ^b[15]}
		return []netip.Addr{netip.AddrFrom4([4]byte(b[4:8])), netip.AddrFrom4(client)}
	case compatible.Contains(ip) && !ip.IsUnspecified() && !ip.IsLoopback():
		return []netip.Addr{last}
	}
	return nil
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
	s.retirePublicLocked()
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
