package errtrack

import (
	"context"
	"encoding/json"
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
		AND (?='' OR EXISTS(SELECT 1 FROM error_issue_releases r WHERE r.issue_id=i.id AND r.release=?))
		AND (?='' OR instr(lower(i.title),lower(?))>0 OR instr(lower(i.culprit),lower(?))>0)
		AND (?='' OR (i.last_seen_ms,i.id)<(?,?))
		ORDER BY i.last_seen_ms DESC,i.id DESC LIMIT ?`, workspace, f.Project, f.Project, f.Status, f.Status,
		f.Level, f.Level, f.Environment, f.Environment, f.Release, f.Release, f.Query, f.Query, f.Query,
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

func fillHistogram(ctx context.Context, q db.Querier, scope projectScope, id string, h Histogram) error {
	start, end := h.span()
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
		h.N[(timestamp-start)/3600] = count
	}
	return rows.Err()
}

// fillProjectHistograms adds the hourly counts of the live projects among ids and returns how many projects it found.
func fillProjectHistograms(ctx context.Context, q db.Querier, workspace string, ids []string, out map[string]Histogram) (int, error) {
	list, err := json.Marshal(ids)
	if err != nil {
		return 0, err
	}
	start, end := out[ids[0]].span()
	rows, err := q.QueryContext(ctx, `SELECT p.id,c.ts,c.n FROM error_projects p
		LEFT JOIN error_project_counts_1h c ON c.project_id=p.id AND c.ts BETWEEN ? AND ?
		WHERE p.workspace_id=? AND p.deleted_ms IS NULL AND p.id IN (SELECT value FROM json_each(?))`,
		start, end, workspace, string(list))
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	found := map[string]bool{}
	for rows.Next() {
		var id string
		var timestamp, count *int64
		if err := rows.Scan(&id, &timestamp, &count); err != nil {
			return 0, err
		}
		found[id] = true
		if timestamp != nil {
			out[id].N[(*timestamp-start)/3600] = *count
		}
	}
	return len(found), rows.Err()
}

func dashboard(ctx context.Context, q db.Querier, workspace string, now time.Time) (dashboardSummary, error) {
	out := dashboardSummary{Latest: []dashboardIssue{}}
	err := q.QueryRowContext(ctx, `SELECT count(*) FILTER (WHERE i.status='unresolved'),
		count(*) FILTER (WHERE i.first_seen_ms BETWEEN ? AND ?)`+workspaceIssues,
		now.Add(-24*time.Hour).UnixMilli(), now.UnixMilli(), workspace).Scan(&out.Unresolved, &out.New)
	if err != nil {
		return out, err
	}
	rows, err := q.QueryContext(ctx, `SELECT i.id,p.id,p.name,i.title,i.last_seen_ms`+
		workspaceIssues+` AND i.status='unresolved' ORDER BY i.last_seen_ms DESC,i.id DESC LIMIT 5`, workspace)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var v dashboardIssue
		if err := rows.Scan(&v.IssueID, &v.ProjectID, &v.Project, &v.Title, &v.LastSeen); err != nil {
			return out, err
		}
		out.Latest = append(out.Latest, v)
	}
	return out, rows.Err()
}
