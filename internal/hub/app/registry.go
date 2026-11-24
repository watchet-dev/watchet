package app

import (
	"context"
	"sync"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/account"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/jobs"
	"github.com/watchet-dev/watchet/internal/hub/setup"
	usersapi "github.com/watchet-dev/watchet/internal/hub/users/api"
	workspacesapi "github.com/watchet-dev/watchet/internal/hub/workspaces/api"
)

// Modules returns Stage 0 modules in registration order.
func Modules() []Module { return []Module{&healthModule{}, identityModule{}, workspaceModule{}} }

type identityModule struct{}

func (identityModule) Name() string { return "identity" }

func (identityModule) Register(a *App, r *httpx.Router) error {
	source := a.Config.Source["WATCHET_PUBLIC_URL"]
	a.setup = setup.New(setup.Options{
		DB: a.DB, Auth: a.Auth, Workspaces: a.Workspaces, Clock: a.Clock, Log: a.setupLog, Started: a.Started,
		Public: a.Config.PublicURL, Machine: a.Config.MachineURL, Listen: a.Config.HTTP,
		OriginLocked:    a.Config.PublicURL != "" && (source == "env" || source == "flag"),
		NormalizeOrigin: func(raw string) (string, error) { return NormalizeOrigin(raw, a.Config.Dev) },
		Complete:        a.completeSetup,
	})
	a.setup.Register(r)
	account.Routes{Auth: a.Auth, Access: a.Access, DB: a.DB, Clock: a.Clock, Origins: a.origins}.Register(r)
	return nil
}

func (identityModule) Start(context.Context) error { return nil }
func (identityModule) Stop(context.Context) error  { return nil }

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

type workspaceModule struct{}

func (workspaceModule) Name() string { return "workspaces" }

func (workspaceModule) Register(a *App, r *httpx.Router) error {
	routes := workspacesapi.Routes{DB: a.DB, Access: a.Access, Auth: a.Auth, Workspaces: a.Workspaces, Clock: a.Clock, Origins: a.origins}
	routes.Register(r)
	usersapi.Routes{DB: a.DB, Access: a.Access, Auth: a.Auth}.Register(r)
	return nil
}

func (workspaceModule) Start(context.Context) error { return nil }
func (workspaceModule) Stop(context.Context) error  { return nil }
