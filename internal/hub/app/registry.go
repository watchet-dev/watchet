package app

import (
	"context"
	"sync"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/jobs"
)

// Modules returns Stage 0 modules in registration order.
func Modules() []Module { return []Module{&healthModule{}} }

type healthModule struct {
	app     *App
	mu      sync.RWMutex
	diskErr error
}

func (*healthModule) Name() string { return "health" }

func (m *healthModule) Register(a *App, r *httpx.Router) error {
	m.app = a
	r.Handle("GET /api/watchet/health", access.Public, a.Health.Handle, httpx.Hosts(httpx.AnyHost))
	if err := a.Health.Register("disk", m.diskStatus); err != nil {
		return err
	}
	if err := a.Jobs.Register(jobs.Job{Name: "health_probe", Schedule: jobs.Every(10 * time.Second), Timeout: 8 * time.Second, Run: a.Health.Probe}); err != nil {
		return err
	}
	return a.Jobs.Register(jobs.Job{Name: "disk_check", Schedule: jobs.Every(30 * time.Second), Timeout: 5 * time.Second, Run: m.checkDisk})
}

func (m *healthModule) Start(ctx context.Context) error {
	_ = m.checkDisk(ctx)
	return nil
}

func (*healthModule) Stop(context.Context) error { return nil }

func (m *healthModule) checkDisk(ctx context.Context) error {
	err := m.app.DB.CheckDisk(ctx)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.diskErr = err
	return err
}

func (m *healthModule) diskStatus(context.Context) error {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.diskErr
}
