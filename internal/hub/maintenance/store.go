package maintenance

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

const chunkSize = 5000

func watermark(ctx context.Context, q db.Querier, name string) (time.Time, error) {
	var ms int64
	err := q.QueryRowContext(ctx, "SELECT watermark_ms FROM maintenance_state WHERE task = ?", name).Scan(&ms)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, nil
	}
	return time.UnixMilli(ms).UTC(), err
}

func setWatermark(ctx context.Context, tx *db.Tx, name string, hour time.Time) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO maintenance_state (task, watermark_ms) VALUES (?, ?)
		ON CONFLICT (task) DO UPDATE SET watermark_ms = excluded.watermark_ms`, name, hour.UnixMilli())
	return err
}

// pruneIncidents keeps a workspace point incident that reached no channel for the dashboard's 30-day notice window
// (S1-DSH-3), even when the incident retention is shorter. ?3 is the start of that window.
const pruneIncidents = `DELETE FROM incidents WHERE id IN (
	SELECT id FROM incidents WHERE state = 'resolved' AND resolved_ms < ?1
		AND NOT (point = 1 AND workspace_id IS NOT NULL AND delivered_ms IS NULL AND started_ms >= ?3)
	ORDER BY resolved_ms, id LIMIT ?2
)`

const pruneNotifications = `DELETE FROM notifications_log WHERE id IN (
	SELECT id FROM notifications_log WHERE state <> 'pending' AND created < ?
		AND (incident_id IS NULL OR incident_id NOT IN (SELECT id FROM incidents WHERE state = 'open'))
	ORDER BY created, id LIMIT ?
)`

const pruneAudit = `DELETE FROM audit_log WHERE id IN (
	SELECT id FROM audit_log WHERE ts_ms < ? ORDER BY ts_ms, id LIMIT ?
)`

// pruneInvites deletes invites some time after they were accepted or expired, with the email address of someone who may
// never have joined (S1-MNT-7). A revoked one expires too.
const pruneInvites = `DELETE FROM invites WHERE id IN (
	SELECT id FROM invites WHERE coalesce(accepted_ms, expires_ms) < ? ORDER BY id LIMIT ?
)`

func deleteChunk(ctx context.Context, tx *db.Tx, statement string, args ...any) (int64, error) {
	result, err := tx.ExecContext(ctx, statement, args...)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

func dueWorkspaces(ctx context.Context, q db.Querier, now time.Time) ([]string, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT id FROM workspaces WHERE status = 'deleted' AND purged_ms IS NULL AND purge_at <= ?
		ORDER BY purge_at, id`, now.UnixMilli())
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

// These identifiers are fixed here and never originate from configuration.
var purgeTables = []struct{ table, id string }{
	{"notifications_log", "id"},
	{"incidents", "id"},
	{"alert_rules", "id"},
	{"notification_channels", "id"},
	{"telegram_links", "id"},
	{"workspace_members", "user_id"},
	{"invites", "id"},
}

func purgePlatformRows(ctx context.Context, tx *db.Tx, workspaceID string) (int64, error) {
	var total int64
	for _, item := range purgeTables {
		query := "DELETE FROM " + item.table + " WHERE workspace_id = ? AND " + item.id + " IN (" +
			"SELECT " + item.id + " FROM " + item.table + " WHERE workspace_id = ? ORDER BY " + item.id + " LIMIT ?)"
		for {
			n, err := deleteChunk(ctx, tx, query, workspaceID, workspaceID, chunkSize)
			if err != nil {
				return 0, err
			}
			total += n
			if n < chunkSize {
				break
			}
		}
	}
	return total, nil
}

func markPurged(ctx context.Context, tx *db.Tx, workspaceID string) (bool, error) {
	now := tx.Now().UnixMilli()
	n, err := deleteChunk(ctx, tx, `
		UPDATE workspaces SET purged_ms = ?, updated = ?
		WHERE id = ? AND status = 'deleted' AND purged_ms IS NULL AND purge_at <= ?`,
		now, now, workspaceID, now)
	return n == 1, err
}

// vacuum gives up to 2000 free pages back to the filesystem and reports whether another call can free more.
func vacuum(ctx context.Context, tx *db.Tx) (bool, error) {
	var before, after int64
	if err := tx.QueryRowContext(ctx, "PRAGMA freelist_count").Scan(&before); err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, "PRAGMA incremental_vacuum(2000)"); err != nil {
		return false, err
	}
	err := tx.QueryRowContext(ctx, "PRAGMA freelist_count").Scan(&after)
	return after > 0 && after < before, err
}

func optimize(ctx context.Context, tx *db.Tx) error {
	_, err := tx.ExecContext(ctx, "PRAGMA optimize")
	return err
}

func skipPendingOnRestore(ctx context.Context, tx *db.Tx) (int64, error) {
	return deleteChunk(ctx, tx, `
		UPDATE notifications_log SET state = 'skipped', error = 'restored', next_attempt_ms = NULL, updated = ?
		WHERE state = 'pending'`, tx.Now().UnixMilli())
}
