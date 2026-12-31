package hostmetrics

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/db"
)

type (
	thresholdKey    struct{ kind, detail string }
	thresholdStreak struct {
		since, last     int64
		threshold       float64
		duration, below int
		open            bool
	}
)
type streakAction int

const (
	noAction streakAction = iota
	openAction
	resolveAction
)

func (s *thresholdStreak) observe(ts int64, value, threshold, resolve float64, duration, interval int) streakAction {
	if s.threshold != threshold || s.duration != duration {
		*s = thresholdStreak{threshold: threshold, duration: duration, open: s.open}
	}
	if value > resolve {
		s.below = 0
	}
	if value > threshold {
		if s.since == 0 || ts-s.last > int64(2*interval) {
			s.since = ts
		}
		s.last = ts
		if !s.open && ts-s.since >= int64(duration) {
			s.open = true
			return openAction
		}
		return noAction
	}
	s.since, s.last = 0, ts
	if s.open && value <= resolve {
		s.below++
		if s.below == 2 {
			s.open, s.below = false, 0
			return resolveAction
		}
	}
	return noAction
}

func (s *Service) evaluateThresholds(ctx context.Context, tx *db.Tx, scope serverScope, cfg serverConfig,
	e *evaluation, obs sample, cores int, rules map[string]alerting.RuleView,
) error {
	// Apply rule changes even when the collector has no value for the kind.
	for key, streak := range e.thresholds {
		rule := rules[key.kind]
		if rule.Enabled {
			threshold := effectiveThreshold(key.kind, rule.Threshold, cores)
			if threshold != streak.threshold || rule.DurationS != streak.duration {
				e.thresholds[key] = thresholdStreak{threshold: threshold, duration: rule.DurationS, open: streak.open}
			}
			continue
		}
		if streak.open {
			if err := s.applyAlert(ctx, tx, scope, key, resolveAction, "rule disabled", 0); err != nil {
				return err
			}
		}
		delete(e.thresholds, key)
	}
	for _, value := range []struct {
		kind  string
		value *float64
	}{
		{"cpu", obs.cpu},
		{"mem", pctOf(obs.memUsed, obs.memTotal)},
		{"swap", pctOf(obs.swapUsed, obs.swapTotal)},
		{"load", obs.load1},
	} {
		if err := s.evaluateThreshold(ctx, tx, scope, e, thresholdKey{kind: value.kind}, rules[value.kind], obs.ts, value.value, cfg.sampleInterval, cores); err != nil {
			return err
		}
	}
	seen := make(map[string]bool, len(obs.disks))
	for _, disk := range obs.disks {
		seen[disk.Mount] = true
		value := disk.pct()
		if err := s.evaluateThreshold(ctx, tx, scope, e, thresholdKey{"disk", disk.Mount}, rules["disk"], obs.ts, &value, max(cfg.diskInterval, cfg.sampleInterval), cores); err != nil {
			return err
		}
	}
	if obs.disks != nil && !obs.partial {
		if err := s.dropMissing(ctx, tx, scope, e, "disk", seen, "mount gone"); err != nil {
			return err
		}
	}
	if err := s.evaluateTemps(ctx, tx, scope, cfg, e, obs, rules); err != nil {
		return err
	}
	for _, group := range []struct {
		kind, reason string
		listed       bool
	}{
		{"disk", "disk data gone", obs.disks != nil},
		{"cpu_temp", "sensor gone", obs.temps != nil},
		{"fans", "", obs.fans != nil}, // no alert, only the latest values (S25-FAN-2)
		{"disk_temp", "sensor gone", obs.temps != nil && obs.disks != nil || slices.ContainsFunc(obs.temps, func(t observedTemp) bool { return t.Kind == tempDisk })},
	} {
		if last := e.reported[group.kind]; last == 0 || group.listed {
			e.reported[group.kind] = obs.ts
		} else if obs.ts-last > staleAfter(cfg) {
			if err := s.dropMissing(ctx, tx, scope, e, group.kind, nil, group.reason); err != nil {
				return err
			}
		}
	}
	return nil
}

// staleAfter is how many seconds a server may send samples without its disks or sensors before their last values stop
// to count (S3-THR-9): an agent rolled back to an older version does not send them at all.
func staleAfter(cfg serverConfig) int64 {
	return int64(max(600, 3*max(cfg.diskInterval, cfg.sampleInterval)))
}

// dropMissing ends the streaks of a kind whose details are gone and resolves their incidents.
func (s *Service) dropMissing(ctx context.Context, tx *db.Tx, scope serverScope, e *evaluation,
	kind string, seen map[string]bool, reason string,
) error {
	for key, streak := range e.thresholds {
		if key.kind != kind || seen[key.detail] {
			continue
		}
		if streak.open {
			if err := s.applyAlert(ctx, tx, scope, key, resolveAction, reason, 0); err != nil {
				return err
			}
		}
		delete(e.thresholds, key)
	}
	return nil
}

func (s *Service) evaluateThreshold(ctx context.Context, tx *db.Tx, scope serverScope, e *evaluation, key thresholdKey,
	rule alerting.RuleView, ts int64, value *float64, interval, cores int,
) error {
	if !rule.Enabled {
		return nil
	}
	if rule.Threshold <= 0 || percentKind(key.kind) && rule.Threshold > 100 {
		s.warnHourly("rule "+rule.ID, "invalid server metric threshold", tx.Now())
		return nil
	}
	if value == nil {
		return nil
	}
	threshold := effectiveThreshold(key.kind, rule.Threshold, cores)
	resolve := max(0, threshold-5)
	if key.kind == "load" {
		resolve = threshold
	}
	streak := e.thresholds[key]
	action := streak.observe(ts, *value, threshold, resolve, rule.DurationS, interval)
	e.thresholds[key] = streak
	switch action {
	case resolveAction:
		return s.applyAlert(ctx, tx, scope, key, action, "back to normal", *value)
	case openAction:
		return s.applyAlert(ctx, tx, scope, key, action, thresholdReason(key, *value, threshold, rule, cores), *value)
	}
	return nil
}

func percentKind(kind string) bool {
	return kind != "load" && kind != "cpu_temp" && kind != "disk_temp"
}

func effectiveThreshold(kind string, threshold float64, cores int) float64 {
	if kind == "load" {
		return threshold * float64(cores)
	}
	return threshold
}

func pctOf(used, total *int64) *float64 {
	if used == nil || total == nil || *total == 0 {
		return nil
	}
	value := 100 * float64(*used) / float64(*total)
	return &value
}

func thresholdReason(key thresholdKey, value, threshold float64, rule alerting.RuleView, cores int) string {
	duration := fmt.Sprintf("%d s", rule.DurationS)
	if rule.DurationS >= 60 {
		duration = fmt.Sprintf("%d min", rule.DurationS/60)
	}
	limit := strings.TrimSuffix(fmt.Sprintf("%.1f", threshold), ".0")
	switch key.kind {
	case "load":
		return fmt.Sprintf("load %.1f for %s (threshold %.1f = %.1f × %d cores)", value, duration, threshold, rule.Threshold, cores)
	case "disk":
		return fmt.Sprintf("%s at %.1f%% (threshold %s%%)", key.detail, value, limit)
	case "cpu_temp", "disk_temp":
		return fmt.Sprintf("%s at %.1f °C for %s (threshold %s °C)", key.detail, value, duration, limit)
	}
	label := map[string]string{"cpu": "CPU", "mem": "memory", "swap": "swap"}[key.kind]
	return fmt.Sprintf("%s %.1f%% for %s (threshold %s%%)", label, value, duration, limit)
}
