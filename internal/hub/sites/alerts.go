package sites

import (
	"context"
	"errors"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/sites/schedule"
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
