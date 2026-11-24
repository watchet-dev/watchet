// Package agentdist serves embedded, version-matched agent binaries.
package agentdist

import (
	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
)

// Register installs the agent download route on both configured hosts.
func Register(r *httpx.Router) {
	r.Handle("GET /dl/agent/{arch}", access.Public, handler(), httpx.Hosts(httpx.MachineHost), writeDeadline())
}
