package notify

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Clients hands out the egress clients a channel's requests go through.
type Clients interface {
	Workspace(ctx context.Context, id string) (*http.Client, error)
	Private() *http.Client
}

// HTTPClient is the client for a Send: the workspace's egress policy for a workspace channel, the hub's private
// policy for a hub channel (S15-CH-3). It follows no redirect, so a signed body never moves to another address.
func HTTPClient(ctx context.Context, c Clients) (*http.Client, error) {
	var client *http.Client
	if id, ok := Workspace(ctx); ok {
		var err error
		if client, err = c.Workspace(ctx, id); err != nil {
			return nil, err
		}
	} else {
		client = c.Private()
	}
	plain := *client
	plain.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &plain, nil
}

// HTTPError is an answer outside 2xx (S15-WH-4).
type HTTPError struct {
	Prefix string
	Status int
	After  time.Duration
}

func (e *HTTPError) Error() string { return e.Prefix + ": HTTP " + strconv.Itoa(e.Status) }

// RetryAfter is the wait the receiver asked for with a 429 or 503.
func (e *HTTPError) RetryAfter() time.Duration { return e.After }

// maxAnswer is how much of an answer is read before the connection is reused.
const maxAnswer = 64 << 10

// Unreachable is a transport failure of client.Do as "<prefix>: <cause>", without the request URL, which may carry
// a token in its query.
func Unreachable(prefix string, err error) error {
	var requestErr *url.Error
	for errors.As(err, &requestErr) {
		err = requestErr.Err
	}
	return &transportError{message: prefix + ": " + err.Error(), cause: err}
}

// Answer reads an answer, whose body the caller closes: nil for 2xx, an *HTTPError otherwise.
func Answer(resp *http.Response, prefix string, now time.Time) error {
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxAnswer))
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	out := &HTTPError{Prefix: prefix, Status: resp.StatusCode}
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable {
		out.After = retryAfter(resp.Header.Get("Retry-After"), now)
	}
	return out
}

// retryAfter reads seconds or an HTTP date, capped at an hour.
func retryAfter(value string, now time.Time) time.Duration {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0
	}
	var wait time.Duration
	if seconds, err := strconv.ParseInt(value, 10, 64); err == nil {
		wait = time.Duration(min(max(seconds, 0), 3600)) * time.Second
	} else if at, err := http.ParseTime(value); err == nil {
		wait = at.Sub(now)
	}
	return min(max(wait, 0), time.Hour)
}

type transportError struct {
	message string
	cause   error
}

func (e *transportError) Error() string { return e.message }
func (e *transportError) Unwrap() error { return e.cause }

// CheckURL validates the URL of a webhook or a server: absolute http or https, no user info or fragment, at most
// 2048 bytes, and a query only when query is true.
func CheckURL(field, raw string, query bool) error {
	u, err := url.Parse(raw)
	switch {
	case raw == "":
		return &ConfigError{Field: field, Code: "required", Message: field + " is required"}
	case len(raw) > 2048:
		return &ConfigError{Field: field, Code: "too_long", Message: field + " exceeds 2048 bytes"}
	case err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Host == "" || u.Hostname() == "" ||
		u.User != nil || u.Fragment != "" || strings.Contains(raw, "#") || strings.ContainsAny(raw, " \t\r\n"):
		return Invalid(field, field+": expected an absolute http or https URL without credentials")
	case !query && (u.RawQuery != "" || u.ForceQuery):
		return Invalid(field, field+": a query is not allowed")
	}
	return nil
}

// SameHost reports whether two URLs name the same scheme, host and port, so a stored secret follows a URL only
// while it stays on the server it was entered for, and never falls back from https to plain http.
func SameHost(a, b string) bool {
	ua, errA := url.Parse(a)
	ub, errB := url.Parse(b)
	return errA == nil && errB == nil && strings.EqualFold(ua.Scheme, ub.Scheme) && strings.EqualFold(ua.Host, ub.Host)
}

// Link is a message's URL when it is an absolute http or https URL, else "": without a public URL the hub's links
// are paths, which a phone or a mail client cannot open.
func Link(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Host == "" {
		return ""
	}
	return raw
}
