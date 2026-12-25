package egress

import (
	"context"
	"errors"
	"maps"
	"net"
	"net/netip"
	"net/url"
	"slices"
	"syscall"
	"time"
)

var (
	anyNetwork = netip.MustParsePrefix("0.0.0.0/8")
	carrierNAT = netip.MustParsePrefix("100.64.0.0/10")
	broadcast  = netip.MustParseAddr("255.255.255.255")
	nat64      = netip.MustParsePrefix("64:ff9b::/96")
	nat64Local = netip.MustParsePrefix("64:ff9b:1::/48")
	sixToFour  = netip.MustParsePrefix("2002::/16")
	teredo     = netip.MustParsePrefix("2001::/32")
	compatible = netip.MustParsePrefix("::/96")
	translated = netip.MustParsePrefix("::ffff:0:0:0/96")
)

// metadata holds the cloud instance metadata and host agent addresses outside link-local, always refused
// (S1-EGR-2): most sit in ranges a workspace may open (CGNAT, fc00::/7), and all hand out the hub host's
// credentials or configuration.
var metadata = map[netip.Addr]bool{
	netip.MustParseAddr("fd00:ec2::254"):      true, // AWS
	netip.MustParseAddr("fd20:ce::254"):       true, // Google Cloud
	netip.MustParseAddr("100.100.100.200"):    true, // Alibaba Cloud
	netip.MustParseAddr("fd00:c1::a9fe:a9fe"): true, // Oracle Cloud
	netip.MustParseAddr("fd00:a9fe:a9fe::1"):  true, // Akamai (Linode)
	netip.MustParseAddr("fd00:42::42"):        true, // Scaleway
	netip.MustParseAddr("168.63.129.16"):      true, // Azure WireServer
}

// reserved holds the special-purpose ranges refused unless AllowPrivate besides RFC 1918, fc00::/7 and CGNAT
// (S11-EGR-1): IETF protocol assignments, documentation, benchmarking, the 6to4 relay anycast, the reserved
// 240.0.0.0/4, discard-only, ORCHID, SRv6 SIDs and the deprecated site-local prefix. None is a public service.
var reserved = []netip.Prefix{
	carrierNAT,
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("100::/64"),
	netip.MustParsePrefix("2001:2::/48"),
	netip.MustParsePrefix("2001:10::/28"),
	netip.MustParsePrefix("2001:20::/28"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("3fff::/20"),
	netip.MustParsePrefix("5f00::/16"),
	netip.MustParsePrefix("fec0::/10"),
}

type addressSnapshot struct {
	public, machine string
	// local are the addresses of the hub's interfaces, broadcasts the broadcast addresses of their IPv4 subnets
	// (S11-EGR-2).
	local, broadcasts map[netip.Addr]struct{}
	// origins are the resolved addresses of the public and machine URL hosts.
	origins map[netip.Addr]struct{}
}

func (a *addressSnapshot) owns(ip netip.Addr) bool {
	_, local := a.local[ip]
	_, origin := a.origins[ip]
	return local || origin
}

func (a *addressSnapshot) equal(b *addressSnapshot) bool {
	return a.public == b.public && a.machine == b.machine && maps.Equal(a.local, b.local) &&
		maps.Equal(a.broadcasts, b.broadcasts) && maps.Equal(a.origins, b.origins)
}

// Dialer checks every resolved address immediately before connecting.
func (s *Service) Dialer(policy Policy) *net.Dialer {
	dialer := s.newDialer()
	dialer.Control = func(_, address string, _ syscall.RawConn) error {
		addrPort, err := netip.ParseAddrPort(address)
		if err != nil {
			return ErrNotAllowed
		}
		return s.check(addrPort.Addr(), policy)
	}
	return dialer
}

// Allows checks a single address against the workspace dial policy. An IPv6 address that carries an IPv4
// address (NAT64, 6to4, Teredo, IPv4-compatible) is allowed only if each carried IPv4 address is allowed too.
func (s *Service) Allows(ip netip.Addr, policy Policy) bool { return s.check(ip, policy) == nil }

// check is Allows with the reason: ErrNotAllowed for an address the policy refuses, ErrAddressesUnknown for one
// that could be the hub's own while the hub's address set is unknown (S1-EGR-8).
func (s *Service) check(ip netip.Addr, policy Policy) error {
	ip = ip.Unmap().WithZone("")
	var unknown error
	for _, embedded := range embeddedIPv4(ip) {
		if err := s.check(embedded, policy); errors.Is(err, ErrNotAllowed) {
			return err
		} else if err != nil {
			unknown = err
		}
	}
	if ip.IsLoopback() {
		if hooks := s.testHooks.Load(); hooks != nil && hooks.loopback && policy.AllowPrivate {
			return nil
		}
		return ErrNotAllowed
	}
	if neverAllowed(ip) {
		return ErrNotAllowed
	}
	snapshot := s.addresses.Load()
	if snapshot != nil {
		if _, subnet := snapshot.broadcasts[ip]; subnet {
			return ErrNotAllowed
		}
	}
	if policy.AllowPrivate {
		return nil
	}
	if restricted(ip) {
		return ErrNotAllowed
	}
	public, machine := s.origins()
	if snapshot == nil || snapshot.public != public || snapshot.machine != machine {
		return ErrAddressesUnknown
	}
	if snapshot.owns(ip) {
		return ErrNotAllowed
	}
	return unknown
}

// neverAllowed holds the addresses refused with any policy, besides loopback and the hub's subnet broadcasts.
func neverAllowed(ip netip.Addr) bool {
	return !ip.IsValid() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() || ip.IsMulticast() ||
		ip == broadcast || metadata[ip] || anyNetwork.Contains(ip)
}

// restricted holds the ranges refused unless AllowPrivate.
func restricted(ip netip.Addr) bool {
	return ip.IsPrivate() || slices.ContainsFunc(reserved, func(p netip.Prefix) bool { return p.Contains(ip) })
}

// PublicAddr reports whether ip is outside every range the guard refuses without AllowPrivate. The hub's own
// addresses do not matter here: a public one is no secret in a DNS answer (S22-SEC-1).
func PublicAddr(ip netip.Addr) bool {
	ip = ip.Unmap().WithZone("")
	return !ip.IsLoopback() && !neverAllowed(ip) && !restricted(ip) &&
		!slices.ContainsFunc(embeddedIPv4(ip), func(carried netip.Addr) bool { return !PublicAddr(carried) })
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
	case compatible.Contains(ip) && !ip.IsUnspecified() && !ip.IsLoopback(), translated.Contains(ip):
		return []netip.Addr{last}
	}
	return nil
}

// RefreshAddresses updates the hub address set at startup, on origin changes, and periodically. A failed refresh
// keeps what it could not read from the last good set while the origins are the same; without such a set restricted
// clients cannot dial. After a failure the job runs again within seconds (S1-EGR-8).
func (s *Service) RefreshAddresses(ctx context.Context) error {
	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()
	public, machine := s.origins()
	next, err := s.readAddresses(ctx, public, machine, s.addresses.Load())
	s.storeAddresses(next)
	failing := s.failures.Load() != 0
	if err != nil {
		s.failures.Add(1)
	} else {
		s.failures.Store(0)
	}
	if err != nil || failing {
		s.reschedule()
	}
	return err
}

// unknownFailures failed refreshes in a row take about two minutes: a restart or a changed URL settles sooner.
const unknownFailures = 10

// AddressesHealth fails when the hub cannot find out its own addresses. Until it can, every check and message of a
// workspace without private targets is refused and not counted, so nothing else would say that monitoring stopped.
func (s *Service) AddressesHealth(context.Context) error {
	if s.failures.Load() < unknownFailures {
		return nil
	}
	public, machine := s.origins()
	if known := s.addresses.Load(); known != nil && known.public == public && known.machine == machine {
		return nil
	}
	return errors.New("the public or machine URL of the hub does not resolve, so checks and messages are refused")
}

func (s *Service) storeAddresses(next *addressSnapshot) {
	s.mu.Lock()
	defer s.mu.Unlock()
	previous := s.addresses.Swap(next)
	// Without a previous set every restricted dial was refused, so there is no connection to retire. Retiring
	// would fail a check that is still in its DNS lookup as "not allowed", which counts against its site.
	if previous != nil && (next == nil || !previous.equal(next)) {
		s.retireRestrictedLocked()
	}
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

// readAddresses returns the hub's own addresses. A part that cannot be read is taken from last when it was read for
// the same origins, and the error is returned with the set; without it the set is unknown and nil.
func (s *Service) readAddresses(ctx context.Context, public, machine string, last *addressSnapshot) (*addressSnapshot, error) {
	next := &addressSnapshot{public: public, machine: machine}
	var localErr, originErr error
	next.local, next.broadcasts, localErr = s.interfaceAddresses()
	next.origins, originErr = s.originAddresses(ctx, public, machine)
	err := errors.Join(localErr, originErr)
	if err == nil {
		return next, nil
	}
	if last == nil || last.public != public || last.machine != machine {
		return nil, err
	}
	if localErr != nil {
		next.local, next.broadcasts = last.local, last.broadcasts
	}
	if originErr != nil {
		// The host that still resolves may have moved, and its old addresses stay the other host's until that one
		// resolves again.
		maps.Copy(next.origins, last.origins)
	}
	return next, err
}

func (s *Service) interfaceAddresses() (addrs, broadcasts map[netip.Addr]struct{}, err error) {
	interfaces, err := s.interfaces()
	if err != nil {
		return nil, nil, errors.New("egress: could not read interface addresses")
	}
	addrs, broadcasts = make(map[netip.Addr]struct{}), make(map[netip.Addr]struct{})
	for _, iface := range interfaces {
		var ip net.IP
		switch a := iface.(type) {
		case *net.IPNet:
			ip = a.IP
			if last, ok := subnetBroadcast(a); ok {
				broadcasts[last] = struct{}{}
			}
		case *net.IPAddr:
			ip = a.IP
		}
		if addr, ok := netip.AddrFromSlice(ip); ok {
			addrs[addr.Unmap()] = struct{}{}
		}
	}
	return addrs, broadcasts, nil
}

// originAddresses resolves the hosts of the hub's URLs. With an error it returns what the other host resolved to.
func (s *Service) originAddresses(ctx context.Context, public, machine string) (map[netip.Addr]struct{}, error) {
	addrs, seen := make(map[netip.Addr]struct{}), make(map[string]bool)
	var failure error
	for _, origin := range []string{public, machine} {
		if origin == "" {
			continue
		}
		u, err := url.Parse(origin)
		if err != nil || u.Hostname() == "" {
			failure = errors.New("egress: invalid hub origin")
			continue
		}
		host := u.Hostname()
		if seen[host] {
			continue
		}
		seen[host] = true
		resolved, err := s.lookupHost(ctx, host)
		if err != nil {
			failure = errors.New("egress: could not resolve hub origin")
			continue
		}
		for _, addr := range resolved {
			addrs[addr.Unmap().WithZone("")] = struct{}{}
		}
	}
	return addrs, failure
}

// subnetBroadcast returns the broadcast address of an IPv4 interface subnet; /31 and /32 have none.
func subnetBroadcast(network *net.IPNet) (netip.Addr, bool) {
	ip, mask := network.IP.To4(), network.Mask
	if len(mask) == net.IPv6len {
		mask = mask[12:]
	}
	if ip == nil || len(mask) != net.IPv4len {
		return netip.Addr{}, false
	}
	if ones, _ := mask.Size(); ones > 30 {
		return netip.Addr{}, false
	}
	var last [4]byte
	for i := range last {
		last[i] = ip[i] | ^mask[i]
	}
	return netip.AddrFrom4(last), true
}
