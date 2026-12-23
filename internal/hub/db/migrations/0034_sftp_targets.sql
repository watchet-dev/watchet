-- +goose NO TRANSACTION
-- +goose Up
-- Stage 19: a workspace's own storage can be an SFTP server (S19-MIG-1). SQLite cannot alter a CHECK, so
-- backup_targets is rebuilt; backup_repos references it. As in 0016, the pragma that turns foreign keys off is
-- ignored inside a transaction, so this migration runs outside Goose's and opens its own.
PRAGMA foreign_keys = OFF;
BEGIN IMMEDIATE;
CREATE TABLE backup_targets_new (
    id             TEXT PRIMARY KEY,
    workspace_id   TEXT NOT NULL REFERENCES workspaces (id),
    kind           TEXT NOT NULL CHECK (kind IN ('hub', 'bucket', 'sftp')),
    name           TEXT NOT NULL DEFAULT '' CHECK (length(name) <= 60),
    endpoint       TEXT NOT NULL DEFAULT '' CHECK (length(endpoint) <= 300),
    region         TEXT NOT NULL DEFAULT '' CHECK (length(region) <= 64),
    bucket         TEXT NOT NULL DEFAULT '' CHECK (length(bucket) <= 63),
    prefix         TEXT NOT NULL DEFAULT '' CHECK (length(CAST(prefix AS BLOB)) <= 257),
    path_style     INTEGER NOT NULL DEFAULT 1 CHECK (path_style IN (0, 1)),
    access_key_id  TEXT NOT NULL DEFAULT '' CHECK (length(access_key_id) <= 128),
    -- The sealed secret: the bucket's secret key, or the SFTP password or private key.
    secret_key     TEXT,
    versioning     TEXT NOT NULL DEFAULT '' CHECK (versioning IN ('', 'Enabled', 'Suspended', 'Unknown')),
    host           TEXT NOT NULL DEFAULT '' CHECK (length(host) <= 253),
    port           INTEGER NOT NULL DEFAULT 0 CHECK (port BETWEEN 0 AND 65535),
    username       TEXT NOT NULL DEFAULT '' CHECK (length(username) <= 64),
    path           TEXT NOT NULL DEFAULT '' CHECK (length(CAST(path AS BLOB)) <= 256),
    auth           TEXT NOT NULL DEFAULT '' CHECK (auth IN ('', 'key', 'password')),
    host_key       TEXT NOT NULL DEFAULT '' CHECK (length(host_key) <= 4096),
    public_key     TEXT NOT NULL DEFAULT '' CHECK (length(public_key) <= 200),
    free_bytes     INTEGER CHECK (free_bytes >= 0),
    total_bytes    INTEGER CHECK (total_bytes > 0),
    space_ms       INTEGER,
    state          TEXT NOT NULL CHECK (state IN ('proposed', 'approved', 'active', 'retired', 'cancelled')),
    proposed_by    TEXT NOT NULL,
    proposed_ms    INTEGER NOT NULL,
    approved_by    TEXT,
    approved_ms    INTEGER,
    effective_ms   INTEGER,
    cancelled_by   TEXT,
    cancelled_ms   INTEGER,
    applied_ms     INTEGER,
    retired_ms     INTEGER,
    apply_error    TEXT NOT NULL DEFAULT '' CHECK (length(apply_error) <= 32),
    apply_error_ms INTEGER,
    updated        INTEGER NOT NULL,
    CHECK (kind <> 'hub' OR secret_key IS NULL),
    CHECK (CASE kind WHEN 'bucket' THEN endpoint <> '' AND bucket <> '' AND access_key_id <> ''
        ELSE endpoint = '' AND bucket = '' AND access_key_id = '' END),
    CHECK (CASE kind WHEN 'sftp' THEN host <> '' AND port > 0 AND username <> '' AND auth <> '' AND host_key <> ''
        ELSE host = '' AND port = 0 AND username = '' AND path = '' AND auth = '' AND host_key = '' AND public_key = ''
            AND free_bytes IS NULL END),
    CHECK ((free_bytes IS NULL) = (total_bytes IS NULL)),
    CHECK (state NOT IN ('approved', 'active', 'retired') OR approved_ms IS NOT NULL),
    CHECK ((approved_ms IS NULL) = (effective_ms IS NULL))
) STRICT;
INSERT INTO backup_targets_new (id, workspace_id, kind, name, endpoint, region, bucket, prefix, path_style,
                                access_key_id, secret_key, versioning, state, proposed_by, proposed_ms, approved_by,
                                approved_ms, effective_ms, cancelled_by, cancelled_ms, applied_ms, retired_ms,
                                apply_error, apply_error_ms, updated)
SELECT id, workspace_id, kind, name, endpoint, region, bucket, prefix, path_style, access_key_id, secret_key,
       versioning, state, proposed_by, proposed_ms, approved_by, approved_ms, effective_ms, cancelled_by,
       cancelled_ms, applied_ms, retired_ms, apply_error, apply_error_ms, updated
FROM backup_targets;
DROP TABLE backup_targets;
ALTER TABLE backup_targets_new RENAME TO backup_targets;
CREATE UNIQUE INDEX backup_targets_pending ON backup_targets (workspace_id) WHERE state IN ('proposed', 'approved');
CREATE UNIQUE INDEX backup_targets_active ON backup_targets (workspace_id) WHERE state = 'active';
-- The key pair a workspace installs on its server before the change that uses it applies (S19-TGT-3).
CREATE TABLE backup_ssh_keys (
    id          TEXT PRIMARY KEY REFERENCES workspaces (id),
    public_key  TEXT NOT NULL CHECK (length(public_key) BETWEEN 1 AND 200),
    private_key TEXT NOT NULL,
    created_ms  INTEGER NOT NULL
) STRICT;
-- As in 0020: the version row is written here too, so a kill after this COMMIT leaves a database that opens (S0-MIG-7).
INSERT INTO goose_db_version (version_id, is_applied) VALUES (34, 1);
COMMIT;
PRAGMA foreign_keys = ON;
