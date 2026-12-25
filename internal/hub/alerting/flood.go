package alerting

import (
	"context"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

// Limits on the incidents of one object within an hour, so that nobody can fill the database with them.
const (
	floodWindow = time.Hour
	// maxOpenings is how often one condition may open; then its last incident opens again (S1-ENG-19),
	// with its message held for the minute job: a condition that ends before stays silent, one that lasts is announced.
	maxOpenings = 20
	// maxIncidents is how many incidents of one kind an object may leave; the next ones are not recorded (S1-ENG-20).
	maxIncidents = 200

	floodKind = "alert_flood"
)

// flooded reports whether the object already left too many incidents of this kind, and says so once an hour. The hub's
// own events and required notices are always recorded.
func (e *Engine) flooded(ctx context.Context, tx *db.Tx, event Event, k KindSpec, recorded int) (bool, error) {
	if recorded < maxIncidents || event.WorkspaceID == "" || k.Mandatory {
		return false, nil
	}
	if k.Name == floodKind {
		return true, nil
	}
	if covered, err := e.covered(ctx, tx, event, k, tx.Now()); err != nil || covered {
		// The message after the window tells how many single notices it held (S20-ALR-5).
		return !k.Point, err
	}
	if silenced, err := e.silenced(ctx, tx, event, k); err != nil || silenced {
		return true, err
	}
	notice := Event{
		WorkspaceID: event.WorkspaceID, SourceType: "workspace", SourceID: event.WorkspaceID, DetailID: event.SourceID,
		SourceName: event.SourceName, Kind: floodKind, Severity: Warning, URL: event.URL,
		Reason: "more than 200 incidents of one kind within an hour",
	}
	told, err := recentIncidents(ctx, tx, notice, dedupeKey(notice), tx.Now().Add(-floodWindow))
	if err != nil || told.same > 0 {
		return true, err
	}
	return true, e.Notify(ctx, tx, notice)
}

// silenced reports whether nobody wants to hear of the event: its rule is off or its object is muted.
func (e *Engine) silenced(ctx context.Context, tx *db.Tx, event Event, k KindSpec) (bool, error) {
	r, err := matchRule(ctx, tx, scopeID(event.WorkspaceID), event)
	if err != nil || !r.Enabled {
		return true, err
	}
	return e.muted(ctx, incident{Event: event}, k, tx.Now())
}
