package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime/debug"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/health"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/jobs"
	"github.com/watchet-dev/watchet/internal/hub/secrets"
	"github.com/watchet-dev/watchet/internal/hub/settings"
	"github.com/watchet-dev/watchet/internal/hub/users"
	"github.com/watchet-dev/watchet/internal/version"
)

// App holds the hub's shared services.
type App struct {
	Config  Config
	Clock   clock.Clock
	Log     *slog.Logger
	DB      *db.DB
	Keys    *secrets.Keyring
	Jobs    *jobs.Runner
	Health  *health.Registry
	Router  *httpx.Router
	Started time.Time

	startedModules []Module
	setupRequired  atomic.Bool
}

// Module registers routes and services, then manages its background work.
type Module interface {
	Name() string
	Register(a *App, r *httpx.Router) error
	Start(ctx context.Context) error
	Stop(ctx context.Context) error
}

func (a *App) startModules(ctx context.Context, modules []Module) error {
	for _, module := range modules {
		if err := module.Register(a, a.Router); err != nil {
			return fmt.Errorf("register %s: %w", module.Name(), err)
		}
	}
	a.Router.Freeze()
	if a.Keys != nil {
		a.Keys.Freeze()
	}
	if a.Health != nil {
		a.Health.Freeze()
	}
	if a.Jobs != nil {
		a.Jobs.Freeze()
	}
	for _, module := range modules {
		if err := module.Start(ctx); err != nil {
			stop, cancel := clock.WithTimeout(ctx, a.Clock, 9*time.Second)
			defer cancel()
			return errors.Join(fmt.Errorf("start %s: %w", module.Name(), err), a.stopModules(stop))
		}
		a.startedModules = append(a.startedModules, module)
	}
	return nil
}

func (a *App) stopModules(ctx context.Context) error {
	var result error
	for len(a.startedModules) > 0 {
		last := len(a.startedModules) - 1
		module := a.startedModules[last]
		a.startedModules = a.startedModules[:last]
		done := make(chan error, 1)
		go func() { done <- module.Stop(ctx) }()
		select {
		case err := <-done:
			if err != nil {
				result = errors.Join(result, fmt.Errorf("module %s: %w", module.Name(), err))
			}
		case <-ctx.Done():
			return errors.Join(result, fmt.Errorf("module %s: %w", module.Name(), ctx.Err()))
		}
	}
	return result
}

// Run serves the hub until ctx is cancelled and returns the process exit code.
func Run(ctx context.Context, args []string, env func(string) (string, bool), environ []string, out io.Writer) int {
	config, err := LoadConfig(args, env)
	if err != nil {
		log := newLogger(Config{}, out)
		log.Error("invalid configuration", "error", err)
		return 2
	}
	syscall.Umask(0o077)
	config.applyMemory(func(n int64) { debug.SetMemoryLimit(n) }, func(n int) { debug.SetGCPercent(n) })
	log := newLogger(config, out)
	a := &App{Config: config, Clock: clock.Real(), Log: log}
	a.Started = a.Clock.Now()
	if err := a.serve(ctx, environ); err != nil {
		if !errors.Is(err, db.ErrMigrationFailed) {
			log.Error("hub stopped", "error", err)
		}
		return 1
	}
	return 0
}

func (a *App) serve(ctx context.Context, environ []string) (err error) {
	lock, err := lockDir(a.Config.DataDir)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, lock.Close()) }()
	bootCtx, cancel := clock.WithTimeout(ctx, a.Clock, 5*time.Minute)
	defer cancel()
	if err := a.open(bootCtx); err != nil {
		if a.DB != nil {
			err = errors.Join(err, a.DB.Close(context.WithoutCancel(ctx)))
		}
		return err
	}
	a.Config.logEffective(a.Log, environ)
	a.Router = httpx.NewRouter(httpx.RouterDeps{
		Clock: a.Clock, Log: a.Log, Origins: a.origins,
		TrustedProxies: a.Config.TrustedProxies, SetupRequired: a.setupRequired.Load,
	})
	a.Jobs = jobs.NewRunner(a.Clock, a.Log)
	a.Health = health.New(a.Clock, a.DB, version.Version)
	background, stopBackground := context.WithCancel(context.WithoutCancel(ctx))
	defer stopBackground()
	server := httpx.NewServer(a.Config.HTTP, a.Router)
	defer func() { err = errors.Join(err, a.shutdown(ctx, server)) }()
	if err := a.startModules(background, Modules()); err != nil {
		return err
	}
	a.Jobs.Start(background)
	listen := net.ListenConfig{}
	listener, err := listen.Listen(ctx, "tcp", a.Config.HTTP)
	if err != nil {
		return err
	}
	a.Log.Info("listening", "address", listener.Addr().String(), "version", version.Version, "data_dir", a.Config.DataDir)
	served := make(chan error, 1)
	go func() { served <- server.Serve(listener) }()
	select {
	case <-ctx.Done():
		return nil
	case err := <-served:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

func (a *App) open(ctx context.Context) error {
	path := filepath.Join(a.Config.DataDir, "watchet.db")
	var existing settings.Settings
	if _, err := os.Stat(path); err == nil {
		if err := db.Inspect(ctx, path, func(ctx context.Context, q db.Querier) error {
			hasSettings, err := db.HasTable(ctx, q, "settings")
			if err != nil || !hasSettings {
				return err
			}
			existing, err = settings.Get(ctx, q)
			return err
		}); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	keys, err := secrets.Load(a.Config.DataDir, a.Config.EncryptionKey, a.Config.EncryptionKeysOld, existing.KeyCheck, a.Log)
	if err != nil {
		return err
	}
	if err := keys.Verify(existing.KeyCheck); err != nil {
		return err
	}
	if err := a.Config.ApplySettings(existing.PublicURL, existing.MachineURL); err != nil {
		return err
	}
	a.Keys = keys
	a.DB, err = db.Open(ctx, db.Options{Path: path, Clock: a.Clock, Log: a.Log, MinFreeBytes: a.Config.MinFreeMB << 20})
	if err != nil {
		return err
	}
	if _, err := a.DB.Migrate(ctx, a.Config.DataDir, version.Version); err != nil {
		return err
	}
	if err := keys.Check(ctx, a.DB); err != nil {
		return err
	}
	required, err := users.Empty(ctx, a.DB.Reader())
	a.setupRequired.Store(required)
	return err
}

func (a *App) shutdown(parent context.Context, server *http.Server) error {
	parent = context.WithoutCancel(parent)
	total, cancel := clock.WithTimeout(parent, a.Clock, 10*time.Second)
	defer cancel()
	components, stopComponents := clock.WithTimeout(total, a.Clock, 9*time.Second)
	defer stopComponents()
	requests, stopRequests := clock.WithTimeout(components, a.Clock, 5*time.Second)
	err := server.Shutdown(requests)
	stopRequests()
	if err != nil {
		err = errors.Join(fmt.Errorf("HTTP server: %w", err), server.Close())
	}
	err = errors.Join(err, a.stopModules(components))
	if jobsErr := a.Jobs.Stop(components); jobsErr != nil {
		err = errors.Join(err, fmt.Errorf("job runner: %w", jobsErr))
	}
	if dbErr := a.DB.Close(total); dbErr != nil {
		err = errors.Join(err, fmt.Errorf("database: %w", dbErr))
	}
	return err
}

func lockDir(dir string) (*os.File, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	info, err := os.Stat(dir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || info.Mode().Perm()&0o022 != 0 {
		return nil, errors.New("data dir may not be writable by group or others")
	}
	lock, err := os.OpenFile(filepath.Join(dir, "watchet.lock"), os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return nil, err
	}
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = lock.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errors.New("another watchet process uses this data dir")
		}
		return nil, err
	}
	return lock, nil
}

func (a *App) origins() (public, machine string) {
	return a.Config.PublicURL, a.Config.MachineURL
}
