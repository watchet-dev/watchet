package hostmetrics

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/gateway"
	"github.com/watchet-dev/watchet/internal/hub/health"
	"github.com/watchet-dev/watchet/internal/hub/maintenance"
	"github.com/watchet-dev/watchet/internal/hub/servers"
)

type Service struct {
	db           *db.DB
	clock        clock.Clock
	alerts       *alerting.Engine
	live, replay *db.Batcher[*ingestItem]

	mu           sync.RWMutex
	latest       map[string]latestObservation
	stateVersion uint64
	pending      *statePublication
	warnMu       sync.Mutex
	warnings     map[string]time.Time
	trackedMu    sync.Mutex
	tracked      map[trackedKey]*trackedNames
	minuteErr    error
	minutesDone  chan struct{}
	stopMinutes  context.CancelFunc
	network      Network
	started      time.Time // of the module, or of its return after a pause (S3-ST-3)
	lastCheck    time.Time
	statusDone   chan struct{}
	stopStatus   context.CancelFunc

	stored, duplicate, skipped atomic.Uint64
	busyLive, busyReplay       atomic.Uint64
	task                       taskMetrics
}

func New(d *db.DB, c clock.Clock, alerts *alerting.Engine) *Service {
	s := &Service{
		db: d, clock: c, alerts: alerts, latest: make(map[string]latestObservation),
		tracked: make(map[trackedKey]*trackedNames),
	}
	s.live = db.NewBatcher(d, db.BatcherOptions{Name: "metrics_live", FlushEvery: 5 * time.Second, MaxRows: 20, QueueCap: 100}, s.write)
	s.replay = db.NewBatcher(d, db.BatcherOptions{Name: "metrics_replay", FlushEvery: 5 * time.Second, MaxRows: 5, QueueCap: 20, Growth: true}, s.write)
	s.live.LimitWeight(maxIngestRows, (*ingestItem).rows)
	s.replay.LimitWeight(maxIngestRows, (*ingestItem).rows)
	return s
}

func (s *Service) Register(gw *gateway.Gateway, sv *servers.Service) error {
	return errors.Join(s.registerOfflineKind(), s.registerMetricKinds(), sv.RegisterFields(metricsFieldSet()),
		gw.OnMessageAsync("metrics", s.handleMetrics), gw.RegisterConfig("metrics", s.agentConfig))
}

func (s *Service) registerOfflineKind() error {
	return s.alerts.RegisterKind(alerting.KindSpec{Name: "server_offline", SourceType: "server", Severity: alerting.Critical, DefaultOn: true})
}

func (s *Service) agentConfig(ctx context.Context, serverID string) (any, error) {
	scope, err := findServerScope(ctx, s.db.Reader(), serverID)
	if err != nil {
		return nil, err
	}
	row, err := readServer(ctx, s.db.Reader(), scope)
	if err != nil {
		return nil, err
	}
	return row.agentConfig(), nil
}

func (s *Service) Start(ctx context.Context) error {
	s.started = s.clock.Now()
	s.lastCheck = s.started
	if err := s.initializeMinutes(ctx); err != nil {
		return err
	}
	minuteCtx, cancel := context.WithCancel(ctx)
	s.stopMinutes = cancel
	s.minutesDone = make(chan struct{})
	go s.minuteLoop(minuteCtx, s.clock.NewTicker(minuteTick))
	s.live.Start(context.WithoutCancel(ctx))
	s.replay.Start(context.WithoutCancel(ctx))
	if s.network != nil {
		statusCtx, stop := context.WithCancel(ctx)
		s.stopStatus = stop
		s.statusDone = make(chan struct{})
		go s.statusLoop(statusCtx, s.clock.NewTicker(statusTick))
	}
	return nil
}

func (s *Service) Stop(ctx context.Context) error {
	if s.stopStatus != nil {
		s.stopStatus()
		select {
		case <-s.statusDone:
		case <-ctx.Done():
		}
	}
	if s.stopMinutes != nil {
		s.stopMinutes()
		select {
		case <-s.minutesDone:
		case <-ctx.Done():
		}
	}
	return errors.Join(s.live.Stop(ctx), s.replay.Stop(ctx))
}

func (s *Service) RegisterMaintenance(m *maintenance.Service, health *health.Registry, sv *servers.Service) error {
	return errors.Join(m.Register(maintenance.Task{Name: "metrics", Rollup: s.timedRollup, Prune: s.timedPrune}),
		health.Register("metrics_rollup", s.rollupHealth), sv.RegisterPurge("metrics", s.purgeServer))
}
