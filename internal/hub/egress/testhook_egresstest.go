//go:build egresstest

package egress

import (
	"crypto/x509"
	"net/netip"
	"slices"
	"strings"
)

// TestHooks overrides workspace network fixtures in an egresstest build.
type TestHooks struct {
	Loopback bool
	Roots    *x509.CertPool
	Hosts    map[string][]netip.Addr
}

// SetTestHooks installs the overrides and retires any clients using the old configuration.
func SetTestHooks(s *Service, hooks TestHooks) {
	hosts := make(map[string][]netip.Addr, len(hooks.Hosts))
	for name, ips := range hooks.Hosts {
		hosts[strings.ToLower(strings.TrimSuffix(name, "."))] = slices.Clone(ips)
	}
	s.testHooks.Store(&resolverOverrides{loopback: hooks.Loopback, roots: hooks.Roots, hosts: hosts})
	s.CloseIdleConnections()
}
