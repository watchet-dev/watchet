package errtrack

import (
	"context"
	"encoding/json"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

// usageColumns are the counts of ProjectUsage for project p; the argument is hubFull.
const usageColumns = `(SELECT count(*) FROM error_events e WHERE e.project_id=p.id),
		(SELECT count(*) FROM error_issues i WHERE i.project_id=p.id),
		(SELECT count(*) FROM error_issues i WHERE i.project_id=p.id AND i.status='unresolved'),
		(SELECT COALESCE(sum(stored_bytes),0)>=? FROM error_projects)`

// listProjects reads one page with each project's usage, counted as projectUsage does.
func listProjects(ctx context.Context, q db.Querier, workspace, afterName, afterID string, limit int) ([]ProjectDetail, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+projectColumns+`,`+usageColumns+`
		FROM error_projects p
		WHERE p.workspace_id=? AND p.deleted_ms IS NULL AND (p.name,p.id)>(?,?)
		ORDER BY p.name,p.id LIMIT ?`, hubFull, workspace, afterName, afterID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []ProjectDetail{}
	for rows.Next() {
		var u ProjectUsage
		p, err := scanProject(usageScanner{rows, &u})
		if err != nil {
			return nil, err
		}
		items = append(items, ProjectDetail{Project: p.view(), Usage: u})
	}
	return items, rows.Err()
}

// usageScanner appends the usage columns to the project columns of a row.
type usageScanner struct {
	row   scanner
	usage *ProjectUsage
}

func (s usageScanner) Scan(dest ...any) error {
	return s.row.Scan(append(dest, &s.usage.Events, &s.usage.Issues, &s.usage.Unresolved, &s.usage.HubFull)...)
}

// CountProjects counts a workspace's live error projects: the usage of the error_projects quota.
func CountProjects(ctx context.Context, q db.Querier, workspace string) (int64, error) {
	var count int64
	err := q.QueryRowContext(ctx, `SELECT count(*) FROM error_projects WHERE workspace_id=? AND deleted_ms IS NULL`, workspace).Scan(&count)
	return count, err
}

func projectUsage(ctx context.Context, q db.Querier, scope projectScope) (u ProjectUsage, err error) {
	err = q.QueryRowContext(ctx, `SELECT `+usageColumns+`
		FROM error_projects p WHERE p.workspace_id=? AND p.id=? AND p.deleted_ms IS NULL`,
		hubFull, scope.workspace, scope.project).Scan(&u.Events, &u.Issues, &u.Unresolved, &u.HubFull)
	return u, storeError(err)
}

func saveProject(ctx context.Context, tx *db.Tx, p projectRow) error {
	origins, err := json.Marshal(p.allowedOrigins)
	if err != nil {
		return err
	}
	envs, err := json.Marshal(p.alertEnvs)
	if err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `UPDATE error_projects SET name=?, platform=?, public_key=?, allowed_origins=?,
		rate_limit_per_min=?, retention_d=?, storage_budget_mb=?, max_issues=?, paused=?, muted_until_ms=?,
		scrub_enabled=?, ip_mode=?, keep_email=?, keep_extra=?, alert_include_message=?, min_alert_level=?,
		alert_envs=?, updated=? WHERE workspace_id=? AND id=? AND deleted_ms IS NULL`,
		p.name, p.platform, p.publicKey, string(origins), p.rateLimit, p.retentionDays, p.budgetMiB, p.maxIssues,
		p.paused, p.mutedUntil, p.scrubEnabled, p.ipMode, p.keepEmail, p.keepExtra, p.alertIncludeMessage,
		p.minAlertLevel, string(envs), tx.Now().UnixMilli(), p.workspace, p.id)
	return requireChange(res, err)
}
