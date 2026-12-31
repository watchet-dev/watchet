// Package egress builds outbound clients for hub and workspace traffic.
package egress

import (
	"context"
	"errors"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/jobs"
)

// HTTP/2 health check: ping a connection that read nothing for h2PingAfter and close it
// when the ping gets no answer within h2PingTimeout. Variables so a test can shorten them.
var (
	h2PingAfter   = 10 * time.Second
	h2PingTimeout = 5 * time.Second
)

// ErrNotAllowed is the sanitized cause of an address-policy refusal.
var ErrNotAllowed = errors.New("egress: address not allowed")

// ErrAddressesUnknown refuses an address that only the hub's own address set could rule out while that set is
// unknown (S1-EGR-8). It says nothing about the target, so a check that meets it is not counted.
var ErrAddressesUnknown = errors.New("egress: hub addresses unknown")

// ErrHeadersTooLarge is the sanitized cause of an answer whose headers exceed maxResponseHeaders (S1-EGR-9).
var ErrHeadersTooLarge = errors.New("egress: response headers too large")

// Policy controls whether a workspace may contact private and hub addresses.
type Policy struct{ AllowPrivate bool }

// Service caches a dedicated transport per workspace and a separate hub client.
type Service struct {
	policy     func(context.Context, string) (bool, error)
	origins    func() (string, string)
	resolver   *net.Resolver
	interfaces func() ([]net.Addr, error)
	hubDialer  *net.Dialer
	hub        *http.Client
	mu         sync.Mutex
	workspaces map[string]*workspaceClients
	public     *workspaceClients
	private    *workspaceClients
	testHooks  atomic.Pointer[resolverOverrides]
	refreshMu  sync.Mutex
	addresses  atomic.Pointer[addressSnapshot]
	failures   atomic.Int64 // failed address refreshes in a row
	jobs       atomic.Pointer[jobs.Runner]
}

// New uses system DNS and interface addresses. The app supplies the workspace
// policy reader and its current effective public and machine origins.
func New(policy func(context.Context, string) (bool, error), origins func() (string, string)) *Service {
	return newService(policy, origins)
}

type option func(*Service)

func withNetwork(resolver *net.Resolver, interfaces func() ([]net.Addr, error)) option {
	return func(s *Service) {
		s.resolver, s.interfaces = resolver, interfaces
	}
}

func newService(policy func(context.Context, string) (bool, error), origins func() (string, string), opts ...option) *Service {
	if origins == nil {
		origins = func() (string, string) { return "", "" }
	}
	s := &Service{
		policy: policy, origins: origins, resolver: net.DefaultResolver, interfaces: net.InterfaceAddrs,
		workspaces: make(map[string]*workspaceClients),
	}
	for _, opt := range opts {
		opt(s)
	}
	s.hubDialer = s.newDialer()
	s.hub = s.makeClient(s.hubDialer)
	return s
}

const refreshJob = "egress_addresses"

// RegisterJobs schedules a refresh of the hub's own addresses.
func (s *Service) RegisterJobs(r *jobs.Runner) error {
	s.jobs.Store(r)
	return r.Register(jobs.Job{
		Name: refreshJob, Schedule: s.refreshSchedule(), Timeout: 10 * time.Second, Run: s.RefreshAddresses,
		OwnAlert: true, // AddressesHealth
	})
}

func (s *Service) refreshSchedule() jobs.Schedule {
	return refreshSchedule{Schedule: jobs.Every(5 * time.Minute), failures: &s.failures}
}

// refreshSchedule runs the refresh every 5 minutes, and 2, 4, 8 and then every 16 seconds after a failed one.
type refreshSchedule struct {
	jobs.Schedule
	failures *atomic.Int64
}

func (r refreshSchedule) Next(after time.Time) time.Time {
	if n := r.failures.Load(); n > 0 {
		return after.Add(time.Second << min(n, 4))
	}
	return r.Schedule.Next(after)
}

// reschedule moves the next refresh after the outcome of one changed when it is due.
func (s *Service) reschedule() {
	if r := s.jobs.Load(); r != nil {
		_ = r.Reschedule(refreshJob, s.refreshSchedule())
	}
}

// maxResponseHeaders bounds the headers of an answer (S1-EGR-9). Go parses them before the caller sees the answer, and
// its default of 10 MB costs over 100 MB of memory when they are many short lines.
const maxResponseHeaders = 64 << 10

// Hub returns the unrestricted client for hub-configured destinations.
func (s *Service) Hub() *http.Client { return s.hub }

// HubDialContext opens a TCP connection to a hub-configured destination.
func (s *Service) HubDialContext(ctx context.Context, network, address string) (net.Conn, error) {
	return s.dial(ctx, s.hubDialer, network, address)
}

func (s *Service) newDialer() *net.Dialer {
	return &net.Dialer{Resolver: s.resolver, Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}
}

func (s *Service) makeClient(dialer *net.Dialer) *http.Client {
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			return s.dial(ctx, dialer, network, address)
		},
		TLSHandshakeTimeout: 5 * time.Second,
		ForceAttemptHTTP2:   true, MaxIdleConns: 100, IdleConnTimeout: 90 * time.Second,
		ExpectContinueTimeout: time.Second, MaxResponseHeaderBytes: maxResponseHeaders,
		// A peer can go silent without a reset (a dropped NAT entry). Without a health
		// check the pooled HTTP/2 connection is never closed: cancelled streams keep it
		// busy, so every later request to that host times out on it.
		// The default receive buffer of 4 MiB per stream fills when the hub's own client reads slowly.
		HTTP2: &http.HTTP2Config{SendPingTimeout: h2PingAfter, PingTimeout: h2PingTimeout, MaxReceiveBufferPerStream: 256 << 10},
	}
	return &http.Client{Transport: transport, CheckRedirect: func(_ *http.Request, via []*http.Request) error {
		if len(via) > 10 {
			return errors.New("egress: too many redirects")
		}
		return nil
	}}
}
