package backups

import (
	"context"
	"encoding/json"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

const (
	pruneBackupRuns = `DELETE FROM backup_runs WHERE id IN (
SELECT id FROM backup_runs WHERE created_ms<? ORDER BY created_ms LIMIT ?)`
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
