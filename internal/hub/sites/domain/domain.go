// Package domain asks domain registries when a registration expires: RDAP where the IANA bootstrap names a
// server, WHOIS over port 43 where it does not.
package domain

import (
	"net/netip"
	"strings"
	"time"
)

// State is what the registry said about a name.
type State string

const (
	// Registered names a registration; Expires is zero when the registry publishes no date.
	Registered State = "registered"
	// Absent means the registry does not know the name.
	Absent State = "absent"
	// NoService means the zone has neither RDAP nor WHOIS.
	NoService State = "no_service"
	// NotPublic means IANA does not list the name's TLD.
	NotPublic State = "not_public"
	// Failed means no answer could be read; Error says why.
	Failed State = "failed"
	// Deferred means the server is backing off: nothing was asked, try again later.
	Deferred State = "deferred"
)

// Error codes of a failed lookup.
const (
	ErrUnreachable = "unreachable"
	ErrTimeout     = "timeout"
	ErrRateLimited = "rate_limited"
	ErrBadResponse = "bad_response"
)

// Result is one registry answer, reduced to what the hub keeps (S12-SEC-2).
type Result struct {
	State   State
	Expires time.Time
	Source  string
	Error   string
}

func failed(source, code string) Result { return Result{State: Failed, Source: source, Error: code} }

// Special-use and private TLDs: no registry knows them, so they are never asked about (S12-LKP-1).
var specialTLDs = map[string]bool{
	"localhost": true, "local": true, "localdomain": true, "test": true, "example": true, "invalid": true,
	"onion": true, "internal": true, "alt": true, "arpa": true, "lan": true, "home": true, "corp": true,
	"intranet": true, "private": true,
}

// Public reports whether host can belong to the public DNS: it is no single label and not under a special-use or
// private TLD (S22-VAL-6).
func Public(host string) bool {
	i := strings.LastIndexByte(host, '.')
	return i > 0 && !specialTLDs[host[i+1:]]
}

// Candidates returns the names to ask a registry for host, longest first, down to its TLD plus one label. It
// returns nil for an IP literal, a single label, a special-use TLD or a malformed name.
func Candidates(host string) []string {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if _, err := netip.ParseAddr(host); err == nil {
		return nil
	}
	labels := strings.Split(host, ".")
	if len(labels) < 2 || specialTLDs[labels[len(labels)-1]] {
		return nil
	}
	for _, label := range labels {
		if !validLabel(label) {
			return nil
		}
	}
	names := make([]string, 0, len(labels)-1)
	for i := range len(labels) - 1 {
		names = append(names, strings.Join(labels[i:], "."))
	}
	return names
}

func validLabel(label string) bool {
	if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
		return false
	}
	for _, c := range label {
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' {
			return false
		}
	}
	return true
}

// validHost accepts a DNS name a registry referral may point to.
func validHost(host string) bool {
	if len(host) > 253 || !strings.Contains(host, ".") {
		return false
	}
	for label := range strings.SplitSeq(host, ".") {
		if !validLabel(label) {
			return false
		}
	}
	return true
}

var dateLayouts = []string{
	time.RFC3339Nano, "2006-01-02T15:04:05Z0700", "2006-01-02T15:04:05", "2006-01-02 15:04:05",
	"2006-01-02", "2006.01.02", "2006/01/02", "02.01.2006", "02-Jan-2006", "02 Jan 2006",
}

// parseDate reads an expiry date in the formats registries use. A value without a zone is UTC; text after the
// date ("(YYYY-MM-DD)", "UTC") is ignored.
func parseDate(text string) (time.Time, bool) {
	fields := strings.Fields(text)
	tries := []string{strings.TrimSpace(text)}
	for n := min(3, len(fields)); n >= 1; n-- {
		tries = append(tries, strings.Join(fields[:n], " "))
	}
	for _, try := range tries {
		for _, layout := range dateLayouts {
			if t, err := time.Parse(layout, try); err == nil {
				return t.UTC(), true
			}
		}
	}
	return time.Time{}, false
}
