package windows

import (
	"context"
	"slices"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

// Occurrence is a running or planned time of a window as a status page tells it (S21-WIN-1).
type Occurrence struct {
	StartMS, EndMS int64
	Text           string
	All            bool
	Objects        []Object
}

// Covers reports whether the occurrence covers an object.
func (o Occurrence) Covers(object Object) bool {
	return o.All || slices.ContainsFunc(o.Objects, func(c Object) bool { return c.Type == object.Type && c.ID == object.ID })
}

// Ahead returns the runs that are running, the first to end first, and the next start of every window up to a time.
func (s *Service) Ahead(ctx context.Context, q db.Querier, ws string, until time.Time) ([]Occurrence, error) {
	now := s.clock.Now().UnixMilli()
	running, err := runningRuns(ctx, q, ws, now)
	if err != nil {
		return nil, err
	}
	planned, err := listWindows(ctx, q, ws, now)
	if err != nil || len(running)+len(planned) == 0 {
		return nil, err
	}
	objects, err := s.catalog(ctx, q, ws)
	if err != nil {
		return nil, err
	}
	var out []Occurrence
	for _, r := range running {
		covered, err := runObjects(ctx, q, r.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, Occurrence{StartMS: r.StartMS, EndMS: r.EndMS, Text: r.PublicText, All: r.All, Objects: covered})
	}
	for _, w := range planned {
		if err := describe(ctx, q, objects, &w, now); err != nil {
			return nil, err
		}
		if w.NextStartMS == nil || *w.NextStartMS > until.UnixMilli() {
			continue
		}
		out = append(out, Occurrence{
			StartMS: *w.NextStartMS, EndMS: *w.NextStartMS + w.duration().Milliseconds(), Text: w.PublicText, All: w.All,
			Objects: objects.resolve(w.Objects),
		})
	}
	return out, nil
}
