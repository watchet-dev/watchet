package hostmetrics

import (
	"context"
	"database/sql"
	"errors"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

type serverView struct {
	id, name                string
	status                  string
	statusSince, lastSample *int64
	send, sample            int
	cores                   *int64
	docker                  bool
	running, down           int
}

const viewColumns = `SELECT id,name,status,status_since_ms,last_sample_ms,send_interval_s,sample_interval_s,
 nullif(cast(json_extract(host_info,'$.cores') as integer),0), docker_enabled,
 (SELECT count(*) FROM server_containers WHERE server_id=s.id AND gone_ms IS NULL AND state='running' AND down_since_ms IS NULL),
 (SELECT count(*) FROM server_containers WHERE server_id=s.id AND gone_ms IS NULL AND down_since_ms IS NOT NULL)
 FROM servers s WHERE workspace_id=?`

func scanServerView(row interface{ Scan(...any) error }) (serverView, error) {
	var view serverView
	err := row.Scan(&view.id, &view.name, &view.status, &view.statusSince, &view.lastSample, &view.send, &view.sample, &view.cores, &view.docker, &view.running, &view.down)
	return view, err
}

func readServerViews(ctx context.Context, q db.Querier, workspace string) ([]serverView, error) {
	return readRows(ctx, q, viewColumns, func(row *sql.Rows) (serverView, error) { return scanServerView(row) }, workspace)
}

func readServerView(ctx context.Context, q db.Querier, scope serverScope) (serverView, error) {
	v, err := scanServerView(q.QueryRowContext(ctx, viewColumns+` AND id=?`, scope.workspace, scope.id))
	if errors.Is(err, sql.ErrNoRows) {
		err = db.ErrNotFound
	}
	return v, err
}

func countServerStatuses(ctx context.Context, q db.Querier) ([3]int, error) {
	var counts [3]int
	err := q.QueryRowContext(ctx, `SELECT count(CASE WHEN status='pending' THEN 1 END),
 count(CASE WHEN status='online' THEN 1 END), count(CASE WHEN status='offline' THEN 1 END) FROM servers`).
		Scan(&counts[0], &counts[1], &counts[2])
	return counts, err
}
