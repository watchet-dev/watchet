//go:build !linux

package egress

import (
	"context"
	"net"
	"net/netip"
)

// DialPing is available only on Linux, whose unprivileged ICMP sockets need no capability (S11-EGR-4).
func (s *Service) DialPing(context.Context, string, netip.Addr) (*net.UDPConn, error) {
	return nil, ErrPingUnavailable
}

// PingAvailable reports whether the hub can open an unprivileged IPv4 ICMP socket (S11-VAL-5).
func PingAvailable() bool { return false }
