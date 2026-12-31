package backups

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/db"
)

func updateRepoStatus(ctx context.Context, tx *db.Tx, workspace, server, version string, confirmed *int64) error {
	_, err := tx.ExecContext(ctx, `UPDATE backup_repos SET restic_version=?,password_confirmed_ms=?,
server_name=(SELECT name FROM servers WHERE id=?),updated=? WHERE workspace_id=? AND server_id=? AND archived_ms IS NULL`,
		version, confirmed, server, tx.Now().UnixMilli(), workspace, server)
	return err
}

func changedRows(result sql.Result, err error) (bool, error) {
	if err != nil {
		return false, err
	}
	count, err := result.RowsAffected()
	return count != 0, err
}

const scheduleJobsJoin = ` FROM backup_jobs j JOIN backup_sources s ON s.id=j.source_id JOIN servers v ON v.id=s.server_id
JOIN workspaces w ON w.id=v.workspace_id`

func schedulableJobs(ctx context.Context, q db.Querier) ([]scheduleJob, error) {
	rows, err := q.QueryContext(ctx, `SELECT j.id,w.id`+scheduleJobsJoin+` WHERE w.status='active' AND j.enabled=1 AND s.present=1 ORDER BY j.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var jobs []scheduleJob
	for rows.Next() {
		var job scheduleJob
		if err := rows.Scan(&job.job, &job.workspace); err != nil {
			return nil, err
		}
		jobs = append(jobs, job)
	}
	return jobs, rows.Err()
}

func enabledScheduleJobs(ctx context.Context, q db.Querier) ([]scheduleJob, error) {
	rows, err := q.QueryContext(ctx, `SELECT j.id,j.schedule,j.schedule_from_ms,j.missed_checked_ms`+
		scheduleJobsJoin+` WHERE j.enabled=1 ORDER BY j.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var jobs []scheduleJob
	for rows.Next() {
		var job scheduleJob
		if err := rows.Scan(&job.job, &job.expression, &job.from, &job.checked); err != nil {
			return nil, err
		}
		jobs = append(jobs, job)
	}
	return jobs, rows.Err()
}

func scheduleJobByID(ctx context.Context, q db.Querier, workspace, id string) (scheduleJob, error) {
	var job scheduleJob
	err := q.QueryRowContext(ctx, `SELECT j.id,w.id,w.slug,v.id,v.name,s.name,coalesce(j.label,''),j.schedule,
j.schedule_from_ms,j.missed_checked_ms,j.timeout_s,j.enabled,s.present,w.status='active'`+scheduleJobsJoin+` WHERE w.id=? AND j.id=?`, workspace, id).Scan(
		&job.job, &job.workspace, &job.slug, &job.server, &job.serverName, &job.source, &job.label, &job.expression,
		&job.from, &job.checked, &job.timeout, &job.enabled, &job.present, &job.active)
	return job, storeError(err)
}

func slotClaimed(ctx context.Context, q db.Querier, job string, slot int64) (bool, error) {
	var found bool
	err := q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM backup_runs WHERE job_id=? AND trigger='schedule' AND slot_ms=?)`, job, slot).Scan(&found)
	return found, err
}

func runByRequest(ctx context.Context, q db.Querier, job, request string) (string, error) {
	var id string
	err := q.QueryRowContext(ctx, `SELECT id FROM backup_runs WHERE job_id=? AND request_id=?`, job, request).Scan(&id)
	return id, storeError(err)
}

func runningJob(ctx context.Context, q db.Querier, job string) (bool, error) {
	var found bool
	err := q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM backup_runs WHERE job_id=? AND status IN ('queued','running'))`, job).Scan(&found)
	return found, err
}

func insertRun(ctx context.Context, tx *db.Tx, run Run) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO backup_runs(id,job_id,trigger,slot_ms,command_id,request_id,created_ms) VALUES(?,?,?,?,?,?,?)`,
		run.ID, run.JobID, run.Trigger, run.SlotMS, run.CommandID, run.RequestID, run.CreatedMS)
	return err
}

func startRun(ctx context.Context, tx *db.Tx, command string, started int64) error {
	_, err := tx.ExecContext(ctx, `UPDATE backup_runs SET status='running',started_ms=? WHERE command_id=? AND status='queued'`, started, command)
	return err
}

// satisfiedSlot also takes the job's own last success: the row of its run may be pruned by now.
func satisfiedSlot(ctx context.Context, q db.Querier, job string, start, end int64) (bool, error) {
	var ok bool
	err := q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM backup_runs WHERE job_id=? AND status='success' AND finished_ms BETWEEN ? AND ?)
OR EXISTS(SELECT 1 FROM backup_jobs WHERE id=? AND last_success_ms BETWEEN ? AND ?)`, job, start, end, job, start, end).Scan(&ok)
	return ok, err
}

func markSlotChecked(ctx context.Context, tx *db.Tx, job string, slot int64, satisfied bool) error {
	_, err := tx.ExecContext(ctx, `UPDATE backup_jobs SET missed_checked_ms=?,
missed_since_ms=CASE WHEN ? THEN missed_since_ms ELSE coalesce(missed_since_ms,?) END,updated=? WHERE id=?`,
		slot, satisfied, slot, tx.Now().UnixMilli(), job)
	return err
}

// skipPausedSlots marks a workspace's slots until now as checked: a suspended workspace runs no backups.
func skipPausedSlots(ctx context.Context, tx *db.Tx, workspace string) error {
	now := tx.Now().UnixMilli()
	_, err := tx.ExecContext(ctx, `UPDATE backup_jobs SET missed_checked_ms=?,updated=? WHERE enabled=1 AND source_id IN (
SELECT s.id FROM backup_sources s JOIN servers v ON v.id=s.server_id WHERE v.workspace_id=?)`, now, now, workspace)
	return err
}

func storeJobSettings(ctx context.Context, tx *db.Tx, job Job) error {
	_, err := tx.ExecContext(ctx, `UPDATE backup_jobs SET enabled=?,enabled_ms=?,schedule=?,schedule_from_ms=?,missed_checked_ms=?,
retention=?,retention_pending=?,retention_effective_ms=?,timeout_s=?,label=?,shrink_alert=?,updated=? WHERE id=?`, job.Enabled,
		job.EnabledMS, job.Schedule, job.ScheduleFromMS, job.MissedCheckedMS, job.Retention, job.RetentionPending, job.RetentionEffectiveMS,
		job.TimeoutS, job.Label, job.ShrinkAlert, job.Updated, job.ID)
	return err
}

func dueRetentionJobs(ctx context.Context, q db.Querier, now int64) ([]scheduleJob, error) {
	rows, err := q.QueryContext(ctx, `SELECT j.id,v.workspace_id FROM backup_jobs j JOIN backup_sources s ON s.id=j.source_id
JOIN servers v ON v.id=s.server_id WHERE j.retention_effective_ms<=? ORDER BY j.id`, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var jobs []scheduleJob
	for rows.Next() {
		var job scheduleJob
		if err := rows.Scan(&job.job, &job.workspace); err != nil {
			return nil, err
		}
		jobs = append(jobs, job)
	}
	return jobs, rows.Err()
}

type existingSource struct {
	id, name, jobID string
	present         bool
	enabled         bool // its job is on
}

func reportedSourceRows(ctx context.Context, q db.Querier, server string) ([]existingSource, error) {
	rows, err := q.QueryContext(ctx, `SELECT s.id,s.name,coalesce(j.id,''),s.present,coalesce(j.enabled,0) FROM backup_sources s
LEFT JOIN backup_jobs j ON j.source_id=s.id WHERE s.server_id=?`, server)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var sources []existingSource
	for rows.Next() {
		var s existingSource
		if err := rows.Scan(&s.id, &s.name, &s.jobID, &s.present, &s.enabled); err != nil {
			return nil, err
		}
		sources = append(sources, s)
	}
	return sources, rows.Err()
}

func setSourceAbsent(ctx context.Context, tx *db.Tx, id string) error {
	now := tx.Now().UnixMilli()
	_, err := tx.ExecContext(ctx, `UPDATE backup_sources SET present=0,absent_ms=?,updated=? WHERE id=? AND present=1`, now, now, id)
	return err
}

// setSourcesError puts the error of a server's source file on every source it still reports (S5-SRC-4).
func setSourcesError(ctx context.Context, tx *db.Tx, server, reason string) error {
	_, err := tx.ExecContext(ctx, `UPDATE backup_sources SET error=?,updated=? WHERE server_id=? AND present=1`, reason, tx.Now().UnixMilli(), server)
	return err
}

func deleteOldestSource(ctx context.Context, tx *db.Tx, server string, sources []reportedSource) (bool, error) {
	names := make([]string, len(sources))
	for i, source := range sources {
		names[i] = source.Name
	}
	data, err := json.Marshal(names)
	if err != nil {
		return false, err
	}
	result, err := tx.ExecContext(ctx, `DELETE FROM backup_sources WHERE id=(SELECT id FROM backup_sources
WHERE server_id=? AND present=0 AND name NOT IN (SELECT value FROM json_each(?)) ORDER BY absent_ms,id LIMIT 1)`, server, string(data))
	return changedRows(result, err)
}

func upsertReportedSource(ctx context.Context, tx *db.Tx, c clock.Clock, server string, s reportedSource) error {
	now := tx.Now().UnixMilli()
	var sourceID string
	if err := tx.QueryRowContext(ctx, `INSERT INTO backup_sources(id,server_id,name,type,docker,database,error,tool_version,created,updated)
VALUES (?,?,?,?,?,?,?,?,?,?) ON CONFLICT(server_id,name) DO UPDATE SET type=excluded.type,docker=excluded.docker,
database=excluded.database,error=excluded.error,tool_version=excluded.tool_version,present=1,absent_ms=NULL,updated=excluded.updated RETURNING id`,
		db.NewID(c), server, s.Name, s.Type, s.Docker, s.Database, s.Error, s.ToolVersion, now, now).Scan(&sourceID); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO backup_jobs(id,source_id,schedule_from_ms,created,updated)
VALUES(?,?,?,?,?) ON CONFLICT(source_id) DO NOTHING`, db.NewID(c), sourceID, now, now, now)
	return err
}
