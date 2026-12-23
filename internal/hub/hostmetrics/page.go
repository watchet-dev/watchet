package hostmetrics

import (
	"context"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/status"
)

const (
	pageHistory = 24 * time.Hour
	// pageStep gives a status page a point every 15 minutes.
	pageStep = 900
)

var pageStates = map[string]string{"online": status.Up, "offline": status.Down}

// PageFacts tells a status page about servers: the state and 24 hours of load in percent, the disk being the fullest
// one, never a host name or a mount (S21-BLK-4).
func (s *Service) PageFacts(ctx context.Context, ws string, ids []string, _ *time.Location) (map[string]status.Facts, error) {
	q := s.db.Reader()
	states, err := pageStatuses(ctx, q, ws, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[string]status.Facts, len(states))
	for id, state := range states {
		facts := status.Facts{State: status.Unknown, Load: make(map[string][]status.Point, len(status.Metrics))}
		if known, ok := pageStates[state]; ok {
			facts.State = known
		}
		out[id] = facts
	}
	to := s.clock.Now()
	points, err := pageLoad(ctx, q, ws, ids, to.Add(-pageHistory).Unix(), to.Unix())
	if err != nil {
		return nil, err
	}
	for _, p := range points {
		if facts, ok := out[p.server]; ok && p.value != nil {
			facts.Load[p.metric] = append(facts.Load[p.metric], status.Point{TSMS: p.ts * 1000, Value: *p.value})
		}
	}
	return out, nil
}
