package probe

import (
	"context"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/egress"
	"github.com/watchet-dev/watchet/internal/version"
)

type testClient func(*http.Request) (*http.Response, error)

func (f testClient) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func (f testClient) Probe(context.Context, string, egress.ProbeOptions) (*http.Client, error) {
	return &http.Client{Transport: f, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, nil
}

func request(t *testing.T) Request {
	t.Helper()
	set, err := ParseStatusSet("200-399")
	if err != nil {
		t.Fatal(err)
	}
	return Request{WorkspaceID: "fixture", URL: "https://example.test/first", Method: "GET", Timeout: time.Second, ExpectedStatus: set, KeywordMode: "contains", FollowRedirects: true}
}

func reply(code int, body io.Reader) *http.Response {
	return &http.Response{StatusCode: code, Header: make(http.Header), Body: io.NopCloser(body)}
}

func TestS2_PRB_7_StatusGrammar(t *testing.T) {
	t.Parallel()
	s, err := ParseStatusSet(" 200-204, 301 , 500-599 ")
	if err != nil || s.String() != "200-204,301,500-599" || !s.Contains(204) || !s.Contains(301) || !s.Contains(599) || s.Contains(205) {
		t.Fatalf("status set: %v, %v", s, err)
	}
	for _, invalid := range []string{"", " ", "099", "600", "100-099", "200,,202", "200 - 204", "200, +20", strings.Repeat("200,", 10) + "200", strings.Repeat(" ", 101)} {
		if _, err := ParseStatusSet(invalid); err == nil {
			t.Errorf("accepted %q", invalid)
		}
	}
}

type readFunc func([]byte) (int, error)

func (f readFunc) Read(p []byte) (int, error) { return f(p) }

func TestS2_PRB_1_S2_PRB_2_S2_PRB_5_HTTPResult(t *testing.T) {
	t.Parallel()
	c := clock.NewFake(time.Unix(700, 0))
	for _, tc := range []struct {
		name, ua, keyword, expected string
		code                        int
		read                        bool
	}{
		{"default and latency", "", "Welcome", "", 200, true},
		{"status before keyword", "fixture", "Welcome", "status 503", 503, false},
		{"no keyword", "", "", "", 200, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			now := c.Now()
			r := request(t)
			r.Keyword = tc.keyword
			wantAgent := "watchet/" + version.Version
			if tc.ua != "" {
				r.Headers = map[string]string{"user-agent": tc.ua}
				wantAgent = tc.ua
			}
			p := NewHTTP(c, testClient(func(req *http.Request) (*http.Response, error) {
				if req.UserAgent() != wantAgent {
					t.Errorf("expected User-Agent %q, got %q", wantAgent, req.UserAgent())
				}
				c.Advance(50 * time.Millisecond)
				return reply(tc.code, readFunc(func(buf []byte) (int, error) {
					if !tc.read {
						t.Error("response body was read")
					}
					c.Advance(850 * time.Millisecond)
					return copy(buf, "Welcome"), io.EOF
				})), nil
			}))
			got := p.Check(t.Context(), r)
			if got.OK != (tc.expected == "") || got.Error != tc.expected || got.StartMS != now.UnixMilli() || got.LatencyMS != 50 || got.StatusCode != tc.code {
				t.Errorf("result = %+v", got)
			}
		})
	}
}

func TestS2_PRB_3_Redirects(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, location, method, failure string
		code                            int
		keepHeader                      bool
	}{
		{"301", "/second", "GET", "", 301, true},
		{"302", "/second", "GET", "", 302, true},
		{"303", "/second", "GET", "", 303, true},
		{"307", "/second", "POST", "", 307, true},
		{"308", "/second", "POST", "", 308, true},
		{"cross origin", "https://another.test/second", "GET", "", 303, false},
		{"cross origin body", "https://another.test/second", "", "redirect: body not resent", 307, false},
		{"downgrade", "http://example.test/second", "", "redirect: insecure", 302, false},
		{"invalid scheme", "ftp://example.test/second", "", "redirect: invalid location", 301, false},
		{"invalid credentials", "https://a:b@example.test/second", "", "redirect: invalid location", 301, false},
		{"invalid URL", "https://%", "", "redirect: invalid location", 302, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := request(t)
			r.Method, r.Body, r.Headers = "POST", []byte("body"), map[string]string{"X-Test": "value"}
			hops := 0
			p := NewHTTP(clock.NewFake(time.Unix(0, 0)), testClient(func(req *http.Request) (*http.Response, error) {
				hops++
				if req.URL.Path == "/first" {
					res := reply(tc.code, strings.NewReader(""))
					res.Header.Set("Location", tc.location)
					return res, nil
				}
				if req.Method != tc.method || (req.Header.Get("X-Test") != "") != tc.keepHeader {
					t.Errorf("redirect request method %s, custom header present %v", req.Method, req.Header.Get("X-Test") != "")
				}
				if req.Method == "POST" {
					body, err := io.ReadAll(req.Body)
					if err != nil || string(body) != "body" {
						t.Error("POST body lost on same-origin redirect")
					}
				} else if req.Body != nil {
					t.Error("redirect carried body on GET")
				}
				return reply(200, strings.NewReader("")), nil
			}))
			got := p.Check(t.Context(), r)
			if got.Error != tc.failure || got.OK != (tc.failure == "") || hops != 1+btoi(tc.failure == "") {
				t.Errorf("result = %+v, hops %d", got, hops)
			}
		})
	}
}

func btoi(value bool) int {
	if value {
		return 1
	}
	return 0
}

func TestS2_PRB_1_S2_PRB_3_RedirectBudget(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		step   time.Duration
		follow bool
		want   string
		hops   int
	}{
		{"timeout", 600 * time.Millisecond, true, "timeout", 2},
		{"limit", 0, true, "redirect: too many", 6},
		{"disabled", 0, false, "", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := clock.NewFake(time.Unix(0, 0))
			req := request(t)
			req.FollowRedirects = tc.follow
			hops := 0
			var first time.Time
			p := NewHTTP(c, testClient(func(req *http.Request) (*http.Response, error) {
				hops++
				c.Advance(tc.step)
				deadline, ok := req.Context().Deadline()
				if !ok {
					t.Fatal("request has no deadline")
				}
				if hops == 1 {
					first = deadline
				}
				if tc.name == "timeout" && hops == 2 {
					if !deadline.Equal(first) {
						t.Fatal("redirect reset the deadline")
					}
					return nil, context.DeadlineExceeded
				}
				res := reply(http.StatusFound, strings.NewReader(""))
				res.Header.Set("Location", "/next")
				return res, nil
			}))
			got := p.Check(t.Context(), req)
			if got.Error != tc.want || hops != tc.hops {
				t.Fatalf("result = %+v, hops %d", got, hops)
			}
		})
	}
}

func TestS2_PRB_4_KeywordCap(t *testing.T) {
	t.Parallel()
	const limit = 1 << 20
	for _, tc := range []struct {
		name, body, mode, want string
	}{
		{"read edge", strings.Repeat(".", 32771) + "needle", "contains", ""},
		{"cap inclusive", strings.Repeat(".", limit-len("needle")) + "needle", "contains", ""},
		{"over cap", strings.Repeat(".", limit-len("needle")+1) + "needle", "contains", "keyword missing"},
		{"not contains", "needle", "not_contains", "keyword present"},
		{"not contains over cap", strings.Repeat(".", limit) + "needle", "not_contains", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := clock.NewFake(time.Unix(0, 0))
			r := request(t)
			r.Keyword, r.KeywordMode = "needle", tc.mode
			p := NewHTTP(c, testClient(func(*http.Request) (*http.Response, error) {
				return reply(200, strings.NewReader(tc.body)), nil
			}))
			if got := p.Check(t.Context(), r); got.Error != tc.want || got.OK != (tc.want == "") {
				t.Errorf("result = %+v", got)
			}
		})
	}
}

func TestS2_PRB_6_NormalizedErrors(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		err  error
		want string
	}{
		{context.DeadlineExceeded, "timeout"},
		{egress.ErrNotAllowed, "egress: address not allowed"},
		{egress.ErrAddressesUnknown, "egress: hub addresses unknown"},
		{egress.ErrHeadersTooLarge, "http: response headers too large"},
		{&net.DNSError{IsNotFound: true, Name: "secret-url.test"}, "dns: no such host"},
		{&net.DNSError{Err: "sensitive text"}, "dns: lookup failed"},
		{x509.UnknownAuthorityError{}, "tls: unknown authority"},
		{x509.CertificateInvalidError{Reason: x509.Expired}, "tls: certificate expired or not yet valid"},
		{x509.HostnameError{}, "tls: hostname mismatch"},
		{errors.New("remote error: tls: secret"), "tls: handshake failed"},
		{syscall.ECONNREFUSED, "connect: refused"},
		{syscall.ECONNRESET, "connect: reset"},
		{syscall.ENETUNREACH, "connect: unreachable"},
		{errors.New("secret plain error"), "http: request failed"},
	} {
		if got := normalize(&url.Error{Op: "Get", URL: "https://private-host.test", Err: tc.err}); got != tc.want {
			t.Errorf("got %q, want %q", got, tc.want)
		}
	}
}

func TestS2_PRB_3_HeadersStayStripped(t *testing.T) {
	t.Parallel()
	r := request(t)
	r.Headers = map[string]string{"User-Agent": "custom", "X-Test": "fixture"}
	var hops int
	p := NewHTTP(clock.NewFake(time.Unix(0, 0)), testClient(func(req *http.Request) (*http.Response, error) {
		hops++
		if hops > 1 && (req.Header.Get("X-Test") != "" || req.UserAgent() != "watchet/"+version.Version) {
			t.Error("custom headers resumed after leaving the original origin")
		}
		if hops == 3 {
			return reply(http.StatusOK, strings.NewReader("")), nil
		}
		next := "https://other.test/second"
		if hops == 2 {
			next = "https://example.test/third"
		}
		res := reply(http.StatusFound, strings.NewReader(""))
		res.Header.Set("Location", next)
		return res, nil
	}))
	if got := p.Check(t.Context(), r); !got.OK || hops != 3 {
		t.Fatalf("result = %+v, hops %d", got, hops)
	}
}

func TestS2_PRB_8_NormalizedOutputOmitsRequestAndBody(t *testing.T) {
	t.Parallel()
	const canary = "canary-site-probe-fixture"
	r := request(t)
	r.URL += "?secret=" + canary
	r.Method, r.Body = "POST", []byte(canary)
	r.Headers, r.Keyword = map[string]string{"X-Test": canary}, "needle"
	for _, failed := range []bool{true, false} {
		p := NewHTTP(clock.NewFake(time.Unix(0, 0)), testClient(func(*http.Request) (*http.Response, error) {
			if failed {
				return reply(200, readFunc(func([]byte) (int, error) { return 0, errors.New(canary) })), nil
			}
			return reply(200, strings.NewReader("needle "+canary)), nil
		}))
		got := p.Check(t.Context(), r)
		if strings.Contains(got.Error, canary) || got.OK == failed || failed && got.Error != "http: body read failed" {
			t.Fatalf("probe exposed request data or returned an unexpected verdict: %+v", got)
		}
	}
}
