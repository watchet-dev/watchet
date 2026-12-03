package proto

import (
	"net/netip"
	"net/url"
	"strings"
)

var tailnet = netip.MustParsePrefix("100.64.0.0/10")

// PlainAllowed permits plain transport on loopback, private and Tailscale hosts.
func PlainAllowed(u *url.URL) bool {
	if u == nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if ip, err := netip.ParseAddr(host); err == nil {
		ip = ip.Unmap()
		return ip.IsLoopback() || ip.IsPrivate() || tailnet.Contains(ip)
	}
	prefix, ok := strings.CutSuffix(host, ".ts.net")
	return host == "localhost" || ok && prefix != "" && !strings.HasSuffix(prefix, ".")
}
