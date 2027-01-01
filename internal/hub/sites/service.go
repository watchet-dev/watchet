package sites

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/egress"
	"github.com/watchet-dev/watchet/internal/hub/health"
	"github.com/watchet-dev/watchet/internal/hub/netcheck"
	"github.com/watchet-dev/watchet/internal/hub/quota"
	"github.com/watchet-dev/watchet/internal/hub/secrets"
	"github.com/watchet-dev/watchet/internal/hub/sites/domain"
	"github.com/watchet-dev/watchet/internal/hub/sites/probe"
	"github.com/watchet-dev/watchet/internal/hub/sites/schedule"
)

type checkScope struct {
	workspace string
	rev       int64
	interval  time.Duration
}

type metrics struct {
	mu     sync.Mutex
	checks [3]uint64
}

// Service owns the result writer and check scheduler for a single hub.
type Service struct {
	db            *db.DB
	clock         clock.Clock
	log           *slog.Logger
	keys          *secrets.Keyring
	egress        *egress.Service
	probe         *probe.HTTP
	tcp           *probe.TCP
	ping          *probe.Ping
	dns           *probe.DNS
	tls           *probe.TLS
	domains       DomainLookup
	pingAvailable func() bool
	engine        *alerting.Engine
	writer        *resultWriter
	scheduler     *schedule.Scheduler
	confirm       confirmation
	online        func() bool
	names         nameServers
	metrics       metrics
	frozen        bool
	backfillMu    sync.Mutex
	backfillAt    histCursor
	backfillDone  bool
	uptimeMu      sync.Mutex
	uptimeCache   map[uptimeKey]cachedUptime
	scopesMu      sync.RWMutex
	scopes        map[schedule.Key]checkScope
	lastScheduled time.Time
}

// New builds the sites service before module registration.
func New(d *db.DB, c clock.Clock, log *slog.Logger, keys *secrets.Keyring,
	clients *egress.Service, engine *alerting.Engine, network *netcheck.Service, workers int,
) *Service {
	if workers == 0 {
		workers = 8
	}
	s := &Service{
		db: d, clock: c, log: log, keys: keys, egress: clients, engine: engine,
		probe: probe.NewHTTP(c, clients), tcp: probe.NewTCP(c, clients), ping: probe.NewPing(c, clients),
		dns: probe.NewDNS(c, clients),
		tls: probe.NewTLS(c, clients), domains: domain.NewClient(c, clients), pingAvailable: egress.PingAvailable,
		confirm: confirmation{confirm: network.Confirm}, online: network.Online, names: nameServers{clock: c},
		scopes: make(map[schedule.Key]checkScope),
	}
	s.writer = newResultWriter(d, c, log, engine)
	s.scheduler = schedule.New(c, workers, s.run, randomBelow)
	return s
}

func randomBelow(n int64) int64 {
	v, err := rand.Int(rand.Reader, big.NewInt(n))
	if err != nil {
		return 0
	}
	return v.Int64()
}

// Register contributes alert sources, check quotas, health and metrics.
func (s *Service) Register(quotas *quota.Service, health *health.Registry, addMetrics func(func(io.Writer)) error) error {
	if s.frozen {
		return errors.New("sites registry is frozen")
	}
	if err := s.engine.RegisterSource("site", resolver{service: s, source: "site"}); err != nil {
		return err
	}
	if err := s.engine.RegisterSource("ssl", resolver{service: s, source: "ssl"}); err != nil {
		return err
	}
	return errors.Join(registerKinds(s.engine), quotas.Register("sites", 20), quotas.Register("ssl_targets", 20),
		quotas.Count("sites", countSites), quotas.Count("ssl_targets", countUserTargets),
		health.Register("checks", s.checkHealth), health.Register("name_servers", s.names.check), addMetrics(s.writeMetrics))
}

// Freeze closes registration before startup.
func (s *Service) Freeze() { s.frozen = true }

// Start loads workspace scopes and restores the cadence of enabled checks.
func (s *Service) Start(ctx context.Context) error {
	items, err := loadPlans(ctx, s.db.Reader())
	if err != nil {
		return err
	}
	s.lastScheduled = s.clock.Now()
	s.writer.batch.Start(context.WithoutCancel(ctx))
	s.scheduler.Start(ctx)
	for _, item := range items {
		s.configure(ctx, item.key, item.scope, item.first, false)
	}
	return nil
}

// Stop drains workers, then flushes the accepted results within the component deadline.
func (s *Service) Stop(ctx context.Context) error {
	err := s.scheduler.Stop(ctx)
	return errors.Join(err, s.writer.batch.Stop(ctx))
}

func (s *Service) configure(ctx context.Context, key schedule.Key, scope checkScope, first time.Time, immediate bool) {
	s.scopesMu.Lock()
	if previous, exists := s.scopes[key]; exists && previous.rev > scope.rev {
		s.scopesMu.Unlock()
		return
	}
	s.scopes[key] = scope
	s.scopesMu.Unlock()
	s.scheduler.Apply(ctx, schedule.Item{
		Key: key, Rev: scope.rev, Owner: scope.workspace, Interval: scope.interval, First: first, Immediate: immediate,
	})
}

func (s *Service) scope(key schedule.Key) checkScope {
	s.scopesMu.RLock()
	defer s.scopesMu.RUnlock()
	return s.scopes[key]
}

func (s *Service) checkHealth(context.Context) error {
	s.scopesMu.RLock()
	defer s.scopesMu.RUnlock()
	var longest time.Duration
	for key, scope := range s.scopes {
		if strings.HasPrefix(string(key), "site:") {
			longest = max(longest, scope.interval)
		}
	}
	if longest > 0 && s.clock.Now().Sub(s.lastScheduled) > max(3*time.Minute, 2*longest) {
		return errors.New("no recent scheduled site checks")
	}
	return nil
}

func (s *Service) writeMetrics(w io.Writer) {
	drift := s.Drift()
	slices.Sort(drift)
	median, p99, peak := 0.0, 0.0, 0.0
	if n := len(drift); n != 0 {
		median, p99, peak = drift[(50*n+99)/100-1].Seconds(), drift[(99*n+99)/100-1].Seconds(), drift[n-1].Seconds()
	}
	fmt.Fprintf(w, "watchet_check_drift_seconds{quantile=\"0.5\"} %g\nwatchet_check_drift_seconds{quantile=\"0.99\"} %g\nwatchet_check_drift_seconds_max %g\n", median, p99, peak)
	s.metrics.mu.Lock()
	values := s.metrics.checks
	s.metrics.mu.Unlock()
	for i, label := range []string{"ok", "fail", "uncounted"} {
		fmt.Fprintf(w, "watchet_checks_total{result=%q} %d\n", label, values[i])
	}
	fmt.Fprintf(w, "watchet_check_results_dropped_total %d\nwatchet_checks_in_flight %d\n", s.writer.dropped.Load(), s.InFlight())
}

// Drift reports recent scheduled start delays.
func (s *Service) Drift() []time.Duration { return s.scheduler.Drift() }

// InFlight counts the checks that run now, until their results are stored.
func (s *Service) InFlight() int64 { return s.scheduler.InFlight() }
