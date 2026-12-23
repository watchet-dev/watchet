package egress

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

// ProbeOptions selects the TLS policy for an HTTP check.
type ProbeOptions struct{ InsecureTLS bool }

type workspaceClients struct {
	policy        Policy
	retired       atomic.Bool
	client        *http.Client
	probe         *http.Client
	insecureProbe *http.Client
}

type resolverOverrides struct {
	loopback bool
	roots    *x509.CertPool
	hosts    map[string][]netip.Addr
}

func (s *Service) workspaceLocked(ctx context.Context, id string) (*workspaceClients, error) {
	if clients := s.workspaces[id]; clients != nil {
		return clients, nil
	}
	private, err := s.policy(ctx, id)
	if err != nil {
		return nil, err
	}
	clients := &workspaceClients{policy: Policy{AllowPrivate: private}}
	s.workspaces[id] = clients
	return clients, nil
}

// Workspace returns the client for the current policy of a workspace.
func (s *Service) Workspace(ctx context.Context, id string) (*http.Client, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	clients, err := s.workspaceLocked(ctx, id)
	if err != nil {
		return nil, err
	}
	if clients.client == nil {
		clients.client = s.workspaceClient(clients, false, false)
	}
	return clients.client, nil
}

// Probe returns a workspace client whose caller controls redirects.
func (s *Service) Probe(ctx context.Context, id string, opts ProbeOptions) (*http.Client, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	clients, err := s.workspaceLocked(ctx, id)
	if err != nil {
		return nil, err
	}
	if opts.InsecureTLS {
		if clients.insecureProbe == nil {
			clients.insecureProbe = s.workspaceClient(clients, true, true)
		}
		return clients.insecureProbe, nil
	}
	if clients.probe == nil {
		clients.probe = s.workspaceClient(clients, true, false)
	}
	return clients.probe, nil
}

func (s *Service) workspaceClient(clients *workspaceClients, probe, insecure bool) *http.Client {
	dial := s.workspaceDialer(clients)
	client := s.makeClient(dial)
	transport := client.Transport.(*http.Transport)
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		return s.dialCurrent(ctx, clients, dial, network, address)
	}
	if probe {
		transport.TLSClientConfig = &tls.Config{RootCAs: s.RootCAs(), MinVersion: tls.VersionTLS12, InsecureSkipVerify: insecure} // #nosec G402 -- Explicit workspace probe opt-in.
		transport.MaxIdleConnsPerHost = 1
		transport.IdleConnTimeout = 30 * time.Second
		client.CheckRedirect = func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		}
	}
	client.Transport = &workspaceTransport{Transport: transport, retired: &clients.retired}
	return client
}

// InspectTLS performs a guarded handshake and returns the peer chain for caller verification.
func (s *Service) InspectTLS(ctx context.Context, id, host string, port int) (*tls.ConnectionState, error) {
	conn, err := s.DialWorkspace(ctx, id, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	// crypto/tls omits SNI automatically when ServerName is an IP literal.
	tlsConn := tls.Client(conn, &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12, InsecureSkipVerify: true}) // #nosec G402 -- The certificate probe verifies chain and hostname separately.
	if err := tlsConn.HandshakeContext(ctx); err != nil {
		return nil, err
	}
	state := tlsConn.ConnectionState()
	return &state, nil
}

// RootCAs returns the configured probe trust pool, or nil to use the system roots.
func (s *Service) RootCAs() *x509.CertPool {
	if hooks := s.testHooks.Load(); hooks != nil {
		return hooks.roots
	}
	return nil
}

// DialWorkspace opens a raw connection using the workspace's current policy.
func (s *Service) DialWorkspace(ctx context.Context, id, network, address string) (net.Conn, error) {
	s.mu.Lock()
	clients, err := s.workspaceLocked(ctx, id)
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return s.dialCurrent(ctx, clients, s.workspaceDialer(clients), network, address)
}

// DialWorkspaceSession opens a connection that is kept between requests (S19-CON-1): once the workspace's policy
// changes, it sends and reads nothing more.
func (s *Service) DialWorkspaceSession(ctx context.Context, id, network, address string) (net.Conn, error) {
	clients, err := s.clients(ctx, id)
	if err != nil {
		return nil, err
	}
	conn, err := s.dialCurrent(ctx, clients, s.workspaceDialer(clients), network, address)
	if err != nil {
		return nil, err
	}
	return &sessionConn{Conn: conn, retired: &clients.retired}, nil
}

// sessionConn refuses to go on under a policy that is no longer the workspace's.
type sessionConn struct {
	net.Conn
	retired *atomic.Bool
}

func (c *sessionConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if c.retired.Load() {
		_ = c.Close()
		return 0, ErrNotAllowed
	}
	return n, err
}

func (c *sessionConn) Write(p []byte) (int, error) {
	if c.retired.Load() {
		_ = c.Close()
		return 0, ErrNotAllowed
	}
	return c.Conn.Write(p)
}

func (s *Service) workspaceDialer(clients *workspaceClients) *net.Dialer {
	dial := s.Dialer(clients.policy)
	control := dial.Control
	dial.Control = func(network, address string, conn syscall.RawConn) error {
		if clients.retired.Load() {
			return ErrNotAllowed
		}
		return control(network, address, conn)
	}
	return dial
}

func (s *Service) dialCurrent(ctx context.Context, clients *workspaceClients, dial *net.Dialer, network, address string) (net.Conn, error) {
	if clients.retired.Load() {
		return nil, ErrNotAllowed
	}
	conn, err := s.dial(ctx, dial, network, address)
	if clients.retired.Load() {
		if conn != nil {
			_ = conn.Close()
		}
		return nil, ErrNotAllowed
	}
	return conn, err
}

func (s *Service) staticIPs(host string) []netip.Addr {
	if hooks := s.testHooks.Load(); hooks != nil {
		return hooks.hosts[strings.ToLower(strings.TrimSuffix(host, "."))]
	}
	return nil
}

func (s *Service) lookupHost(ctx context.Context, host string) ([]netip.Addr, error) {
	if ips := s.staticIPs(host); len(ips) != 0 {
		return ips, nil
	}
	return s.resolver.LookupNetIP(ctx, "ip", host)
}

func (s *Service) dial(ctx context.Context, dial *net.Dialer, network, address string) (net.Conn, error) {
	if host, port, err := net.SplitHostPort(address); err == nil {
		if ips := s.staticIPs(host); len(ips) != 0 {
			return dialStatic(ctx, dial, network, port, ips)
		}
	}
	return dial.DialContext(ctx, network, address)
}

func dialStatic(ctx context.Context, dial *net.Dialer, network, port string, ips []netip.Addr) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, dial.Timeout)
	defer cancel()
	var first error
	for _, ip := range ips {
		conn, err := dial.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if err == nil {
			return conn, nil
		}
		if first == nil {
			first = err
		}
	}
	return nil, first
}

// Invalidate retires all clients under the previous workspace policy.
func (s *Service) Invalidate(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.retireWorkspaceLocked(id)
}

// CloseIdleConnections releases idle sockets as the app shuts down.
func (s *Service) CloseIdleConnections() {
	s.hub.CloseIdleConnections()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.retirePublicLocked()
	s.retirePrivateLocked()
	for id := range s.workspaces {
		s.retireWorkspaceLocked(id)
	}
}

func (s *Service) retireWorkspaceLocked(id string) {
	clients := s.workspaces[id]
	if clients == nil {
		return
	}
	clients.retired.Store(true)
	for _, client := range []*http.Client{clients.client, clients.probe, clients.insecureProbe} {
		if client != nil {
			client.CloseIdleConnections()
		}
	}
	delete(s.workspaces, id)
}

type workspaceTransport struct {
	*http.Transport
	retired *atomic.Bool
}

func (t *workspaceTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if t.retired.Load() {
		return nil, ErrNotAllowed
	}
	resp, err := t.Transport.RoundTrip(req)
	if t.retired.Load() {
		t.CloseIdleConnections()
	}
	switch {
	case errors.Is(err, ErrNotAllowed):
		return nil, ErrNotAllowed
	case errors.Is(err, ErrAddressesUnknown):
		return nil, ErrAddressesUnknown
	case headersTooLarge(err):
		return nil, ErrHeadersTooLarge
	}
	return resp, err
}

// headersTooLarge recognizes the errors of net/http for an answer over MaxResponseHeaderBytes, HTTP/1 and HTTP/2; the
// package exports neither.
func headersTooLarge(err error) bool {
	return err != nil && (strings.Contains(err.Error(), "server response headers exceeded") ||
		strings.Contains(err.Error(), "response header list larger than advertised limit"))
}
