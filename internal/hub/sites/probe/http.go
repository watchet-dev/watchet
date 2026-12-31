package probe

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/egress"
	"github.com/watchet-dev/watchet/internal/version"
)

// Request contains the validated configuration for one HTTP check.
type Request struct {
	WorkspaceID     string
	URL             string
	Method          string
	Body            []byte
	Headers         map[string]string
	Timeout         time.Duration
	ExpectedStatus  StatusSet
	Keyword         string
	KeywordMode     string
	Conditions      []Condition
	FollowRedirects bool
	InsecureTLS     bool
}

// Result describes the HTTP response or a normalized failure.
type Result struct {
	StartMS    int64
	OK         bool
	StatusCode int
	LatencyMS  int64
	Error      string
}

// HTTP runs checks using workspace-scoped egress clients.
type HTTP struct {
	clock   clock.Clock
	clients ClientProvider
}

// ClientProvider supplies the workspace's HTTP transport.
type ClientProvider interface {
	Probe(context.Context, string, egress.ProbeOptions) (*http.Client, error)
}

// NewHTTP constructs an HTTP probe.
func NewHTTP(c clock.Clock, clients ClientProvider) *HTTP {
	return &HTTP{clock: c, clients: clients}
}

// Check runs the complete request chain under a single deadline.
func (p *HTTP) Check(ctx context.Context, r Request) Result {
	start := p.clock.Now()
	result := Result{StartMS: start.UnixMilli()}
	ctx, cancel := context.WithTimeout(ctx, r.Timeout)
	defer cancel()
	client, err := p.clients.Probe(ctx, r.WorkspaceID, egress.ProbeOptions{InsecureTLS: r.InsecureTLS})
	if err != nil {
		result.LatencyMS = p.latency(start)
		result.Error = errorText(ctx, err)
		return result
	}
	current, err := url.Parse(r.URL)
	if err != nil || !usableURL(current) {
		result.Error = requestFailed
		return result
	}

	method, body, headers := r.Method, r.Body, r.Headers
	for hop := 0; ; hop++ {
		req, err := buildRequest(ctx, current, method, body, headers)
		if err != nil {
			result.Error, result.LatencyMS = requestFailed, p.latency(start)
			return result
		}
		// The transport provides egress for each hop. Inspect the response directly so malformed
		// Location headers go through the same redirect checks and error normalization as valid URLs.
		response, err := client.Transport.RoundTrip(req)
		result.LatencyMS = p.latency(start)
		if err != nil {
			result.Error = errorText(ctx, err)
			return result
		}
		code, location := response.StatusCode, response.Header.Get("Location")
		result.StatusCode = code
		if !r.FollowRedirects || !redirectStatus(code) || location == "" {
			result.Error = checkResponse(ctx, response, r)
			_ = response.Body.Close()
			result.OK = result.Error == ""
			return result
		}
		_ = response.Body.Close()
		if hop >= 5 {
			result.Error = "redirect: too many"
			return result
		}
		next, failure := redirectURL(current, location)
		if failure != "" {
			result.Error = failure
			return result
		}
		crossed := origin(current) != origin(next)
		switch {
		case code == 303, (code == 301 || code == 302) && method == http.MethodPost:
			method, body = http.MethodGet, nil
		case crossed && len(body) != 0:
			result.Error = "redirect: body not resent"
			return result
		}
		if crossed {
			headers = nil
		}
		current, result.StatusCode = next, 0
	}
}

func (p *HTTP) latency(start time.Time) int64 {
	return max(0, p.clock.Now().Sub(start).Milliseconds())
}

func buildRequest(ctx context.Context, u *url.URL, method string, body []byte, headers map[string]string) (*http.Request, error) {
	var content io.Reader
	if len(body) != 0 {
		content = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), content)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "watchet/"+version.Version)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	return req, nil
}

func redirectStatus(code int) bool {
	switch code {
	case 301, 302, 303, 307, 308:
		return true
	default:
		return false
	}
}

func redirectURL(from *url.URL, location string) (*url.URL, string) {
	next, err := from.Parse(location)
	if err != nil || !usableURL(next) {
		return nil, "redirect: invalid location"
	}
	if from.Scheme == "https" && next.Scheme == "http" {
		return nil, "redirect: insecure"
	}
	return next, ""
}

func usableURL(u *url.URL) bool {
	return u != nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && u.User == nil
}

// Origin returns the scheme, lowercase host and effective port of u.
func Origin(u *url.URL) string { return origin(u) }

func origin(u *url.URL) string {
	port := u.Port()
	if port == "" {
		port = "80"
		if u.Scheme == "https" {
			port = "443"
		}
	}
	return u.Scheme + "://" + net.JoinHostPort(strings.ToLower(u.Hostname()), port)
}

func checkResponse(ctx context.Context, response *http.Response, r Request) string {
	if !r.ExpectedStatus.Contains(response.StatusCode) {
		return "status " + strconv.Itoa(response.StatusCode)
	}
	var body io.Reader = response.Body
	var read []byte
	if slices.ContainsFunc(r.Conditions, Condition.readsBody) {
		var err error
		if read, err = io.ReadAll(io.LimitReader(body, maxBody+1)); err != nil {
			return bodyError(ctx, err)
		}
		body = bytes.NewReader(read)
	}
	if failure := checkKeyword(ctx, body, r); failure != "" {
		return failure
	}
	return checkConditions(ctx, r.Conditions, response.Header, read)
}

func checkKeyword(ctx context.Context, body io.Reader, r Request) string {
	if r.Keyword == "" {
		return ""
	}
	found, err := findKeyword(io.LimitReader(body, maxBody), []byte(r.Keyword))
	if err != nil {
		return bodyError(ctx, err)
	}
	switch {
	case found && r.KeywordMode == "not_contains":
		return "keyword present"
	case !found && r.KeywordMode == "contains":
		return "keyword missing"
	default:
		return ""
	}
}

func bodyError(ctx context.Context, err error) string {
	if text := errorText(ctx, err); text != requestFailed {
		return text
	}
	return "http: body read failed"
}

func errorText(ctx context.Context, err error) string {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return "timeout"
	}
	return normalize(err)
}

func findKeyword(reader io.Reader, keyword []byte) (bool, error) {
	buf := make([]byte, 32<<10+len(keyword)-1)
	carry := 0
	for {
		n, err := reader.Read(buf[carry:])
		read := buf[:carry+n]
		if bytes.Contains(read, keyword) {
			return true, nil
		}
		if errors.Is(err, io.EOF) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		carry = min(len(read), len(keyword)-1)
		copy(buf, read[len(read)-carry:])
	}
}
