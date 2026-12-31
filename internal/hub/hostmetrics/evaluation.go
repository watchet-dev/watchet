package hostmetrics

import (
	"context"
	"log/slog"
	"maps"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/db"
)

var metricKinds = []string{"cpu", "mem", "swap", "disk", "load", "container_down", "cpu_temp", "disk_temp"}

func (s *Service) registerMetricKinds() error {
	for _, spec := range []struct {
		name     string
		on       bool
		value    float64
		duration int
	}{
		{"cpu", true, 90, 300},
		{"mem", true, 90, 300},
		{"swap", false, 50, 600},
		{"disk", true, 90, 0},
		{"load", true, 2, 300},
		{"container_down", true, 0, 120},
		{"cpu_temp", true, 80, 300},
		{"disk_temp", true, 70, 300},
	} {
		if err := s.alerts.RegisterKind(alerting.KindSpec{
			Name: spec.name, SourceType: "server", Severity: alerting.Warning,
			DefaultOn: spec.on, Threshold: spec.value, DurationS: spec.duration,
		}); err != nil {
			return err
		}
	}
	return nil
}

type evaluation struct {
	lastTS     int64
	thresholds map[thresholdKey]thresholdStreak
	containers map[string]containerStreak
	// reported is the ts of the last sample that listed the details of a kind (S3-THR-9).
	reported map[string]int64
	// diskInterval is the setting the reported times belong to.
	diskInterval int
	// dockerLostMS is the first of the current run of Docker-unavailable observations, 0 outside one.
	dockerLostMS int64
}

func (e evaluation) clone() evaluation {
	return evaluation{
		lastTS: e.lastTS, thresholds: maps.Clone(e.thresholds), containers: maps.Clone(e.containers),
		reported: maps.Clone(e.reported), diskInterval: e.diskInterval, dockerLostMS: e.dockerLostMS,
	}
}

func (s *Service) seedEvaluation(ctx context.Context, tx *db.Tx, scope serverScope) (evaluation, error) {
	open, err := alerting.OpenDetails(ctx, tx, scope.workspace, "server", scope.id)
	if err != nil {
		return evaluation{}, err
	}
	e := evaluation{thresholds: make(map[thresholdKey]thresholdStreak), containers: make(map[string]containerStreak), reported: make(map[string]int64)}
	for _, item := range open {
		switch item.Kind {
		case "cpu", "mem", "swap", "disk", "load", "cpu_temp", "disk_temp":
			e.thresholds[thresholdKey{item.Kind, item.DetailID}] = thresholdStreak{open: true}
		case "container_down":
			e.containers[item.DetailID] = containerStreak{open: true}
		}
	}
	return e, nil
}

// unreported tells whether the samples have come without a group for more than after seconds.
func (e evaluation) unreported(kind string, after int64) bool {
	return e.lastTS-e.reported[kind] > after
}

func (s *Service) evaluate(ctx context.Context, tx *db.Tx, scope serverScope, cfg serverConfig,
	last *latestObservation, inserted []sample, newest int64, receivedMS int64,
) error {
	e := &last.evaluation
	var err error
	if e.thresholds == nil {
		*e, err = s.seedEvaluation(ctx, tx, scope)
		if err != nil {
			return err
		}
	}
	rules, err := s.alerts.EffectiveRules(ctx, tx, scope.workspace, "server", scope.id, metricKinds)
	if err != nil {
		return err
	}
	cores, err := readCores(ctx, tx, scope)
	if err != nil {
		return err
	}
	observation := inserted[len(inserted)-1]
	// A message evaluated with a low disk may come again when its samples can be stored: it counts once.
	fresh := observation.ts > e.lastTS
	for _, obs := range inserted {
		if obs.ts <= e.lastTS {
			continue
		}
		// The first sample after a pause, or after a change of the interval, may be taken between two disk ticks: the
		// server gets the whole time again to send its disks.
		if obs.ts-e.lastTS > int64(offlineAfter(cfg.sampleInterval, cfg.sampleInterval)) || e.diskInterval != cfg.diskInterval {
			clear(e.reported)
			e.diskInterval = cfg.diskInterval
		}
		if err := s.evaluateThresholds(ctx, tx, scope, cfg, e, obs, cores, rules); err != nil {
			return err
		}
		e.lastTS = obs.ts
	}
	if !cfg.dockerEnabled || fresh && observation.ts == newest && observation.docker != nil {
		return s.evaluateContainers(ctx, tx, scope, cfg, e, observation, receivedMS, rules["container_down"])
	}
	return nil
}

func (s *Service) warnHourly(key, message string, now time.Time) {
	s.warnMu.Lock()
	defer s.warnMu.Unlock()
	if last, ok := s.warnings[key]; ok && now.Sub(last) < time.Hour {
		return
	}
	if s.warnings == nil {
		s.warnings = make(map[string]time.Time)
	}
	for old, at := range s.warnings {
		if now.Sub(at) >= time.Hour {
			delete(s.warnings, old)
		}
	}
	s.warnings[key] = now
	slog.Warn(message, "key", key)
}

func (s *Service) applyAlert(ctx context.Context, tx *db.Tx, scope serverScope, key thresholdKey,
	action streakAction, reason string, value float64,
) error {
	if action == noAction {
		return nil
	}
	event, err := serverEvent(ctx, tx, scope, key.kind, alerting.Warning, reason)
	if err != nil {
		return err
	}
	event.DetailID, event.Value = key.detail, value
	if action == openAction {
		return s.alerts.Open(ctx, tx, event)
	}
	return s.alerts.Resolve(ctx, tx, event)
}
