package hostmetrics

import (
	"context"

	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/db"
)

func applyLiveness(tx *db.Tx, scope serverScope, row serverConfig, receivedMS int64,
	resolve func(context.Context, *db.Tx, alerting.Event) error,
) error {
	ctx, now := tx.Context(), tx.Now().UnixMilli()
	// A stamp later than now is from a clock that ran ahead: kept, it would hide a dead server until that time comes.
	receivedMS = min(receivedMS, now)
	if last := row.lastSampleMS; last == nil || *last < receivedMS || *last > now {
		row.lastSampleMS = &receivedMS
	} else if row.status == "online" {
		return nil
	}
	if row.status == "online" {
		return setServerStatus(ctx, tx, scope, row)
	}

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
