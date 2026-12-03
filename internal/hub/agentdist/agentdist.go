// Package agentdist serves embedded, version-matched agent binaries.
package agentdist

import (
	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
)

// Register installs the agent download and installer routes.
func Register(r *httpx.Router, machineOrigin func() string) {
	r.Handle("GET /dl/agent/{arch}", access.Public, handler(), httpx.Hosts(httpx.MachineHost), writeDeadline())
	r.Handle("GET /install-agent.sh", access.Public, installHandler(machineOrigin), httpx.Hosts(httpx.MachineHost))
}
