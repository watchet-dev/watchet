package sites

import (
	"encoding/json"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/sites/domain"
	"github.com/watchet-dev/watchet/internal/hub/sites/probe"
)

const (
	dnsPort = 53
	// maxDNSRecordBytes bounds the stored JSON of the expected records (S22-VAL-2).
	maxDNSRecordBytes = 16384
)

// dnsOnly are the fields every other type refuses (S22-VAL-5).
var dnsOnly = []string{"dns_type", "dns_mode", "dns_records", "dns_server"}

func refuseFields(input Fields, names []string, message string, fields httpx.FieldErrors) {
	for _, name := range names {
		if input[name] != nil {
			addField(fields, name, "not_allowed", message)
		}
	}
}

// dnsTarget validates what a DNS check asks for, whom and what it expects, and returns its canonical name.
func dnsTarget(input Fields, site *Site, rules siteRules, fields httpx.FieldErrors) string {
	site.CheckDomain = false
	refuseFields(input, append([]string{"port"}, httpOnly...), "DNS checks have no port or HTTP settings", fields)
	if site.DNSMode == "" && input["dns_mode"] == nil {
		site.DNSMode = probe.DNSExact
	}
	switch site.DNSMode {
	case probe.DNSExact, probe.DNSContains, probe.DNSAbsent:
	default:
		addField(fields, "dns_mode", "invalid", "expected exact, contains or absent")
	}
	switch {
	case site.DNSType == "":
		addField(fields, "dns_type", "required", "expected a record type")
	case !probe.ValidRecordType(site.DNSType):
		addField(fields, "dns_type", "invalid", "expected A, AAAA, CNAME, MX, TXT, NS or CAA")
	default:
		if code := dnsRecords(input, site); code != "" {
			addField(fields, "dns_records", code, "expected up to 20 records valid for the type")
		}
	}
	resolver := strings.TrimSpace(site.DNSServer) == ""
	server, code := dnsServer(site.DNSServer)
	if code == "" {
		code = guardHost(serverHost(server), rules)
	}
	if code != "" {
		addField(fields, "dns_server", code, "expected a permitted DNS name or IP address with an optional port")
	}
	site.DNSServer = server
	host, code := dnsHost(site.Host)
	// The policy may have changed since the check was saved: only a write of its target is judged again.
	if named := input["host"] != nil || input["dns_server"] != nil; code == "" && named && resolver &&
		!rules.policy.AllowPrivate && !domain.Public(host) {
		code = "not_allowed"
	}
	if code != "" {
		addField(fields, "host", code, "expected a permitted DNS name")
		return ""
	}
	site.Host = host
	return host
}

// dnsHost canonicalizes the name of a DNS check (S22-VAL-1): the rules of rawHost plus underscores, no address.
func dnsHost(text string) (string, string) {
	host := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(text)), ".")
	if host == "" {
		return "", "required"
	}
	if name, ok := recordHost(host); ok {
		return name, ""
	}
	return "", "invalid"
}

// recordHost canonicalizes a name inside a record or the name of a DNS check.
func recordHost(text string) (string, bool) {
	host := strings.TrimSuffix(strings.ToLower(text), ".")
	if _, err := netip.ParseAddr(host); err == nil || len(host) > 1024 {
		return "", false
	}
	ascii, ok := toASCII(host)
	return ascii, ok && dnsName(strings.ReplaceAll(ascii, "_", "x"))
}

// dnsRecords stores the expected records in canonical form, each once (S22-VAL-2, S22-VAL-3).
func dnsRecords(input Fields, site *Site) string {
	if site.DNSMode == probe.DNSAbsent {
		if input["dns_records"] != nil && len(site.DNSRecords) != 0 {
			return "not_allowed"
		}
		site.DNSRecords = []string{}
		return ""
	}
	records := make([]string, 0, len(site.DNSRecords))
	for _, text := range site.DNSRecords {
		record, ok := probe.ParseRecord(site.DNSType, text, recordHost)
		if !ok {
			return "invalid"
		}
		if !slices.Contains(records, record) {
			records = append(records, record)
		}
	}
	encoded, err := json.Marshal(records)
	switch {
	case len(records) == 0:
		return "required"
	case err != nil || len(records) > probe.MaxDNSRecords || len(encoded) > maxDNSRecordBytes:
		return "too_long"
	}
	site.DNSRecords = records
	return ""
}

// dnsServer canonicalizes the server of a DNS check (S22-VAL-4); port 53 is left out.
func dnsServer(text string) (string, string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return "", ""
	}
	name, port := text, uint64(dnsPort)
	if _, err := netip.ParseAddr(text); err != nil && strings.Contains(text, ":") && !strings.HasSuffix(text, "]") {
		host, number, err := net.SplitHostPort(text)
		if err != nil {
			return "", "invalid"
		}
		if port, err = strconv.ParseUint(number, 10, 16); err != nil || port == 0 {
			return "", "invalid"
		}
		if name = host; strings.Contains(host, ":") {
			name = "[" + host + "]"
		}
	}
	host, code := rawHost(name)
	if code != "" {
		return "", "invalid"
	}
	if port == dnsPort {
		return host, ""
	}
	return net.JoinHostPort(host, strconv.FormatUint(port, 10)), ""
}

// serverHost and serverPort split a canonical server.
func serverHost(server string) string {
	host, _, err := net.SplitHostPort(server)
	if _, literal := netip.ParseAddr(server); literal == nil || err != nil {
		return server
	}
	return host
}

func serverPort(server string) uint16 {
	if _, literal := netip.ParseAddr(server); literal != nil {
		if _, number, err := net.SplitHostPort(server); err == nil {
			if port, err := strconv.ParseUint(number, 10, 16); err == nil {
				return uint16(port) // #nosec G115 -- Parsed as 16 bits.
			}
		}
	}
	return dnsPort
}
