package sites

import (
	"bytes"
	"encoding/json"
	"maps"
	"net"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/egress"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/sites/probe"
)

const headerMask = "••••"

// Fields holds supplied write fields until workspace-specific validation runs.
type Fields map[string]json.RawMessage

// Validate defers validation until the workspace policy can be read in the transaction.
func (Fields) Validate() httpx.FieldErrors { return nil }

type allowAddress func(netip.Addr, egress.Policy) bool

const (
	typeHTTP = "http"
	typeTCP  = "tcp"
	typePing = "ping"
	typeDNS  = "dns"
)

// httpOnly are the fields TCP, ping and DNS checks refuse (S11-VAL-3, S22-VAL-5). The domain check rides on the certificate
// target of an HTTPS site, so it is HTTP-only like check_ssl.
var httpOnly = []string{
	"url", "method", "body", "headers", "expected_status", "keyword", "keyword_mode", "conditions",
	"follow_redirects", "tls_skip_verify", "check_ssl", "check_domain",
}

// siteRules is what validateSite checks a write against besides the stored site.
type siteRules struct {
	now    time.Time
	allow  allowAddress
	policy egress.Policy
	// lookup is the resolution of a TCP or ping host or a DNS server made before the transaction (S11-VAL-4).
	lookup HostLookup
	// ping reports whether the hub can open ping sockets (S11-VAL-5); nil means it cannot.
	ping func() bool
}

func validSiteDefaults() Site {
	return Site{
		Type: typeHTTP, Method: "GET", FollowRedirects: true, IntervalS: 60, TimeoutMS: 10000,
		ExpectedStatus: "200-399", KeywordMode: "contains", FailThreshold: 2, Tags: []string{}, CheckDomain: true,
		DNSRecords: []string{}, Conditions: []probe.Condition{},
	}
}

// validateSite rejects reused stored header values when the URL origin differs from savedURL.
func validateSite(input Fields, site Site, savedURL string, headers map[string]string, create bool, rules siteRules) (Site, map[string]string, []string, error) {
	if create {
		site = validSiteDefaults()
	}
	stored := site.Type
	// Decoding writes into the slices, which the caller's site shares.
	site.DNSRecords, site.Conditions = slices.Clone(site.DNSRecords), slices.Clone(site.Conditions)
	var headerJSON json.RawMessage
	errors := httpx.FieldErrors{}
	fields, err := decodeFields(input, siteInputs(&site, &headerJSON), errors)
	if err != nil {
		return Site{}, nil, nil, err
	}
	validateType(site.Type, stored, create, rules.ping, errors)
	var u *url.URL
	target := ""
	if site.Type != typeDNS {
		refuseFields(input, dnsOnly, "only DNS checks have DNS settings", errors)
	}
	switch site.Type {
	case typeHTTP:
		if u = httpTarget(input, &site, rules, errors); u != nil {
			target = u.Hostname()
		}
	case typeTCP, typePing:
		target = rawTarget(input, &site, rules, errors)
	case typeDNS:
		target = dnsTarget(input, &site, rules, errors)
	}
	site.Name = strings.TrimSpace(site.Name)
	if site.Name == "" && create {
		site.Name = target[:min(80, len(target))]
	}
	// An empty name on create is left only by a refused target, whose error comes first.
	switch {
	case len(site.Name) > 80:
		addField(errors, "name", "too_long", "name exceeds 80 bytes")
	case site.Name != "" || !create:
		errors.Add("name", httpx.NameError(site.Name))
	}
	if _, present := input["check_ssl"]; create && !present {
		site.CheckSSL = u != nil && u.Scheme == "https" && !site.InsecureTLS
	}
	if site.CheckSSL && (u != nil && u.Scheme != "https" || site.InsecureTLS) {
		addField(errors, "check_ssl", "invalid", "certificate checking requires HTTPS with verification")
	}
	validateSiteSettings(&site, errors)
	validateMute(errors, site.MutedUntilMS, rules.now, create || input["muted_until_ms"] != nil)
	reused := len(headers) > 0
	if headerJSON != nil && site.Type == typeHTTP {
		headers, reused, err = parseHeaders(headerJSON, headers)
		if err != nil {
			addField(errors, "headers", "invalid", "invalid check headers")
		}
	}
	if reused && u != nil && savedURL != "" {
		if saved, parseErr := url.Parse(savedURL); parseErr != nil || probe.Origin(saved) != probe.Origin(u) {
			addField(errors, "headers", "invalid", "enter header values again when the URL origin changes")
		}
	}
	if len(errors) != 0 {
		return Site{}, nil, nil, validationError(errors)
	}
	return site, headers, fields, nil
}

// validateType keeps a check's type (S11-API-1) and refuses new ping checks on a hub without ping (S11-VAL-5).
func validateType(kind, stored string, create bool, ping func() bool, fields httpx.FieldErrors) {
	switch {
	case !create && kind != stored:
		addField(fields, "type", "not_allowed", "a check keeps its type")
	case kind != typeHTTP && kind != typeTCP && kind != typePing && kind != typeDNS:
		addField(fields, "type", "invalid", "expected http, tcp, ping or dns")
	case create && kind == typePing && (ping == nil || !ping()):
		addField(fields, "type", "ping_unavailable", "ping is not available on this hub")
	}
}

// httpTarget canonicalizes the URL of an HTTP check, which has no host or port of its own (S11-VAL-2).
func httpTarget(input Fields, site *Site, rules siteRules, fields httpx.FieldErrors) *url.URL {
	refuseFields(input, []string{"host", "port"}, "HTTP checks take their target from the URL", fields)
	u, code := canonicalURL(site.URL, rules.allow, rules.policy)
	if code != "" {
		addField(fields, "url", code, "expected a permitted HTTP or HTTPS URL")
		return nil
	}
	site.URL = u.String()
	return u
}

// rawTarget validates the host and port of a TCP or ping check and returns its canonical host
// (S11-VAL-1 to S11-VAL-4).
func rawTarget(input Fields, site *Site, rules siteRules, fields httpx.FieldErrors) string {
	site.CheckDomain = false
	refuseFields(input, httpOnly, "TCP and ping checks have no HTTP settings", fields)
	switch {
	case site.Type == typePing && input["port"] != nil:
		addField(fields, "port", "not_allowed", "ping checks have no port")
	case site.Type == typeTCP && site.Port == nil:
		addField(fields, "port", "required", "expected port 1 to 65535")
	case site.Type == typeTCP && (*site.Port < 1 || *site.Port > 65535):
		addField(fields, "port", "out_of_range", "expected port 1 to 65535")
	}
	host, code := rawHost(site.Host)
	if code == "" {
		code = guardHost(host, rules)
	}
	if code != "" {
		addField(fields, "host", code, "expected a permitted DNS name or IP address")
		return ""
	}
	site.Host = host
	return host
}

// rawHost canonicalizes the host of a TCP or ping check (S11-VAL-1); the code is empty when it is valid.
func rawHost(text string) (string, string) {
	host := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(text)), ".")
	switch {
	case host == "":
		return "", "required"
	case len(host) > 1024:
		return "", "invalid"
	case strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]"):
		ip, err := netip.ParseAddr(host[1 : len(host)-1])
		if err != nil || !ip.Is6() || ip.Zone() != "" {
			return "", "invalid"
		}
		return ip.Unmap().String(), ""
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		if ip.Zone() != "" {
			return "", "invalid"
		}
		return ip.Unmap().String(), ""
	}
	ascii, ok := toASCII(host)
	if !ok || !dnsName(ascii) {
		return "", "invalid"
	}
	return ascii, ""
}

// guardHost checks a TCP or ping host before it is saved (S11-VAL-4): an IP literal itself, a name the
// addresses it resolved to before the transaction. A name that did not resolve passes.
func guardHost(host string, rules siteRules) string {
	var addrs []netip.Addr
	if ip, err := netip.ParseAddr(host); err == nil {
		addrs = []netip.Addr{ip}
	} else if rules.lookup.host == host {
		addrs = rules.lookup.addrs
	}
	for _, ip := range addrs {
		if !rules.allow(ip, rules.policy) {
			return "not_allowed"
		}
	}
	return ""
}

func validateSiteSettings(site *Site, fields httpx.FieldErrors) {
	if site.Method != "GET" && site.Method != "HEAD" && site.Method != "POST" {
		addField(fields, "method", "invalid", "expected GET, HEAD or POST")
	}
	if len(site.Body) > 65536 || site.Method != "POST" && site.Body != "" {
		addField(fields, "body", "invalid", "a POST body may contain up to 64 KiB")
	}
	if len(site.Keyword) > 200 || site.Method == "HEAD" && site.Keyword != "" {
		addField(fields, "keyword", "invalid", "keyword requires GET or POST and at most 200 bytes")
	}
	if site.KeywordMode != "contains" && site.KeywordMode != "not_contains" {
		addField(fields, "keyword_mode", "invalid", "expected contains or not_contains")
	}
	if site.IntervalS < 30 || site.IntervalS > 86400 {
		addField(fields, "interval_s", "out_of_range", "expected 30 to 86400 seconds")
	}
	if site.TimeoutMS < 1000 || site.TimeoutMS > 60000 || site.TimeoutMS/1000 >= site.IntervalS {
		addField(fields, "timeout_ms", "out_of_range", "expected 1000 to 60000 milliseconds and less than the check interval")
	}
	if site.FailThreshold < 1 || site.FailThreshold > 10 {
		addField(fields, "fail_threshold", "out_of_range", "expected 1 to 10 failures")
	}
	if site.LatencyThresholdMS != 0 && (site.LatencyThresholdMS < 100 || site.LatencyThresholdMS > 60000 ||
		site.LatencyThresholdMS > site.TimeoutMS) {
		addField(fields, "latency_threshold_ms", "out_of_range", "expected zero or 100 to 60000 milliseconds within the timeout")
	}
	validateConditions(site.Conditions, site.Method, fields)
	status, err := probe.ParseStatusSet(site.ExpectedStatus)
	if err != nil {
		addField(fields, "expected_status", "invalid", err.Error())
	} else {
		site.ExpectedStatus = status.String()
	}
	if !normalizeTags(site.Tags) {
		addField(fields, "tags", "invalid", "expected up to ten unique tags of 1 to 32 bytes within 400 encoded bytes")
	}
}

func normalizeTags(tags []string) bool {
	if len(tags) > 10 {
		return false
	}
	seen := make(map[string]bool, len(tags))
	for i, tag := range tags {
		tag = strings.TrimSpace(tag)
		if tag == "" || len(tag) > 32 || seen[tag] {
			return false
		}
		seen[tag], tags[i] = true, tag
	}
	encoded, err := json.Marshal(tags)
	return err == nil && len(encoded) <= 400
}

// siteInputs are the fields of a site's body and where each is decoded.
func siteInputs(site *Site, headers *json.RawMessage) map[string]any {
	return map[string]any{
		"type": &site.Type, "host": &site.Host, "port": &site.Port,
		"name": &site.Name, "url": &site.URL, "method": &site.Method, "body": &site.Body, "headers": headers,
		"interval_s": &site.IntervalS, "timeout_ms": &site.TimeoutMS, "expected_status": &site.ExpectedStatus,
		"keyword": &site.Keyword, "keyword_mode": &site.KeywordMode, "conditions": &site.Conditions,
		"follow_redirects": &site.FollowRedirects, "tls_skip_verify": &site.InsecureTLS, "tags": &site.Tags, "fail_threshold": &site.FailThreshold,
		"latency_threshold_ms": &site.LatencyThresholdMS, "check_ssl": &site.CheckSSL, "check_domain": &site.CheckDomain,
		"muted_until_ms": &site.MutedUntilMS, "group_id": &site.GroupID,
		"dns_type": &site.DNSType, "dns_mode": &site.DNSMode, "dns_records": &site.DNSRecords, "dns_server": &site.DNSServer,
	}
}

// SiteFields are the names a site's body may set (S26-DOC-1).
func SiteFields() []string {
	return slices.Sorted(maps.Keys(siteInputs(new(Site), new(json.RawMessage))))
}

// targetInputs are the fields of a certificate host's body and where each is decoded.
func targetInputs(target *SSLTarget, create bool) map[string]any {
	inputs := map[string]any{
		"enabled": &target.Enabled, "muted_until_ms": &target.MutedUntilMS, "check_domain": &target.CheckDomain,
		"group_id": &target.GroupID, "warn_days": &target.WarnDays,
	}
	if create {
		inputs["host"], inputs["port"] = &target.Host, &target.Port
	}
	return inputs
}

// TargetFields are the names a change of a certificate host may set (S26-DOC-1).
func TargetFields() []string {
	return slices.Sorted(maps.Keys(targetInputs(new(SSLTarget), false)))
}

func decodeFields(input Fields, known map[string]any, fields httpx.FieldErrors) ([]string, error) {
	names := make([]string, 0, len(input))
	for name, raw := range input {
		value, found := known[name]
		if !found {
			return nil, &httpx.Error{Status: 400, Code: "bad_request", Message: "unknown request field"}
		}
		// A decoder writes through a pointer that is set, which the caller's stored value shares, and keeps the fields of
		// an element that the new one leaves out.
		switch pointer := value.(type) {
		case *[]probe.Condition:
			*pointer = nil
		case **int:
			*pointer = nil
		case **int64:
			*pointer = nil
		case **string:
			*pointer = nil
		}
		nullable := name == "muted_until_ms" || name == "group_id" || name == "warn_days"
		decoder := json.NewDecoder(bytes.NewReader(raw))
		// A misspelled key of a condition would leave its value empty, and the condition would compare with that (S23-VAL-1).
		decoder.DisallowUnknownFields()
		if !nullable && bytes.Equal(raw, []byte("null")) || decoder.Decode(value) != nil {
			addField(fields, name, "invalid", "field has the wrong type")
		}
		names = append(names, name)
	}
	slices.Sort(names)
	return names, nil
}

// validateTarget takes warning days above critDays, the common critical threshold, when a write changes them (S23-WRN-1).
func validateTarget(input Fields, target SSLTarget, create bool, now time.Time, critDays int, allow allowAddress, policy egress.Policy) (SSLTarget, []string, error) {
	stored := target.WarnDays
	if create {
		target.Enabled, target.Port, target.CheckDomain = true, 443, true
	}
	known := targetInputs(&target, create)
	fields := httpx.FieldErrors{}
	names, err := decodeFields(input, known, fields)
	if err != nil {
		return SSLTarget{}, nil, err
	}
	if create {
		host, code := canonicalHost(target.Host, allow, policy)
		if code != "" {
			addField(fields, "host", code, "expected a permitted DNS name or IP address")
		} else {
			target.Host = host
		}
		if target.Port < 1 || target.Port > 65535 {
			addField(fields, "port", "out_of_range", "expected port 1 to 65535")
		}
	}
	if own := target.WarnDays; own != nil && (*own < 1 || *own > maxWarnDays || *own <= critDays && (stored == nil || *own != *stored)) {
		addField(fields, "warn_days", "out_of_range", "expected up to 365 days and more than the critical threshold")
	}
	if target.AutoCreated && input["muted_until_ms"] != nil {
		addField(fields, "muted_until_ms", "not_allowed", "mute the linked sites")
	}
	if target.AutoCreated && input["group_id"] != nil {
		addField(fields, "group_id", "not_allowed", "set the group on the linked sites")
	}
	if target.AutoCreated && input["check_domain"] != nil {
		addField(fields, "check_domain", "not_allowed", "set the domain check on the linked sites")
	}
	validateMute(fields, target.MutedUntilMS, now, create || input["muted_until_ms"] != nil)
	if len(fields) != 0 {
		return SSLTarget{}, nil, validationError(fields)
	}
	return target, names, nil
}

func canonicalURL(text string, allow allowAddress, policy egress.Policy) (*url.URL, string) {
	u, err := url.Parse(text)
	if err != nil || !u.IsAbs() || u.User != nil || u.Opaque != "" {
		return nil, "invalid"
	}
	u.Scheme = strings.ToLower(u.Scheme)
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, "invalid"
	}
	host, code := canonicalHost(u.Hostname(), allow, policy)
	if code != "" {
		return nil, code
	}
	port := u.Port()
	if strings.HasSuffix(u.Host, ":") {
		return nil, "invalid"
	}
	if port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 {
			return nil, "invalid"
		}
		port = strconv.FormatUint(n, 10)
	}
	u.Host = host
	if strings.Contains(host, ":") {
		u.Host = "[" + host + "]"
	}
	defaultPort := u.Scheme == "http" && port == "80" || u.Scheme == "https" && port == "443"
	if port != "" && !defaultPort {
		u.Host = net.JoinHostPort(host, port)
	}
	u.Fragment, u.RawFragment = "", ""
	if len(u.String()) > 2048 {
		return nil, "too_long"
	}
	return u, ""
}

func canonicalHost(host string, allow allowAddress, policy egress.Policy) (string, string) {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if ip, err := netip.ParseAddr(host); err == nil {
		if ip.Zone() != "" {
			return "", "invalid"
		}
		if !allow(ip, policy) {
			return "", "not_allowed"
		}
		return ip.Unmap().String(), ""
	}
	if !dnsName(host) {
		return "", "invalid"
	}
	return host, ""
}

// dnsName reports whether host follows the DNS name rules of S2-VAL-1: at most 253 bytes of lower-case
// letter-digit-hyphen labels of 1 to 63 bytes.
func dnsName(host string) bool {
	if len(host) > 253 {
		return false
	}
	for label := range strings.SplitSeq(host, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, c := range label {
			valid := c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-'
			if !valid {
				return false
			}
		}
	}
	return true
}

func validateMute(fields httpx.FieldErrors, stamp *int64, now time.Time, changed bool) {
	if changed && stamp != nil && (*stamp <= now.UnixMilli() || *stamp > now.Add(365*24*time.Hour).UnixMilli()) {
		addField(fields, "muted_until_ms", "out_of_range", "expected a future time within 365 days")
	}
}

func addField(fields httpx.FieldErrors, name, code, message string) {
	if _, exists := fields[name]; !exists {
		fields[name] = httpx.FieldError{Code: code, Message: message}
	}
}

func validationError(fields httpx.FieldErrors) error {
	return &httpx.Error{Status: 400, Code: "validation", Message: "invalid fields", Fields: fields}
}
