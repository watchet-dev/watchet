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
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/watchet-dev/watchet/internal/agent/release"
	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/auth"
	"github.com/watchet-dev/watchet/internal/hub/backups"
	"github.com/watchet-dev/watchet/internal/hub/dashboard"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/egress"
	"github.com/watchet-dev/watchet/internal/hub/errtrack"
	"github.com/watchet-dev/watchet/internal/hub/gateway"
	"github.com/watchet-dev/watchet/internal/hub/groups"
	"github.com/watchet-dev/watchet/internal/hub/health"
	"github.com/watchet-dev/watchet/internal/hub/heartbeats"
	"github.com/watchet-dev/watchet/internal/hub/hostmetrics"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/jobs"
	"github.com/watchet-dev/watchet/internal/hub/maintenance"
	"github.com/watchet-dev/watchet/internal/hub/netcheck"
	"github.com/watchet-dev/watchet/internal/hub/notify"
	"github.com/watchet-dev/watchet/internal/hub/notify/email"
	"github.com/watchet-dev/watchet/internal/hub/quota"
	"github.com/watchet-dev/watchet/internal/hub/s3"
	"github.com/watchet-dev/watchet/internal/hub/secrets"
	"github.com/watchet-dev/watchet/internal/hub/selfbackup"
	"github.com/watchet-dev/watchet/internal/hub/servers"
	"github.com/watchet-dev/watchet/internal/hub/settings"
	"github.com/watchet-dev/watchet/internal/hub/sites"
	"github.com/watchet-dev/watchet/internal/hub/status"
	"github.com/watchet-dev/watchet/internal/hub/users"
	"github.com/watchet-dev/watchet/internal/hub/windows"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
	"github.com/watchet-dev/watchet/internal/version"
)

// App holds the hub's shared services.
type App struct {
	Metrics     []func(io.Writer)
	Config      Config
	Clock       clock.Clock
	Log         *slog.Logger
	DB          *db.DB
	Keys        *secrets.Keyring
	Jobs        *jobs.Runner
	Health      *health.Registry
	Auth        *auth.Service
	Access      *access.Service
	Workspaces  *workspaces.Service
	SelfBackup  *selfbackup.Service
	Egress      *egress.Service
	Netcheck    *netcheck.Service
	Alerting    *alerting.Engine
	Notify      *notify.Sender
	Maintenance *maintenance.Service
	Quota       *quota.Service
	Dashboard   *dashboard.Registry
	Servers     *servers.Service
	Sites       *sites.Service
	HostMetrics *hostmetrics.Service
	Errors      *errtrack.Service
	Backups     *backups.Service
	Heartbeats  *heartbeats.Service
	Groups      *groups.Service
	Windows     *windows.Service
	Status      *status.Service
	Gateway     *gateway.Gateway
	Router      *httpx.Router
	Started     time.Time

	modules            []Module
	startedModules     []Module
	noUsers            bool
	notice             *slog.Logger
	runtimeOrigins     atomic.Pointer[origins]
	reportInviteLimits func(map[string]uint64)
	reportSiteLimits   func(map[string]uint64)
	reportErrorLimits  func(map[string]uint64)
	reportBackupLimits func(map[string]uint64)
}

// Module registers routes and services, then manages its background work.
type Module interface {
	Name() string
	Register(a *App, r *httpx.Router) error
	Start(ctx context.Context) error
	Stop(ctx context.Context) error
}

func (a *App) registerModules(modules []Module) error {
	for _, module := range modules {
		if err := module.Register(a, a.Router); err != nil {
			return fmt.Errorf("register %s: %w", module.Name(), err)
		}
	}
	a.Router.Freeze()
	if a.Workspaces != nil {
		a.Workspaces.Freeze()
	}
	if a.SelfBackup != nil {
		a.SelfBackup.Freeze()
	}
	if a.Access != nil {
		a.Access.Freeze()
	}
	if a.Keys != nil {
		a.Keys.Freeze()
	}
	if a.Health != nil {
		a.Health.Freeze()
	}
	if a.Alerting != nil {
		a.Alerting.Freeze()
	}
	if a.Notify != nil {
		a.Notify.Freeze()
	}
	if a.Maintenance != nil {
		a.Maintenance.Freeze()
	}
	if a.Quota != nil {
		a.Quota.Freeze()
	}
	if a.Dashboard != nil {
		a.Dashboard.Freeze()
	}
	if a.Sites != nil {
		a.Sites.Freeze()
	}
	if a.Servers != nil {
		a.Servers.Freeze()
	}
	if a.Gateway != nil {
		a.Gateway.Freeze()
	}
	if a.Jobs != nil {
		a.Jobs.Freeze()
	}
	return nil
}

func (a *App) startModules(ctx context.Context, modules []Module) error {
	if err := a.registerModules(modules); err != nil {
		return err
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
	a := newApp(config, clock.Real(), out)
	slog.SetDefault(a.Log) // packages without a logger of their own use the default one (S0-LOG-1)
	if err := a.serve(ctx, environ); err != nil {
		if !errors.Is(err, db.ErrMigrationFailed) {
			a.Log.Error("hub stopped", "error", err)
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
	background, stopBackground := context.WithCancel(context.WithoutCancel(ctx))
	defer stopBackground()
	if err := a.start(ctx, background, environ, Modules()); err != nil {
		return err
	}
	server := httpx.NewServer(a.Config.HTTP, a.Router)
	defer func() { err = errors.Join(err, a.shutdown(ctx, server)) }()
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

// StartInProcess starts the hub with a caller-owned listener and clock. A supplied
// module may replace a default module by name for an in-process fixture.
func StartInProcess(ctx context.Context, cfg Config, c clock.Clock, out io.Writer, modules ...Module) (*App, error) {
	a := newApp(cfg, c, out)
	selected := Modules()
	for _, module := range modules {
		replaced := false
		for i, existing := range selected {
			if existing.Name() == module.Name() {
				selected[i], replaced = module, true
				break
			}
		}
		if !replaced {
			selected = append(selected, module)
		}
	}
	if err := a.start(ctx, ctx, nil, selected); err != nil {
		return nil, err
	}
	return a, nil
}

// bootLimit bounds each part of the start but the migration.
const bootLimit = 5 * time.Minute

func (a *App) limited(ctx context.Context, part func(context.Context) error) error {
	ctx, cancel := clock.WithTimeout(ctx, a.Clock, bootLimit)
	defer cancel()
	return part(ctx)
}

func (a *App) start(ctx, background context.Context, environ []string, modules []Module) (err error) {
	defer func() {
		if err != nil && a.DB != nil {
			err = errors.Join(err, a.DB.Close(context.WithoutCancel(ctx)))
		}
	}()
	// A copy of the database cut by a limit would begin anew at the next start, and a large one never end.
	if err := a.limited(ctx, a.open); err != nil {
		return err
	}
	if _, err := a.DB.Migrate(ctx, a.Config.DataDir, version.Version); err != nil {
		return err
	}
	if err := a.limited(ctx, a.prepare); err != nil {
		return err
	}
	bootCtx, cancel := clock.WithTimeout(ctx, a.Clock, bootLimit)
	defer cancel()
	a.Config.logEffective(a.Log, environ)
	newAuth := auth.New
	if a.Config.TestLightHashing {
		newAuth = auth.NewLightHashing
	}
	a.Auth, err = newAuth(bootCtx, a.DB, a.Clock, a.Log)
	if err != nil {
		return err
	}
	a.Auth.UseKeys(a.Keys)
	a.initRegistries()
	if err := a.Access.RegisterMachineAuth("metrics", access.MetricsAuth(a.Config.MetricsToken)); err != nil {
		return err
	}
	if err := a.SelfBackup.RemoveLeftovers(); err != nil {
		a.Log.WarnContext(ctx, "leftovers of an unfinished self-backup were not removed", "error", err)
	}
	if err := a.startModules(background, modules); err != nil {
		return err
	}
	a.Auth.Start(background)
	a.Jobs.Start(background)
	if a.noUsers {
		a.notice.Info("no users yet; create the admin with: watchet user create-admin <email> --name <name>")
	}
	return nil
}

// NewForRestore prepares module registries without opening the database or starting services. The keyring
// must already carry the encrypted fields (RegisterSecrets).
func NewForRestore(cfg Config, keys *secrets.Keyring, c clock.Clock, out io.Writer) *App {
	a := newApp(cfg, c, out)
	a.Keys = keys
	a.modules = Modules()
	a.initRegistries()
	return a
}

// RestoreHooks registers modules without starting them and returns their restore hooks.
func (a *App) RestoreHooks() []selfbackup.RestoreHook {
	if !a.Router.Frozen() {
		if err := a.registerModules(a.modules); err != nil {
			return []selfbackup.RestoreHook{func(context.Context, *db.Tx, io.Writer) error { return err }}
		}
	}
	return a.SelfBackup.RestoreHooks()
}

// RegisterSecrets declares every encrypted field on a keyring. Serve, restore and the key CLI share it, so key
// status, re-encryption and backup manifests see the same fields.
func RegisterSecrets(keys *secrets.Keyring) error {
	if err := notify.RegisterSecrets(keys); err != nil {
		return err
	}
	if err := keys.RegisterField("settings", "telegram_bot_token"); err != nil {
		return err
	}
	if err := auth.RegisterSecrets(keys); err != nil {
		return err
	}
	if err := email.RegisterSecrets(keys); err != nil {
		return err
	}
	if err := sites.RegisterSecrets(keys); err != nil {
		return err
	}
	if err := backups.RegisterTargetSecrets(keys); err != nil {
		return err
	}
	if err := heartbeats.RegisterSecrets(keys); err != nil {
		return err
	}
	return errtrack.RegisterSecrets(keys)
}

func (a *App) initRegistries() {
	a.Access = access.New(a.DB, a.Auth)
	a.Workspaces = workspaces.NewService()
	a.SelfBackup = selfbackup.New(a.Config.DataDir, a.DB, a.Keys, a.Clock, a.Access)

	a.Router = httpx.NewRouter(httpx.RouterDeps{
		Clock: a.Clock, Log: a.Log, Origins: a.origins,
		TrustedProxies: a.Config.TrustedProxies,
		Authenticate: func(r *http.Request) (*http.Request, httpx.Identity, error) {
			public, _ := a.origins()
			return a.Access.Authenticate(r, strings.HasPrefix(public, "https://"))
		},
		AuthenticateToken:   a.Access.AuthenticateToken,
		AuthenticateMachine: a.Access.AuthenticateMachine,
		ResolveWorkspace:    a.Access.ResolveWorkspace,
	})
	a.Jobs = jobs.NewRunner(a.Clock, a.Log)
	a.Health = health.New(a.Clock, a.DB, version.Version)
	a.Egress = egress.New(func(ctx context.Context, workspaceID string) (bool, error) {
		return quota.AllowPrivateTargets(ctx, a.DB.Reader(), workspaceID)
	}, a.origins)
	dial := netcheck.DialContextFunc(a.Egress.HubDialContext)
	if a.Config.NetDial != nil {
		dial = a.Config.NetDial
	}
	a.Netcheck = netcheck.New(a.Clock, func(ctx context.Context) ([]string, error) {
		values, err := settings.Get(ctx, a.DB.Reader())
		return settings.NetcheckTargetList(values.NetcheckTargets), err
	}, dial)
	a.Alerting = alerting.New(a.DB, a.Clock, a.Log, func() string { public, _ := a.origins(); return public })
	a.Notify = notify.New(a.DB, a.Keys, a.Clock, a.Log, notify.Network{
		Online: a.Netcheck.Online, OnOnline: a.Netcheck.OnChange, NamesSilent: func() bool { return a.Sites.NamesSilent() },
	})
	a.Notify.SetChannelHealth(a.Alerting)
	a.Alerting.SetWake(a.Notify.Wake)
	a.Alerting.SetNotifierLookup(a.Notify.SendDirect)
	a.Maintenance = maintenance.New(a.DB, a.Clock, a.Log)
	a.Quota = quota.New(a.Clock, a.Egress.Invalidate)
	a.Dashboard = dashboard.New(a.DB, a.Clock, a.Log, a.Alerting, a.Quota)
	a.Sites = sites.New(a.DB, a.Clock, a.Log, a.Keys, a.Egress, a.Alerting, a.Netcheck, a.Config.ChecksConcurrency)
	if a.Config.TestDomainLookup != nil {
		a.Sites.UseDomainLookup(a.Config.TestDomainLookup)
	}
	a.HostMetrics = hostmetrics.New(a.DB, a.Clock, a.Alerting)
	a.Errors = errtrack.New(a.DB, a.Clock, a.Keys)
	a.Servers = servers.New(a.DB, a.Clock, a.Alerting, a.Quota, func() string { _, machine := a.origins(); return machine }, a.agentRelease())
	a.Gateway = gateway.New(a.DB, a.Clock, a.Log)
	a.Servers.SetGateway(a.Gateway, a.Gateway.PushConfig)
	a.Groups = groups.New(a.Clock)
	a.Windows = windows.New(a.DB, a.Clock)
	a.Status = status.New(a.DB, a.Clock, a.Quota, a.Windows)
	a.Heartbeats = heartbeats.New(a.DB, a.Clock, a.Log, a.Keys, a.Alerting, func() string { _, machine := a.origins(); return machine })
	storage := backups.NewStorage(a.Config.DataDir, a.DB, a.Clock, a.Gateway)
	storage.UseTargets(a.Keys, a.Egress.Workspace)
	storage.UseServers(a.Egress.DialWorkspaceSession)
	if b := a.Config.BackupS3; b != nil {
		storage.UseHubBucket(backups.HubBucket{
			S3: s3.Config{
				Endpoint: b.Endpoint, Region: b.Region, Bucket: b.Bucket, AccessKeyID: b.AccessKeyID,
				SecretAccessKey: b.SecretAccessKey, PathStyle: b.PathStyle,
			},
			Prefix: b.Prefix, HTTP: a.Egress.Hub(), TrashDays: a.Config.BackupTrashDays,
		})
	}
	a.Backups = backups.NewService(storage, a.Config.BackupMinKeepLast, func() string { _, machine := a.origins(); return machine })
}

func (a *App) open(ctx context.Context) error {
	// The hub holds the lock of its data dir, under which all of these are made.
	if err := db.RemoveLeftovers(a.Config.DataDir, ".restore-*", ".pre-*.db.tmp", ".encryption-key-*"); err != nil {
		a.Log.WarnContext(ctx, "leftovers of an unfinished operation were not removed", "error", err)
	}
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
	if err := RegisterSecrets(keys); err != nil {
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
	return err
}

// prepare checks and completes the migrated database.
func (a *App) prepare(ctx context.Context) (err error) {
	if err := a.Keys.Check(ctx, a.DB); err != nil {
		return err
	}
	if err := sites.SealBodies(ctx, a.DB, a.Keys); err != nil {
		return err
	}
	if err := auth.KeyRecoveryCodes(ctx, a.DB, a.Keys); err != nil {
		return err
	}
	a.noUsers, err = users.Empty(ctx, a.DB.Reader())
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
	return errors.Join(err, a.stop(components, total))
}

// StopInProcess shuts down services after the caller's listener has stopped.
func (a *App) StopInProcess(ctx context.Context) error {
	return a.stop(ctx, ctx)
}

func (a *App) stop(components, total context.Context) (err error) {
	err = a.stopModules(components)
	if jobsErr := a.Jobs.Stop(components); jobsErr != nil {
		err = errors.Join(err, fmt.Errorf("job runner: %w", jobsErr))
	}
	if authErr := a.Auth.Stop(components); authErr != nil {
		err = errors.Join(err, fmt.Errorf("session activity: %w", authErr))
	}
	if dbErr := a.DB.Close(total); dbErr != nil {
		err = errors.Join(err, fmt.Errorf("database: %w", dbErr))
	}
	return err
}

func lockDir(dir string) (*os.File, error) { return db.LockDataDir(dir) }

func (a *App) origins() (public, machine string) {
	if current := a.runtimeOrigins.Load(); current != nil {
		return current.public, current.machine
	}
	return a.Config.PublicURL, a.Config.MachineURL
}

type origins struct{ public, machine string }

// agentRelease is the release whose agents this hub installs and offers (S8-HUB-2): the nearest tag of its version, "" for
// a build without one. In-process tests supply their own.
func (a *App) agentRelease() string {
	if a.Config.TestAgentRelease != "" {
		return release.Base(a.Config.TestAgentRelease)
	}
	return release.Base(version.Version)
}

// RegisterMetrics appends a metric writer before module registration freezes.
func (a *App) RegisterMetrics(write func(io.Writer)) error {
	if write == nil || a.Router.Frozen() {
		return errors.New("invalid metrics registration")
	}
	a.Metrics = append(a.Metrics, write)
	return nil
}
