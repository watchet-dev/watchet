package sites

import (
	"bytes"
	"encoding/json"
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

func validSiteDefaults() Site {
	return Site{
		Method: "GET", FollowRedirects: true, IntervalS: 60, TimeoutMS: 10000,
		ExpectedStatus: "200-399", KeywordMode: "contains", FailThreshold: 2, Tags: []string{}, CheckDomain: true,
	}
}

// validateSite rejects reused stored header values when the URL origin differs from savedURL.
func validateSite(input Fields, site Site, savedURL string, headers map[string]string, create bool, now time.Time, allow allowAddress, policy egress.Policy) (Site, map[string]string, []string, error) {
	if create {
		site = validSiteDefaults()
	}
	var headerJSON json.RawMessage
	errors := httpx.FieldErrors{}
	fields, err := decodeFields(input, map[string]any{
		"name": &site.Name, "url": &site.URL, "method": &site.Method, "body": &site.Body, "headers": &headerJSON,
		"interval_s": &site.IntervalS, "timeout_ms": &site.TimeoutMS, "expected_status": &site.ExpectedStatus,
		"keyword": &site.Keyword, "keyword_mode": &site.KeywordMode, "follow_redirects": &site.FollowRedirects,
		"tls_skip_verify": &site.InsecureTLS, "tags": &site.Tags, "fail_threshold": &site.FailThreshold,
		"latency_threshold_ms": &site.LatencyThresholdMS, "check_ssl": &site.CheckSSL, "check_domain": &site.CheckDomain,
		"muted_until_ms": &site.MutedUntilMS,
	}, errors)
	if err != nil {
		return Site{}, nil, nil, err
	}

	u, code := canonicalURL(site.URL, allow, policy)
	if code != "" {
		addField(errors, "url", code, "expected a permitted HTTP or HTTPS URL")
	} else {
		site.URL = u.String()
	}
	site.Name = strings.TrimSpace(site.Name)
	if site.Name == "" && create && u != nil {
		host := u.Hostname()
		site.Name = host[:min(80, len(host))]
	}
	if len(site.Name) > 80 {
		addField(errors, "name", "too_long", "name exceeds 80 bytes")
	} else {
		errors.Add("name", httpx.NameError(site.Name))
	}
	if _, present := input["check_ssl"]; create && !present {
		site.CheckSSL = u != nil && u.Scheme == "https" && !site.InsecureTLS
	}
	if site.CheckSSL && (u != nil && u.Scheme != "https" || site.InsecureTLS) {
		addField(errors, "check_ssl", "invalid", "certificate checking requires HTTPS with verification")
	}
	validateSiteSettings(&site, errors)
	validateMute(errors, site.MutedUntilMS, now, create || input["muted_until_ms"] != nil)
	reused := len(headers) > 0
	if headerJSON != nil {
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

func decodeFields(input Fields, known map[string]any, fields httpx.FieldErrors) ([]string, error) {
	names := make([]string, 0, len(input))
	for name, raw := range input {
		value, found := known[name]
		if !found {
			return nil, &httpx.Error{Status: 400, Code: "bad_request", Message: "unknown request field"}
		}
		if name != "muted_until_ms" && bytes.Equal(raw, []byte("null")) || json.Unmarshal(raw, value) != nil {
			addField(fields, name, "invalid", "field has the wrong type")
		}
		names = append(names, name)
	}
	slices.Sort(names)
	return names, nil
}

func validateTarget(input Fields, target SSLTarget, create bool, now time.Time, allow allowAddress, policy egress.Policy) (SSLTarget, []string, error) {
	known := map[string]any{"enabled": &target.Enabled, "muted_until_ms": &target.MutedUntilMS, "check_domain": &target.CheckDomain}
	if create {
		target.Enabled, target.Port, target.CheckDomain = true, 443, true
		known["host"], known["port"] = &target.Host, &target.Port
	}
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
	if target.AutoCreated && input["muted_until_ms"] != nil {
		addField(fields, "muted_until_ms", "not_allowed", "mute the linked sites")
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
	if len(host) > 253 {
		return "", "invalid"
	}
	for label := range strings.SplitSeq(host, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return "", "invalid"
		}
		for _, c := range label {
			valid := c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-'
			if !valid {
				return "", "invalid"
			}
		}
	}
	return host, ""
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
