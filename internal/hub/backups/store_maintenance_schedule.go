package backups

import (
	"context"
	"encoding/json"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

// maintainableRepos are the repositories the weekly maintenance runs on: active ones that somebody initialized
// (S5-MAI-1).
func maintainableRepos(ctx context.Context, q db.Querier) ([]policyRepo, error) {
	rows, err := q.QueryContext(ctx, `SELECT r.id,r.workspace_id FROM backup_repos r JOIN servers v ON v.id=r.server_id
JOIN workspaces w ON w.id=r.workspace_id WHERE r.archived_ms IS NULL AND r.initialized_ms IS NOT NULL
AND w.status='active' ORDER BY r.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var targets []policyRepo
	for rows.Next() {
		var item policyRepo
		if err := rows.Scan(&item.id, &item.workspace); err != nil {
			return nil, err
		}
		targets = append(targets, item)
	}
	return targets, rows.Err()
}

func maintenanceRepo(ctx context.Context, q db.Querier, workspace, repoID string) (maintenanceTarget, error) {
	var target maintenanceTarget
	// A moving repository takes no maintenance (S14-MOV-2): it is refused like an archived one.
	err := q.QueryRowContext(ctx, `SELECT r.id,r.workspace_id,r.server_id,r.server_name,w.slug,
r.archived_ms IS NOT NULL OR r.move_state IS NOT NULL,
r.maint_slot_ms,r.maint_command_id,r.maint_request_id,
coalesce(r.window_command_id,''),coalesce(r.window_open_ms,0),r.window_close_ms
FROM backup_repos r JOIN workspaces w ON w.id=r.workspace_id
WHERE w.status='active' AND r.workspace_id=? AND r.id=?`, workspace, repoID).Scan(
		&target.repo.id, &target.repo.workspace, &target.repo.server, &target.repo.name, &target.repo.slug, &target.archived,
		&target.slot, &target.command, &target.request, &target.window.command, &target.window.openMS, &target.window.closeMS)
	return target, storeError(err)
}

func repositoryPolicies(ctx context.Context, q db.Querier, server string, minLast int) ([]maintenancePolicy, error) {
	rows, err := q.QueryContext(ctx, `SELECT s.name,j.retention FROM backup_jobs j JOIN backup_sources s ON s.id=j.source_id
WHERE s.server_id=? ORDER BY s.name`, server)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []maintenancePolicy{}
	for rows.Next() {
		var item maintenancePolicy
		var retention string
		if err := rows.Scan(&item.Source, &retention); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(retention), &item.Keep); err != nil {
			return nil, err
		}
		item.Keep.Last = max(item.Keep.Last, minLast)
		items = append(items, item)
	}
	return items, rows.Err()
}

func setMaintenanceCommand(ctx context.Context, tx *db.Tx, repo, command string, slot *int64, req *string) error {
	_, err := tx.ExecContext(ctx, `UPDATE backup_repos SET maint_slot_ms=coalesce(?,maint_slot_ms),maint_command_id=?,maint_request_id=?,updated=? WHERE id=?`,
		slot, command, req, tx.Now().UnixMilli(), repo)
	return err
}

func setMaintenanceResult(ctx context.Context, tx *db.Tx, repo string, ok bool, check *bool) error {
	now := tx.Now().UnixMilli()
	_, err := tx.ExecContext(ctx, `UPDATE backup_repos SET last_maintenance_ms=?,last_maintenance_ok=?,updated=?,
last_check_ms=CASE WHEN ? IS NULL THEN last_check_ms ELSE ? END,last_check_ok=coalesce(?,last_check_ok) WHERE id=?`,
		now, ok, now, check, now, check, repo)
	return err
}
