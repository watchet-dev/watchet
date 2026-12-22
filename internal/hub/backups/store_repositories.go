package backups

import (
	"context"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

const dumpRepoColumns = `SELECT r.id,r.workspace_id,w.slug,r.server_id,r.server_name,r.archived_ms IS NOT NULL,r.used_bytes,
r.trash_bytes,` + placeColumns + ` FROM backup_repos r JOIN workspaces w ON w.id=r.workspace_id`

func scanDumpRepo(row interface{ Scan(...any) error }) (DumpRepository, error) {
	var r DumpRepository
	err := row.Scan(append([]any{
		&r.ID, &r.WorkspaceID, &r.WorkspaceSlug, &r.ServerID, &r.ServerName, &r.Archived,
		&r.UsedBytes, &r.TrashBytes,
	}, r.place.fields()...)...)
	return r, storeError(err)
}

// dumpRepository finds a repository by its id, or by its server's id: the active one, else the newest (S14-STO-9).
func dumpRepository(ctx context.Context, q db.Querier, ref string) (DumpRepository, error) {
	return scanDumpRepo(q.QueryRowContext(ctx, dumpRepoColumns+` WHERE r.id=? OR r.server_id=?
ORDER BY r.id=? DESC, r.archived_ms IS NULL DESC, r.created_ms DESC, r.id DESC LIMIT 1`, ref, ref, ref))
}

func listDumpRepositories(ctx context.Context, q db.Querier) ([]DumpRepository, error) {
	rows, err := q.QueryContext(ctx, dumpRepoColumns+" ORDER BY w.slug,r.server_name,r.id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var repos []DumpRepository
	for rows.Next() {
		repo, err := scanDumpRepo(rows)
		if err != nil {
			return nil, err
		}
		repos = append(repos, repo)
	}
	return repos, rows.Err()
}

func archiveRepository(ctx context.Context, tx *db.Tx, serverID string) (string, error) {
	now := tx.Now().UnixMilli()
	var id string
	err := tx.QueryRowContext(ctx, `UPDATE backup_repos SET archived_ms=?, archived_reason='server_deleted',
 server_name=(SELECT name FROM servers WHERE id=?), updated=?,
 window_close_ms=CASE WHEN window_open_ms IS NOT NULL THEN min(?,coalesce(window_close_ms,?)) END
WHERE server_id=? AND archived_ms IS NULL RETURNING id`, now, serverID, now, now, now, serverID).Scan(&id)
	return id, storeError(err)
}

func serverBackupJobs(ctx context.Context, q db.Querier, serverID string) ([]string, error) {
	rows, err := q.QueryContext(ctx, `SELECT j.id FROM backup_jobs j JOIN backup_sources s ON s.id=j.source_id
WHERE s.server_id=?`, serverID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func purgeBackupWorkspace(ctx context.Context, tx *db.Tx, workspace string) error {
	now := tx.Now().UnixMilli()
	if _, err := tx.ExecContext(ctx, `UPDATE backup_repos SET workspace_purged_ms=?,updated=?
WHERE workspace_id=? AND workspace_purged_ms IS NULL`, now, now, workspace); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM backup_read_tokens WHERE user_id IS NOT NULL
AND repo_id IN (SELECT id FROM backup_repos WHERE workspace_id=?)`, workspace)
	return err
}

// startPurge marks an archived repository whose files are about to be deleted: a purge that stops halfway leaves one
// that is never used again.
func startPurge(ctx context.Context, tx *db.Tx, id string) error {
	now := tx.Now().UnixMilli()
	found, err := changedRows(tx.ExecContext(ctx, `UPDATE backup_repos SET purge_started_ms=coalesce(purge_started_ms,?),updated=?
WHERE id=? AND archived_ms IS NOT NULL`, now, now, id))
	if err == nil && !found {
		return db.ErrNotFound
	}
	return err
}

func deleteArchivedRepo(ctx context.Context, tx *db.Tx, id string) error {
	res, err := tx.ExecContext(ctx, "DELETE FROM backup_repos WHERE id=? AND archived_ms IS NOT NULL", id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return db.ErrNotFound
	}
	return err
}
