package errtrack

import (
	"context"
	"encoding/json"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/windows"
)

// PageObjects lists a workspace's error projects for status pages (a windows.Lister).
func PageObjects(ctx context.Context, q db.Querier, ws string) ([]windows.Item, error) {
	return windows.ScanItems(q.QueryContext(ctx, "SELECT id,name,NULL FROM error_projects WHERE workspace_id=? AND deleted_ms IS NULL", ws))
}

type hourCount struct {
	project string
	ts, n   int64
}

func hourCounts(ctx context.Context, q db.Querier, ws string, ids []string, since int64) ([]hourCount, error) {
	list, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	rows, err := q.QueryContext(ctx, `SELECT c.project_id,c.ts,c.n FROM error_project_counts_1h c JOIN error_projects p ON p.id=c.project_id
		WHERE p.workspace_id=? AND p.id IN (SELECT value FROM json_each(?)) AND c.ts>=?`, ws, string(list), since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []hourCount
	for rows.Next() {
		var c hourCount
		if err := rows.Scan(&c.project, &c.ts, &c.n); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
