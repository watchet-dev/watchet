package domain

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// fakeNet answers HTTP by URL and WHOIS by host, and records what was asked.
type fakeNet struct {
	mu    sync.Mutex
	http  map[string]func() *http.Response
	whois map[string]func(query string) []byte
	asked []string
}

func newFakeNet(t *testing.T) *fakeNet {
	f := &fakeNet{http: map[string]func() *http.Response{}, whois: map[string]func(string) []byte{}}
	f.http[bootstrapURL] = func() *http.Response { return respond(200, string(fixture(t, "iana/dns.json"))) }
	return f
}

func respond(status int, body string, header ...string) *http.Response {
	r := &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}
	for i := 0; i+1 < len(header); i += 2 {
		r.Header.Set(header[i], header[i+1])
	}
	return r
}

func (f *fakeNet) record(what string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, what)
}

func (f *fakeNet) count(what string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, asked := range f.asked {
		if asked == what {
			n++
		}
	}
	return n
}

func (f *fakeNet) Public() *http.Client {
	return &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		f.record(r.URL.String())
		f.mu.Lock()
		handler := f.http[r.URL.String()]
		f.mu.Unlock()
		if handler == nil {
			return nil, errors.New("connection refused")
		}
		resp := handler()
		resp.Request = r
		return resp, nil
	})}
}

func (f *fakeNet) DialPublic(_ context.Context, _, address string) (net.Conn, error) {
	host, port, _ := net.SplitHostPort(address)
	f.mu.Lock()
	handler := f.whois[host]
	f.mu.Unlock()
	if port != "43" || handler == nil {
		return nil, errors.New("connection refused")
	}
	server, client := net.Pipe()
	go func() {
		defer server.Close()
		line, err := bufio.NewReader(server).ReadString('\n')
		if err != nil || !strings.HasSuffix(line, "\r\n") {
			return
		}
		query := strings.TrimSuffix(line, "\r\n")
		f.record(host + " " + query)
		_, _ = server.Write(handler(query))
	}()
	return client, nil
}

// lookup runs one lookup and moves the fake clock past every pacing wait it starts.
func lookup(t *testing.T, c *Client, fake *clock.Fake, name string) Result {
	t.Helper()
	done := make(chan Result, 1)
	go func() { done <- c.Lookup(t.Context(), name) }()
	deadline := time.Now().Add(30 * time.Second)
	for {
		select {
		case r := <-done:
			return r
		case <-time.After(time.Millisecond):
		}
		if fake.Waiters() > 0 {
			fake.Advance(time.Second)
		}
		if time.Now().After(deadline) {
			t.Fatalf("lookup of %s hung", name)
		}
	}
}

func testClient(t *testing.T) (*Client, *clock.Fake, *fakeNet) {
	fake := clock.NewFake(time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC))
	network := newFakeNet(t)
	return NewClient(fake, network), fake, network
}

const verisign = "https://rdap.verisign.com/com/v1/domain/"

func TestS12_LKP_2_RDAPLookupAndBootstrapCache(t *testing.T) {
	t.Parallel()
	c, fake, network := testClient(t)
	network.http[verisign+"example.com"] = func() *http.Response {
		return respond(200, string(fixture(t, "rdap/example.com.json")), "Content-Type", "application/rdap+json")
	}
	network.http[verisign+"www.example.com"] = func() *http.Response { return respond(404, "") }
	if r := lookup(t, c, fake, "www.example.com"); r.State != Absent || r.Source != "rdap" {
		t.Fatalf("subdomain = %+v", r)
	}
	r := lookup(t, c, fake, "example.com")
	if r.State != Registered || formatDate(r.Expires) != "2027-08-13T04:00:00Z" {
		t.Fatalf("example.com = %+v", r)
	}
	if n := network.count(bootstrapURL); n != 1 {
		t.Fatalf("bootstrap fetched %d times within 7 days", n)
	}
	fake.Advance(7*24*time.Hour + time.Second)
	lookup(t, c, fake, "example.com")
	if n := network.count(bootstrapURL); n != 2 {
		t.Fatalf("bootstrap fetched %d times after 7 days", n)
	}
}

func TestS12_LKP_2_BootstrapFailureRetriedAfterTenMinutes(t *testing.T) {
	t.Parallel()
	c, fake, network := testClient(t)
	network.http[bootstrapURL] = func() *http.Response { return respond(503, "") }
	for range 2 {
		if r := lookup(t, c, fake, "example.com"); r.State != Failed || r.Error != ErrUnreachable {
			t.Fatalf("lookup without a bootstrap = %+v", r)
		}
	}
	if n := network.count(bootstrapURL); n != 1 {
		t.Fatalf("bootstrap fetched %d times within 10 minutes", n)
	}
	fake.Advance(10 * time.Minute)
	lookup(t, c, fake, "example.com")
	if n := network.count(bootstrapURL); n != 2 {
		t.Fatalf("bootstrap fetched %d times after 10 minutes", n)
	}
}

func TestS12_SEC_1_RedirectsOnlyOverHTTPS(t *testing.T) {
	t.Parallel()
	c, fake, network := testClient(t)
	registrar := "https://rdap.registrar.example/domain/"
	network.http[verisign+"example.com"] = func() *http.Response {
		return respond(302, "", "Location", registrar+"example.com")
	}
	network.http[registrar+"example.com"] = func() *http.Response {
		return respond(200, string(fixture(t, "rdap/example.com.json")))
	}
	network.http[verisign+"plain.com"] = func() *http.Response {
		return respond(302, "", "Location", "http://rdap.registrar.example/domain/plain.com")
	}
	network.http[verisign+"loop.com"] = func() *http.Response { return respond(302, "", "Location", verisign+"loop.com") }
	if r := lookup(t, c, fake, "example.com"); r.State != Registered {
		t.Fatalf("HTTPS redirect = %+v", r)
	}
	if r := lookup(t, c, fake, "plain.com"); r.State != Failed || r.Error != ErrBadResponse {
		t.Fatalf("HTTP redirect = %+v", r)
	}
	if network.count("http://rdap.registrar.example/domain/plain.com") != 0 {
		t.Fatal("the HTTP redirect was followed")
	}
	if r := lookup(t, c, fake, "loop.com"); r.State != Failed || network.count(verisign+"loop.com") != 4 {
		t.Fatalf("redirect loop = %+v after %d requests", r, network.count(verisign+"loop.com"))
	}
}

func TestS12_SEC_2_AnswerLimits(t *testing.T) {
	t.Parallel()
	c, fake, network := testClient(t)
	network.http[verisign+"big.com"] = func() *http.Response {
		return respond(200, `{"objectClassName":"domain","x":"`+strings.Repeat("a", 256<<10)+`"}`)
	}
	network.whois["whois.iana.org"] = func(string) []byte { return fixture(t, "iana/ru.txt") }
	network.whois["whois.tcinet.ru"] = func(string) []byte { return []byte(strings.Repeat("x", 64<<10+1)) }
	if r := lookup(t, c, fake, "big.com"); r.State != Failed || r.Error != ErrBadResponse {
		t.Fatalf("oversized RDAP answer = %+v", r)
	}
	if r := lookup(t, c, fake, "big.ru"); r.State != Failed || r.Error != ErrBadResponse {
		t.Fatalf("oversized WHOIS answer = %+v", r)
	}
}

func TestS12_LKP_3_WHOISLookupThroughIANA(t *testing.T) {
	t.Parallel()
	c, fake, network := testClient(t)
	var mdAsked atomic.Int32
	network.whois["whois.iana.org"] = func(q string) []byte {
		switch q {
		case "ru":
			return fixture(t, "iana/ru.txt")
		case "gr":
			return fixture(t, "iana/gr.txt")
		case "md":
			if mdAsked.Add(1) == 1 {
				return []byte("<html>busy</html>\n")
			}
			return []byte("domain: MD\nwhois: whois.nic.md\n")
		}
		return fixture(t, "iana/lan.txt")
	}
	network.whois["whois.nic.md"] = func(string) []byte { return fixture(t, "whois/example.md.txt") }
	network.whois["whois.tcinet.ru"] = func(q string) []byte {
		if q == "example.ru" {
			return fixture(t, "whois/example.ru.txt")
		}
		return []byte("No entries found for the selected source(s).\n")
	}
	if r := lookup(t, c, fake, "example.ru"); r.State != Registered || r.Source != "whois" || formatDate(r.Expires) != "2027-07-06T21:00:00Z" {
		t.Fatalf("example.ru = %+v", r)
	}
	if r := lookup(t, c, fake, "other.ru"); r.State != Absent {
		t.Fatalf("other.ru = %+v", r)
	}
	if n := network.count("whois.iana.org ru"); n != 1 {
		t.Fatalf("IANA asked %d times for .ru", n)
	}
	if r := lookup(t, c, fake, "example.gr"); r.State != NoService {
		t.Fatalf("example.gr = %+v", r)
	}
	if r := lookup(t, c, fake, "example.zz"); r.State != NotPublic {
		t.Fatalf("example.zz = %+v", r)
	}
	// An unreadable IANA answer is a failure, not a TLD IANA does not list, and is not cached (S12-LKP-6).
	if r := lookup(t, c, fake, "example.md"); r.State != Failed || r.Error != ErrBadResponse {
		t.Fatalf("example.md with a broken IANA answer = %+v", r)
	}
	if r := lookup(t, c, fake, "example.md"); r.State != Registered || r.Source != "whois" {
		t.Fatalf("example.md asked again = %+v", r)
	}
}

func TestS12_LKP_5_RateLimitBacksOff(t *testing.T) {
	t.Parallel()
	c, fake, network := testClient(t)
	var limited atomic.Bool
	limited.Store(true)
	network.http[verisign+"example.com"] = func() *http.Response {
		if limited.Load() {
			return respond(429, "", "Retry-After", "3600")
		}
		return respond(200, string(fixture(t, "rdap/example.com.json")))
	}
	if r := lookup(t, c, fake, "example.com"); r.State != Failed || r.Error != ErrRateLimited {
		t.Fatalf("429 = %+v", r)
	}
	if r := lookup(t, c, fake, "example.com"); r.State != Deferred || network.count(verisign+"example.com") != 1 {
		t.Fatalf("a backing-off server was asked: %+v", r)
	}
	fake.Advance(time.Hour)
	limited.Store(false)
	if r := lookup(t, c, fake, "example.com"); r.State != Registered {
		t.Fatalf("after Retry-After = %+v", r)
	}

	network.whois["whois.iana.org"] = func(string) []byte { return fixture(t, "iana/ru.txt") }
	network.whois["whois.tcinet.ru"] = func(string) []byte { return nil }
	for _, wait := range []time.Duration{15 * time.Minute, 30 * time.Minute} {
		if r := lookup(t, c, fake, "example.ru"); r.State != Failed || r.Error != ErrRateLimited {
			t.Fatalf("empty WHOIS answer = %+v", r)
		}
		fake.Advance(wait - time.Minute)
		if r := lookup(t, c, fake, "example.ru"); r.State != Deferred {
			t.Fatalf("server asked %v into a %v back-off: %+v", wait-time.Minute, wait, r)
		}
		fake.Advance(time.Minute)
	}
}

func TestS12_LKP_5_SilentServerBacksOff(t *testing.T) {
	t.Parallel()
	c, fake, network := testClient(t)
	c.timeout = 50 * time.Millisecond
	network.whois["whois.iana.org"] = func(string) []byte { return fixture(t, "iana/ru.txt") }
	network.whois["whois.tcinet.ru"] = func(string) []byte {
		time.Sleep(time.Second)
		return nil
	}
	if r := lookup(t, c, fake, "example.ru"); r.State != Failed || r.Error != ErrTimeout {
		t.Fatalf("silent server = %+v", r)
	}
	if r := lookup(t, c, fake, "example.ru"); r.State != Deferred {
		t.Fatalf("a silent server was asked again at once: %+v", r)
	}
}

// deadlineCtx has a deadline on the fake clock without a timer, so lookup's clock steps do not cancel it.
type deadlineCtx struct {
	context.Context
	at time.Time
}

func (d deadlineCtx) Deadline() (time.Time, bool) { return d.at, true }

func TestS12_LKP_5_RequestsEndBeforeTheJobDeadline(t *testing.T) {
	t.Parallel()
	// The fake clock starts at the real time: a request's own timeout is measured in real time and stays within
	// the deadline only when both clocks agree.
	fake := clock.NewFake(time.Now())
	network := newFakeNet(t)
	c := NewClient(fake, network)
	network.whois["whois.iana.org"] = func(string) []byte { return fixture(t, "iana/ru.txt") }
	network.whois["whois.tcinet.ru"] = func(string) []byte { return fixture(t, "whois/example.ru.txt") }
	ctx := deadlineCtx{t.Context(), fake.Now().Add(20 * time.Second)}
	if r := c.Lookup(ctx, "example.ru"); r.State != Registered {
		t.Fatalf("first lookup = %+v", r)
	}
	// The next request to the server waits 14 s and may take 15 s more: past the deadline, so it is deferred
	// without waiting and without taking the server's slot.
	fake.Advance(time.Second)
	if r := c.Lookup(ctx, "example.ru"); r.State != Deferred || fake.Waiters() != 0 {
		t.Fatalf("a request past the deadline = %+v, %d waiters", r, fake.Waiters())
	}
	fake.Advance(14 * time.Second)
	if r := lookup(t, c, fake, "example.ru"); r.State != Registered {
		t.Fatalf("a deferred name asked in the next run = %+v", r)
	}
	if n := network.count("whois.tcinet.ru example.ru"); n != 2 {
		t.Fatalf("the registry was asked %d times", n)
	}
	// Without time for the bootstrap, a lookup that needs it is deferred too.
	fresh := NewClient(fake, network)
	if r := fresh.Lookup(deadlineCtx{t.Context(), fake.Now().Add(10 * time.Second)}, "example.com"); r.State != Deferred {
		t.Fatalf("a bootstrap past the deadline = %+v", r)
	}
}

func TestS12_LKP_5_OneRequestPerServerGap(t *testing.T) {
	t.Parallel()
	fake := clock.NewFake(time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC))
	network := newFakeNet(t)
	network.whois["whois.iana.org"] = func(string) []byte { return fixture(t, "iana/ru.txt") }
	network.whois["whois.tcinet.ru"] = func(string) []byte { return fixture(t, "whois/example.ru.txt") }
	c := NewClient(fake, network)
	lookup(t, c, fake, "example.ru")
	started := fake.Now()
	done := make(chan Result, 1)
	go func() { done <- c.Lookup(t.Context(), "example.ru") }()
	deadline := time.Now().Add(30 * time.Second)
	for fake.WaitersIn(whoisGap) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the second WHOIS request did not wait for its server's gap")
		}
		time.Sleep(time.Millisecond)
	}
	fake.Advance(whoisGap)
	if r := <-done; r.State != Registered || fake.Now().Sub(started) < whoisGap {
		t.Fatalf("paced lookup = %+v after %v", r, fake.Now().Sub(started))
	}
}

func TestS12_LKP_5_IANAWhoisGap(t *testing.T) {
	t.Parallel()
	fake := clock.NewFake(time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC))
	network := newFakeNet(t)
	network.whois["whois.iana.org"] = func(query string) []byte { return fixture(t, "iana/"+query+".txt") }
	network.whois["whois.tcinet.ru"] = func(string) []byte { return fixture(t, "whois/example.ru.txt") }
	c := NewClient(fake, network)
	lookup(t, c, fake, "example.ru")
	done := make(chan Result, 1)
	go func() { done <- c.Lookup(t.Context(), "example.gr") }()
	deadline := time.Now().Add(30 * time.Second)
	for fake.Waiters() == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the second IANA request did not wait")
		}
		time.Sleep(time.Millisecond)
	}
	if n := fake.WaitersIn(whoisGap); n != 1 {
		t.Fatalf("the second IANA request waits %d times for the WHOIS gap, want once", n)
	}
	fake.Advance(whoisGap)
	<-done
}
