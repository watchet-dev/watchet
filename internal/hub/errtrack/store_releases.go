package errtrack

import (
	"context"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

const (
	releasesPerProject = 1000
	releasesPerIssue   = 100
)

// rememberRelease records that an event of the issue came from the release, and returns when the project first saw
// that release (S24-REL-1). Past the caps the releases not seen for the longest time go.
func rememberRelease(ctx context.Context, tx *db.Tx, scope projectScope, issueID, release string, received int64) (int64, error) {
	var first int64
	err := tx.QueryRowContext(ctx, `INSERT INTO error_releases (project_id, release, first_seen_ms, last_seen_ms)
		SELECT id, ?, ?, ? FROM error_projects WHERE workspace_id=? AND id=? AND deleted_ms IS NULL
		ON CONFLICT (project_id, release) DO UPDATE SET last_seen_ms=max(last_seen_ms, excluded.last_seen_ms)
		RETURNING first_seen_ms`, release, received, received, scope.workspace, scope.project).Scan(&first)
	if err != nil {
		return 0, storeError(err)
	}
	if first == received {
		if _, err := tx.ExecContext(ctx, `DELETE FROM error_releases WHERE project_id=? AND release IN (
			SELECT release FROM error_releases WHERE project_id=? AND release<>?
			ORDER BY last_seen_ms DESC, release LIMIT -1 OFFSET ?)`,
			scope.project, scope.project, release, releasesPerProject-1); err != nil {
			return 0, err
		}
	}
	res, err := tx.ExecContext(ctx, `UPDATE error_issue_releases SET last_seen_ms=max(last_seen_ms, ?)
		WHERE release=? AND issue_id=(SELECT i.id`+scopedIssue+`)`, received, release, scope.workspace, scope.project, issueID)
	if known, err := changed(res, err); err != nil || known {
		return first, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO error_issue_releases (issue_id, release, last_seen_ms)
		SELECT i.id, ?, ?`+scopedIssue, release, received, scope.workspace, scope.project, issueID); err != nil {
		return 0, err
	}
	_, err = tx.ExecContext(ctx, `DELETE FROM error_issue_releases WHERE issue_id=? AND release IN (
		SELECT release FROM error_issue_releases WHERE issue_id=? AND release<>?
		ORDER BY last_seen_ms DESC, release LIMIT -1 OFFSET ?)`, issueID, issueID, release, releasesPerIssue-1)
	return first, err
}

// Release is a release the workspace's errors came from.
type Release struct {
	Release   string `json:"release"`
	FirstSeen int64  `json:"first_seen_ms"`
	LastSeen  int64  `json:"last_seen_ms"`
}

// ListReleases returns the releases of one project, or of all projects of the workspace, that contain query, the
// newest first (S24-REL-4).
func (s *Service) ListReleases(ctx context.Context, workspace, project, query string, limit int) ([]Release, error) {
	q := s.db.Reader()
	if project != "" {
		if _, err := readProject(ctx, q, projectScope{workspace, project}); err != nil {
			return nil, err
		}
	}
	rows, err := q.QueryContext(ctx, `SELECT r.release, min(r.first_seen_ms) AS first, max(r.last_seen_ms)
		FROM error_releases r JOIN error_projects p ON p.id=r.project_id
		WHERE p.workspace_id=? AND p.deleted_ms IS NULL AND (?='' OR p.id=?)
		AND (?='' OR instr(lower(r.release),lower(?))>0)
		GROUP BY r.release ORDER BY first DESC, r.release DESC LIMIT ?`, workspace, project, project, query, query, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Release{}
	for rows.Next() {
		var r Release
		if err := rows.Scan(&r.Release, &r.FirstSeen, &r.LastSeen); err != nil {
			return nil, err
		}
		list = append(list, r)
	}
	return list, rows.Err()
}
