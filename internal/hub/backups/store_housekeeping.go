package backups

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

const (
	pruneReadTokens = `DELETE FROM backup_read_tokens WHERE id IN (
SELECT id FROM backup_read_tokens WHERE expires_ms<? ORDER BY expires_ms LIMIT ?)`
	pruneAbsentSnapshots = `DELETE FROM backup_snapshots WHERE (repo_id,snapshot_id) IN (
SELECT repo_id,snapshot_id FROM backup_snapshots WHERE present=0 AND absent_ms<? LIMIT ?)`
)

func pruneBackupChunk(ctx context.Context, tx *db.Tx, query string, cutoff int64) (int64, error) {
	result, err := tx.ExecContext(ctx, query, cutoff, housekeepingChunk)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

type expiredRun struct {
	id             string
	created        int64
	job            string
	slot, finished sql.NullInt64
	success        bool
}

// expiredRuns pages through runs created before cutoff in (created_ms, id) order after the given run.
func expiredRuns(ctx context.Context, q db.Querier, cutoff int64, after expiredRun) ([]expiredRun, error) {
	rows, err := q.QueryContext(ctx, `SELECT id,created_ms,job_id,slot_ms,finished_ms,status='success' FROM backup_runs
WHERE created_ms<? AND (created_ms>? OR (created_ms=? AND id>?)) ORDER BY created_ms,id LIMIT ?`,
		cutoff, after.created, after.created, after.id, housekeepingChunk)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var runs []expiredRun
	for rows.Next() {
		var run expiredRun
		if err := rows.Scan(&run.id, &run.created, &run.job, &run.slot, &run.finished, &run.success); err != nil {
			return nil, err
		}
		runs = append(runs, run)
	}
	return runs, rows.Err()
}

func deleteRuns(ctx context.Context, tx *db.Tx, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	data, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `DELETE FROM backup_runs WHERE id IN (SELECT value FROM json_each(?))`, string(data))
	return err
}

type snapshotPresence struct {
	id      string
	present bool
}

func snapshotPresenceChunk(ctx context.Context, q db.Querier, repo, after string) ([]snapshotPresence, error) {
	rows, err := q.QueryContext(ctx, `SELECT snapshot_id,present FROM backup_snapshots
WHERE repo_id=? AND snapshot_id>? ORDER BY snapshot_id LIMIT ?`, repo, after, housekeepingChunk)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []snapshotPresence
	for rows.Next() {
		var item snapshotPresence
		if err := rows.Scan(&item.id, &item.present); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// lostSnapshots counts the snapshots among items that turn absent though they were received after cutoff. A repository
// that is being purged loses its files on purpose.
func lostSnapshots(ctx context.Context, q db.Querier, repo string, items []snapshotPresence, cutoff int64) (int64, error) {
	var missing []string
	for _, item := range items {
		if !item.present {
			missing = append(missing, item.id)
		}
	}
	data, err := json.Marshal(missing)
	if err != nil || len(missing) == 0 {
		return 0, err
	}
	var count int64
	err = q.QueryRowContext(ctx, `SELECT count(*) FROM backup_snapshots s JOIN backup_repos r ON r.id=s.repo_id
WHERE s.repo_id=? AND s.present=1 AND s.received_ms>? AND r.purge_started_ms IS NULL AND r.workspace_purged_ms IS NULL
AND s.snapshot_id IN (SELECT value FROM json_each(?))`, repo, cutoff, string(data)).Scan(&count)
	return count, err
}

func updateSnapshotPresence(ctx context.Context, tx *db.Tx, repo string, items []snapshotPresence) error {
	var returned, missing []string
	for _, item := range items {
		if item.present {
			returned = append(returned, item.id)
		} else {
			missing = append(missing, item.id)
		}
	}
	for _, update := range []struct {
		ids     []string
		present bool
	}{{returned, true}, {missing, false}} {
		if len(update.ids) == 0 {
			continue
		}
		data, err := json.Marshal(update.ids)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE backup_snapshots SET present=?,
absent_ms=CASE WHEN ? THEN NULL ELSE ? END
WHERE repo_id=? AND snapshot_id IN (SELECT value FROM json_each(?)) AND present<>?`,
			update.present, update.present, tx.Now().UnixMilli(), repo, string(data), update.present); err != nil {
			return err
		}
	}
	return nil
}

func unknownSnapshotFiles(ctx context.Context, q db.Querier, repo string, candidates []string) (int64, error) {
	data, err := json.Marshal(candidates)
	if err != nil {
		return 0, err
	}
	var count int64
	err = q.QueryRowContext(ctx, `SELECT count(*) FROM json_each(?) f
WHERE NOT EXISTS(SELECT 1 FROM backup_snapshots s WHERE s.repo_id=? AND s.snapshot_id=f.value)`,
		string(data), repo).Scan(&count)
	return count, err
}

func setUnknownSnapshots(ctx context.Context, tx *db.Tx, repo string, count int64) error {
	_, err := tx.ExecContext(ctx, "UPDATE backup_repos SET unknown_snapshots=? WHERE id=? AND unknown_snapshots<>?", count, repo, count)
	return err
}
