-- +goose Up
ALTER TABLE workspaces ADD COLUMN limit_backup_gb INTEGER NOT NULL DEFAULT 20
    CHECK (limit_backup_gb BETWEEN 0 AND 1000);

CREATE TABLE backup_repos (
    id                    TEXT PRIMARY KEY,
    workspace_id          TEXT NOT NULL REFERENCES workspaces (id),
    server_id             TEXT NOT NULL UNIQUE,
    server_name           TEXT NOT NULL CHECK (length(server_name) BETWEEN 1 AND 80),
    location              TEXT NOT NULL UNIQUE CHECK (location = 'restic/' || server_id),
    restic_version        TEXT NOT NULL DEFAULT '' CHECK (length(CAST(restic_version AS BLOB)) <= 200),
    created_ms            INTEGER NOT NULL,
    initialized_ms        INTEGER,
    password_confirmed_ms INTEGER,
    used_bytes            INTEGER NOT NULL DEFAULT 0 CHECK (used_bytes >= 0),
    trash_bytes           INTEGER NOT NULL DEFAULT 0 CHECK (trash_bytes >= 0),
    unknown_snapshots     INTEGER NOT NULL DEFAULT 0 CHECK (unknown_snapshots >= 0),
    last_maintenance_ms   INTEGER,
    last_maintenance_ok   INTEGER CHECK (last_maintenance_ok IS NULL OR last_maintenance_ok IN (0, 1)),
    last_check_ms         INTEGER,
    last_check_ok         INTEGER CHECK (last_check_ok IS NULL OR last_check_ok IN (0, 1)),
    maint_slot_ms         INTEGER,
    maint_command_id      TEXT,
    maint_request_id      TEXT CHECK (maint_request_id IS NULL OR length(maint_request_id) BETWEEN 1 AND 64),
    window_command_id     TEXT,
    window_open_ms        INTEGER,
    window_close_ms       INTEGER,
    window_start_bytes    INTEGER NOT NULL DEFAULT 0 CHECK (window_start_bytes >= 0),
    window_deleted_bytes  INTEGER NOT NULL DEFAULT 0 CHECK (window_deleted_bytes >= 0),
    window_allowed        INTEGER NOT NULL DEFAULT 0 CHECK (window_allowed IN (0, 1)),
    window_held           INTEGER NOT NULL DEFAULT 0 CHECK (window_held IN (0, 1)),
    large_cleanup_allowed INTEGER NOT NULL DEFAULT 0 CHECK (large_cleanup_allowed IN (0, 1)),
    last_unexpected_ms    INTEGER,
    archived_ms           INTEGER,
    archived_reason       TEXT CHECK (archived_reason IS NULL OR archived_reason IN ('server_deleted')),
    workspace_purged_ms   INTEGER,
    updated               INTEGER NOT NULL,
    CHECK ((archived_ms IS NULL) = (archived_reason IS NULL)),
    CHECK ((window_open_ms IS NULL) = (window_command_id IS NULL)),
    CHECK (window_close_ms IS NULL OR window_open_ms IS NOT NULL),
    CHECK (workspace_purged_ms IS NULL OR archived_ms IS NOT NULL)
) STRICT;
CREATE INDEX backup_repos_workspace ON backup_repos (workspace_id, server_name, id);

CREATE TABLE backup_sources (
    id           TEXT PRIMARY KEY,
    server_id    TEXT NOT NULL REFERENCES servers (id) ON DELETE CASCADE,
    name         TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 40 AND name NOT GLOB '*[^a-z0-9_-]*'),
    type         TEXT NOT NULL CHECK (type IN ('postgres', 'mysql', 'sqlite')),
    docker       TEXT NOT NULL DEFAULT '' CHECK (length(CAST(docker AS BLOB)) <= 128),
    database     TEXT NOT NULL DEFAULT '' CHECK (length(CAST(database AS BLOB)) <= 255),
    present      INTEGER NOT NULL DEFAULT 1 CHECK (present IN (0, 1)),
    absent_ms    INTEGER,
    error        TEXT NOT NULL DEFAULT '' CHECK (length(CAST(error AS BLOB)) <= 500),
    tool_version TEXT NOT NULL DEFAULT '' CHECK (length(CAST(tool_version AS BLOB)) <= 200),
    created      INTEGER NOT NULL,
    updated      INTEGER NOT NULL,
    CHECK ((present = 1) = (absent_ms IS NULL)),
    UNIQUE (server_id, name)
) STRICT;

CREATE TABLE backup_jobs (
    id                     TEXT PRIMARY KEY,
    source_id              TEXT NOT NULL UNIQUE REFERENCES backup_sources (id) ON DELETE CASCADE,
    enabled                INTEGER NOT NULL DEFAULT 0 CHECK (enabled IN (0, 1)),
    enabled_ms             INTEGER,
    schedule               TEXT NOT NULL DEFAULT '0 3 * * *' CHECK (length(schedule) BETWEEN 9 AND 100),
    schedule_from_ms       INTEGER NOT NULL,
    retention              TEXT NOT NULL DEFAULT '{"last":3,"daily":7,"weekly":4,"monthly":6}'
                               CHECK (json_valid(retention) AND json_type(retention) = 'object'),
    retention_pending      TEXT CHECK (retention_pending IS NULL
                               OR (json_valid(retention_pending) AND json_type(retention_pending) = 'object')),
    retention_effective_ms INTEGER,
    timeout_s              INTEGER NOT NULL DEFAULT 3600 CHECK (timeout_s BETWEEN 60 AND 21600),
    last_status            TEXT NOT NULL DEFAULT 'never'
                               CHECK (last_status IN ('never', 'success', 'failed', 'outcome_unknown')),
    last_run_ms            INTEGER,
    last_success_ms        INTEGER,
    last_size_bytes        INTEGER CHECK (last_size_bytes IS NULL OR last_size_bytes >= 0),
    missed_since_ms        INTEGER,
    missed_checked_ms      INTEGER NOT NULL DEFAULT 0,
    created                INTEGER NOT NULL,
    updated                INTEGER NOT NULL,
    CHECK ((retention_pending IS NULL) = (retention_effective_ms IS NULL)),
    CHECK (enabled = 0 OR enabled_ms IS NOT NULL)
) STRICT;

CREATE TABLE backup_runs (
    id          TEXT PRIMARY KEY,
    job_id      TEXT NOT NULL REFERENCES backup_jobs (id) ON DELETE CASCADE,
    trigger     TEXT NOT NULL CHECK (trigger IN ('schedule', 'manual')),
    slot_ms     INTEGER,
    command_id  TEXT NOT NULL UNIQUE,
    request_id  TEXT CHECK (request_id IS NULL OR length(request_id) BETWEEN 1 AND 64),
    status      TEXT NOT NULL DEFAULT 'queued'
                    CHECK (status IN ('queued', 'running', 'success', 'failed', 'outcome_unknown')),
    created_ms  INTEGER NOT NULL,
    started_ms  INTEGER,
    finished_ms INTEGER,
    duration_ms INTEGER CHECK (duration_ms IS NULL OR duration_ms >= 0),
    snapshot_id TEXT CHECK (snapshot_id IS NULL OR (length(snapshot_id) = 64 AND snapshot_id NOT GLOB '*[^0-9a-f]*')),
    dump_bytes  INTEGER CHECK (dump_bytes IS NULL OR dump_bytes >= 0),
    added_bytes INTEGER CHECK (added_bytes IS NULL OR added_bytes >= 0),
    error       TEXT NOT NULL DEFAULT '' CHECK (length(CAST(error AS BLOB)) <= 500),
    log_tail    TEXT NOT NULL DEFAULT '' CHECK (length(CAST(log_tail AS BLOB)) <= 4096),
    CHECK ((trigger = 'schedule') = (slot_ms IS NOT NULL)),
    CHECK ((status = 'success') = (snapshot_id IS NOT NULL))
) STRICT;
CREATE UNIQUE INDEX backup_runs_slot ON backup_runs (job_id, slot_ms) WHERE trigger = 'schedule';
CREATE UNIQUE INDEX backup_runs_request ON backup_runs (job_id, request_id) WHERE request_id IS NOT NULL;
CREATE INDEX backup_runs_job ON backup_runs (job_id, created_ms DESC, id DESC);
CREATE INDEX backup_runs_created ON backup_runs (created_ms);

CREATE TABLE backup_snapshots (
    repo_id     TEXT NOT NULL REFERENCES backup_repos (id) ON DELETE CASCADE,
    snapshot_id TEXT NOT NULL CHECK (length(snapshot_id) = 64 AND snapshot_id NOT GLOB '*[^0-9a-f]*'),
    short_id    TEXT NOT NULL CHECK (length(short_id) = 8 AND short_id NOT GLOB '*[^0-9a-f]*'),
    source_name TEXT NOT NULL CHECK (length(source_name) BETWEEN 1 AND 40),
    job_id      TEXT REFERENCES backup_jobs (id) ON DELETE SET NULL,
    file_name   TEXT NOT NULL CHECK (length(file_name) BETWEEN 5 AND 47),
    time_ms     INTEGER NOT NULL,
    received_ms INTEGER NOT NULL,
    size_bytes  INTEGER NOT NULL CHECK (size_bytes >= 0),
    present     INTEGER NOT NULL DEFAULT 1 CHECK (present IN (0, 1)),
    absent_ms   INTEGER,
    CHECK ((present = 1) = (absent_ms IS NULL)),
    PRIMARY KEY (repo_id, snapshot_id)
) STRICT, WITHOUT ROWID;
CREATE INDEX backup_snapshots_job ON backup_snapshots (job_id, time_ms DESC);
CREATE INDEX backup_snapshots_time ON backup_snapshots (repo_id, time_ms DESC);

CREATE TABLE backup_read_tokens (
    id           TEXT PRIMARY KEY,
    repo_id      TEXT NOT NULL REFERENCES backup_repos (id) ON DELETE CASCADE,
    user_id      TEXT REFERENCES users (id),
    token_hash   BLOB NOT NULL UNIQUE CHECK (length(token_hash) = 32),
    created_ms   INTEGER NOT NULL,
    expires_ms   INTEGER NOT NULL,
    last_used_ms INTEGER,
    as_of_ms     INTEGER,
    CHECK (expires_ms > created_ms),
    CHECK (as_of_ms IS NULL OR as_of_ms <= created_ms)
) STRICT;
CREATE INDEX backup_read_tokens_expires ON backup_read_tokens (expires_ms);
