package errtrack

import (
	"context"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

type maintenanceProject struct {
	scope   projectScope
	deleted bool
}

func maintenanceProjects(ctx context.Context, q db.Querier, workspace string) ([]maintenanceProject, error) {
	stmt := `SELECT workspace_id,id,deleted_ms IS NOT NULL FROM error_projects`
	var args []any
	if workspace != "" {
		stmt += ` WHERE workspace_id=?`
		args = append(args, workspace)
	}
	rows, err := q.QueryContext(ctx, stmt+" ORDER BY id", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var projects []maintenanceProject
	for rows.Next() {
		var p maintenanceProject
		if err := rows.Scan(&p.scope.workspace, &p.scope.project, &p.deleted); err != nil {
			return nil, err
		}
		projects = append(projects, p)
	}
	return projects, rows.Err()
}

const expiredLedger = `DELETE FROM error_event_ids WHERE (project_id,event_id) IN (
	SELECT project_id,event_id FROM error_event_ids WHERE received_ms<? ORDER BY received_ms LIMIT ?)`

func deleteChunk(ctx context.Context, tx *db.Tx, stmt string, args ...any) (int64, error) {
	res, err := tx.ExecContext(ctx, stmt, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func markProject(ctx context.Context, tx *db.Tx, scope projectScope) error {
	now := tx.Now().UnixMilli()
	res, err := tx.ExecContext(ctx, `UPDATE error_projects SET deleted_ms=?,updated=?
		WHERE workspace_id=? AND id=? AND deleted_ms IS NULL`, now, now, scope.workspace, scope.project)
	return requireChange(res, err)
}

func markWorkspaceProjects(ctx context.Context, tx *db.Tx, workspace string) error {
	now := tx.Now().UnixMilli()
	_, err := tx.ExecContext(ctx, `UPDATE error_projects SET deleted_ms=?,updated=?
		WHERE workspace_id=? AND deleted_ms IS NULL AND EXISTS (
		SELECT 1 FROM workspaces w WHERE w.id=error_projects.workspace_id AND w.status='deleted' AND w.purge_at<=? AND w.purged_ms IS NULL)`, now, now, workspace, now)
	return err
}

func removeProject(ctx context.Context, tx *db.Tx, scope projectScope) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM error_projects WHERE workspace_id=? AND id=? AND deleted_ms IS NOT NULL`, scope.workspace, scope.project)
	return err
}

func subtractBytes(ctx context.Context, tx *db.Tx, scope projectScope, bytes int64) error {
	if bytes == 0 {
		return nil
	}
	res, err := tx.ExecContext(ctx, `UPDATE error_projects SET stored_bytes=stored_bytes-? WHERE workspace_id=? AND id=?`,
		bytes, scope.workspace, scope.project)
	return requireChange(res, err)
}

func pruneEventChunk(ctx context.Context, tx *db.Tx, scope projectScope, cutoff int64, deleted bool) (int64, error) {
	rows, err := tx.QueryContext(ctx, `DELETE FROM error_events WHERE (project_id,id) IN (
		SELECT e.project_id,e.id FROM error_events e JOIN error_projects p ON p.id=e.project_id
		WHERE p.workspace_id=? AND p.id=? AND ((? AND p.deleted_ms IS NOT NULL) OR
			(NOT ? AND p.deleted_ms IS NULL AND e.received_ms<?))
		ORDER BY e.received_ms,e.id LIMIT ?) RETURNING size`,
		scope.workspace, scope.project, deleted, deleted, cutoff, pruneLimit)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	var bytes, n int64
	for rows.Next() {
		var size int64
		if err := rows.Scan(&size); err != nil {
			return 0, err
		}
		bytes += size
		n++
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	return n, subtractBytes(ctx, tx, scope, bytes)
}

func pruneCountChunk(ctx context.Context, tx *db.Tx, scope projectScope, cutoff int64, deleted bool) (int64, error) {
	return deleteChunk(ctx, tx, `DELETE FROM error_counts_1h WHERE (issue_id,ts) IN (
		SELECT c.issue_id,c.ts FROM error_issues i JOIN error_projects p ON p.id=i.project_id
		JOIN error_counts_1h c ON c.issue_id=i.id WHERE p.workspace_id=? AND p.id=?
		AND ((? AND p.deleted_ms IS NOT NULL) OR (NOT ? AND p.deleted_ms IS NULL AND c.ts<?))
		LIMIT ?)`, scope.workspace, scope.project, deleted, deleted, cutoff/1000, pruneLimit)
}

// pruneProjectCounts needs no limit: a project has at most 2162 hours (S4-DB-5). Those of a deleted project go with
// its row.
func pruneProjectCounts(ctx context.Context, tx *db.Tx, scope projectScope, cutoff int64, _ bool) (int64, error) {
	return deleteChunk(ctx, tx, `DELETE FROM error_project_counts_1h WHERE ts<? AND project_id=(
		SELECT id FROM error_projects WHERE workspace_id=? AND id=?)`, cutoff/1000, scope.workspace, scope.project)
}

func pruneHashChunk(ctx context.Context, tx *db.Tx, scope projectScope, _ int64, _ bool) (int64, error) {
	return deleteChunk(ctx, tx, `DELETE FROM error_user_hashes WHERE (issue_id,h) IN (
		SELECT h.issue_id,h.h FROM error_issues i JOIN error_projects p ON p.id=i.project_id
		JOIN error_user_hashes h ON h.issue_id=i.id
		WHERE p.workspace_id=? AND p.id=? AND p.deleted_ms IS NOT NULL LIMIT ?)`, scope.workspace, scope.project, pruneLimit)
}

func pruneProjectLedger(ctx context.Context, tx *db.Tx, scope projectScope, _ int64, _ bool) (int64, error) {
	return deleteChunk(ctx, tx, `DELETE FROM error_event_ids WHERE (project_id,event_id) IN (
		SELECT e.project_id,e.event_id FROM error_event_ids e JOIN error_projects p ON p.id=e.project_id
		WHERE p.workspace_id=? AND p.id=? AND p.deleted_ms IS NOT NULL LIMIT ?)`, scope.workspace, scope.project, pruneLimit)
}

// pruneReleases needs no limit: a project has at most releasesPerProject of them. Those of a deleted project go with
// its row. A release seen before an issue was resolved in the next one stays: gone and back, it would count as next.
func pruneReleases(ctx context.Context, tx *db.Tx, scope projectScope, cutoff int64, _ bool) (int64, error) {
	return deleteChunk(ctx, tx, `DELETE FROM error_releases WHERE last_seen_ms<? AND project_id=(
		SELECT id FROM error_projects WHERE workspace_id=? AND id=?) AND first_seen_ms>COALESCE((
		SELECT max(i.resolved_ms) FROM error_issues i
		WHERE i.project_id=error_releases.project_id AND i.resolved_in_release IS NOT NULL),0)`,
		cutoff, scope.workspace, scope.project)
}

// issueRows counts the rows that go with issue i, itself included.
const issueRows = `1+(SELECT count(*) FROM error_events e WHERE e.issue_id=i.id)
		+(SELECT count(*) FROM error_counts_1h c WHERE c.issue_id=i.id)
		+(SELECT count(*) FROM error_user_hashes h WHERE h.issue_id=i.id)
		+(SELECT count(*) FROM error_issue_releases r WHERE r.issue_id=i.id)`

func pruneIssueChunk(ctx context.Context, tx *db.Tx, scope projectScope, cutoff int64, deleted bool) (int64, error) {
	rows, err := tx.QueryContext(ctx, `SELECT i.id,`+issueRows+`
		FROM error_issues i JOIN error_projects p ON p.id=i.project_id
		WHERE p.workspace_id=? AND p.id=? AND ((? AND p.deleted_ms IS NOT NULL) OR
			(NOT ? AND p.deleted_ms IS NULL AND i.last_received_ms<?))
		ORDER BY i.last_received_ms,i.id LIMIT ?`, scope.workspace, scope.project, deleted, deleted, cutoff, pruneLimit)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	var ids []string
	budget := pruneLimit
	for rows.Next() {
		var id string
		var cost int
		if err := rows.Scan(&id, &cost); err != nil {
			return 0, err
		}
		if len(ids) > 0 && cost > budget {
			break
		}
		ids = append(ids, id)
		budget -= cost
	}
	if err := rows.Close(); err != nil {
		return 0, err
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	for _, id := range ids {
		if err := removeIssue(ctx, tx, scope, id); err != nil {
			return 0, err
		}
	}
	return int64(len(ids)), nil
}

// oldestIssue finds the issue of a closed status that was seen the longest ago, and the rows that go with it. An
// issue that got an event at received or later is in use, perhaps by the same envelope; an ignore that has ended
// leaves the issue open.
func oldestIssue(ctx context.Context, tx *db.Tx, scope projectScope, status string, received int64) (id string, rows int64, err error) {
	err = tx.QueryRowContext(ctx, `SELECT i.id,`+issueRows+`
		FROM error_issues i JOIN error_projects p ON p.id=i.project_id
		WHERE p.workspace_id=? AND p.id=? AND p.deleted_ms IS NULL AND i.status=? AND i.fingerprint<>?
			AND i.last_received_ms<? AND (i.ignored_until_ms IS NULL OR i.ignored_until_ms>?)
		ORDER BY i.last_seen_ms,i.id DESC LIMIT 1`,
		scope.workspace, scope.project, status, fallbackFingerprint, received, tx.Now().UnixMilli()).Scan(&id, &rows)
	return id, rows, storeError(err)
}

func removeIssue(ctx context.Context, tx *db.Tx, scope projectScope, id string) error {
	bytes, err := deleteIssue(ctx, tx, scope, id)
	if err != nil {
		return err
	}
	return subtractBytes(ctx, tx, scope, bytes)
}

// deleteIssue deletes an issue with its rows and returns the event bytes the caller takes off the project.
func deleteIssue(ctx context.Context, tx *db.Tx, scope projectScope, id string) (int64, error) {
	var bytes int64
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(sum(e.size),0) FROM error_events e
		JOIN error_issues i ON i.id=e.issue_id AND i.project_id=e.project_id
		JOIN error_projects p ON p.id=i.project_id WHERE p.workspace_id=? AND p.id=? AND i.id=?`,
		scope.workspace, scope.project, id).Scan(&bytes)
	if err != nil {
		return 0, err
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM error_issues WHERE id=? AND project_id=(
		SELECT id FROM error_projects WHERE workspace_id=? AND id=?)`, id, scope.workspace, scope.project)
	return bytes, requireChange(res, err)
}
