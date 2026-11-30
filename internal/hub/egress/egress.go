// Package egress builds outbound clients for hub and workspace traffic.
package egress

import (
	"context"
	"errors"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/jobs"
)

// ErrNotAllowed is the sanitized cause of an address-policy refusal.
var ErrNotAllowed = errors.New("egress: address not allowed")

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
	workspaces map[string]*http.Client
	refreshMu  sync.Mutex
	addresses  atomic.Pointer[addressSnapshot]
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
		workspaces: make(map[string]*http.Client),
	}
	for _, opt := range opts {
		opt(s)
	}
	s.hubDialer = s.newDialer()
	s.hub = s.makeClient(s.hubDialer)
	return s
}

// RegisterJobs schedules a refresh of the hub's own addresses.
func (s *Service) RegisterJobs(r *jobs.Runner) error {
	return r.Register(jobs.Job{
		Name: "egress_addresses", Schedule: jobs.Every(5 * time.Minute), Timeout: 10 * time.Second, Run: s.RefreshAddresses,
	})
}

// Hub returns the unrestricted client for hub-configured destinations.
func (s *Service) Hub() *http.Client { return s.hub }

// HubDialContext opens a TCP connection to a hub-configured destination.
func (s *Service) HubDialContext(ctx context.Context, network, address string) (net.Conn, error) {
	return s.hubDialer.DialContext(ctx, network, address)
}

// Workspace returns the client for the current policy of a workspace.
func (s *Service) Workspace(ctx context.Context, workspaceID string) (*http.Client, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if client := s.workspaces[workspaceID]; client != nil {
		return client, nil
	}
	allowPrivate, err := s.policy(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	transport := &workspaceTransport{allowPrivate: allowPrivate}
	dialer := s.Dialer(Policy{AllowPrivate: allowPrivate})
	control := dialer.Control
	dialer.Control = func(network, address string, conn syscall.RawConn) error {
		// A request may pass RoundTrip's check and still be resolving when the policy changes.
		if transport.retired.Load() {
			return ErrNotAllowed
		}
		return control(network, address, conn)
	}
	client := s.makeClient(dialer)
	transport.Transport = client.Transport.(*http.Transport)
	client.Transport = transport
	s.workspaces[workspaceID] = client
	return client, nil
}

// Invalidate retires the transport cached under the previous workspace policy.
func (s *Service) Invalidate(workspaceID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if client := s.workspaces[workspaceID]; client != nil {
		client.Transport.(*workspaceTransport).retire()
		delete(s.workspaces, workspaceID)
	}
}

// CloseIdleConnections releases idle sockets as the app shuts down.
func (s *Service) CloseIdleConnections() {
	s.hub.CloseIdleConnections()
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, client := range s.workspaces {
		client.Transport.(*workspaceTransport).retire()
		delete(s.workspaces, id)
	}
}

func (s *Service) newDialer() *net.Dialer {
	return &net.Dialer{Resolver: s.resolver, Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}
}

func (s *Service) makeClient(dialer *net.Dialer) *http.Client {
	transport := &http.Transport{
		DialContext: dialer.DialContext, TLSHandshakeTimeout: 5 * time.Second,
		ForceAttemptHTTP2: true, MaxIdleConns: 100, IdleConnTimeout: 90 * time.Second,
		ExpectContinueTimeout: time.Second,
	}
	return &http.Client{Transport: transport, CheckRedirect: func(_ *http.Request, via []*http.Request) error {
		if len(via) > 10 {
			return errors.New("egress: too many redirects")
		}
		return nil
	}}
}

type workspaceTransport struct {
	*http.Transport
	allowPrivate bool
	retired      atomic.Bool
}

func (t *workspaceTransport) retire() {
	t.retired.Store(true)
	t.CloseIdleConnections()
}

func (t *workspaceTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if t.retired.Load() {
		return nil, ErrNotAllowed
	}
	resp, err := t.Transport.RoundTrip(req)
	if t.retired.Load() {
		t.CloseIdleConnections()
	}
	if errors.Is(err, ErrNotAllowed) {
		return nil, ErrNotAllowed
	}
	return resp, err
}
