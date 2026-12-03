package apptest

import (
	"testing"

	"github.com/watchet-dev/watchet/internal/hub/gateway/gatewaytest"
)

// TestAgent is the wire client available before the full agent harness.
type (
	TestAgent   = gatewaytest.Agent
	AgentOption = gatewaytest.Option
)

func OnAgentPing(fn func() bool) AgentOption { return gatewaytest.OnPing(fn) }

func WithAgents() Option { return func(h *Hub) { h.agents = true } }

func (h *Hub) Agent(t *testing.T, _ string, token string, opts ...AgentOption) *TestAgent {
	t.Helper()
	if !h.agents {
		t.Fatal("agent fixture requires WithAgents")
	}
	return gatewaytest.New(t, h.server.Client(), h.URL(), token, opts...)
}
