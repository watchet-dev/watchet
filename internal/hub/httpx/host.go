package httpx

import (
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
)

func peerIP(s string) netip.Addr {
	if address, err := netip.ParseAddrPort(s); err == nil {
		return address.Addr().Unmap()
	}
	if address, err := netip.ParseAddr(s); err == nil {
		return address.Unmap()
	}
	return netip.Addr{}
}

func forwardedIP(peer netip.Addr, lines []string, trusted []netip.Prefix) netip.Addr {
	if !isTrusted(peer, trusted) || len(lines) == 0 {
		return peer
	}
	client := peer
	for line := len(lines) - 1; line >= 0; line-- {
		entries := strings.Split(lines[line], ",")
		for i := len(entries) - 1; i >= 0; i-- {
			address, err := netip.ParseAddr(strings.TrimSpace(entries[i]))
			if err != nil || address.Zone() != "" {
				return peer
			}
			client = address.Unmap()
			if !isTrusted(client, trusted) {
				return client
			}
		}
	}
	return client
}

func isTrusted(ip netip.Addr, trusted []netip.Prefix) bool {
	for _, prefix := range trusted {
		if prefix.Contains(ip) {
			return true
		}
	}
	return false
}

func classifyHost(requestHost, public, machine string, peer netip.Addr) (ok, machineOnly bool) {
	if public == "" {
		return true, false
	}
	// The configured hosts come first: a hub whose public URL is localhost sits behind Docker's port publishing,
	// where the peer is the bridge gateway, not a loopback address.
	ui, _ := url.Parse(public)
	if ui != nil && ui.Host != "" && NormalizeHost(requestHost, ui.Scheme) == ui.Host {
		return true, false
	}
	m, _ := url.Parse(machine)
	if m != nil && m.Host != "" && NormalizeHost(requestHost, m.Scheme) == m.Host {
		return true, true
	}
	if isLoopback(requestHost) {
		return peer.IsLoopback(), false
	}
	return false, false
}

// NormalizeHost canonicalizes an authority for host routing, or returns empty if invalid.
func NormalizeHost(authority, scheme string) string {
	host, port := hostAndPort(authority)
	if host == "" {
		return ""
	}
	if port == "" || scheme == "https" && port == "443" || scheme == "http" && port == "80" {
		return strings.ToLower(host)
	}
	return strings.ToLower(host) + ":" + port
}

func hostAndPort(authority string) (host, port string) {
	if h, p, err := net.SplitHostPort(authority); err == nil {
		n, err := strconv.ParseUint(p, 10, 16)
		if h == "" || err != nil || n == 0 {
			return "", ""
		}
		if strings.HasPrefix(authority, "[") {
			address, err := netip.ParseAddr(h)
			if err != nil || !address.Is6() || address.Zone() != "" {
				return "", ""
			}
			h = "[" + h + "]"
		}
		return h, strconv.FormatUint(n, 10)
	}
	if strings.HasPrefix(authority, "[") && strings.HasSuffix(authority, "]") {
		if address, err := netip.ParseAddr(authority[1 : len(authority)-1]); err == nil && address.Is6() {
			return authority, ""
		}
		return "", ""
	}
	if strings.ContainsAny(authority, ": []/\\@?#\t\r\n") {
		return "", ""
	}
	return authority, ""
}

func isLoopback(host string) bool {
	name, _ := hostAndPort(host)
	if strings.EqualFold(name, "localhost") {
		return true
	}
	ip, err := netip.ParseAddr(strings.Trim(name, "[]"))
	return err == nil && ip.Unmap().IsLoopback()
}
