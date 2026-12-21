-- +goose NO TRANSACTION
-- +goose Up
-- Stage 14: dumps in S3-compatible storage (S14-MIG-1). backup_repos is rebuilt because SQLite cannot drop its
-- one-repository-per-server UNIQUE constraint or alter its CHECKs. backup_snapshots and backup_read_tokens reference
-- it with ON DELETE CASCADE, so this migration runs outside Goose's transaction with foreign keys off and opens its
-- own, as 0016 does.
PRAGMA foreign_keys = OFF;
BEGIN IMMEDIATE;
CREATE TABLE backup_targets (
    id            TEXT PRIMARY KEY,
    workspace_id  TEXT NOT NULL REFERENCES workspaces (id),
    kind          TEXT NOT NULL CHECK (kind IN ('hub', 'bucket')),
    endpoint      TEXT NOT NULL DEFAULT '' CHECK (length(endpoint) <= 300),
    region        TEXT NOT NULL DEFAULT '' CHECK (length(region) <= 64),
    bucket        TEXT NOT NULL DEFAULT '' CHECK (length(bucket) <= 63),
    prefix        TEXT NOT NULL DEFAULT '' CHECK (length(CAST(prefix AS BLOB)) <= 257),
    path_style    INTEGER NOT NULL DEFAULT 1 CHECK (path_style IN (0, 1)),
    access_key_id TEXT NOT NULL DEFAULT '' CHECK (length(access_key_id) <= 128),
    secret_key    TEXT,
    versioning    TEXT NOT NULL DEFAULT '' CHECK (versioning IN ('', 'Enabled', 'Suspended', 'Unknown')),
    state         TEXT NOT NULL CHECK (state IN ('proposed', 'approved', 'active', 'retired', 'cancelled')),
    proposed_by   TEXT NOT NULL,
    proposed_ms   INTEGER NOT NULL,
    approved_by   TEXT,
    approved_ms   INTEGER,
    effective_ms  INTEGER,
    cancelled_by  TEXT,
    cancelled_ms  INTEGER,
    applied_ms    INTEGER,
    retired_ms    INTEGER,
    updated       INTEGER NOT NULL,
    CHECK (kind = 'bucket' OR (endpoint = '' AND bucket = '' AND access_key_id = '' AND secret_key IS NULL)),
    CHECK (kind = 'hub' OR (endpoint <> '' AND bucket <> '' AND access_key_id <> '')),
    CHECK (state NOT IN ('approved', 'active', 'retired') OR approved_ms IS NOT NULL),
    CHECK ((approved_ms IS NULL) = (effective_ms IS NULL))
) STRICT;
CREATE UNIQUE INDEX backup_targets_pending ON backup_targets (workspace_id) WHERE state IN ('proposed', 'approved');
CREATE UNIQUE INDEX backup_targets_active ON backup_targets (workspace_id) WHERE state = 'active';
CREATE TABLE backup_hub_bucket (
    id         INTEGER PRIMARY KEY CHECK (id = 1),
    endpoint   TEXT NOT NULL,
    bucket     TEXT NOT NULL,
    prefix     TEXT NOT NULL,
    created_ms INTEGER NOT NULL
) STRICT;
CREATE TABLE backup_repos_new (
    id                    TEXT PRIMARY KEY,
    workspace_id          TEXT NOT NULL REFERENCES workspaces (id),
    server_id             TEXT NOT NULL,
    server_name           TEXT NOT NULL CHECK (length(server_name) BETWEEN 1 AND 80),
    target_id             TEXT REFERENCES backup_targets (id),
    storage               TEXT NOT NULL DEFAULT 'disk' CHECK (storage IN ('disk', 'bucket')),
    location              TEXT NOT NULL CHECK (length(location) BETWEEN 1 AND 100),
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
    archived_reason       TEXT CHECK (archived_reason IS NULL OR archived_reason IN ('server_deleted', 'target_changed')),
    workspace_purged_ms   INTEGER,
    move_state            TEXT CHECK (move_state IS NULL OR move_state IN ('copying', 'verifying')),
    move_started_ms       INTEGER,
    moved_ms              INTEGER,
    lock_extended_ms      INTEGER,
    updated               INTEGER NOT NULL,
    CHECK ((archived_ms IS NULL) = (archived_reason IS NULL)),
    CHECK ((window_open_ms IS NULL) = (window_command_id IS NULL)),
    CHECK (window_close_ms IS NULL OR window_open_ms IS NOT NULL),
    CHECK (workspace_purged_ms IS NULL OR archived_ms IS NOT NULL),
    CHECK (target_id IS NULL OR storage = 'bucket'),
    CHECK (storage = 'bucket' OR location = 'restic/' || server_id),
    CHECK (move_state IS NULL OR (storage = 'disk' AND target_id IS NULL AND move_started_ms IS NOT NULL)),
    CHECK (moved_ms IS NULL OR (storage = 'bucket' AND move_started_ms IS NOT NULL))
) STRICT;
INSERT INTO backup_repos_new (id, workspace_id, server_id, server_name, location, restic_version, created_ms,
                              initialized_ms, password_confirmed_ms, used_bytes, trash_bytes, unknown_snapshots,
                              last_maintenance_ms, last_maintenance_ok, last_check_ms, last_check_ok, maint_slot_ms,
                              maint_command_id, maint_request_id, window_command_id, window_open_ms, window_close_ms,
                              window_start_bytes, window_deleted_bytes, window_allowed, window_held,
                              large_cleanup_allowed, last_unexpected_ms, archived_ms, archived_reason,
                              workspace_purged_ms, updated)
SELECT id, workspace_id, server_id, server_name, location, restic_version, created_ms,
       initialized_ms, password_confirmed_ms, used_bytes, trash_bytes, unknown_snapshots,
       last_maintenance_ms, last_maintenance_ok, last_check_ms, last_check_ok, maint_slot_ms,
       maint_command_id, maint_request_id, window_command_id, window_open_ms, window_close_ms,
       window_start_bytes, window_deleted_bytes, window_allowed, window_held,
       large_cleanup_allowed, last_unexpected_ms, archived_ms, archived_reason,
       workspace_purged_ms, updated
FROM backup_repos;
DROP TABLE backup_repos;
ALTER TABLE backup_repos_new RENAME TO backup_repos;
CREATE INDEX backup_repos_workspace ON backup_repos (workspace_id, server_name, id);
CREATE UNIQUE INDEX backup_repos_active ON backup_repos (server_id) WHERE archived_ms IS NULL;
CREATE UNIQUE INDEX backup_repos_target ON backup_repos (server_id, coalesce(target_id, ''));
ALTER TABLE backup_jobs ADD COLUMN shrink_alert INTEGER NOT NULL DEFAULT 1 CHECK (shrink_alert IN (0, 1));
-- The version row is written here too: a kill between this COMMIT and Goose's own row would otherwise leave a
-- database on which the migration cannot run again. Goose adds a second row, which it allows (S0-MIG-7).
INSERT INTO goose_db_version (version_id, is_applied) VALUES (20, 1);
COMMIT;
PRAGMA foreign_keys = ON;
