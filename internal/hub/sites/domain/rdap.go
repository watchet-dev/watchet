package domain

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	bootstrapURL   = "https://data.iana.org/rdap/dns.json"
	bootstrapLimit = 1 << 20
	rdapLimit      = 256 << 10
	maxRedirects   = 3
)

var errRedirect = errors.New("rdap: redirect refused")

// parseBootstrap maps each TLD of the IANA RDAP bootstrap to its first HTTPS base URL; a TLD with only HTTP
// servers is left out and falls back to WHOIS (S12-SEC-1).
func parseBootstrap(body []byte) (map[string]string, error) {
	var doc struct {
		Services [][][]string `json:"services"`
	}
	if err := json.Unmarshal(body, &doc); err != nil || len(doc.Services) == 0 {
		return nil, errors.New("rdap: invalid bootstrap")
	}
	zones := make(map[string]string)
	for _, service := range doc.Services {
		if len(service) != 2 {
			continue
		}
		base := ""
		for _, raw := range service[1] {
			if u, err := url.Parse(raw); err == nil && u.Scheme == "https" && u.Host != "" {
				base = strings.TrimSuffix(u.String(), "/") + "/"
				break
			}
		}
		if base == "" {
			continue
		}
		for _, tld := range service[0] {
			zones[strings.ToLower(tld)] = base
		}
	}
	return zones, nil
}

// parseRDAP reads the expiration event of a domain object (S12-LKP-2).
func parseRDAP(body []byte, name string) Result {
	var doc struct {
		Class  string `json:"objectClassName"`
		Name   string `json:"ldhName"`
		Events []struct {
			Action string `json:"eventAction"`
			Date   string `json:"eventDate"`
		} `json:"events"`
	}
	if err := json.Unmarshal(body, &doc); err != nil || doc.Class != "domain" {
		return failed("rdap", ErrBadResponse)
	}
	if doc.Name != "" && !strings.EqualFold(strings.TrimSuffix(doc.Name, "."), name) {
		return Result{State: Absent, Source: "rdap"}
	}
	for _, event := range doc.Events {
		if !strings.EqualFold(strings.TrimSpace(event.Action), "expiration") {
			continue
		}
		expires, ok := parseDate(event.Date)
		if !ok {
			return failed("rdap", ErrBadResponse)
		}
		return Result{State: Registered, Expires: expires, Source: "rdap"}
	}
	return Result{State: Registered, Source: "rdap"}
}

// rdap asks one RDAP server; redirects are followed only over HTTPS, at most maxRedirects (S12-SEC-1).
func (c *Client) rdap(ctx context.Context, base, name string) (Result, time.Duration) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"domain/"+name, nil)
	if err != nil {
		return failed("rdap", ErrBadResponse), 0
	}
	req.Header.Set("Accept", "application/rdap+json")
	client := *c.net.Public()
	client.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if len(via) > maxRedirects || next.URL.Scheme != "https" {
			return errRedirect
		}
		return nil
	}
	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(err, errRedirect) {
			return failed("rdap", ErrBadResponse), 0
		}
		return failed("rdap", networkError(ctx, err)), 0
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusOK:
		body, err := readLimited(resp.Body, rdapLimit)
		if err != nil {
			return failed("rdap", readError(ctx, err)), 0
		}
		return parseRDAP(body, name), 0
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusBadRequest ||
		resp.StatusCode == http.StatusUnprocessableEntity:
		return Result{State: Absent, Source: "rdap"}, 0
	case resp.StatusCode == http.StatusTooManyRequests:
		return failed("rdap", ErrRateLimited), retryAfter(resp.Header.Get("Retry-After"), c.clock.Now())
	case resp.StatusCode >= 500:
		return failed("rdap", ErrUnreachable), 0
	default:
		return failed("rdap", ErrBadResponse), 0
	}
}

// fetchBootstrap downloads the IANA RDAP bootstrap through the public egress client.
func (c *Client) fetchBootstrap(ctx context.Context) (map[string]string, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, bootstrapURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.net.Public().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New("rdap: bootstrap unavailable")
	}
	body, err := readLimited(resp.Body, bootstrapLimit)
	if err != nil {
		return nil, err
	}
	return parseBootstrap(body)
}

var errTooLarge = errors.New("answer too large")

func readLimited(r io.Reader, limit int64) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > limit {
		return nil, errTooLarge
	}
	return body, nil
}

func readError(ctx context.Context, err error) string {
	if errors.Is(err, errTooLarge) {
		return ErrBadResponse
	}
	return networkError(ctx, err)
}

// networkError codes a failed request: a timeout when the request's deadline passed, whether the context or the
// connection's own deadline noticed it first.
func networkError(ctx context.Context, err error) string {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, os.ErrDeadlineExceeded) {
		return ErrTimeout
	}
	return ErrUnreachable
}

// retryAfter reads a Retry-After header in seconds or as an HTTP date.
func retryAfter(header string, now time.Time) time.Duration {
	if seconds, err := strconv.Atoi(strings.TrimSpace(header)); err == nil && seconds > 0 {
		return time.Duration(seconds) * time.Second
	}
	if at, err := http.ParseTime(header); err == nil {
		return at.Sub(now)
	}
	return 0
}
