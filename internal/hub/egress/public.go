package egress

import (
	"context"
	"net"
	"net/http"
)

// Public returns a client restricted to public addresses for hub lookups that serve every workspace, such as
// domain registries: no workspace policy applies, so none may widen it. The client is replaced when the hub's
// addresses change; take it again for each request.
func (s *Service) Public() *http.Client {
	s.mu.Lock()
	defer s.mu.Unlock()
	clients := s.publicLocked()
	if clients.client == nil {
		clients.client = s.workspaceClient(clients, false, false)
	}
	return clients.client
}

// DialPublic opens a raw connection under the restriction of Public.
func (s *Service) DialPublic(ctx context.Context, network, address string) (net.Conn, error) {
	s.mu.Lock()
	clients := s.publicLocked()
	s.mu.Unlock()
	return s.dialCurrent(ctx, clients, s.workspaceDialer(clients), network, address)
}

func (s *Service) publicLocked() *workspaceClients {
	if s.public == nil {
		s.public = &workspaceClients{policy: Policy{}}
	}
	return s.public
}

func (s *Service) retirePublicLocked() {
	if s.public == nil {
		return
	}
	s.public.retired.Store(true)
	if s.public.client != nil {
		s.public.client.CloseIdleConnections()
	}
	s.public = nil
}
