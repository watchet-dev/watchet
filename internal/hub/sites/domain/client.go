package domain

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
)

const (
	zoneTTL        = 7 * 24 * time.Hour
	bootstrapRetry = 10 * time.Minute
	requestTimeout = 15 * time.Second
	rdapGap        = time.Second
	whoisGap       = 15 * time.Second
	ianaGap        = time.Second
	backoffMin     = 15 * time.Minute
	backoffMax     = 6 * time.Hour
)

// Network is the egress the client uses: public addresses only (S12-SEC-1).
type Network interface {
	Public() *http.Client
	DialPublic(ctx context.Context, network, address string) (net.Conn, error)
}

type zone struct {
	rdap, whois string
	public      bool
	at          time.Time
}

type server struct {
	last, blockedUntil time.Time
	backoff            time.Duration
}

// Client looks names up one at a time; the caller serializes calls. It caches the IANA bootstrap and WHOIS
// referrals for 7 days and paces each registry server.
type Client struct {
	clock   clock.Clock
	net     Network
	timeout time.Duration

	mu          sync.Mutex
	bootstrap   map[string]string
	bootstrapAt time.Time
	retryAt     time.Time
	zones       map[string]zone
	servers     map[string]*server
}

// NewClient uses the supplied clock for caches and pacing.
func NewClient(c clock.Clock, n Network) *Client {
	return &Client{clock: c, net: n, timeout: requestTimeout, zones: make(map[string]zone), servers: make(map[string]*server)}
}

// Lookup asks the registry of name's zone about name.
func (c *Client) Lookup(ctx context.Context, name string) Result {
	labels := strings.Split(name, ".")
	z, failure := c.zone(ctx, labels[len(labels)-1])
	switch {
	case failure.State != "":
		return failure
	case !z.public:
		return Result{State: NotPublic}
	case z.rdap != "":
		u, _ := url.Parse(z.rdap)
		return c.ask(ctx, u.Host, rdapGap, func() (Result, time.Duration) { return c.rdap(ctx, z.rdap, name) })
	case z.whois != "":
		return c.ask(ctx, z.whois, whoisGap, func() (Result, time.Duration) {
			body, code := c.whois(ctx, z.whois, name)
			if code != "" {
				return failed("whois", code), 0
			}
			return parseWHOIS(body, name), 0
		})
	default:
		return Result{State: NoService}
	}
}

// zone returns how to ask about a TLD: RDAP from the bootstrap, else the WHOIS server IANA names.
func (c *Client) zone(ctx context.Context, tld string) (zone, Result) {
	now := c.clock.Now()
	c.mu.Lock()
	z, cached := c.zones[tld]
	c.mu.Unlock()
	if cached && now.Sub(z.at) < zoneTTL {
		return z, Result{}
	}
	bootstrap, failure := c.loadBootstrap(ctx)
	if failure.State != "" {
		return zone{}, failure
	}
	if base, found := bootstrap[tld]; found {
		z = zone{rdap: base, public: true, at: now}
	} else {
		failure = c.ask(ctx, ianaWHOIS, ianaGap, func() (Result, time.Duration) {
			body, code := c.whois(ctx, ianaWHOIS, tld)
			if code != "" {
				return failed("whois", code), 0
			}
			var answer Result
			z, answer = parseReferral(body)
			return answer, 0
		})
		if failure.State != "" {
			return zone{}, failure
		}
		z.at = now
	}
	c.mu.Lock()
	c.zones[tld] = z
	c.mu.Unlock()
	return z, Result{}
}

func (c *Client) loadBootstrap(ctx context.Context) (map[string]string, Result) {
	now := c.clock.Now()
	c.mu.Lock()
	current, at, retry := c.bootstrap, c.bootstrapAt, c.retryAt
	c.mu.Unlock()
	if current != nil && now.Sub(at) < zoneTTL {
		return current, Result{}
	}
	if now.Before(retry) || !c.fits(ctx, 0) {
		switch {
		case current != nil:
			return current, Result{}
		case now.Before(retry):
			return nil, failed("rdap", ErrUnreachable)
		default:
			return nil, Result{State: Deferred}
		}
	}
	fresh, err := c.fetchBootstrap(ctx)
	c.mu.Lock()
	defer c.mu.Unlock()
	if err != nil {
		c.retryAt = now.Add(bootstrapRetry)
		if current != nil {
			return current, Result{}
		}
		return nil, failed("rdap", ErrUnreachable)
	}
	c.bootstrap, c.bootstrapAt = fresh, now
	// Zones read from the old bootstrap are read again from the new one.
	clear(c.zones)
	return fresh, Result{}
}

// fits reports whether a request that starts after wait can end before ctx's deadline.
func (c *Client) fits(ctx context.Context, wait time.Duration) bool {
	deadline, ok := ctx.Deadline()
	return !ok || !c.clock.Now().Add(wait+c.timeout).After(deadline)
}

// ask runs one request to a server: deferred while the server backs off or when the request could not end before
// ctx's deadline, otherwise after its gap since the previous request. A rate-limited answer or a timeout (a
// throttling WHOIS server may just stop answering) starts or doubles the back-off; any other answer ends it
// (S12-LKP-5).
func (c *Client) ask(ctx context.Context, key string, gap time.Duration, request func() (Result, time.Duration)) Result {
	c.mu.Lock()
	s := c.servers[key]
	if s == nil {
		s = &server{}
		c.servers[key] = s
	}
	now := c.clock.Now()
	if now.Before(s.blockedUntil) {
		c.mu.Unlock()
		return Result{State: Deferred}
	}
	wait := max(s.last.Add(gap).Sub(now), 0)
	if !c.fits(ctx, wait) {
		c.mu.Unlock()
		return Result{State: Deferred}
	}
	s.last = now.Add(wait)
	c.mu.Unlock()
	if wait > 0 {
		if err := c.clock.Sleep(ctx, wait); err != nil {
			return Result{State: Deferred}
		}
	}
	result, after := request()
	c.mu.Lock()
	defer c.mu.Unlock()
	if result.Error != ErrRateLimited && result.Error != ErrTimeout {
		s.backoff = 0
		return result
	}
	s.backoff = min(max(2*s.backoff, backoffMin), backoffMax)
	s.blockedUntil = c.clock.Now().Add(min(max(s.backoff, after), backoffMax))
	return result
}
