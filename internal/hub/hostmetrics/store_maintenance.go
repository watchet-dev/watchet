package hostmetrics

import (
	"context"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

var pruneQueries = [...]string{
	`DELETE FROM metrics_raw WHERE server_id=? AND ts IN
(SELECT ts FROM metrics_raw WHERE server_id=? AND ts>=? AND ts<? LIMIT ?)`,
	`DELETE FROM metrics_1m WHERE server_id=? AND ts IN
(SELECT ts FROM metrics_1m WHERE server_id=? AND ts>=? AND ts<? LIMIT ?)`,
	`DELETE FROM metrics_1h WHERE server_id=? AND ts IN
(SELECT ts FROM metrics_1h WHERE server_id=? AND ts>=? AND ts<? LIMIT ?)`,
	`DELETE FROM disk_metrics_1m WHERE server_id=? AND (ts,mount) IN
(SELECT ts,mount FROM disk_metrics_1m WHERE server_id=? AND ts>=? AND ts<? LIMIT ?)`,
	`DELETE FROM disk_metrics_1h WHERE server_id=? AND (ts,mount) IN
(SELECT ts,mount FROM disk_metrics_1h WHERE server_id=? AND ts>=? AND ts<? LIMIT ?)`,
	`DELETE FROM temp_metrics_1m WHERE server_id=? AND (ts,sensor) IN
(SELECT ts,sensor FROM temp_metrics_1m WHERE server_id=? AND ts>=? AND ts<? LIMIT ?)`,
	`DELETE FROM temp_metrics_1h WHERE server_id=? AND (ts,sensor) IN
(SELECT ts,sensor FROM temp_metrics_1h WHERE server_id=? AND ts>=? AND ts<? LIMIT ?)`,
	`DELETE FROM container_metrics_1m WHERE server_id=? AND (ts,container) IN
(SELECT ts,container FROM container_metrics_1m WHERE server_id=? AND ts>=? AND ts<? LIMIT ?)`,
	`DELETE FROM container_metrics_1h WHERE server_id=? AND (ts,container) IN
(SELECT ts,container FROM container_metrics_1h WHERE server_id=? AND ts>=? AND ts<? LIMIT ?)`,
	`DELETE FROM fan_metrics_1m WHERE server_id=? AND (ts,fan) IN
(SELECT ts,fan FROM fan_metrics_1m WHERE server_id=? AND ts>=? AND ts<? LIMIT ?)`,
	`DELETE FROM fan_metrics_1h WHERE server_id=? AND (ts,fan) IN
(SELECT ts,fan FROM fan_metrics_1h WHERE server_id=? AND ts>=? AND ts<? LIMIT ?)`,
}

func pruneChunk(ctx context.Context, tx *db.Tx, query string, scope serverScope, cutoff int64) (int64, error) {
	res, err := tx.ExecContext(ctx, query, scope.id, scope.id, 0, cutoff, pruneLimit)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func purgeMetricRows(ctx context.Context, tx *db.Tx, id string) error {
	for _, query := range [...]string{
		`DELETE FROM metrics_raw WHERE server_id=?`,
		`DELETE FROM metrics_1m WHERE server_id=?`,
		`DELETE FROM metrics_1h WHERE server_id=?`,
		`DELETE FROM disk_metrics_1m WHERE server_id=?`,
		`DELETE FROM disk_metrics_1h WHERE server_id=?`,
		`DELETE FROM temp_metrics_1m WHERE server_id=?`,
		`DELETE FROM temp_metrics_1h WHERE server_id=?`,
		`DELETE FROM container_metrics_1m WHERE server_id=?`,
		`DELETE FROM container_metrics_1h WHERE server_id=?`,
		`DELETE FROM fan_metrics_1m WHERE server_id=?`,
		`DELETE FROM fan_metrics_1h WHERE server_id=?`,
		`DELETE FROM rollup_dirty WHERE server_id=?`,
	} {
		if _, err := tx.ExecContext(ctx, query, id); err != nil {
			return err
		}
	}
	return nil
}
