//go:build linux

package egress

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"os"
	"syscall"
)

// DialPing opens an unprivileged ICMP datagram socket and connects it to addr once the workspace's current
// policy allows it (S11-EGR-4). It is never a raw socket and never gets SO_BROADCAST, so it needs no capability:
// the kernel lets the groups in net.ipv4.ping_group_range open it, sets the echo identifier to the socket's
// port, and delivers only replies that carry it. IP_RECVERR turns an ICMP error for a sent request into an
// error of the next read.
func (s *Service) DialPing(ctx context.Context, id string, addr netip.Addr) (*net.UDPConn, error) {
	addr = addr.Unmap().WithZone("")
	if !addr.IsValid() {
		return nil, ErrNotAllowed
	}
	family, proto, level, recverr := syscall.AF_INET6, syscall.IPPROTO_ICMPV6, syscall.IPPROTO_IPV6, syscall.IPV6_RECVERR
	var peer syscall.Sockaddr = &syscall.SockaddrInet6{Addr: addr.As16()}
	if addr.Is4() {
		family, proto, level, recverr = syscall.AF_INET, syscall.IPPROTO_ICMP, syscall.IPPROTO_IP, syscall.IP_RECVERR
		peer = &syscall.SockaddrInet4{Addr: addr.As4()}
	}
	fd, err := syscall.Socket(family, syscall.SOCK_DGRAM|syscall.SOCK_CLOEXEC, proto)
	if err != nil {
		return nil, pingSocketError(err, addr.Is6(), PingAvailable)
	}
	file := os.NewFile(uintptr(fd), "ping")
	defer func() { _ = file.Close() }()
	if err := syscall.SetsockoptInt(fd, level, recverr, 1); err != nil {
		return nil, err
	}
	clients, err := s.permit(ctx, id, addr)
	if err != nil {
		return nil, err
	}
	if err := syscall.Connect(fd, peer); err != nil {
		return nil, err
	}
	packets, err := net.FilePacketConn(file)
	if err != nil {
		return nil, err
	}
	conn, ok := packets.(*net.UDPConn)
	if !ok || clients.retired.Load() {
		_ = packets.Close()
		return nil, ErrNotAllowed
	}
	return conn, nil
}

// PingAvailable reports whether the hub can open an unprivileged IPv4 ICMP socket (S11-VAL-5).
func PingAvailable() bool {
	fd, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_DGRAM|syscall.SOCK_CLOEXEC, syscall.IPPROTO_ICMP)
	if err != nil {
		return false
	}
	_ = syscall.Close(fd)
	return true
}

// pingSocketError maps the errors of a socket the kernel does not let this process open to ErrPingUnavailable:
// a group outside net.ipv4.ping_group_range (EACCES), a seccomp or LSM refusal (EPERM), or a kernel without
// ping sockets or without the address family. An IPv6 socket refused while an IPv4 one opens is
// ErrPingIPv6Unavailable, and the check does not move to an IPv4 address (S11-PNG-3).
func pingSocketError(err error, v6 bool, v4 func() bool) error {
	for _, unavailable := range []syscall.Errno{
		syscall.EACCES, syscall.EPERM, syscall.EPROTONOSUPPORT, syscall.EAFNOSUPPORT, syscall.ESOCKTNOSUPPORT,
	} {
		if errors.Is(err, unavailable) {
			if v6 && v4() {
				return ErrPingIPv6Unavailable
			}
			return ErrPingUnavailable
		}
	}
	return err
}
