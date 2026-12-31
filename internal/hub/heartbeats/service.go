package heartbeats

import (
	"context"
	"errors"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/dashboard"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/jobs"
	"github.com/watchet-dev/watchet/internal/hub/maintenance"
	"github.com/watchet-dev/watchet/internal/hub/quota"
	"github.com/watchet-dev/watchet/internal/hub/ratelimit"
	"github.com/watchet-dev/watchet/internal/hub/secrets"
	"github.com/watchet-dev/watchet/internal/hub/settings"
	"github.com/watchet-dev/watchet/internal/hub/windows"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

const (
	// QuotaColumn is the workspace quota of heartbeats (S10-API-3).
	QuotaColumn  = "heartbeats"
	defaultQuota = 20
	tokenTable   = "heartbeats"
	tokenColumn  = "token"
	chunk        = 5000

	// restartGrace caps, in seconds, what a hub start adds to a missed deadline (S10-ST-4).
	restartGrace = 3600
	// maxPings bounds the ping log of one heartbeat, maxPingsLow while the hub's disk is low (S10-RET-2).
	maxPings    = 10000
	maxPingsLow = 100
)

// RegisterSecrets declares the sealed ping token (S10-HB-2).
func RegisterSecrets(keys *secrets.Keyring) error { return keys.RegisterField(tokenTable, tokenColumn) }

// Service owns heartbeat configuration, pings and deadlines.
type Service struct {
	db         *db.DB
	clock      clock.Clock
	log        *slog.Logger
	keys       *secrets.Keyring
	engine     *alerting.Engine
	origin     func() string
	ipLimit    *ratelimit.Limiter
	tokenLimit *ratelimit.Limiter
	started    atomic.Int64
}

// New builds the service; origin returns the hub's machine URL.
func New(d *db.DB, c clock.Clock, log *slog.Logger, keys *secrets.Keyring, engine *alerting.Engine, origin func() string) *Service {
	return &Service{
		db: d, clock: c, log: log, keys: keys, engine: engine, origin: origin,
		ipLimit:    ratelimit.New(c, ratelimit.Rule{Name: "heartbeats.ping_ip", Events: 600, Per: time.Minute, Burst: 120}, 16384),
		tokenLimit: ratelimit.New(c, ratelimit.Rule{Name: "heartbeats.ping_token", Events: 60, Per: time.Minute, Burst: 20}, 16384),
	}
}

// Registration lists the registries a heartbeat service joins.
type Registration struct {
	Router      *httpx.Router
	Access      *access.Service
	Quota       *quota.Service
	Jobs        *jobs.Runner
	Maintenance *maintenance.Service
	Workspaces  *workspaces.Service
	Dashboard   *dashboard.Registry
}

// Register contributes the alert source and kind, the quota, the ping route, the deadline job, retention and the
// dashboard summary.
func (s *Service) Register(r Registration) error {
	return errors.Join(
		s.engine.RegisterSource(sourceType, resolver{s}),
		s.engine.RegisterKind(alerting.KindSpec{Name: alertKind, SourceType: sourceType, Severity: alerting.Critical, DefaultOn: true}),
		r.Quota.Register(QuotaColumn, defaultQuota),
		r.Quota.Count(QuotaColumn, countHeartbeats),
		r.Jobs.Register(jobs.Job{Name: "heartbeat_deadlines", Schedule: jobs.Every(10 * time.Second), Timeout: time.Minute, Run: s.checkDeadlines}),
		r.Maintenance.Register(maintenance.Task{Name: "heartbeats", Prune: s.prune}),
		r.Maintenance.RegisterPurge("heartbeats", s.purge),
		r.Workspaces.OnStatusChange(s.workspaceChanged),
		r.Dashboard.Register("heartbeats", s.Summary),
		s.registerPing(r.Access, r.Router),
	)
}

// Start records the start time from which deadlines that fell while the hub was down get the restart grace (S10-ST-4).
func (s *Service) Start() { s.started.Store(s.clock.Now().UnixMilli()) }

// ReportLimits adds the ping rate-limit rejections to the hub's counters.
func (s *Service) ReportLimits(counts map[string]uint64) {
	s.ipLimit.Report(counts)
	s.tokenLimit.Report(counts)
}

type resolver struct{ s *Service }

func (resolver) Channels(context.Context, string) ([]string, error) { return nil, nil }

func (r resolver) MutedUntil(ctx context.Context, id string) (time.Time, error) {
	stamp, err := mutedUntil(ctx, r.s.db.Reader(), id)
	if errors.Is(err, db.ErrNotFound) || err == nil && stamp == nil {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, err
	}
	return time.UnixMilli(*stamp), nil
}

func (resolver) Exists(ctx context.Context, q db.Querier, ws, id string) (bool, error) {
	return exists(ctx, q, ws, id)
}

func (resolver) Covering(_ context.Context, _ db.Querier, _, id string) ([]windows.Object, error) {
	return []windows.Object{{Type: windows.Heartbeat, ID: id}}, nil
}

func event(slug string, h Heartbeat, reason string) alerting.Event {
	return alerting.Event{
		WorkspaceID: h.WorkspaceID, SourceType: sourceType, SourceID: h.ID, SourceName: h.Name, Kind: alertKind,
		Severity: alerting.Critical, Reason: reason, URL: "/w/" + slug + "/heartbeats/" + h.ID,
	}
}

// commit saves a heartbeat after a state change and applies the change to the status log and the incidents.
func (s *Service) commit(ctx context.Context, tx *db.Tx, h Heartbeat, c change) error {
	h.Updated = tx.Now().UnixMilli()
	if err := saveHeartbeat(ctx, tx, h); err != nil {
		return err
	}
	if c.logged {
		if err := appendStatus(ctx, tx, h.ID, h.Status, h.StatusSinceMS); err != nil {
			return err
		}
	}
	if !c.open && !c.resolve {
		return nil
	}
	w, err := workspaces.ByID(ctx, tx, h.WorkspaceID)
	if err != nil {
		return err
	}
	if c.open {
		return s.engine.Open(ctx, tx, event(w.Slug, h, c.reason))
	}
	return s.engine.Resolve(ctx, tx, event(w.Slug, h, c.reason))
}

// checkDeadlines takes overdue heartbeats down once the restart grace has passed (S10-ST-2 to S10-ST-4, S10-ST-6).
func (s *Service) checkDeadlines(ctx context.Context) error {
	now := s.clock.Now()
	items, err := overdue(ctx, s.db.Reader(), now.UnixMilli(), s.started.Load(), restartGrace)
	if err != nil {
		return err
	}
	return jobs.Each(ctx, items, func(item overdueItem) string { return "heartbeat " + item.id }, func(ctx context.Context, item overdueItem) error {
		return s.db.Write(ctx, func(tx *db.Tx) error { return s.expire(ctx, tx, item.workspace, item.id) })
	})
}

func (s *Service) expire(ctx context.Context, tx *db.Tx, ws, id string) error {
	h, err := readHeartbeat(ctx, tx, ws, id)
	if errors.Is(err, db.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	w, err := workspaces.ByID(ctx, tx, ws)
	if err != nil || w.Status != workspaces.Active {
		return err
	}
	c, due := expire(&h, tx.Now().UnixMilli())
	if !due {
		return nil
	}
	return s.commit(ctx, tx, h, c)
}

// workspaceChanged gives the heartbeats of a reactivated workspace a fresh schedule (S10-ST-2, S10-ST-6).
func (s *Service) workspaceChanged(ctx context.Context, tx *db.Tx, ws workspaces.Workspace, _, to workspaces.Status) error {
	if to != workspaces.Active {
		return nil
	}
	items, err := workspaceHeartbeats(ctx, tx, ws.ID)
	if err != nil {
		return err
	}
	now := tx.Now().UnixMilli()
	for _, h := range items {
		rearm(&h, now, true)
		if err := s.commit(ctx, tx, h, change{}); err != nil {
			return err
		}
	}
	return nil
}

// Summary is the dashboard entry: heartbeats per status (S10-API-4).
func (s *Service) Summary(ctx context.Context, ws string) (any, error) {
	counts, err := statusCounts(ctx, s.db.Reader(), ws)
	if err != nil {
		return nil, err
	}
	total := 0
	for _, n := range counts {
		total += n
	}
	return struct {
		Total  int `json:"total"`
		Up     int `json:"up"`
		Down   int `json:"down"`
		New    int `json:"new"`
		Paused int `json:"paused"`
	}{total, counts[statusUp], counts[statusDown], counts[statusNew], counts[statusPaused]}, nil
}

// prune drops pings and status entries past their retention (S10-RET-1).
func (s *Service) prune(ctx context.Context, now, _ time.Time) error {
	q := s.db.Reader()
	cfg, err := settings.Get(ctx, q)
	if err != nil {
		return err
	}
	ids, err := heartbeatIDs(ctx, q, "")
	if err != nil {
		return err
	}
	pings := now.AddDate(0, 0, -cfg.RetentionChecksD).UnixMilli()
	statuses := now.AddDate(0, 0, -cfg.RetentionChecks1hD).UnixMilli()
	for _, id := range ids {
		if err := s.deleteChunks(ctx, prunePings, id, pings); err != nil {
			return err
		}
		if err := s.deleteChunks(ctx, pruneLog, id, statuses); err != nil {
			return err
		}
	}
	return nil
}

// purge removes a purged workspace's heartbeats with their pings and status log (S10-RET-1).
func (s *Service) purge(ctx context.Context, ws string) error {
	due, err := purgeDue(ctx, s.db.Reader(), ws, s.clock.Now().UnixMilli())
	if err != nil || !due {
		return err
	}
	ids, err := heartbeatIDs(ctx, s.db.Reader(), ws)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := s.deleteChunks(ctx, purgePings, id); err != nil {
			return err
		}
		if err := s.db.WriteLow(ctx, func(tx *db.Tx) error { return deleteHeartbeat(ctx, tx, ws, id) }); err != nil {
			return err
		}
	}
	return nil
}
