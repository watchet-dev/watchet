package hostmetrics

import (
	"context"

	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/db"
)

func applyLiveness(tx *db.Tx, scope serverScope, row serverConfig, receivedMS int64,
	resolve func(context.Context, *db.Tx, alerting.Event) error,
) error {
	ctx := tx.Context()
	if row.lastSampleMS == nil || *row.lastSampleMS < receivedMS {
		row.lastSampleMS = &receivedMS
	} else if row.status == "online" {
		return nil
	}
	if row.status == "online" {
		return setServerStatus(ctx, tx, scope, row)
	}

	now := tx.Now().UnixMilli()
	row.status, row.statusSinceMS = "online", &now
	if err := setServerStatus(ctx, tx, scope, row); err != nil {
		return err
	}
	name, slug, err := readServerIdentity(ctx, tx, scope)
	if err != nil {
		return err
	}
	return resolve(ctx, tx, alerting.Event{
		WorkspaceID: scope.workspace, SourceType: "server", SourceID: scope.id, SourceName: name,
		Kind: "server_offline", Severity: alerting.Critical, Reason: "back online",
		URL: "/w/" + slug + "/servers/" + scope.id, At: tx.Now(),
	})
}
