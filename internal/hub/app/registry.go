package app

import (
	"context"
	"errors"
	"io"
	"math"
	"net/http"
	"sync"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/account"
	"github.com/watchet-dev/watchet/internal/hub/alerting"
	alertingapi "github.com/watchet-dev/watchet/internal/hub/alerting/api"
	"github.com/watchet-dev/watchet/internal/hub/auth"
	"github.com/watchet-dev/watchet/internal/hub/backups"
	backupsapi "github.com/watchet-dev/watchet/internal/hub/backups/api"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/errtrack"
	errorsapi "github.com/watchet-dev/watchet/internal/hub/errtrack/api"
	"github.com/watchet-dev/watchet/internal/hub/gateway"
	"github.com/watchet-dev/watchet/internal/hub/groups"
	groupsapi "github.com/watchet-dev/watchet/internal/hub/groups/api"
	"github.com/watchet-dev/watchet/internal/hub/heartbeat"
	"github.com/watchet-dev/watchet/internal/hub/heartbeats"
	heartbeatsapi "github.com/watchet-dev/watchet/internal/hub/heartbeats/api"
	"github.com/watchet-dev/watchet/internal/hub/hostmetrics"
	metricsapi "github.com/watchet-dev/watchet/internal/hub/hostmetrics/api"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/jobs"
	"github.com/watchet-dev/watchet/internal/hub/maintenance"
	notifyapi "github.com/watchet-dev/watchet/internal/hub/notify/api"
	"github.com/watchet-dev/watchet/internal/hub/notify/chat"
	"github.com/watchet-dev/watchet/internal/hub/notify/email"
	"github.com/watchet-dev/watchet/internal/hub/notify/hubbot"
	"github.com/watchet-dev/watchet/internal/hub/notify/ntfy"
	"github.com/watchet-dev/watchet/internal/hub/notify/pushover"
	"github.com/watchet-dev/watchet/internal/hub/notify/telegram"
	"github.com/watchet-dev/watchet/internal/hub/notify/webhook"
	"github.com/watchet-dev/watchet/internal/hub/reports"
	reportsapi "github.com/watchet-dev/watchet/internal/hub/reports/api"
	"github.com/watchet-dev/watchet/internal/hub/selfbackup"
	"github.com/watchet-dev/watchet/internal/hub/servers"
	serversapi "github.com/watchet-dev/watchet/internal/hub/servers/api"
	"github.com/watchet-dev/watchet/internal/hub/settings"
	settingsapi "github.com/watchet-dev/watchet/internal/hub/settings/api"
	"github.com/watchet-dev/watchet/internal/hub/sites"
	sitesapi "github.com/watchet-dev/watchet/internal/hub/sites/api"
	"github.com/watchet-dev/watchet/internal/hub/status"
	statusapi "github.com/watchet-dev/watchet/internal/hub/status/api"
	usersapi "github.com/watchet-dev/watchet/internal/hub/users/api"
	"github.com/watchet-dev/watchet/internal/hub/webui"
	"github.com/watchet-dev/watchet/internal/hub/windows"
	windowsapi "github.com/watchet-dev/watchet/internal/hub/windows/api"
	workspacesapi "github.com/watchet-dev/watchet/internal/hub/workspaces/api"
	"github.com/watchet-dev/watchet/web"
)

// Modules returns Stage 0 modules in registration order.
func Modules() []Module {
	return append([]Module{&healthModule{}, identityModule{}, workspaceModule{}, &platformModule{}, &deliveryModule{}, &serversModule{}, &gatewayModule{}, &sitesModule{}, &heartbeatsModule{}, groupsModule{}, &windowsModule{}, &statusModule{}, reportsModule{}, &hostMetricsModule{}, errorsModule{}, &backupsModule{}, mcpModule{}, operationsModule{}, &backupModule{}, servingModule{}}, extraModules...)
}

type serversModule struct{ service *servers.Service }

func (*serversModule) Name() string { return "servers" }

func (m *serversModule) Register(a *App, r *httpx.Router) error {
	target := a.agentRelease()
	m.service = a.Servers
	if err := m.service.Register(a.Maintenance); err != nil {
		return err
	}
	routes := serversapi.Routes{
		DB: a.DB, Access: a.Access, Servers: m.service, Clock: a.Clock, Origins: a.origins, Commands: a.Gateway, ReleaseVersion: target,
		Update: func(ctx context.Context, tx *db.Tx, id string) (string, error) {
			existing, err := gateway.UpdateFor(ctx, tx, id, target)
			if existing != "" || err != nil {
				return existing, err
			}
			return a.Gateway.SendTx(ctx, tx, id, "agent.update", map[string]string{"version": target}, gateway.SendOpts{Redeliver: true, TimeoutS: 300, Until: tx.Now().Add(15 * time.Minute)})
		},
		CallInfo: func(ctx context.Context, id string, check func(context.Context, *db.Tx) error) (string, error) {
			result, err := a.Gateway.Call(ctx, id, gateway.AgentInfo, struct{}{}, gateway.SendOpts{TimeoutS: 30, Check: check})
			if errors.Is(err, gateway.ErrAgentOffline) {
				err = &httpx.Error{Status: http.StatusServiceUnavailable, Code: "agent_offline", Message: "agent offline"}
			}
			return result.ID, err
		},
	}
	if err := routes.Register(r); err != nil {
		return err
	}
	return a.SelfBackup.OnRestore(servers.Restore)
}

func (m *serversModule) Start(ctx context.Context) error { return m.service.CheckSchema(ctx) }
func (*serversModule) Stop(context.Context) error        { return nil }

type gatewayModule struct{ service *gateway.Gateway }

func (*gatewayModule) Name() string { return "gateway" }

func (m *gatewayModule) Register(a *App, r *httpx.Router) error {
	m.service = a.Gateway
	if err := a.Maintenance.Register(maintenance.Task{Name: "agent", Prune: m.service.Prune}); err != nil {
		return err
	}
	r.Handle("GET /api/watchet/agent/self", access.Machine("agent"), func(w http.ResponseWriter, r *http.Request) error {
		agent, _ := access.AgentFrom(r.Context())
		_, machine := a.origins()
		var repoURL *string
		if machine != "" {
			value := machine + "/api/watchet/restic/" + agent.ServerID + "/"
			repoURL = &value
		}
		return httpx.JSON(w, http.StatusOK, struct {
			ServerID string  `json:"server_id"`
			RepoURL  *string `json:"repo_url"`
		}{ServerID: agent.ServerID, RepoURL: repoURL})
	}, httpx.Hosts(httpx.MachineHost))
	return m.service.Register(r, a.Access, a.Workspaces)
}

func (m *gatewayModule) Start(ctx context.Context) error { return m.service.Start(ctx) }
func (m *gatewayModule) Stop(ctx context.Context) error  { return m.service.Stop(ctx) }

var extraModules []Module

// AddModule appends a module to Modules; build-tagged test binaries use it from main.
func AddModule(m Module) { extraModules = append(extraModules, m) }

// platformModule wires the alert engine and maintenance into the Stage 0 registries.
type platformModule struct{ a *App }

func (*platformModule) Name() string { return "platform" }

func (m *platformModule) Register(a *App, _ *httpx.Router) error {
	m.a = a
	if err := a.Workspaces.OnCreate(a.Alerting.SeedWorkspace); err != nil {
		return err
	}
	if err := a.Workspaces.OnMemberChange(a.Alerting.AdminJoined); err != nil {
		return err
	}
	if err := a.Workspaces.OnMemberChange(a.Alerting.OwnerChanged); err != nil {
		return err
	}
	if err := a.Alerting.RegisterJobs(a.Jobs, a.Health.Snapshot); err != nil {
		return err
	}
	if err := a.Maintenance.RegisterJobs(a.Jobs); err != nil {
		return err
	}
	if err := a.Maintenance.RegisterHealth(a.Health); err != nil {
		return err
	}
	return a.SelfBackup.OnRestore(maintenance.SkipRestored)
}

func (m *platformModule) Start(ctx context.Context) error {
	m.a.Maintenance.Start()
	return m.a.Alerting.Seed(ctx)
}

func (*platformModule) Stop(context.Context) error { return nil }

// deliveryModule wires egress, netcheck, the notification sender, the hub's Telegram bot and quotas.
type deliveryModule struct {
	a   *App
	bot *hubbot.Service
}

func (*deliveryModule) Name() string { return "delivery" }

func (m *deliveryModule) Register(a *App, r *httpx.Router) error {
	m.a = a
	tg, err := telegram.New(a.Egress.Hub(), a.Config.TelegramAPIURL)
	if err != nil {
		return err
	}
	if err := a.Notify.Register(tg); err != nil {
		return err
	}
	m.bot = hubbot.New(a.DB, a.Keys, tg, a.Quota, a.Clock, a.Log)
	tg.UseHubBot(m.bot.Token)
	tg.UseMutable(a.Alerting.Mutable)
	m.bot.UseIncidents(a.Alerting)
	network := a.Config.TestSMTP
	if network.Dial == nil {
		network.Dial = a.Egress.HubDialContext
	}
	mail := email.New(a.DB, a.Keys, a.Clock, a.Quota, network)
	if err := errors.Join(
		a.Notify.Register(webhook.New(a.Egress, a.Clock)), a.Notify.Register(ntfy.New(a.Egress, a.Clock)),
		a.Notify.Register(mail), mail.RegisterQuota(),
		a.Notify.Register(chat.New(chat.Slack, a.Egress, a.Clock)), a.Notify.Register(chat.New(chat.Discord, a.Egress, a.Clock)),
		a.Notify.Register(chat.New(chat.GoogleChat, a.Egress, a.Clock)), a.Notify.Register(pushover.New(a.Egress, a.Clock)),
	); err != nil {
		return err
	}
	if err := a.Egress.RegisterJobs(a.Jobs); err != nil {
		return err
	}
	if err := a.Netcheck.Register(r, a.Access, a.Health, a.Jobs); err != nil {
		return err
	}
	if err := a.Quota.RegisterRoutes(r, a.Access, a.DB); err != nil {
		return err
	}
	alerts := alertingapi.Routes{DB: a.DB, Access: a.Access, Engine: a.Alerting, Clock: a.Clock}
	if err := alerts.Register(r); err != nil {
		return err
	}
	channels := notifyapi.Routes{DB: a.DB, Access: a.Access, Keys: a.Keys, Sender: a.Notify, Quota: a.Quota, Clock: a.Clock, Alerts: a.Alerting}
	if err := channels.Register(r); err != nil {
		return err
	}
	if err := a.Workspaces.OnMemberChange(channels.MemberChanged); err != nil {
		return err
	}
	bot := hubbot.Routes{Bot: m.bot, Access: a.Access}
	if err := bot.Register(r); err != nil {
		return err
	}
	smtp := email.Routes{Email: mail, Access: a.Access}
	if err := smtp.Register(r); err != nil {
		return err
	}
	return a.Dashboard.RegisterRoutes(r, a.Access)
}

func (m *deliveryModule) Start(ctx context.Context) error {
	if err := m.a.Egress.RefreshAddresses(ctx); err != nil {
		m.a.Log.WarnContext(ctx, "could not resolve the hub's own addresses", "error", err)
	}
	// The bot reads its stored token first: a hub bot delivery due at start must not find it unset (S9-BOT-4).
	if err := m.bot.Start(ctx); err != nil {
		return err
	}
	return m.a.Notify.Start(ctx)
}

func (m *deliveryModule) Stop(ctx context.Context) error {
	err := errors.Join(m.bot.Stop(ctx), m.a.Notify.Stop(ctx))
	m.a.Egress.CloseIdleConnections()
	return err
}

type identityModule struct{}

func (identityModule) Name() string { return "identity" }

func (identityModule) Register(a *App, r *httpx.Router) error {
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

// signedInAdmin lets only a signed-in hub admin see the version and failure details of the health snapshot
// (S0-HLT-1).
func signedInAdmin(r *http.Request) bool {
	u, ok := access.UserFrom(r.Context())
	return ok && u.IsAdmin
}

func (m *healthModule) Register(a *App, r *httpx.Router) error {
	m.app = a
	r.Handle("GET /api/watchet/health", access.Public, a.Health.Handler(signedInAdmin), httpx.Hosts(httpx.AnyHost))
	if err := a.Health.Register("disk", m.diskStatus); err != nil {
		return err
	}
	if err := a.Health.Register("egress_addresses", a.Egress.AddressesHealth); err != nil {
		return err
	}
	if err := a.Jobs.Register(jobs.Job{Name: "health_probe", Schedule: jobs.Every(10 * time.Second), Timeout: 8 * time.Second, Run: a.Health.Probe}); err != nil {
		return err
	}
	return a.Jobs.Register(jobs.Job{Name: "disk_check", Schedule: jobs.Every(30 * time.Second), Timeout: 5 * time.Second, Run: m.checkDisk, OwnAlert: true})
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
	a.reportInviteLimits = routes.ReportLimits
	usersapi.Routes{DB: a.DB, Access: a.Access, Auth: a.Auth, Workspaces: a.Workspaces}.Register(r)
	return nil
}

func (workspaceModule) Start(context.Context) error { return nil }
func (workspaceModule) Stop(context.Context) error  { return nil }

type operationsModule struct{}

func (operationsModule) Name() string { return "operations" }

func (operationsModule) Register(a *App, r *httpx.Router) error {
	locked := func(key string) bool { return a.Config.Source[key] == "env" || a.Config.Source[key] == "flag" }
	publicLocked, machineLocked := locked("WATCHET_PUBLIC_URL"), locked("WATCHET_MACHINE_URL")
	routes := settingsapi.Routes{
		DB: a.DB, Access: a.Access, Clock: a.Clock, Keys: a.Keys, Jobs: a.Jobs, Router: r,
		Extra: []func(io.Writer){func(w io.Writer) {
			for _, write := range a.Metrics {
				write(w)
			}
		}},
		Options: settingsapi.Options{
			Started: a.Started, DataDir: a.Config.DataDir, Config: a.systemConfig,
			PublicLocked: publicLocked, MachineLocked: machineLocked,
			Normalize: func(raw string) (string, error) { return NormalizeOrigin(raw, a.Config.Dev) },
			SetOrigins: func(public, machine string) {
				a.runtimeOrigins.Store(&origins{public: public, machine: machine})
				a.Egress.OriginsChanged(func(err error) { a.Log.Warn("could not refresh hub addresses", "error", err) })
			},
			EffectiveOrigins: func(s settings.Settings) (string, string) {
				public, machine := s.PublicURL, s.MachineURL
				if publicLocked && a.Config.PublicURL != "" {
					public = a.Config.PublicURL
				}
				if machineLocked && a.Config.MachineURL != "" {
					machine = a.Config.MachineURL
				}
				if machine == "" {
					machine = public
				}
				return public, machine
			},
			JobError: func(ctx context.Context, err error) {
				a.Log.WarnContext(ctx, "could not reschedule selfbackup", "error", err)
			},
			Rejected: func() map[string]uint64 {
				counts := make(map[string]uint64)
				a.Auth.ReportLimits(counts)
				a.reportInviteLimits(counts)
				a.reportSiteLimits(counts)
				a.reportErrorLimits(counts)
				if a.reportBackupLimits != nil {
					a.reportBackupLimits(counts)
				}
				a.Heartbeats.ReportLimits(counts)
				return counts
			},
			Logins: a.Auth.LoginCounts,
		},
	}
	routes.Register(r)
	if err := a.Jobs.Register(jobs.Job{
		Name: "sessions_gc", Schedule: jobs.Every(6 * time.Hour), Timeout: time.Minute,
		Run: func(ctx context.Context) error {
			return errors.Join(auth.CollectSessions(ctx, a.DB), auth.CollectAPITokens(ctx, a.DB))
		},
	}); err != nil {
		return err
	}
	if a.Config.HeartbeatURL == "" {
		return nil
	}
	sender := heartbeat.New(a.Config.HeartbeatURL, a.Clock, a.Log, func() bool { return a.Health.Snapshot().OK }, nil)
	return a.Jobs.Register(jobs.Job{Name: "heartbeat", Schedule: jobs.Every(time.Minute), Timeout: 10 * time.Second, Run: sender.Run})
}

func (operationsModule) Start(context.Context) error { return nil }
func (operationsModule) Stop(context.Context) error  { return nil }

const selfBackupAlert = "selfbackup_failed"

type backupModule struct{ a *App }

func (*backupModule) Name() string { return "selfbackup" }

func (m *backupModule) Register(a *App, r *httpx.Router) error {
	m.a = a
	a.SelfBackup.Register(r)
	if err := a.Alerting.RegisterKind(alerting.KindSpec{
		Name: selfBackupAlert, SourceType: "hub", Severity: alerting.Warning, DefaultOn: true, HubLevel: true,
	}); err != nil {
		return err
	}
	schedule, err := jobs.Cron("30 3 * * *", time.UTC)
	if err != nil {
		return err
	}
	return a.Jobs.Register(jobs.Job{
		Name: "selfbackup", Schedule: schedule, Timeout: selfbackup.CreateTimeout, OwnAlert: true,
		Run: func(ctx context.Context) error {
			_, err := a.SelfBackup.Create(ctx, "schedule")
			return errors.Join(err, m.report(ctx, err))
		},
	})
}

// report opens an alert when the scheduled backup of the hub failed and closes it when one is made again (S0-BAK-12).
func (m *backupModule) report(ctx context.Context, failure error) error {
	if errors.Is(failure, context.Canceled) || errors.Is(failure, selfbackup.ErrRunning) {
		return nil // the hub stops, or somebody makes a backup right now
	}
	event := alerting.Event{
		SourceType: "hub", SourceID: "hub", SourceName: "Hub backup", Kind: selfBackupAlert, Severity: alerting.Warning,
		Reason: "backup succeeded", URL: "/admin/backups",
	}
	return m.a.DB.Write(context.WithoutCancel(ctx), func(tx *db.Tx) error {
		if failure == nil {
			return m.a.Alerting.Resolve(ctx, tx, event)
		}
		event.Reason = failure.Error()
		if errors.Is(failure, db.ErrDiskLow) {
			event.Reason = "no room on the disk"
		}
		return m.a.Alerting.Open(ctx, tx, event)
	})
}

func (m *backupModule) Start(ctx context.Context) error {
	values, err := settings.Get(ctx, m.a.DB.Reader())
	if err != nil {
		return err
	}
	schedule, err := jobs.Cron(values.SelfBackupCron, time.UTC)
	if err != nil {
		return err
	}
	return m.a.Jobs.Reschedule("selfbackup", schedule)
}
func (*backupModule) Stop(context.Context) error { return nil }

type servingModule struct{}

func (servingModule) Name() string { return "serving" }

func (servingModule) Register(a *App, r *httpx.Router) error {
	ui, err := webui.New(web.Build)
	if err != nil {
		return err
	}
	ui.Register(r, func() string {
		public, _ := a.origins()
		return public
	}, a.Status.IndexedAt)
	return nil
}

func (servingModule) Start(context.Context) error { return nil }
func (servingModule) Stop(context.Context) error  { return nil }

type sitesModule struct{ service *sites.Service }

func (*sitesModule) Name() string { return "sites" }

func (m *sitesModule) Register(a *App, r *httpx.Router) error {
	m.service = a.Sites
	routes := &sitesapi.Routes{DB: a.DB, Access: a.Access, Sites: a.Sites, Quota: a.Quota}
	a.reportSiteLimits = routes.ReportLimits
	return errors.Join(m.service.Register(a.Quota, a.Health, a.RegisterMetrics), routes.Register(r, a.Clock),
		m.service.RegisterMaintenance(a.Maintenance, a.Workspaces), m.service.RegisterJobs(a.Jobs),
		a.Dashboard.Register("sites", a.Sites.SiteSummary), a.Dashboard.Register("ssl", a.Sites.SSLSummary))
}

func (m *sitesModule) Start(ctx context.Context) error { return m.service.Start(ctx) }
func (m *sitesModule) Stop(ctx context.Context) error  { return m.service.Stop(ctx) }

type heartbeatsModule struct{ service *heartbeats.Service }

func (*heartbeatsModule) Name() string { return "heartbeats" }

func (m *heartbeatsModule) Register(a *App, r *httpx.Router) error {
	m.service = a.Heartbeats
	routes := heartbeatsapi.Routes{DB: a.DB, Access: a.Access, Heartbeats: a.Heartbeats, Quota: a.Quota, Clock: a.Clock}
	return errors.Join(routes.Register(r), a.Heartbeats.Register(heartbeats.Registration{
		Router: r, Access: a.Access, Quota: a.Quota, Jobs: a.Jobs, Maintenance: a.Maintenance,
		Workspaces: a.Workspaces, Dashboard: a.Dashboard,
	}))
}

func (m *heartbeatsModule) Start(context.Context) error {
	m.service.Start()
	return nil
}

func (*heartbeatsModule) Stop(context.Context) error { return nil }

type groupsModule struct{}

func (groupsModule) Name() string { return "groups" }

func (groupsModule) Register(a *App, r *httpx.Router) error {
	a.Groups.RegisterCount("sites", sites.SiteGroupCounts)
	a.Groups.RegisterCount("ssl", sites.TargetGroupCounts)
	a.Groups.RegisterCount("servers", servers.GroupCounts)
	a.Groups.RegisterCount("heartbeats", heartbeats.GroupCounts)
	if err := a.Maintenance.RegisterPurge("groups", func(ctx context.Context, ws string) error {
		return a.DB.WriteLow(ctx, func(tx *db.Tx) error { return groups.Purge(ctx, tx, ws) })
	}); err != nil {
		return err
	}
	return groupsapi.Routes{DB: a.DB, Access: a.Access, Groups: a.Groups}.Register(r)
}

func (groupsModule) Start(context.Context) error { return nil }
func (groupsModule) Stop(context.Context) error  { return nil }

// windowsModule wires maintenance windows (Stage 20).
type windowsModule struct{ service *windows.Service }

func (*windowsModule) Name() string { return "windows" }

func (m *windowsModule) Register(a *App, r *httpx.Router) error {
	m.service = a.Windows
	a.Windows.RegisterObjects(windows.Site, sites.SiteObjects)
	a.Windows.RegisterObjects(windows.SSL, sites.TargetObjects)
	a.Windows.RegisterObjects(windows.Server, servers.WindowObjects)
	a.Windows.RegisterObjects(windows.Heartbeat, heartbeats.WindowObjects)
	a.Windows.RegisterObjects(windows.Group, groups.WindowObjects)
	prune := func(ctx context.Context, now, _ time.Time) error {
		values, err := settings.Get(ctx, a.DB.Reader())
		if err != nil {
			return err
		}
		return a.Windows.Prune(ctx, now, now.AddDate(0, 0, -values.RetentionChecks1hD))
	}
	return errors.Join(windowsapi.Routes{DB: a.DB, Access: a.Access, Windows: a.Windows}.Register(r),
		a.Jobs.Register(jobs.Job{
			Name: "maintenance_windows", Schedule: jobs.Every(time.Minute), Timeout: 30 * time.Second, Run: a.Windows.Plan,
		}),
		a.Maintenance.Register(maintenance.Task{Name: "windows", Prune: prune}),
		a.Maintenance.RegisterPurge("windows", a.Windows.Purge))
}

// Start creates the runs that fell while the hub was stopped before anything is checked or sent.
func (m *windowsModule) Start(ctx context.Context) error { return m.service.Plan(ctx) }
func (*windowsModule) Stop(context.Context) error        { return nil }

// statusModule wires public status pages (Stage 21).
type statusModule struct{ a *App }

func (*statusModule) Name() string { return "status" }

func (m *statusModule) Register(a *App, r *httpx.Router) error {
	m.a = a
	a.Status.RegisterSource(status.Site, status.Source{List: sites.SiteObjects, Facts: a.Sites.PageFacts})
	a.Status.RegisterSource(status.Heartbeat, status.Source{List: heartbeats.WindowObjects, Facts: a.Heartbeats.PageFacts})
	a.Status.RegisterSource(status.Server, status.Source{List: servers.WindowObjects, Facts: a.HostMetrics.PageFacts})
	a.Status.RegisterSource(status.BackupJob, status.Source{List: backups.PageObjects, Facts: a.Backups.PageFacts})
	a.Status.RegisterSource(status.ErrorProject, status.Source{List: errtrack.PageObjects, Facts: a.Errors.PageFacts})
	return errors.Join(a.Status.RegisterQuota(), a.Workspaces.OnStatusChange(a.Status.WorkspaceChanged),
		statusapi.Routes{DB: a.DB, Access: a.Access, Status: a.Status}.Register(r),
		a.Maintenance.RegisterPurge("status", a.Status.Purge))
}

func (m *statusModule) Start(ctx context.Context) error { return m.a.Status.Start(ctx) }
func (*statusModule) Stop(context.Context) error        { return nil }

// reportsModule wires uptime reports and their schedules (Stage 21).
type reportsModule struct{}

func (reportsModule) Name() string { return "reports" }

func (reportsModule) Register(a *App, r *httpx.Router) error {
	service := reports.New(a.DB, a.Clock, a.Sites, a.Notify, func() string { public, _ := a.origins(); return public })
	prune := func(ctx context.Context, now, _ time.Time) error {
		values, err := settings.Get(ctx, a.DB.Reader())
		if err != nil {
			return err
		}
		return service.Prune(ctx, now.AddDate(0, 0, -values.RetentionNotificationsD))
	}
	return errors.Join(reportsapi.Routes{DB: a.DB, Clock: a.Clock, Access: a.Access, Reports: service}.Register(r),
		a.Jobs.Register(jobs.Job{Name: "reports", Schedule: jobs.Every(time.Minute), Timeout: 5 * time.Minute, Run: service.Run}),
		a.Maintenance.Register(maintenance.Task{Name: "reports", Prune: prune}),
		a.Maintenance.RegisterPurge("reports", service.Purge),
		a.SelfBackup.OnRestore(reports.SkipRestored))
}

func (reportsModule) Start(context.Context) error { return nil }
func (reportsModule) Stop(context.Context) error  { return nil }

type hostMetricsModule struct{ service *hostmetrics.Service }

func (*hostMetricsModule) Name() string { return "hostmetrics" }

func (m *hostMetricsModule) Register(a *App, r *httpx.Router) error {
	m.service = a.HostMetrics
	metricsapi.Routes{Metrics: m.service, Clock: a.Clock}.Register(r)
	return errors.Join(m.service.Register(a.Gateway, a.Servers),
		m.service.RegisterMaintenance(a.Maintenance, a.Health, a.Servers),
		m.service.RegisterStatus(a.Servers, a.Workspaces, a.Netcheck),
		a.Dashboard.Register("servers", m.service.Dashboard),
		a.RegisterMetrics(m.service.WriteMetrics))
}

func (m *hostMetricsModule) Start(ctx context.Context) error { return m.service.Start(ctx) }
func (m *hostMetricsModule) Stop(ctx context.Context) error  { return m.service.Stop(ctx) }

type errorsModule struct{}

func (errorsModule) Name() string { return "errors" }

func (errorsModule) Register(a *App, r *httpx.Router) error {
	service := a.Errors
	routes := &errorsapi.Routes{DB: a.DB, Access: a.Access, Errors: service, Quota: a.Quota, MachineOrigin: func() string {
		_, machine := a.origins()
		return machine
	}}
	a.reportErrorLimits = func(counts map[string]uint64) {
		service.ReportLimits(counts)
		routes.ReportLimits(counts)
	}
	return errors.Join(a.Quota.Register(errtrack.QuotaColumn, 5),
		a.Quota.Count(errtrack.QuotaColumn, errtrack.CountProjects), service.RegisterIngest(a.Access, a.Jobs, r),
		service.RegisterSpikes(a.Jobs),
		service.RegisterAlerts(a.Alerting), service.RegisterMaintenance(a.Maintenance), routes.Register(r, a.Clock),
		a.Dashboard.Register("errors", service.Dashboard), a.RegisterMetrics(service.WriteMetrics))
}

func (errorsModule) Start(context.Context) error { return nil }
func (errorsModule) Stop(context.Context) error  { return nil }

type backupsModule struct{ service *backups.Service }

func (*backupsModule) Name() string { return "backups" }

func (m *backupsModule) Register(a *App, r *httpx.Router) error {
	m.service = a.Backups
	minFree := a.Config.BackupMinFreeGB
	if minFree > math.MaxInt64>>30 {
		return errors.New("backup reserve exceeds the supported size")
	}
	if err := m.service.Register(backups.Registration{
		Router: r, Access: a.Access, Alerting: a.Alerting, Jobs: a.Jobs, Restore: a.SelfBackup,
		Servers: a.Servers, Maintenance: a.Maintenance, Workspaces: a.Workspaces, Dashboard: a.Dashboard, Quota: a.Quota,
		AddMetrics: a.RegisterMetrics, TrashDays: a.Config.BackupTrashDays,
		Policy: backups.PolicyConfig{MinKeepDays: a.Config.BackupMinKeepDays, MinFreeGB: int64(minFree)},
	}); err != nil {
		return err
	}
	routes := &backupsapi.Routes{DB: a.DB, Access: a.Access, Backups: m.service, TrashDays: a.Config.BackupTrashDays}
	if err := routes.Register(r, a.Clock); err != nil {
		return err
	}
	a.reportBackupLimits = routes.ReportLimits
	return nil
}

func (m *backupsModule) Start(ctx context.Context) error { return m.service.Start(ctx) }
func (m *backupsModule) Stop(ctx context.Context) error  { return m.service.Stop(ctx) }
