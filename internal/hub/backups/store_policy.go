package backups

import (
	"context"
	"errors"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

type policyRecord struct {
	repo        policyRepo
	window      maintenanceWindow
	used, trash int64
	command     *string
}

// placeColumns are where a repository's files are (repoPlace), for a query over backup_repos r.
const placeColumns = `r.storage,coalesce(r.target_id,''),r.location,r.move_state IS NOT NULL,r.move_started_ms,r.moved_ms`

func (p *repoPlace) fields() []any {
	return []any{&p.storage, &p.target, &p.location, &p.moving, &p.moveStartedMS, &p.movedMS}
}

const policyColumns = `SELECT r.id,r.workspace_id,r.server_id,r.server_name,w.slug,r.workspace_purged_ms IS NOT NULL,
 coalesce(r.window_command_id,''),coalesce(r.window_open_ms,0),r.window_close_ms,r.window_start_bytes,
 r.window_deleted_bytes,r.window_allowed,r.window_held,r.used_bytes,r.trash_bytes,r.maint_command_id,` + placeColumns + `
 FROM backup_repos r JOIN workspaces w ON w.id=r.workspace_id`

func scanPolicyRecord(row interface{ Scan(...any) error }) (policyRecord, error) {
	var r policyRecord
	err := row.Scan(append([]any{
		&r.repo.id, &r.repo.workspace, &r.repo.server, &r.repo.name, &r.repo.slug, &r.repo.purged,
		&r.window.command, &r.window.openMS, &r.window.closeMS, &r.window.startBytes, &r.window.deletedBytes, &r.window.allowed,
		&r.window.held, &r.used, &r.trash, &r.command,
	}, r.repo.place.fields()...)...)
	return r, storeError(err)
}

func allPolicyRepos(ctx context.Context, q db.Querier) ([]policyRecord, error) {
	rows, err := q.QueryContext(ctx, policyColumns)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []policyRecord
	for rows.Next() {
		r, err := scanPolicyRecord(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func policyRepoForServer(ctx context.Context, q db.Querier, workspace, server string) (policyRecord, error) {
	return scanPolicyRecord(q.QueryRowContext(ctx, policyColumns+` WHERE r.workspace_id=? AND r.server_id=? AND r.archived_ms IS NULL`, workspace, server))
}

func backupBudget(ctx context.Context, q db.Querier, workspace string) (int64, error) {
	var gb int64
	err := q.QueryRowContext(ctx, "SELECT limit_backup_gb FROM workspaces WHERE id=?", workspace).Scan(&gb)
	return gb << 30, storeError(err)
}

func writeCounters(ctx context.Context, tx *db.Tx, update counterUpdate) error {
	_, err := tx.ExecContext(ctx, `UPDATE backup_repos SET used_bytes=?,trash_bytes=?,updated=?,
window_deleted_bytes=CASE WHEN window_command_id=? THEN ? ELSE window_deleted_bytes END WHERE id=?`,
		update.used, update.trash, tx.Now().UnixMilli(), update.command, update.deleted, update.repoID)
	return err
}

func openWindow(ctx context.Context, tx *db.Tx, repoID, command string, used int64) (maintenanceWindow, bool, error) {
	window := maintenanceWindow{command: command, openMS: tx.Now().UnixMilli(), startBytes: used}
	err := tx.QueryRowContext(ctx, `UPDATE backup_repos
SET window_command_id=?,window_open_ms=?,window_close_ms=NULL,window_start_bytes=?,window_deleted_bytes=0,
    window_held=0,window_allowed=large_cleanup_allowed,large_cleanup_allowed=0,updated=?
WHERE id=? AND (maint_command_id IS NULL OR maint_command_id=?)
RETURNING window_allowed`, command, window.openMS, used, window.openMS, repoID, command).Scan(&window.allowed)
	err = storeError(err)
	if errors.Is(err, db.ErrNotFound) {
		return maintenanceWindow{}, false, nil
	}
	return window, err == nil, err
}

func closeWindow(ctx context.Context, tx *db.Tx, repoID, command string, now int64) error {
	_, err := tx.ExecContext(ctx, `UPDATE backup_repos SET window_close_ms=?,updated=? WHERE id=? AND window_command_id=?`,
		now, tx.Now().UnixMilli(), repoID, command)
	return err
}

func closeEveryWindow(ctx context.Context, tx *db.Tx) (int64, error) {
	now := tx.Now().UnixMilli()
	result, err := tx.ExecContext(ctx, `UPDATE backup_repos SET window_close_ms=?,updated=?
WHERE window_open_ms IS NOT NULL AND (window_close_ms IS NULL OR window_close_ms>?)`, now, now, now)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

func recordUnexpectedDelete(ctx context.Context, tx *db.Tx, id string, now, cutoff int64) (bool, error) {
	updated, err := tx.ExecContext(ctx, `UPDATE backup_repos SET last_unexpected_ms=?,updated=?
WHERE id=? AND (last_unexpected_ms IS NULL OR last_unexpected_ms<=?)`, now, now, id, cutoff)
	if err != nil {
		return false, err
	}
	n, err := updated.RowsAffected()
	return n == 1, err
}

func holdWindow(ctx context.Context, tx *db.Tx, id, command string) (bool, error) {
	updated, err := tx.ExecContext(ctx, `UPDATE backup_repos SET window_held=1, updated=?
WHERE id=? AND window_command_id=? AND window_held=0`, tx.Now().UnixMilli(), id, command)
	if err != nil {
		return false, err
	}
	n, err := updated.RowsAffected()
	return n == 1, err
}

func alertRepoExists(ctx context.Context, q db.Querier, workspace, id string) (bool, error) {
	var exists bool
	err := q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM backup_repos WHERE workspace_id=? AND id=?)`, workspace, id).Scan(&exists)
	return exists, err
}

func alertJobExists(ctx context.Context, q db.Querier, workspace, id string) (bool, error) {
	var exists bool
	err := q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM backup_jobs j
JOIN backup_sources s ON s.id=j.source_id JOIN servers v ON v.id=s.server_id WHERE v.workspace_id=? AND j.id=?)`, workspace, id).Scan(&exists)
	return exists, err
}

func backupMutedUntil(ctx context.Context, q db.Querier, id string, job bool) (*int64, error) {
	var muted *int64
	query := `SELECT v.muted_until_ms FROM backup_repos r JOIN servers v ON v.id=r.server_id WHERE r.id=?`
	if job {
		query = `SELECT v.muted_until_ms FROM backup_jobs j JOIN backup_sources s ON s.id=j.source_id
JOIN servers v ON v.id=s.server_id WHERE j.id=?`
	}
	err := storeError(q.QueryRowContext(ctx, query, id).Scan(&muted))
	if errors.Is(err, db.ErrNotFound) {
		err = nil
	}
	return muted, err
}
