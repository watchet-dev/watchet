package apptest

import (
	"testing"

	"github.com/watchet-dev/watchet/internal/hub/gateway/gatewaytest"
)

func OnAgentPing(fn func() bool) gatewaytest.Option { return gatewaytest.OnPing(fn) }

func WithAgents() Option { return func(h *Hub) { h.agents = true } }

func (h *Hub) WireAgent(t *testing.T, token string, opts ...gatewaytest.Option) *gatewaytest.Agent {
	t.Helper()
	if !h.agents {
		t.Fatal("agent fixture requires WithAgents")
	}
	return gatewaytest.New(t, h.server.Client(), h.URL(), token, opts...)
}

func WithAgentRelease(version string) Option {
	return func(h *Hub) { h.agentRelease = version }
}
