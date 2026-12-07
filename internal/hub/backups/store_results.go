package backups

import (
	"context"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

func runByCommand(ctx context.Context, q db.Querier, workspace, server, command string) (string, error) {
	var id string
	err := q.QueryRowContext(ctx, `SELECT r.id FROM backup_runs r JOIN backup_jobs j ON j.id=r.job_id
JOIN backup_sources s ON s.id=j.source_id JOIN servers v ON v.id=s.server_id WHERE v.workspace_id=? AND v.id=? AND r.command_id=?`,
		workspace, server, command).Scan(&id)
	return id, storeError(err)
}

func finishRun(ctx context.Context, tx *db.Tx, run Run) error {
	now := tx.Now().UnixMilli()
	if _, err := tx.ExecContext(ctx, `UPDATE backup_runs SET status=?,finished_ms=?,duration_ms=?,snapshot_id=?,dump_bytes=?,added_bytes=?,error=?,log_tail=? WHERE id=?`,
		run.Status, now, run.DurationMS, run.SnapshotID, run.DumpBytes, run.AddedBytes, run.Error, run.LogTail, run.ID); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE backup_jobs SET last_status=?,last_run_ms=?,updated=?,
last_success_ms=CASE WHEN ?='success' THEN ? ELSE last_success_ms END,
last_size_bytes=CASE WHEN ?='success' THEN ? ELSE last_size_bytes END,
missed_since_ms=CASE WHEN ?='success' THEN NULL ELSE missed_since_ms END WHERE id=?`,
		run.Status, now, now, run.Status, now, run.Status, run.DumpBytes, run.Status, run.JobID)
	return err
}

func insertSnapshot(ctx context.Context, tx *db.Tx, s Snapshot) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO backup_snapshots(repo_id,snapshot_id,short_id,source_name,job_id,file_name,time_ms,received_ms,size_bytes,present,absent_ms)
VALUES(?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(repo_id,snapshot_id) DO NOTHING`, s.RepoID, s.SnapshotID, s.ShortID, s.SourceName, s.JobID, s.FileName,
		s.TimeMS, s.ReceivedMS, s.SizeBytes, s.Present, s.AbsentMS)
	return err
}
