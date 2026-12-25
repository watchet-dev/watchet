package backups

import (
	"context"
	"database/sql"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

func validateListServer(ctx context.Context, q db.Querier, workspace, server string) error {
	if server == "" {
		return nil
	}
	var found bool
	err := q.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM servers WHERE workspace_id=? AND id=?)",
		workspace, server).Scan(&found)
	if err == nil && !found {
		return db.ErrNotFound
	}
	return err
}

type backupRow interface{ Scan(...any) error }

func backupRows[T any](rows *sql.Rows, err error, scan func(backupRow) (T, error)) ([]T, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []T
	for rows.Next() {
		value, err := scan(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, value)
	}
	return result, rows.Err()
}

func listSources(ctx context.Context, q db.Querier, workspace string, f ListFilter) ([]SourceView, error) {
	rows, err := q.QueryContext(ctx, `
SELECT s.id,s.name,s.type,s.docker,s.database,s.present,s.error,v.id,v.name,s.tool_version,j.id,s.updated
FROM backup_sources s JOIN servers v ON v.id=s.server_id JOIN backup_jobs j ON j.source_id=s.id
WHERE v.workspace_id=? AND (?='' OR v.id=?) AND (?='' OR (v.name,s.name,s.id)>(?,?,?))
ORDER BY v.name,s.name,s.id LIMIT ?`, workspace, f.Server, f.Server, f.AfterID, f.AfterServer, f.AfterSource, f.AfterID, f.Limit)
	return backupRows(rows, err, func(row backupRow) (SourceView, error) {
		var v SourceView
		err := row.Scan(&v.ID, &v.Name, &v.Type, &v.Docker, &v.Database, &v.Present, &v.Error,
			&v.ServerID, &v.ServerName, &v.ToolVersion, &v.JobID, &v.Updated)
		return v, err
	})
}

const activeRunSQL = `SELECT id FROM backup_runs WHERE job_id=j.id AND status IN ('queued','running')
ORDER BY created_ms DESC,id DESC LIMIT 1`

const selectJobView = `SELECT j.id,v.id,v.name,j.label,
s.id,s.name,s.type,s.docker,s.database,s.present,s.error,
j.enabled,j.schedule,j.retention,j.retention_pending,j.retention_effective_ms,j.timeout_s,j.shrink_alert,j.last_status,
j.last_run_ms,j.last_success_ms,j.last_size_bytes,j.missed_since_ms,
(SELECT count(*) FROM backup_snapshots WHERE job_id=j.id AND present=1),(` + activeRunSQL + `)` + scheduleJobsJoin

func scanJobView(row backupRow, now time.Time) (JobView, error) {
	var v JobView
	var retention string
	var pending *string
	if err := row.Scan(&v.ID, &v.ServerID, &v.ServerName, &v.Label, &v.Source.ID, &v.Source.Name, &v.Source.Type,
		&v.Source.Docker, &v.Source.Database, &v.Source.Present, &v.Source.Error, &v.Enabled, &v.Schedule, &retention,
		&pending, &v.RetentionEffectiveMS, &v.TimeoutS, &v.ShrinkAlert, &v.LastStatus, &v.LastRunMS, &v.LastSuccessMS,
		&v.LastSizeBytes, &v.MissedSinceMS, &v.SnapshotCount, &v.ActiveRunID); err != nil {
		return v, storeError(err)
	}
	return v, populateJobView(&v, retention, pending, now)
}

func readJobView(ctx context.Context, q db.Querier, workspace, id string, now time.Time) (JobView, error) {
	return scanJobView(q.QueryRowContext(ctx, selectJobView+" WHERE w.id=? AND j.id=?", workspace, id), now)
}

// missedSQL is a job without its scheduled backup: a slot passed, or the agent no longer lists the database.
const missedSQL = `(j.missed_since_ms IS NOT NULL OR (j.enabled=1 AND s.present=0))`

func listJobs(ctx context.Context, q db.Querier, workspace string, f ListFilter, now time.Time) ([]JobView, error) {
	rows, err := q.QueryContext(ctx, selectJobView+`
WHERE w.id=? AND (?='' OR v.id=?) AND (?='' OR (v.name,s.name,j.id)>(?,?,?))
AND CASE ? WHEN 'enabled' THEN j.enabled=1 WHEN 'disabled' THEN j.enabled=0
WHEN 'failed' THEN j.last_status IN ('failed','outcome_unknown') WHEN 'missed' THEN `+missedSQL+` ELSE true END
ORDER BY v.name,s.name,j.id LIMIT ?`, workspace, f.Server, f.Server, f.AfterID, f.AfterServer, f.AfterSource, f.AfterID, f.Status, f.Limit)
	return backupRows(rows, err, func(row backupRow) (JobView, error) { return scanJobView(row, now) })
}

func listRuns(ctx context.Context, q db.Querier, workspace, job string, f ListFilter) ([]Run, error) {
	rows, err := q.QueryContext(ctx, `
SELECT r.id,r.job_id,r.trigger,r.slot_ms,r.status,r.created_ms,r.started_ms,r.finished_ms,r.duration_ms,
r.snapshot_id,r.dump_bytes,r.added_bytes,r.error,r.log_tail
FROM backup_runs r JOIN backup_jobs j ON j.id=r.job_id JOIN backup_sources s ON s.id=j.source_id
JOIN servers v ON v.id=s.server_id
WHERE v.workspace_id=? AND j.id=? AND (?='' OR r.created_ms<? OR (r.created_ms=? AND r.id>?))
ORDER BY r.created_ms DESC,r.id LIMIT ?`, workspace, job, f.AfterID, f.BeforeMS, f.BeforeMS, f.AfterID, f.Limit)
	return backupRows(rows, err, func(row backupRow) (Run, error) {
		var v Run
		err := row.Scan(&v.ID, &v.JobID, &v.Trigger, &v.SlotMS, &v.Status, &v.CreatedMS, &v.StartedMS, &v.FinishedMS,
			&v.DurationMS, &v.SnapshotID, &v.DumpBytes, &v.AddedBytes, &v.Error, &v.LogTail)
		return v, err
	})
}

func listSnapshots(ctx context.Context, q db.Querier, workspace, job, repo string, f ListFilter) ([]Snapshot, error) {
	rows, err := q.QueryContext(ctx, `
SELECT s.repo_id,s.snapshot_id,s.short_id,s.source_name,s.job_id,s.file_name,s.time_ms,s.received_ms,s.size_bytes,s.present
FROM backup_snapshots s JOIN backup_repos r ON r.id=s.repo_id
WHERE r.workspace_id=? AND r.workspace_purged_ms IS NULL
AND ((?<>'' AND s.job_id=?) OR (?='' AND s.repo_id=?))
AND (?='' OR s.time_ms<? OR (s.time_ms=? AND s.snapshot_id>?))
ORDER BY s.time_ms DESC,s.snapshot_id LIMIT ?`, workspace, job, job, job, repo, f.AfterID, f.BeforeMS, f.BeforeMS, f.AfterID, f.Limit)
	return backupRows(rows, err, func(row backupRow) (Snapshot, error) {
		var v Snapshot
		err := row.Scan(&v.RepoID, &v.SnapshotID, &v.ShortID, &v.SourceName, &v.JobID, &v.FileName,
			&v.TimeMS, &v.ReceivedMS, &v.SizeBytes, &v.Present)
		return v, err
	})
}

const selectRepoView = `SELECT r.id,r.server_id,coalesce(v.name,r.server_name),v.id IS NOT NULL AND r.archived_ms IS NULL,
r.restic_version,r.initialized_ms,r.password_confirmed_ms,r.used_bytes,r.trash_bytes,r.unknown_snapshots,
r.last_maintenance_ms,r.last_maintenance_ok,r.last_check_ms,r.last_check_ok,
r.maint_command_id,
coalesce(r.window_open_ms,0),coalesce(r.window_command_id,''),r.window_close_ms,r.window_held,r.window_allowed,
r.large_cleanup_allowed,r.archived_ms,r.archived_reason,
coalesce(t.kind,'hub'),r.target_id,CASE WHEN t.kind='sftp' THEN 'sftp' ELSE r.storage END,r.location,
coalesce(r.archived_reason,'')='target_changed',r.move_state IS NOT NULL
FROM backup_repos r LEFT JOIN servers v ON v.id=r.server_id LEFT JOIN backup_targets t ON t.id=r.target_id`

func scanRepoView(row backupRow, now time.Time, repoURL func(string) *string) (RepoView, error) {
	var v RepoView
	var window maintenanceWindow
	if err := row.Scan(&v.ID, &v.ServerID, &v.ServerName, &v.ServerLive, &v.ResticVersion, &v.InitializedMS,
		&v.PasswordConfirmedMS, &v.UsedBytes, &v.TrashBytes, &v.UnknownSnapshots, &v.LastMaintenanceMS,
		&v.LastMaintenanceOK, &v.LastCheckMS, &v.LastCheckOK, &v.maintenanceID, &window.openMS, &window.command,
		&window.closeMS, &window.held, &window.allowed, &v.LargeCleanupAllowed, &v.ArchivedMS, &v.ArchivedReason,
		&v.Target, &v.TargetID, &v.Storage, &v.Location, &v.Frozen, &v.Moving); err != nil {
		return v, storeError(err)
	}
	if window.open(now.UnixMilli()) {
		v.Window = &WindowView{OpenMS: window.openMS, CloseMS: window.closeMS, Held: window.held, Allowed: window.allowed}
	}
	v.RepoURL = repoURL(v.ServerID)
	return v, nil
}

func readRepoView(ctx context.Context, q db.Querier, workspace, id string, now time.Time, repoURL func(string) *string) (RepoView, error) {
	return scanRepoView(q.QueryRowContext(ctx, selectRepoView+" WHERE r.workspace_id=? AND r.id=? AND r.workspace_purged_ms IS NULL", workspace, id),
		now, repoURL)
}

func listRepoViews(ctx context.Context, q db.Querier, workspace string, f ListFilter, now time.Time, repoURL func(string) *string) ([]RepoView, error) {
	rows, err := q.QueryContext(ctx, selectRepoView+`
WHERE r.workspace_id=? AND r.workspace_purged_ms IS NULL AND (?='' OR r.server_id=?)
AND (?='' OR (coalesce(v.name,r.server_name),r.id)>(?,?))
ORDER BY coalesce(v.name,r.server_name),r.id LIMIT ?`, workspace, f.Server, f.Server, f.AfterID, f.AfterServer, f.AfterID, f.Limit)
	return backupRows(rows, err, func(row backupRow) (RepoView, error) { return scanRepoView(row, now, repoURL) })
}

func visibleRepo(ctx context.Context, q db.Querier, workspace, id string) (policyRecord, error) {
	return scanPolicyRecord(q.QueryRowContext(ctx, policyColumns+`
WHERE r.workspace_id=? AND r.id=? AND r.workspace_purged_ms IS NULL`, workspace, id))
}

func allowLargeCleanup(ctx context.Context, tx *db.Tx, repo string) (bool, error) {
	return changedRows(tx.ExecContext(ctx, `UPDATE backup_repos SET large_cleanup_allowed=1,updated=?
WHERE id=? AND archived_ms IS NULL AND large_cleanup_allowed=0`, tx.Now().UnixMilli(), repo))
}

func listStorageRepos(ctx context.Context, q db.Querier, workspace string) ([]RepoUsage, error) {
	rows, err := q.QueryContext(ctx, `SELECT r.id,coalesce(v.name,r.server_name),r.archived_ms IS NOT NULL
FROM backup_repos r LEFT JOIN servers v ON v.id=r.server_id
WHERE r.workspace_id=? AND r.workspace_purged_ms IS NULL ORDER BY coalesce(v.name,r.server_name),r.id`, workspace)
	return backupRows(rows, err, func(row backupRow) (RepoUsage, error) {
		var v RepoUsage
		err := row.Scan(&v.RepoID, &v.ServerName, &v.Archived)
		return v, err
	})
}

func dashboardBackups(ctx context.Context, q db.Querier, workspace string) (BackupSummary, error) {
	var v BackupSummary
	err := q.QueryRowContext(ctx, `SELECT count(*),
count(*) FILTER (WHERE j.last_status='success' AND s.present=1),
count(*) FILTER (WHERE j.last_status IN ('failed','outcome_unknown')),
count(*) FILTER (WHERE `+missedSQL+`),
count(*) FILTER (WHERE (`+activeRunSQL+`) IS NOT NULL)`+scheduleJobsJoin+`
WHERE w.id=? AND j.enabled=1`, workspace).Scan(&v.Jobs, &v.OK, &v.Failed, &v.Missed, &v.Running)
	if err != nil {
		return v, err
	}
	rows, err := q.QueryContext(ctx, `SELECT r.id,j.id,coalesce(j.label,s.name),v.name,r.status,
coalesce(r.finished_ms,r.started_ms,r.created_ms) FROM backup_runs r JOIN backup_jobs j ON j.id=r.job_id
JOIN backup_sources s ON s.id=j.source_id JOIN servers v ON v.id=s.server_id
WHERE v.workspace_id=? AND j.enabled=1 ORDER BY r.created_ms DESC,r.id DESC LIMIT 5`, workspace)
	latest, err := backupRows(rows, err, func(row backupRow) (LatestRun, error) {
		var r LatestRun
		err := row.Scan(&r.RunID, &r.JobID, &r.Name, &r.Server, &r.Status, &r.At)
		return r, err
	})
	v.Latest = append([]LatestRun{}, latest...)
	return v, err
}
