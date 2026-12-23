package probe

import (
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/watchet-dev/watchet/internal/hub/egress"
)

// How a DNS check compares an answer with the expected records (S22-CMP-1).
const (
	DNSExact    = "exact"
	DNSContains = "contains"
	DNSAbsent   = "absent"
)

const (
	recordA     = "A"
	recordAAAA  = "AAAA"
	recordCNAME = "CNAME"
	recordMX    = "MX"
	recordTXT   = "TXT"
	recordNS    = "NS"
	recordCAA   = "CAA"

	typeCAA dnsmessage.Type = 257

	maxTXT = 2048
	// A mismatch names a few records of each side, long ones cut in the middle: keys and tokens often share both
	// their beginning and their end with the previous value, but not all of both.
	shownRecords   = 3
	shownRunes     = 60
	noRecord       = "no record"
	privateAddress = "private address"
)

var recordTypes = map[string]dnsmessage.Type{
	recordA: dnsmessage.TypeA, recordAAAA: dnsmessage.TypeAAAA, recordCNAME: dnsmessage.TypeCNAME, recordMX: dnsmessage.TypeMX,
	recordTXT: dnsmessage.TypeTXT, recordNS: dnsmessage.TypeNS, recordCAA: typeCAA,
}

// ValidRecordType reports whether a DNS check can ask for records of this type.
func ValidRecordType(kind string) bool { return recordTypes[kind] != 0 }

// ParseRecord brings an expected record to the canonical form an answer is compared in (S22-VAL-3). name
// canonicalizes a DNS name and reports whether it is valid.
func ParseRecord(kind, text string, name func(string) (string, bool)) (string, bool) {
	text = strings.TrimSpace(text)
	switch kind {
	case recordA, recordAAAA:
		ip, err := netip.ParseAddr(text)
		return ip.String(), err == nil && ip.Is4() == (kind == recordA) && ip.Zone() == ""
	case recordCNAME, recordNS:
		return name(text)
	case recordMX:
		return parseMX(text, name)
	case recordTXT:
		if strings.HasPrefix(text, `"`) {
			var ok bool
			if text, ok = unquote(text); !ok {
				return "", false
			}
		}
		return textRecord(text), len(text) <= maxTXT
	case recordCAA:
		return parseCAA(text)
	}
	return "", false
}

func parseMX(text string, name func(string) (string, bool)) (string, bool) {
	fields := strings.Fields(text)
	if len(fields) == 0 || len(fields) > 2 {
		return "", false
	}
	host, ok := name(fields[len(fields)-1])
	if len(fields) == 1 {
		return host, ok
	}
	priority, err := strconv.ParseUint(fields[0], 10, 16)
	if fields[1] == "." {
		host, ok = ".", true
	}
	return mxRecord(uint16(priority), host), ok && err == nil // #nosec G115 -- Parsed as 16 bits.
}

func parseCAA(text string) (string, bool) {
	flags, rest, _ := strings.Cut(text, " ")
	tag, value, found := strings.Cut(strings.TrimSpace(rest), " ")
	critical, err := strconv.ParseUint(flags, 10, 8)
	if err != nil || !found || !validTag(tag) {
		return "", false
	}
	value = strings.TrimSpace(value)
	if strings.HasPrefix(value, `"`) {
		var ok bool
		if value, ok = unquote(value); !ok {
			return "", false
		}
	}
	return caaRecord(byte(critical), tag, value), len(value) <= maxTXT
}

func validTag(tag string) bool {
	return tag != "" && len(tag) <= 15 && !strings.ContainsFunc(tag, func(c rune) bool {
		return (c < '0' || c > '9') && (c < 'a' || c > 'z') && (c < 'A' || c > 'Z')
	})
}

func mxRecord(priority uint16, host string) string {
	return strconv.Itoa(int(priority)) + " " + host
}

func caaRecord(flags byte, tag, value string) string {
	return strconv.Itoa(int(flags)) + " " + strings.ToLower(tag) + " " + quote(value)
}

// textRecord writes a TXT value as it is, or quoted when the plain text would read as something else.
func textRecord(value string) string {
	if value == "" || value[0] == '"' || strings.TrimSpace(value) != value || !printable(value) {
		return quote(value)
	}
	return value
}

func printable(value string) bool {
	return utf8.ValidString(value) && !strings.ContainsFunc(value, func(c rune) bool { return !unicode.IsPrint(c) })
}

// quote writes a character string as a zone file does; bytes of text that is not printable become \DDD.
func quote(value string) string {
	plain := printable(value)
	var b strings.Builder
	b.WriteByte('"')
	for i := range len(value) {
		switch c := value[i]; {
		case c == '"' || c == '\\':
			b.WriteByte('\\')
			b.WriteByte(c)
		case !plain && (c < ' ' || c > '~'):
			fmt.Fprintf(&b, `\%03d`, c)
		default:
			b.WriteByte(c)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// unquote joins the quoted parts of a character string and reads their escapes.
func unquote(text string) (string, bool) {
	var b strings.Builder
	quoted := false
	for i := 0; i < len(text); i++ {
		switch c := text[i]; {
		case c == '"':
			quoted = !quoted
		case !quoted:
			if c != ' ' && c != '\t' {
				return "", false
			}
		case c != '\\':
			b.WriteByte(c)
		case i+3 < len(text) && isDigit(text[i+1]) && isDigit(text[i+2]) && isDigit(text[i+3]):
			value, err := strconv.ParseUint(text[i+1:i+4], 10, 8)
			if err != nil {
				return "", false
			}
			b.WriteByte(byte(value))
			i += 3
		case i+1 < len(text):
			i++
			b.WriteByte(text[i])
		}
	}
	return b.String(), !quoted
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// recordName is a name of an answer in the form of an expected one; bytes no valid name has become \DDD.
func recordName(name dnsmessage.Name) string {
	text := strings.ToLower(name.String())
	if text != "." {
		text = strings.TrimSuffix(text, ".")
	}
	var b strings.Builder
	for i := range len(text) {
		if c := text[i]; c <= ' ' || c > '~' {
			fmt.Fprintf(&b, `\%03d`, c)
		} else {
			b.WriteByte(c)
		}
	}
	return b.String()
}

// sameRecord compares canonical records; an MX record expected without a priority matches any.
func sameRecord(kind, expected, received string) bool {
	return expected == received ||
		kind == recordMX && !strings.Contains(expected, " ") && strings.HasSuffix(received, " "+expected)
}

// splitRecords puts the records of list that have no match in other first and counts them.
func splitRecords(list, other []string, same func(record, other string) bool) ([]string, int) {
	var differ, rest []string
	for _, record := range list {
		if slices.ContainsFunc(other, func(o string) bool { return same(record, o) }) {
			rest = append(rest, record)
		} else {
			differ = append(differ, record)
		}
	}
	return append(differ, rest...), len(differ)
}

// compareRecords returns the error of S22-CMP-2, or "" when the answer is the expected one. hide keeps private
// addresses that were not expected out of the text (S22-SEC-1).
func compareRecords(kind, mode string, expected, received []string, hide bool) string {
	wanted, missing := splitRecords(expected, received, func(e, r string) bool { return sameRecord(kind, e, r) })
	got, unexpected := splitRecords(received, expected, func(r, e string) bool { return sameRecord(kind, e, r) })
	if missing == 0 && (unexpected == 0 || mode == DNSContains) {
		return ""
	}
	for i := range got[:unexpected] {
		if hide && hidden(kind, got[i]) {
			got[i] = privateAddress
		}
	}
	if mode == DNSAbsent {
		return "dns: expected no " + kind + " record; got " + listRecords(got)
	}
	return "dns: expected " + kind + " " + listRecords(wanted) + "; got " + listRecords(got)
}

func hidden(kind, record string) bool {
	if kind != recordA && kind != recordAAAA {
		return false
	}
	ip, err := netip.ParseAddr(record)
	return err != nil || !egress.PublicAddr(ip)
}

func listRecords(records []string) string {
	if len(records) == 0 {
		return noRecord
	}
	shown := make([]string, 0, shownRecords)
	for _, record := range records[:min(shownRecords, len(records))] {
		if text := []rune(record); len(text) > shownRunes {
			half := shownRunes / 2
			record = string(text[:half]) + "…" + string(text[len(text)-half+1:])
		}
		shown = append(shown, record)
	}
	list := strings.Join(shown, ", ")
	if more := len(records) - len(shown); more > 0 {
		list += fmt.Sprintf(" +%d more", more)
	}
	return list
}
