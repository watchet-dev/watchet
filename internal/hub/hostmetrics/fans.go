package hostmetrics

import (
	"context"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

const maxRPM = 100_000

// observedFan is a fan in revolutions per minute: 0 when it stands still, RPM nil when the agent could not read it
// (S25-FAN-1).
type observedFan struct {
	Name string `json:"name"`
	RPM  *int64 `json:"rpm"`
}

// parseFans reads the fans of a sample like parseTemps, nil when it has none (S25-FAN-2).
func parseFans(raw []byte, odd map[string]bool) []observedFan {
	fans := []observedFan{}
	seen := make(map[string]bool)
	ok, _ := list(raw, "fans", maxTracked, odd, func(fan observedFan) bool {
		if !takeName(fan.Name, seen) {
			return false
		}
		if !bounded(maxRPM, fan.RPM) {
			fan.RPM, odd["fans"] = nil, true
		}
		fans = append(fans, fan)
		return true
	})
	if !ok {
		return nil
	}
	return fans
}

// admitFans drops new fans past the cap of S25-FAN-2.
func (s *Service) admitFans(tx *db.Tx, scope serverScope, fans []observedFan) ([]observedFan, error) {
	if fans == nil {
		return nil, nil
	}
	kept := make([]observedFan, 0, len(fans))
	for _, fan := range fans {
		tracked, err := s.track(tx, trackedFan, scope, fan.Name)
		if err != nil {
			return nil, err
		}
		if tracked {
			kept = append(kept, fan)
		}
	}
	return kept, nil
}

type FanSeriesResult struct {
	Res  string               `json:"res"`
	Step int64                `json:"step_s"`
	TSMS []int64              `json:"ts_ms"`
	Fans map[string]FanSeries `json:"fans"`
}

type FanSeries struct {
	Avg []*float64 `json:"avg"`
	Max []*float64 `json:"max"`
}

// FanSeries returns the fans of a server on the axis of the disk series (S25-FAN-4).
func (s *Service) FanSeries(ctx context.Context, workspace, id string, query SeriesQuery) (FanSeriesResult, error) {
	scope := serverScope{workspace: workspace, id: id}
	axis, err := s.bucketAxis(ctx, scope, query, tierStep)
	if err != nil {
		return FanSeriesResult{}, err
	}
	rows, err := readFanBuckets(ctx, s.db.Reader(), scope, axis)
	if err != nil {
		return FanSeriesResult{}, err
	}
	result := FanSeriesResult{Res: axis.res.label(), Step: axis.step, TSMS: axis.tsMS, Fans: make(map[string]FanSeries)}
	for _, row := range rows {
		series, ok := result.Fans[row.fan]
		if !ok {
			series = FanSeries{make([]*float64, len(result.TSMS)), make([]*float64, len(result.TSMS))}
			result.Fans[row.fan] = series
		}
		i := row.bucket - axis.start
		series.Avg[i], series.Max[i] = &row.avg, &row.max
	}
	return result, nil
}
