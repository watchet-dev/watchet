package backups

import (
	"context"
	"encoding/json"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/windows"
)

// PageObjects lists a workspace's backup jobs for status pages (a windows.Lister).
func PageObjects(ctx context.Context, q db.Querier, ws string) ([]windows.Item, error) {
	return windows.ScanItems(q.QueryContext(ctx, `SELECT j.id,coalesce(j.label,s.name),NULL FROM backup_jobs j
 JOIN backup_sources s ON s.id=j.source_id JOIN servers v ON v.id=s.server_id WHERE v.workspace_id=?`, ws))
}

type finishedRun struct {
	job string
	at  int64
	ok  bool
}

func finishedRuns(ctx context.Context, q db.Querier, ws string, ids []string, since int64) ([]finishedRun, error) {
	list, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	rows, err := q.QueryContext(ctx, `SELECT r.job_id,r.finished_ms,r.status='success' FROM backup_runs r
 JOIN backup_jobs j ON j.id=r.job_id JOIN backup_sources s ON s.id=j.source_id JOIN servers v ON v.id=s.server_id
 WHERE v.workspace_id=? AND r.job_id IN (SELECT value FROM json_each(?)) AND r.finished_ms>=?`, ws, string(list), since)
	return backupRows(rows, err, func(row backupRow) (r finishedRun, err error) {
		err = row.Scan(&r.job, &r.at, &r.ok)
		return r, err
	})
}
