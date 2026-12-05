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
	event, err := serverEvent(ctx, tx, scope, "server_offline", alerting.Critical, "back online")
	if err != nil {
		return err
	}
	return resolve(ctx, tx, event)
}
