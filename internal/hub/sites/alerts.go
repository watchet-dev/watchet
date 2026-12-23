package sites

import (
	"context"
	"errors"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/sites/schedule"
	"github.com/watchet-dev/watchet/internal/hub/windows"
)

func registerKinds(engine *alerting.Engine) error {
	for _, kind := range []alerting.KindSpec{
		{Name: siteDown, SourceType: "site", Severity: alerting.Critical, DefaultOn: true},
		{Name: siteDegraded, SourceType: "site", Severity: alerting.Warning},
		{Name: sslExpiry, SourceType: "ssl", Severity: alerting.Warning, DefaultOn: true},
		{Name: sslInvalid, SourceType: "ssl", Severity: alerting.Critical, DefaultOn: true},
		{Name: sslUnreachable, SourceType: "ssl", Severity: alerting.Warning, DefaultOn: true},
		{Name: domainExpiry, SourceType: "ssl", Severity: alerting.Warning, DefaultOn: true},
	} {
		if err := engine.RegisterKind(kind); err != nil {
			return err
		}
	}
	return nil
}

func siteEvent(workspaceID, slug string, site Site, action alertAction) alerting.Event {
	return alerting.Event{
		WorkspaceID: workspaceID, SourceType: "site", SourceID: site.ID, SourceName: site.Name,
		URL: "/w/" + slug + "/sites/" + site.ID, Kind: action.kind, Severity: action.severity,
		Reason: action.reason, Value: action.value,
	}
}

func applyAlert(ctx context.Context, tx *db.Tx, engine alerting.Opener, open bool, event alerting.Event) error {
	if open {
		return engine.Open(ctx, tx, event)
	}
	return engine.Resolve(ctx, tx, event)
}

type resolver struct {
	service *Service
	source  string
}

var (
	_ alerting.CoveredSource = resolver{}
	_ alerting.Rechecker     = resolver{}
)

func (resolver) Channels(context.Context, string) ([]string, error) { return nil, nil }

func (r resolver) Exists(ctx context.Context, q db.Querier, ws, id string) (bool, error) {
	_, err := sourceMute(ctx, q, ws, id, r.source)
	if errors.Is(err, db.ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

func (r resolver) MutedUntil(ctx context.Context, id string) (time.Time, error) {
	scope := r.service.scope(schedule.Key(r.source + ":" + id))
	if scope.workspace == "" {
		return time.Time{}, nil
	}
	stamp, err := sourceMute(ctx, r.service.db.Reader(), scope.workspace, id, r.source)
	if errors.Is(err, db.ErrNotFound) {
		return time.Time{}, nil
	}
	if err != nil || stamp == nil {
		return time.Time{}, err
	}
	return time.UnixMilli(*stamp), nil
}

// Covering names the site itself, or the sites of a certificate; a certificate host without sites stands for itself
// (S20-ALR-2).
func (r resolver) Covering(ctx context.Context, q db.Querier, ws, id string) ([]windows.Object, error) {
	if r.source == "site" {
		return []windows.Object{{Type: windows.Site, ID: id}}, nil
	}
	linked, err := targetSites(ctx, q, ws, id)
	if err != nil || len(linked) == 0 {
		return []windows.Object{{Type: windows.SSL, ID: id}}, err
	}
	objects := make([]windows.Object, len(linked))
	for i, site := range linked {
		objects[i] = windows.Object{Type: windows.Site, ID: site.ID}
	}
	return objects, nil
}

// Recheck reports whether a check started after the given time, and runs one when none did (S20-ALR-4). A source that
// is no longer checked has nothing to wait for.
func (r resolver) Recheck(ctx context.Context, tx *db.Tx, ws, id string, after time.Time) (bool, error) {
	last, err := lastObserved(ctx, tx, ws, id, r.source)
	if err != nil || last > after.UnixMilli() {
		return err == nil, err
	}
	key := schedule.Key(r.source + ":" + id)
	scope := r.service.scope(key)
	if scope.workspace == "" || scope.interval == 0 {
		return true, nil
	}
	tx.AfterCommit(func() { r.service.configure(ctx, key, scope, time.Time{}, true) })
	return false, nil
}
