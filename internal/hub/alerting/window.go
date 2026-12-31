package alerting

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/jobs"
	"github.com/watchet-dev/watchet/internal/hub/windows"
)

// recheckWait bounds how long a held alert waits for a check made after its window (S20-ALR-4).
const recheckWait = 3 * time.Minute

// Covered reports whether a maintenance window holds back messages about an event now (S20-ALR-1).
func (e *Engine) Covered(ctx context.Context, q db.Querier, event Event, now time.Time) (bool, error) {
	k, ok := e.kinds[event.Kind]
	if !ok {
		return false, nil
	}
	return e.covered(ctx, q, event, k, now)
}

func (e *Engine) covered(ctx context.Context, q db.Querier, event Event, k KindSpec, now time.Time) (bool, error) {
	if event.WorkspaceID == "" || k.Mandatory {
		return false, nil
	}
	objects, err := e.covering(ctx, q, event)
	if err != nil {
		return false, err
	}
	return windows.Covers(ctx, q, event.WorkspaceID, objects, now)
}

func (e *Engine) covering(ctx context.Context, q db.Querier, event Event) ([]windows.Object, error) {
	source, ok := e.sources[event.SourceType].(CoveredSource)
	if !ok {
		return nil, nil
	}
	return source.Covering(ctx, q, event.WorkspaceID, event.SourceID)
}

// waits reports whether a mute or a window still holds the messages of an incident.
func (e *Engine) waits(ctx context.Context, tx *db.Tx, i incident, k KindSpec) (bool, error) {
	if muted, err := e.muted(ctx, i, k, tx.Now()); err != nil || muted {
		return muted, err
	}
	return e.covered(ctx, tx, i.Event, k, tx.Now())
}

// rechecked reports whether a source that was in a window until just now has been looked at since, so that its held
// alert is still true.
func (e *Engine) rechecked(ctx context.Context, tx *db.Tx, i incident) (bool, error) {
	source, ok := e.sources[i.SourceType].(Rechecker)
	if !ok || i.WorkspaceID == "" {
		return true, nil
	}
	objects, err := e.covering(ctx, tx, i.Event)
	if err != nil {
		return false, err
	}
	now := tx.Now()
	ended, err := windows.LastEnd(ctx, tx, i.WorkspaceID, objects, now.Add(-recheckWait), now)
	if err != nil || ended.IsZero() {
		return true, err
	}
	return source.Recheck(ctx, tx, i.WorkspaceID, i.SourceID, ended)
}

// releaseNotices sends the single notices that windows held back: those of a Digester's source as one message for the
// kinds that go to the same channels, the others as they were (S20-ALR-5). Every source has a transaction of its own:
// a digest stays whole, and a source that fails does not hold back the others.
func (e *Engine) releaseNotices(ctx context.Context) error {
	groups, err := heldNotices(ctx, e.db.Reader())
	if err != nil {
		return err
	}
	var sources [][]incident
	place := make(map[string]int)
	for _, first := range groups {
		key := first.WorkspaceID + ":" + first.SourceType + ":" + first.SourceID
		n, ok := place[key]
		if !ok {
			n, place[key] = len(sources), len(sources)
			sources = append(sources, nil)
		}
		sources[n] = append(sources[n], first)
	}
	name := func(kinds []incident) string { return kinds[0].SourceType + " " + kinds[0].SourceID }
	return jobs.Each(ctx, sources, name, func(ctx context.Context, kinds []incident) error {
		return e.db.WriteLow(ctx, func(tx *db.Tx) error { return e.releaseSource(ctx, tx, kinds) })
	})
}

// releaseSource sends the held notices of one source; kinds are the first of each kind.
func (e *Engine) releaseSource(ctx context.Context, tx *db.Tx, kinds []incident) error {
	_, digests := e.sources[kinds[0].SourceType].(Digester)
	batches := make(map[string][]incident)
	var order []string
	for _, first := range kinds {
		held, channels, err := e.takeNotices(ctx, tx, first)
		if err != nil {
			return err
		}
		for _, i := range held {
			key := i.ID
			if digests {
				key = channels
			}
			if batches[key] == nil {
				order = append(order, key)
			}
			batches[key] = append(batches[key], i)
		}
	}
	for _, key := range order {
		if err := e.sendNotices(ctx, tx, batches[key]); err != nil {
			return err
		}
	}
	return nil
}

// takeNotices unmarks the held notices of one source and kind once nothing holds them, and returns them with the
// channels they go to: none when the source is gone or its alerts have nowhere to go by now.
func (e *Engine) takeNotices(ctx context.Context, tx *db.Tx, first incident) ([]incident, string, error) {
	k, active, err := e.validate(ctx, tx, &first.Event, true)
	if err != nil || !active {
		return nil, "", err
	}
	if waiting, err := e.waits(ctx, tx, first, k); err != nil || waiting {
		return nil, "", err
	}
	scope := scopeID(first.WorkspaceID)
	held, err := unmarkNotices(ctx, tx, scope, first.Event)
	if err != nil {
		return nil, "", err
	}
	if source := e.sources[first.SourceType]; source != nil {
		if exists, err := source.Exists(ctx, tx, first.WorkspaceID, first.SourceID); err != nil || !exists {
			return nil, "", err
		}
	}
	r, err := matchRule(ctx, tx, scope, first.Event)
	if err != nil || !r.Enabled && !k.Mandatory {
		return nil, "", err
	}
	routed, err := e.route(ctx, tx, scope, first, r, k)
	if err != nil || len(routed) == 0 {
		return nil, "", err
	}
	ids := make([]string, len(routed))
	for n, c := range routed {
		ids[n] = c.ID
	}
	return held, strings.Join(ids, ","), nil
}

func (e *Engine) sendNotices(ctx context.Context, tx *db.Tx, held []incident) error {
	slices.SortFunc(held, oldestFirst)
	details := make(map[string]bool, len(held))
	events := make([]Event, len(held))
	for n, i := range held {
		details[i.DetailID], events[n] = true, i.Event
	}
	if len(details) == 1 {
		last := held[len(held)-1]
		return e.queue(ctx, tx, scopeID(last.WorkspaceID), last, e.kinds[last.Kind], "point")
	}
	digest, err := e.sources[held[0].SourceType].(Digester).Digest(ctx, tx, events)
	if err != nil {
		return err
	}
	return e.Notify(ctx, tx, digest)
}
