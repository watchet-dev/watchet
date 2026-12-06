-- +goose Up
ALTER TABLE workspaces ADD COLUMN limit_error_projects INTEGER NOT NULL DEFAULT 5
    CHECK (limit_error_projects BETWEEN 0 AND 1000);

CREATE TABLE error_projects (
    id                    TEXT PRIMARY KEY,
    workspace_id          TEXT NOT NULL REFERENCES workspaces (id),
    int_id                INTEGER NOT NULL UNIQUE CHECK (int_id BETWEEN 1 AND 2147483647),
    name                  TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
    platform              TEXT NOT NULL DEFAULT 'other'
                              CHECK (platform IN ('laravel', 'php', 'javascript', 'node', 'python', 'go', 'other')),
    public_key            TEXT NOT NULL UNIQUE
                              CHECK (length(public_key) = 32 AND public_key NOT GLOB '*[^0-9a-f]*'),
    user_hash_key         TEXT NOT NULL,
    allowed_origins       TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(allowed_origins)
                              AND json_type(allowed_origins) = 'array' AND json_array_length(allowed_origins) <= 20
                              AND length(allowed_origins) <= 6000),
    rate_limit_per_min    INTEGER NOT NULL DEFAULT 60 CHECK (rate_limit_per_min BETWEEN 1 AND 600),
    retention_d           INTEGER NOT NULL DEFAULT 30 CHECK (retention_d BETWEEN 1 AND 90),
    storage_budget_mb     INTEGER NOT NULL DEFAULT 200 CHECK (storage_budget_mb BETWEEN 10 AND 1024),
    max_issues            INTEGER NOT NULL DEFAULT 1000 CHECK (max_issues BETWEEN 10 AND 10000),
    paused                INTEGER NOT NULL DEFAULT 0 CHECK (paused IN (0, 1)),
    muted_until_ms        INTEGER,
    scrub_enabled         INTEGER NOT NULL DEFAULT 1 CHECK (scrub_enabled IN (0, 1)),
    ip_mode               TEXT NOT NULL DEFAULT 'truncate' CHECK (ip_mode IN ('truncate', 'full', 'none')),
    keep_email            INTEGER NOT NULL DEFAULT 0 CHECK (keep_email IN (0, 1)),
    keep_extra            INTEGER NOT NULL DEFAULT 0 CHECK (keep_extra IN (0, 1)),
    alert_include_message INTEGER NOT NULL DEFAULT 0 CHECK (alert_include_message IN (0, 1)),
    min_alert_level       TEXT NOT NULL DEFAULT 'error'
                              CHECK (min_alert_level IN ('fatal', 'error', 'warning', 'info', 'debug')),
    alert_envs            TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(alert_envs) AND json_type(alert_envs) = 'array'
                              AND json_array_length(alert_envs) <= 10 AND length(alert_envs) <= 1000),
    stored_bytes          INTEGER NOT NULL DEFAULT 0 CHECK (stored_bytes >= 0),
    dropped_rate          INTEGER NOT NULL DEFAULT 0 CHECK (dropped_rate >= 0),
    dropped_size          INTEGER NOT NULL DEFAULT 0 CHECK (dropped_size >= 0),
    dropped_invalid       INTEGER NOT NULL DEFAULT 0 CHECK (dropped_invalid >= 0),
    dropped_flood         INTEGER NOT NULL DEFAULT 0 CHECK (dropped_flood >= 0),
    dropped_budget        INTEGER NOT NULL DEFAULT 0 CHECK (dropped_budget >= 0),
    digest_window_ms      INTEGER NOT NULL DEFAULT 0,
    digest_count          INTEGER NOT NULL DEFAULT 0 CHECK (digest_count >= 0),
    deleted_ms            INTEGER,
    created               INTEGER NOT NULL,
    updated               INTEGER NOT NULL
) STRICT;
CREATE INDEX error_projects_workspace ON error_projects (workspace_id, name, id);

CREATE TABLE error_issues (
    id                  TEXT PRIMARY KEY,
    project_id          TEXT NOT NULL REFERENCES error_projects (id),
    fingerprint         TEXT NOT NULL CHECK (length(fingerprint) = 64 AND fingerprint NOT GLOB '*[^0-9a-f]*'),
    grouping_version    INTEGER NOT NULL DEFAULT 1 CHECK (grouping_version >= 1),
    title               TEXT NOT NULL CHECK (length(CAST(title AS BLOB)) BETWEEN 1 AND 200),
    culprit             TEXT NOT NULL DEFAULT '' CHECK (length(CAST(culprit AS BLOB)) <= 200),
    level               TEXT NOT NULL CHECK (level IN ('fatal', 'error', 'warning', 'info', 'debug')),
    platform            TEXT NOT NULL CHECK (platform IN ('php', 'javascript', 'node', 'python', 'go', 'other')),
    status              TEXT NOT NULL DEFAULT 'unresolved' CHECK (status IN ('unresolved', 'resolved', 'ignored')),
    first_seen_ms       INTEGER NOT NULL,
    last_seen_ms        INTEGER NOT NULL,
    event_count         INTEGER NOT NULL DEFAULT 0 CHECK (event_count >= 0),
    user_count          INTEGER NOT NULL DEFAULT 0 CHECK (user_count BETWEEN 0 AND 1000),
    environments        TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(environments)
                            AND json_type(environments) = 'array' AND json_array_length(environments) <= 10),
    first_release       TEXT NOT NULL DEFAULT '' CHECK (length(CAST(first_release AS BLOB)) <= 200),
    last_release        TEXT NOT NULL DEFAULT '' CHECK (length(CAST(last_release AS BLOB)) <= 200),
    last_env            TEXT NOT NULL DEFAULT '' CHECK (length(CAST(last_env AS BLOB)) <= 200),
    resolved_ms         INTEGER,
    resolved_in_release TEXT CHECK (resolved_in_release IS NULL OR length(CAST(resolved_in_release AS BLOB))
                            BETWEEN 1 AND 200),
    ignored_until_ms    INTEGER,
    ignore_until_count  INTEGER CHECK (ignore_until_count IS NULL OR ignore_until_count >= 1),
    last_received_ms    INTEGER NOT NULL,
    regressed_ms        INTEGER,
    regression_count    INTEGER NOT NULL DEFAULT 0 CHECK (regression_count >= 0),
    created             INTEGER NOT NULL,
    updated             INTEGER NOT NULL,
    CHECK ((status = 'resolved') = (resolved_ms IS NOT NULL)),
    CHECK (status = 'resolved' OR resolved_in_release IS NULL),
    CHECK (status = 'ignored' OR (ignored_until_ms IS NULL AND ignore_until_count IS NULL)),
    CHECK (first_seen_ms <= last_seen_ms)
) STRICT;
CREATE UNIQUE INDEX error_issues_fingerprint ON error_issues (project_id, fingerprint);
CREATE INDEX error_issues_list ON error_issues (project_id, status, last_seen_ms DESC, id);
CREATE INDEX error_issues_received ON error_issues (project_id, last_received_ms);

CREATE TABLE error_events (
    project_id  TEXT NOT NULL,
    id          TEXT NOT NULL CHECK (length(id) = 32 AND id NOT GLOB '*[^0-9a-f]*'),
    issue_id    TEXT NOT NULL REFERENCES error_issues (id) ON DELETE CASCADE,
    ts_ms       INTEGER NOT NULL,
    received_ms INTEGER NOT NULL,
    level       TEXT NOT NULL CHECK (level IN ('fatal', 'error', 'warning', 'info', 'debug')),
    release     TEXT NOT NULL DEFAULT '' CHECK (length(CAST(release AS BLOB)) <= 200),
    environment TEXT NOT NULL DEFAULT '' CHECK (length(CAST(environment AS BLOB)) <= 200),
    message     TEXT NOT NULL DEFAULT '' CHECK (length(CAST(message AS BLOB)) <= 200),
    size        INTEGER NOT NULL CHECK (size BETWEEN 1 AND 66560),
    data        BLOB NOT NULL CHECK (length(data) = size),
    PRIMARY KEY (project_id, id)
) STRICT;
CREATE INDEX error_events_issue ON error_events (issue_id, ts_ms DESC, id DESC);
CREATE INDEX error_events_received ON error_events (project_id, received_ms);

CREATE TABLE error_event_ids (
    project_id  TEXT NOT NULL,
    event_id    TEXT NOT NULL,
    received_ms INTEGER NOT NULL,
    PRIMARY KEY (project_id, event_id)
) STRICT, WITHOUT ROWID;
CREATE INDEX error_event_ids_received ON error_event_ids (received_ms);

CREATE TABLE error_counts_1h (
    issue_id TEXT NOT NULL REFERENCES error_issues (id) ON DELETE CASCADE,
    ts       INTEGER NOT NULL CHECK (ts % 3600 = 0),
    n        INTEGER NOT NULL CHECK (n >= 1),
    PRIMARY KEY (issue_id, ts)
) STRICT, WITHOUT ROWID;

CREATE TABLE error_user_hashes (
    issue_id TEXT NOT NULL REFERENCES error_issues (id) ON DELETE CASCADE,
    h        BLOB NOT NULL CHECK (length(h) = 16),
    PRIMARY KEY (issue_id, h)
) STRICT, WITHOUT ROWID;
