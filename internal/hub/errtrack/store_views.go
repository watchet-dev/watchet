package errtrack

import (
	"context"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

const workspaceIssues = ` FROM error_issues i JOIN error_projects p ON p.id=i.project_id
	WHERE p.workspace_id=? AND p.deleted_ms IS NULL`

func workspaceIssue(ctx context.Context, q db.Querier, workspace, id string) (issueRow, error) {
	return scanIssue(q.QueryRowContext(ctx, `SELECT `+issueColumns+workspaceIssues+` AND i.id=?`, workspace, id))
}

func listIssues(ctx context.Context, q db.Querier, workspace string, f IssueFilter) ([]Issue, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+issueColumns+workspaceIssues+`
		AND (?='' OR i.project_id=?) AND (?='all' OR i.status=?) AND (?='' OR i.level=?)
		AND (?='' OR EXISTS(SELECT 1 FROM json_each(i.environments) WHERE value=?))
		AND (?='' OR instr(lower(i.title),lower(?))>0 OR instr(lower(i.culprit),lower(?))>0)
		AND (?='' OR (i.last_seen_ms,i.id)<(?,?))
		ORDER BY i.last_seen_ms DESC,i.id DESC LIMIT ?`, workspace, f.Project, f.Project, f.Status, f.Status,
		f.Level, f.Level, f.Environment, f.Environment, f.Query, f.Query, f.Query,
		f.BeforeID, f.BeforeTime, f.BeforeID, f.Limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []Issue
	for rows.Next() {
		i, err := scanIssue(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, i.view())
	}
	return list, rows.Err()
}

func listEvents(ctx context.Context, q db.Querier, scope projectScope, id string, before int64, beforeID string, limit int) ([]EventItem, error) {
	rows, err := q.QueryContext(ctx, `SELECT e.id,e.ts_ms,e.received_ms,e.level,e.release,e.environment,e.message
		FROM error_events e WHERE e.project_id=? AND e.issue_id=(SELECT i.id`+scopedIssue+`)
		AND (?='' OR (e.ts_ms,e.id)<(?,?))
		ORDER BY e.ts_ms DESC,e.id DESC LIMIT ?`, scope.project, scope.workspace, scope.project, id, beforeID, before, beforeID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []EventItem
	for rows.Next() {
		var e EventItem
		if err := rows.Scan(&e.ID, &e.TS, &e.Received, &e.Level, &e.Release, &e.Environment, &e.Message); err != nil {
			return nil, err
		}
		list = append(list, e)
	}
	return list, rows.Err()
}

func fillHistogram(ctx context.Context, q db.Querier, scope projectScope, id string, start, end int64, counts []int64) error {
	rows, err := q.QueryContext(ctx, `SELECT c.ts,c.n FROM error_counts_1h c
		WHERE c.issue_id=(SELECT i.id`+scopedIssue+`) AND c.ts BETWEEN ? AND ?`,
		scope.workspace, scope.project, id, start, end)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var timestamp, count int64
		if err := rows.Scan(&timestamp, &count); err != nil {
			return err
		}
		counts[(timestamp-start)/3600] = count
	}
	return rows.Err()
}

func dashboard(ctx context.Context, q db.Querier, workspace string, now time.Time) (dashboardSummary, error) {
	out := dashboardSummary{Top: []dashboardTop{}}
	err := q.QueryRowContext(ctx, `SELECT count(*) FILTER (WHERE i.status='unresolved'),
		count(*) FILTER (WHERE i.first_seen_ms BETWEEN ? AND ?)`+workspaceIssues,
		now.Add(-24*time.Hour).UnixMilli(), now.UnixMilli(), workspace).Scan(&out.Unresolved, &out.New)
	if err != nil {
		return out, err
	}
	hour := now.Truncate(time.Hour).Unix()
	rows, err := q.QueryContext(ctx, `SELECT i.id,p.id,p.name,i.title,
		COALESCE((SELECT sum(c.n) FROM error_counts_1h c WHERE c.issue_id=i.id AND c.ts BETWEEN ? AND ?),0) AS events`+
		workspaceIssues+` AND i.status='unresolved' ORDER BY events DESC,i.last_seen_ms DESC,i.id DESC LIMIT 5`,
		hour-23*3600, hour, workspace)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var top dashboardTop
		if err := rows.Scan(&top.IssueID, &top.ProjectID, &top.Project, &top.Title, &top.Events); err != nil {
			return out, err
		}
		out.Top = append(out.Top, top)
	}
	return out, rows.Err()
}
