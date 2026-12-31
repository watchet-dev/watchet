package hostmetrics

import (
	"context"
	"math"
	"slices"
	"strings"
	"unicode"

	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/db"
)

const (
	tempCPU   = "cpu"
	tempDisk  = "disk"
	tempOther = "other"
)

// observedTemp is a temperature sensor in °C; C is nil when the agent could not read it (S3-MSG-5).
type observedTemp struct {
	Name string   `json:"name"`
	Kind string   `json:"kind"`
	C    *float64 `json:"c"`
}

func (t observedTemp) milli() int64 { return int64(math.Round(*t.C * 1000)) }

// parseTemps reads the sensors of a sample, nil when it has none. A value out of range is kept as one that could not be
// read, and an unknown kind as other, which never alerts (S3-ING-12).
func parseTemps(raw []byte, odd map[string]bool) []observedTemp {
	temps := []observedTemp{}
	seen := make(map[string]bool)
	ok, _ := list(raw, "temps", maxTracked, odd, func(temp observedTemp) bool {
		if !takeName(temp.Name, seen) {
			return false
		}
		if temp.C != nil && (*temp.C < -100 || *temp.C > 200) {
			temp.C, odd["temps"] = nil, true
		}
		switch temp.Kind {
		case tempCPU, tempDisk, tempOther:
		default:
			temp.Kind, odd["temps"] = tempOther, true
		}
		temps = append(temps, temp)
		return true
	})
	if !ok {
		return nil
	}
	return temps
}

// takeName accepts the name of a sensor or fan: printable, at most 64 bytes and not repeated in the sample.
func takeName(name string, seen map[string]bool) bool {
	if len(name) == 0 || len(name) > 64 || seen[name] ||
		strings.ContainsFunc(name, func(r rune) bool { return !unicode.IsPrint(r) }) {
		return false
	}
	seen[name] = true
	return true
}

// admitTemps drops new sensors past the cap of S3-ING-12.
func (s *Service) admitTemps(tx *db.Tx, scope serverScope, temps []observedTemp) ([]observedTemp, error) {
	if temps == nil {
		return nil, nil
	}
	kept := make([]observedTemp, 0, len(temps))
	for _, temp := range temps {
		tracked, err := s.track(tx, trackedSensor, scope, temp.Name)
		if err != nil {
			return nil, err
		}
		if tracked {
			kept = append(kept, temp)
		}
	}
	return kept, nil
}

// mergeTemps keeps the disks of the last disk tick when a sample was taken between two of them (S3-LAT-3). A disk tick
// whose mount list failed still has its disk sensors.
func mergeTemps(previous []observedTemp, obs sample) []observedTemp {
	if obs.disks != nil || slices.ContainsFunc(obs.temps, func(t observedTemp) bool { return t.Kind == tempDisk }) {
		return obs.temps
	}
	merged := make([]observedTemp, 0, len(obs.temps)+len(previous))
	for _, kind := range []string{tempCPU, tempDisk, tempOther} {
		source := obs.temps
		if kind == tempDisk {
			source = previous
		}
		for _, temp := range source {
			if temp.Kind == kind {
				merged = append(merged, temp)
			}
		}
	}
	return merged
}

func (l latestObservation) maxTemp(kind string) *float64 {
	var hottest *float64
	for _, temp := range l.temps {
		if temp.Kind == kind && temp.C != nil && (hottest == nil || *temp.C > *hottest) {
			hottest = temp.C
		}
	}
	return hottest
}

func (s *Service) evaluateTemps(ctx context.Context, tx *db.Tx, scope serverScope, cfg serverConfig,
	e *evaluation, obs sample, rules map[string]alerting.RuleView,
) error {
	if obs.temps == nil {
		return nil
	}
	for _, group := range []struct {
		sensors, kind string
		interval      int
		complete      bool
	}{
		{tempCPU, "cpu_temp", cfg.sampleInterval, true},
		{tempDisk, "disk_temp", max(cfg.diskInterval, cfg.sampleInterval), obs.disks != nil},
	} {
		seen := make(map[string]bool)
		for _, temp := range obs.temps {
			if temp.Kind != group.sensors {
				continue
			}
			seen[temp.Name] = true
			if err := s.evaluateThreshold(ctx, tx, scope, e, thresholdKey{group.kind, temp.Name}, rules[group.kind],
				obs.ts, temp.C, group.interval, 1); err != nil {
				return err
			}
		}
		if group.complete {
			if err := s.dropMissing(ctx, tx, scope, e, group.kind, seen, "sensor gone"); err != nil {
				return err
			}
		}
	}
	return nil
}
