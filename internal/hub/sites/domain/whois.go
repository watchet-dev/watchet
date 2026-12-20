package domain

import (
	"bytes"
	"context"
	"net"
	"strings"
	"time"
)

const (
	ianaWHOIS  = "whois.iana.org"
	whoisLimit = 64 << 10
)

// Expiry fields in order of preference: the registry's own date before a registrar's (S12-LKP-3).
var expiryKeys = []string{
	"paid-till", "registry expiry date", "expiration date", "expiry date", "expires", "expires on", "expire",
	"expiration time", "renewal date", "valid until", "registrar registration expiration date",
}

var nameKeys = map[string]bool{"domain": true, "domain name": true, "domain-name": true, "domainname": true}

// Answers for a name the registry does not hold, matched outside comment lines.
var absentMarkers = []string{
	"no match", "not found", "no entries found", "no data found", "no object found", "nothing found",
	"object does not exist", "status: free", "status: available", "is available for registration",
	"returned 0 objects",
}

var rateMarkers = []string{
	"rate limit", "limit exceeded", "too many requests", "too many queries", "try again later", "quota exceeded",
}

type whoisAnswer struct {
	fields map[string]string
	text   string // lower case, comment lines removed, whitespace collapsed
	all    string // lower case with comments, whitespace collapsed
}

func readWHOIS(body []byte) whoisAnswer {
	answer := whoisAnswer{fields: make(map[string]string)}
	var text, all []string
	for line := range strings.Lines(string(body)) {
		line = strings.TrimSpace(line)
		collapsed := strings.ToLower(strings.Join(strings.Fields(line), " "))
		all = append(all, collapsed)
		if strings.HasPrefix(line, "%") || strings.HasPrefix(line, "#") || line == "" {
			continue
		}
		text = append(text, collapsed)
		key, value, found := strings.Cut(line, ":")
		if !found {
			continue
		}
		key = strings.ToLower(strings.Join(strings.Fields(strings.ReplaceAll(key, "_", " ")), " "))
		key = strings.Trim(key, " .[]")
		if _, seen := answer.fields[key]; !seen {
			answer.fields[key] = strings.TrimSpace(value)
		}
	}
	answer.text, answer.all = strings.Join(text, "\n"), strings.Join(all, "\n")
	return answer
}

// echo returns the domain the answer is about, if it names one.
func (a whoisAnswer) echo() string {
	for key, value := range a.fields {
		if nameKeys[key] {
			if fields := strings.Fields(value); len(fields) > 0 {
				return strings.TrimSuffix(strings.ToLower(fields[0]), ".")
			}
		}
	}
	return ""
}

// parseWHOIS reads a registry's WHOIS answer for name (S12-LKP-3). An answer about another name (DENIC answers
// "www.denic.de" with denic.de) means name itself is not registered.
func parseWHOIS(body []byte, name string) Result {
	if len(bytes.TrimSpace(body)) == 0 {
		return failed("whois", ErrRateLimited)
	}
	answer := readWHOIS(body)
	echo := answer.echo()
	other := echo != "" && echo != name
	unreadable := false // an expiry field is there, but its date cannot be read
	for _, key := range expiryKeys {
		value, found := answer.fields[key]
		if !found || value == "" {
			continue
		}
		expires, ok := parseDate(value)
		if !ok {
			unreadable = true
			continue
		}
		if other {
			return Result{State: Absent, Source: "whois"}
		}
		return Result{State: Registered, Expires: expires, Source: "whois"}
	}
	for _, marker := range absentMarkers {
		if strings.Contains(answer.text, marker) {
			return Result{State: Absent, Source: "whois"}
		}
	}
	switch {
	case echo == name && unreadable:
		// Not "no published date": a date the hub cannot read is a failure that keeps the last answer (S12-LKP-6).
		return failed("whois", ErrBadResponse)
	case echo == name:
		return Result{State: Registered, Source: "whois"}
	case other:
		return Result{State: Absent, Source: "whois"}
	}
	for _, marker := range rateMarkers {
		if strings.Contains(answer.all, marker) {
			return failed("whois", ErrRateLimited)
		}
	}
	return failed("whois", ErrBadResponse)
}

// ianaNotListed is how whois.iana.org answers for a TLD it does not list.
const ianaNotListed = "returned 0 objects"

// parseReferral reads the IANA answer for a TLD: whether IANA lists it and the WHOIS server it names. Only
// IANA's own "0 objects" answer means the TLD is not listed; an empty answer is a rate limit and anything else
// unreadable, so a broken answer never marks a zone as not public (S12-LKP-6).
func parseReferral(body []byte) (zone, Result) {
	answer := readWHOIS(body)
	if _, listed := answer.fields["domain"]; listed {
		z := zone{public: true}
		if host := strings.ToLower(strings.TrimSuffix(answer.fields["whois"], ".")); validHost(host) {
			z.whois = host
		}
		return z, Result{}
	}
	switch {
	case strings.Contains(answer.all, ianaNotListed):
		return zone{}, Result{}
	case strings.TrimSpace(string(body)) == "":
		return zone{}, failed("whois", ErrRateLimited)
	default:
		return zone{}, failed("whois", ErrBadResponse)
	}
}

// whois sends one query over port 43 through the public egress dialer and reads up to whoisLimit bytes.
func (c *Client) whois(ctx context.Context, host, query string) ([]byte, string) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	conn, err := c.net.DialPublic(ctx, "tcp", net.JoinHostPort(host, "43"))
	if err != nil {
		return nil, networkError(ctx, err)
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	stop := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Unix(1, 0)) })
	defer stop()
	if err := conn.SetDeadline(deadline); err != nil {
		return nil, ErrUnreachable
	}
	if _, err := conn.Write([]byte(query + "\r\n")); err != nil {
		return nil, networkError(ctx, err)
	}
	body, err := readLimited(conn, whoisLimit)
	if err != nil {
		return nil, readError(ctx, err)
	}
	return body, ""
}
