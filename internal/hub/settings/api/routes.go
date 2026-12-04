// Package api serves hub settings and operational reporting.
package api

import (
	"io"
	"sync"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/jobs"
	"github.com/watchet-dev/watchet/internal/hub/secrets"
)

// Routes uses immutable configuration and app-scoped operational services.
type Routes struct {
	DB      *db.DB
	Access  *access.Service
	Clock   clock.Clock
	Jobs    *jobs.Runner
	Keys    *secrets.Keyring
	Router  *httpx.Router
	Options Options
	Extra   []func(io.Writer)
	patchMu sync.Mutex
	usageMu sync.Mutex
	usage   usageCache
}

// Register mounts the settings and operational endpoints.
func (a *Routes) Register(r *httpx.Router) {
	r.Handle("GET /api/watchet/settings", access.Admin, a.get)
	r.Handle("PATCH /api/watchet/settings", access.Admin, a.patch)
	r.Handle("GET /api/watchet/system", access.Admin, a.system)
	r.Handle("GET /api/watchet/self/metrics", access.Machine("metrics"), a.metrics, httpx.Hosts(httpx.AnyHost))
}
