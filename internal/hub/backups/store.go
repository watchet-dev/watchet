// Package backups owns hub records and storage for database backups.
package backups

import (
	"context"
	"database/sql"
	"errors"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/db"
)

type Repo struct {
	ID, WorkspaceID, ServerID, ServerName, Location, ResticVersion string
	CreatedMS, Updated                                             int64
	InitializedMS, PasswordConfirmedMS                             *int64
	UsedBytes, TrashBytes, UnknownSnapshots                        int64
	LastMaintenanceMS, LastCheckMS                                 *int64
	LastMaintenanceOK, LastCheckOK                                 *bool
	MaintSlotMS                                                    *int64
	MaintCommandID, MaintRequestID, WindowCommandID                *string
	WindowOpenMS, WindowCloseMS                                    *int64
	WindowStartBytes, WindowDeletedBytes                           int64
	WindowAllowed, WindowHeld, LargeCleanupAllowed                 bool
	LastUnexpectedMS, ArchivedMS, WorkspacePurgedMS                *int64
	ArchivedReason                                                 *string
}

type Source struct {
	ID, ServerID, Name, Type, Docker, Database, Error, ToolVersion string
	Present                                                        bool
	AbsentMS                                                       *int64
	Created, Updated                                               int64
}

type Job struct {
	ID, SourceID, Schedule, Retention, LastStatus                                           string
	Enabled, ShrinkAlert                                                                    bool
	RetentionPending, Label                                                                 *string
	EnabledMS, RetentionEffectiveMS, LastRunMS, LastSuccessMS, LastSizeBytes, MissedSinceMS *int64
	ScheduleFromMS, MissedCheckedMS, Created, Updated                                       int64
	TimeoutS                                                                                int
}

type Run struct {
	ID         string  `json:"id"`
	JobID      string  `json:"job_id"`
	Trigger    string  `json:"trigger"`
	CommandID  string  `json:"-"`
	Status     string  `json:"status"`
	Error      string  `json:"error"`
	LogTail    string  `json:"log_tail"`
	RequestID  *string `json:"-"`
	SnapshotID *string `json:"snapshot_id"`
	SlotMS     *int64  `json:"slot_ms"`
	StartedMS  *int64  `json:"started_ms"`
	FinishedMS *int64  `json:"finished_ms"`
	DurationMS *int64  `json:"duration_ms"`
	DumpBytes  *int64  `json:"dump_bytes"`
	AddedBytes *int64  `json:"added_bytes"`
	CreatedMS  int64   `json:"created_ms"`
}

type Snapshot struct {
	RepoID     string  `json:"repo_id"`
	SnapshotID string  `json:"snapshot_id"`
	ShortID    string  `json:"short_id"`
	SourceName string  `json:"source_name"`
	FileName   string  `json:"file_name"`
	JobID      *string `json:"job_id"`
	TimeMS     int64   `json:"time_ms"`
	ReceivedMS int64   `json:"received_ms"`
	SizeBytes  int64   `json:"size_bytes"`
	Present    bool    `json:"present"`
	AbsentMS   *int64  `json:"-"`
}

type TokenRecord struct {
	ID, RepoID           string
	UserID               *string
	TokenHash            []byte
	CreatedMS, ExpiresMS int64
	LastUsedMS, AsOfMS   *int64
}

// ReadRepo finds a repository in the workspace, including archived repositories.
func ReadRepo(ctx context.Context, q db.Querier, workspaceID, repoID string) (Repo, error) {
	var r Repo
	err := q.QueryRowContext(ctx, `
SELECT id, workspace_id, server_id, server_name, location, restic_version, created_ms, updated,
       initialized_ms, password_confirmed_ms, used_bytes, trash_bytes, unknown_snapshots,
       last_maintenance_ms, last_check_ms, last_maintenance_ok, last_check_ok,
       maint_slot_ms, maint_command_id, maint_request_id, window_command_id, window_open_ms, window_close_ms,
       window_start_bytes, window_deleted_bytes, window_allowed, window_held, large_cleanup_allowed,
       last_unexpected_ms, archived_ms, workspace_purged_ms, archived_reason
FROM backup_repos WHERE workspace_id = ? AND id = ?`, workspaceID, repoID).Scan(
		&r.ID, &r.WorkspaceID, &r.ServerID, &r.ServerName, &r.Location, &r.ResticVersion, &r.CreatedMS, &r.Updated,
		&r.InitializedMS, &r.PasswordConfirmedMS, &r.UsedBytes, &r.TrashBytes, &r.UnknownSnapshots,
		&r.LastMaintenanceMS, &r.LastCheckMS, &r.LastMaintenanceOK, &r.LastCheckOK,
		&r.MaintSlotMS, &r.MaintCommandID, &r.MaintRequestID, &r.WindowCommandID, &r.WindowOpenMS, &r.WindowCloseMS,
		&r.WindowStartBytes, &r.WindowDeletedBytes, &r.WindowAllowed, &r.WindowHeld, &r.LargeCleanupAllowed,
		&r.LastUnexpectedMS, &r.ArchivedMS, &r.WorkspacePurgedMS, &r.ArchivedReason)
	return r, storeError(err)
}

// ReadSource finds a source whose server belongs to the workspace.
func ReadSource(ctx context.Context, q db.Querier, workspaceID, sourceID string) (Source, error) {
	var s Source
	err := q.QueryRowContext(ctx, `
SELECT s.id, s.server_id, s.name, s.type, s.docker, s.database, s.error, s.tool_version,
       s.present, s.absent_ms, s.created, s.updated
FROM backup_sources s JOIN servers v ON v.id = s.server_id
WHERE v.workspace_id = ? AND s.id = ?`, workspaceID, sourceID).Scan(
		&s.ID, &s.ServerID, &s.Name, &s.Type, &s.Docker, &s.Database, &s.Error, &s.ToolVersion,
		&s.Present, &s.AbsentMS, &s.Created, &s.Updated)
	return s, storeError(err)
}

// ReadJob finds a job through its source's server.
func ReadJob(ctx context.Context, q db.Querier, workspaceID, jobID string) (Job, error) {
	var j Job
	err := q.QueryRowContext(ctx, `
SELECT j.id, j.source_id, j.schedule, j.retention, j.last_status, j.enabled, j.retention_pending,
       j.enabled_ms, j.retention_effective_ms, j.last_run_ms, j.last_success_ms, j.last_size_bytes, j.missed_since_ms,
       j.schedule_from_ms, j.missed_checked_ms, j.created, j.updated, j.timeout_s, j.label, j.shrink_alert
FROM backup_jobs j JOIN backup_sources s ON s.id = j.source_id JOIN servers v ON v.id = s.server_id
WHERE v.workspace_id = ? AND j.id = ?`, workspaceID, jobID).Scan(
		&j.ID, &j.SourceID, &j.Schedule, &j.Retention, &j.LastStatus, &j.Enabled, &j.RetentionPending,
		&j.EnabledMS, &j.RetentionEffectiveMS, &j.LastRunMS, &j.LastSuccessMS, &j.LastSizeBytes, &j.MissedSinceMS,
		&j.ScheduleFromMS, &j.MissedCheckedMS, &j.Created, &j.Updated, &j.TimeoutS, &j.Label, &j.ShrinkAlert)
	return j, storeError(err)
}

// ReadRun finds a run through its job's workspace.
func ReadRun(ctx context.Context, q db.Querier, workspaceID, runID string) (Run, error) {
	var r Run
	err := q.QueryRowContext(ctx, `
SELECT r.id, r.job_id, r.trigger, r.command_id, r.status, r.error, r.log_tail, r.request_id, r.snapshot_id,
       r.slot_ms, r.started_ms, r.finished_ms, r.duration_ms, r.dump_bytes, r.added_bytes, r.created_ms
FROM backup_runs r JOIN backup_jobs j ON j.id = r.job_id
JOIN backup_sources s ON s.id = j.source_id JOIN servers v ON v.id = s.server_id
WHERE v.workspace_id = ? AND r.id = ?`, workspaceID, runID).Scan(
		&r.ID, &r.JobID, &r.Trigger, &r.CommandID, &r.Status, &r.Error, &r.LogTail, &r.RequestID, &r.SnapshotID,
		&r.SlotMS, &r.StartedMS, &r.FinishedMS, &r.DurationMS, &r.DumpBytes, &r.AddedBytes, &r.CreatedMS)
	return r, storeError(err)
}

// ReadSnapshot finds a snapshot in a workspace repository.
func ReadSnapshot(ctx context.Context, q db.Querier, workspaceID, repoID, snapshotID string) (Snapshot, error) {
	var s Snapshot
	err := q.QueryRowContext(ctx, `
SELECT s.repo_id, s.snapshot_id, s.short_id, s.source_name, s.file_name, s.job_id,
       s.time_ms, s.received_ms, s.size_bytes, s.present, s.absent_ms
FROM backup_snapshots s JOIN backup_repos r ON r.id = s.repo_id
WHERE r.workspace_id = ? AND s.repo_id = ? AND s.snapshot_id = ?`, workspaceID, repoID, snapshotID).Scan(
		&s.RepoID, &s.SnapshotID, &s.ShortID, &s.SourceName, &s.FileName, &s.JobID,
		&s.TimeMS, &s.ReceivedMS, &s.SizeBytes, &s.Present, &s.AbsentMS)
	return s, storeError(err)
}

// ReadToken reads the stored read-token record within its repository's workspace.
func ReadToken(ctx context.Context, q db.Querier, workspaceID, tokenID string) (TokenRecord, error) {
	var t TokenRecord
	err := q.QueryRowContext(ctx, `
SELECT t.id, t.repo_id, t.user_id, t.token_hash, t.created_ms, t.expires_ms, t.last_used_ms, t.as_of_ms
FROM backup_read_tokens t JOIN backup_repos r ON r.id = t.repo_id
WHERE r.workspace_id = ? AND t.id = ?`, workspaceID, tokenID).Scan(
		&t.ID, &t.RepoID, &t.UserID, &t.TokenHash, &t.CreatedMS, &t.ExpiresMS, &t.LastUsedMS, &t.AsOfMS)
	return t, storeError(err)
}

func storeError(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return db.ErrNotFound
	}
	return err
}

// repoForAgent finds a server's active repository: the one its agent writes to.
func repoForAgent(ctx context.Context, q db.Querier, workspaceID, serverID string) (repoStorage, error) {
	var out repoStorage
	err := q.QueryRowContext(ctx, `
SELECT r.id,r.workspace_id,r.server_id,r.server_name,w.slug,r.workspace_purged_ms IS NOT NULL,
       r.initialized_ms,r.archived_ms IS NOT NULL,`+placeColumns+` FROM backup_repos r JOIN workspaces w ON w.id=r.workspace_id
WHERE r.workspace_id=? AND r.server_id=? AND r.archived_ms IS NULL`, workspaceID, serverID).Scan(
		append([]any{&out.id, &out.workspace, &out.server, &out.name, &out.slug, &out.purged, &out.initializedMS, &out.archived},
			out.place.fields()...)...)
	return out, storeError(err)
}

// createRepo creates a server's repository on the workspace's current target (S14-TGT-7): its own bucket when
// one is active, else the hub bucket when configured, else the disk (S14-HUB-3).
func createRepo(ctx context.Context, tx *db.Tx, c clock.Clock, workspaceID, serverID string, hubBucket bool) error {
	now := tx.Now().UnixMilli()
	id := db.NewID(c)
	_, err := tx.ExecContext(ctx, `
INSERT INTO backup_repos(id, workspace_id, server_id, server_name, target_id, storage, location, created_ms, updated)
SELECT ?, v.workspace_id, v.id, v.name, t.id,
       CASE WHEN t.id IS NOT NULL OR ? THEN 'bucket' ELSE 'disk' END,
       CASE WHEN t.id IS NOT NULL THEN ? WHEN ? THEN v.id ELSE 'restic/' || v.id END, ?, ?
FROM servers v LEFT JOIN backup_targets t ON t.workspace_id=v.workspace_id AND t.state='active' AND t.kind='bucket'
WHERE v.workspace_id=? AND v.id=?
ON CONFLICT DO NOTHING`, id, hubBucket, id, hubBucket, now, now, workspaceID, serverID)
	return err
}

func markRepoInitialized(ctx context.Context, tx *db.Tx, workspaceID, repoID string, receivedMS int64) error {
	_, err := tx.ExecContext(ctx, `
UPDATE backup_repos SET initialized_ms=?, updated=?
WHERE workspace_id=? AND id=? AND initialized_ms IS NULL AND archived_ms IS NULL`,
		receivedMS, tx.Now().UnixMilli(), workspaceID, repoID)
	return err
}
