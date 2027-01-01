CREATE INDEX agent_commands_active ON agent_commands (state) WHERE finished_ms IS NULL;
CREATE INDEX agent_commands_finished ON agent_commands (finished_ms) WHERE finished_ms IS NOT NULL;
CREATE INDEX agent_commands_recent ON agent_commands (server_id, created DESC, id DESC);
CREATE INDEX agent_commands_server ON agent_commands (server_id, state);
CREATE INDEX alert_rule_channels_channel ON alert_rule_channels (channel_id);
CREATE UNIQUE INDEX alert_rules_key ON alert_rules (ifnull(workspace_id, ''), kind, target_type, target_id);
CREATE INDEX api_tokens_member ON api_tokens (workspace_id, user_id);
CREATE INDEX api_tokens_user ON api_tokens (user_id);
CREATE INDEX audit_log_ts ON audit_log (ts_ms);
CREATE INDEX audit_log_workspace ON audit_log (workspace_id, id);
CREATE INDEX backup_read_tokens_expires ON backup_read_tokens (expires_ms);
CREATE UNIQUE INDEX backup_repos_active ON backup_repos (server_id) WHERE archived_ms IS NULL;
CREATE UNIQUE INDEX backup_repos_target ON backup_repos (server_id, coalesce(target_id, ''));
CREATE INDEX backup_repos_workspace ON backup_repos (workspace_id, server_name, id);
CREATE INDEX backup_runs_created ON backup_runs (created_ms);
CREATE INDEX backup_runs_job ON backup_runs (job_id, created_ms DESC, id DESC);
CREATE UNIQUE INDEX backup_runs_request ON backup_runs (job_id, request_id) WHERE request_id IS NOT NULL;
CREATE UNIQUE INDEX backup_runs_slot ON backup_runs (job_id, slot_ms) WHERE trigger = 'schedule';
CREATE INDEX backup_snapshots_job ON backup_snapshots (job_id, time_ms DESC);
CREATE INDEX backup_snapshots_time ON backup_snapshots (repo_id, time_ms DESC);
CREATE UNIQUE INDEX backup_targets_active ON backup_targets (workspace_id) WHERE state = 'active';
CREATE UNIQUE INDEX backup_targets_pending ON backup_targets (workspace_id) WHERE state IN ('proposed', 'approved');
CREATE INDEX domain_lookups_next ON domain_lookups (next_ms);
CREATE INDEX email_sends_time ON email_sends (sent_ms);
CREATE INDEX email_sends_workspace ON email_sends (workspace_id, sent_ms);
CREATE INDEX error_event_ids_received ON error_event_ids (received_ms);
CREATE INDEX error_events_issue ON error_events (issue_id, ts_ms DESC, id DESC);
CREATE INDEX error_events_received ON error_events (project_id, received_ms);
CREATE UNIQUE INDEX error_issues_fingerprint ON error_issues (project_id, fingerprint);
CREATE INDEX error_issues_list ON error_issues (project_id, status, last_seen_ms DESC, id);
CREATE INDEX error_issues_received ON error_issues (project_id, last_received_ms);
CREATE UNIQUE INDEX error_projects_rid ON error_projects (workspace_id, rid) WHERE rid IS NOT NULL AND deleted_ms IS NULL;
CREATE INDEX error_projects_workspace ON error_projects (workspace_id, name, id);
CREATE INDEX heartbeat_pings_rid ON heartbeat_pings (heartbeat_id, rid, kind) WHERE rid <> '';
CREATE INDEX heartbeat_pings_time ON heartbeat_pings (heartbeat_id, ts_ms, id);
CREATE INDEX heartbeats_deadline ON heartbeats (deadline_ms) WHERE deadline_ms IS NOT NULL;
CREATE INDEX heartbeats_group ON heartbeats (group_id);
CREATE UNIQUE INDEX heartbeats_rid ON heartbeats (workspace_id, rid) WHERE rid IS NOT NULL;
CREATE INDEX heartbeats_workspace ON heartbeats (workspace_id, name, id);
CREATE INDEX incident_messages_incident ON incident_messages (incident_id, created, id);
CREATE INDEX incidents_held ON incidents (id) WHERE held <> '';
CREATE UNIQUE INDEX incidents_open ON incidents (dedupe_key) WHERE state = 'open';
CREATE INDEX incidents_resolved ON incidents (resolved_ms) WHERE state = 'resolved';
CREATE INDEX incidents_source ON incidents (source_type, source_id, started_ms DESC);
CREATE INDEX incidents_workspace ON incidents (workspace_id, state, started_ms DESC);
CREATE UNIQUE INDEX invites_one_open ON invites (ifnull(workspace_id, ''), email)
WHERE accepted_ms IS NULL AND revoked_ms IS NULL;
CREATE INDEX invites_workspace ON invites (workspace_id, created_ms);
CREATE INDEX maintenance_runs_workspace ON maintenance_runs (workspace_id, end_ms, id);
CREATE INDEX maintenance_windows_next ON maintenance_windows (next_start_ms) WHERE next_start_ms IS NOT NULL;
CREATE UNIQUE INDEX notification_channels_rid ON notification_channels (coalesce(workspace_id, ''), rid) WHERE rid IS NOT NULL;
CREATE INDEX notification_channels_workspace ON notification_channels (workspace_id, created);
CREATE INDEX notifications_log_channel ON notifications_log (channel_id, created);
CREATE INDEX notifications_log_due ON notifications_log (next_attempt_ms) WHERE state = 'pending';
CREATE INDEX notifications_log_incident ON notifications_log (incident_id, channel_id, created, id);
CREATE INDEX notifications_log_report ON notifications_log (report_id) WHERE report_id IS NOT NULL;
CREATE INDEX notifications_log_workspace ON notifications_log (workspace_id, created DESC, id DESC);
CREATE INDEX report_schedule_channels_channel ON report_schedule_channels (channel_id);
CREATE INDEX report_schedule_sites_site ON report_schedule_sites (site_id);
CREATE INDEX report_schedules_group ON report_schedules (group_id) WHERE group_id IS NOT NULL;
CREATE INDEX report_schedules_next ON report_schedules (next_ms);
CREATE INDEX report_schedules_workspace ON report_schedules (workspace_id, created, id);
CREATE INDEX report_sendings_created ON report_sendings (created);
CREATE UNIQUE INDEX report_sendings_period ON report_sendings (schedule_id, first_day, last_day) WHERE manual = 0;
CREATE INDEX report_sendings_workspace ON report_sendings (workspace_id, created, id);
CREATE INDEX servers_group ON servers (group_id);
CREATE UNIQUE INDEX servers_rid ON servers (workspace_id, rid) WHERE rid IS NOT NULL;
CREATE INDEX servers_workspace ON servers (workspace_id, name, id);
CREATE INDEX sessions_expires ON sessions (expires_ms);
CREATE INDEX sessions_user_active ON sessions (user_id) WHERE revoked_ms IS NULL;
CREATE INDEX sites_group ON sites (group_id);
CREATE UNIQUE INDEX sites_rid ON sites (workspace_id, rid) WHERE rid IS NOT NULL;
CREATE INDEX sites_workspace ON sites (workspace_id, name, id);
CREATE UNIQUE INDEX ssl_target_sites_site ON ssl_target_sites (site_id);
CREATE INDEX ssl_targets_group ON ssl_targets (group_id);
CREATE UNIQUE INDEX ssl_targets_key ON ssl_targets (workspace_id, host, port);
CREATE INDEX status_pages_workspace ON status_pages (workspace_id, created, id);
CREATE INDEX telegram_links_expiry ON telegram_links (expires_ms);
CREATE INDEX telegram_presses_created ON telegram_presses (created);
CREATE UNIQUE INDEX workspace_members_one_owner ON workspace_members (workspace_id) WHERE role = 'owner';
CREATE INDEX workspace_members_user ON workspace_members (user_id);
CREATE TABLE agent_commands (
    id               TEXT PRIMARY KEY CHECK (length(id) = 26),
    server_id        TEXT NOT NULL REFERENCES servers (id) ON DELETE CASCADE,
    name             TEXT NOT NULL CHECK (length(name) BETWEEN 3 AND 65),
    args             TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(args) AND length(args) <= 65536),
    state            TEXT NOT NULL CHECK (state IN ('pending', 'sent', 'acked', 'done', 'failed',
                         'outcome_unknown')),
    timeout_s        INTEGER NOT NULL CHECK (timeout_s BETWEEN 1 AND 86400),
    redeliver        INTEGER NOT NULL DEFAULT 0 CHECK (redeliver IN (0, 1)),
    until_ms         INTEGER,
    result           TEXT CHECK (result IS NULL OR (json_valid(result) AND length(result) <= 65536)),
    error            TEXT NOT NULL DEFAULT '' CHECK (length(error) <= 500),
    created          INTEGER NOT NULL,
    sent_ms          INTEGER,
    acked_ms         INTEGER,
    last_progress_ms INTEGER,
    finished_ms      INTEGER,
    CHECK (until_ms IS NULL OR redeliver = 1),
    CHECK ((state IN ('done', 'failed', 'outcome_unknown')) = (finished_ms IS NOT NULL))
) STRICT;
CREATE TABLE alert_rule_channels (
    rule_id    TEXT NOT NULL REFERENCES alert_rules (id) ON DELETE CASCADE,
    channel_id TEXT NOT NULL REFERENCES notification_channels (id) ON DELETE CASCADE,
    PRIMARY KEY (rule_id, channel_id)
) STRICT, WITHOUT ROWID;
CREATE TABLE alert_rules (
    id           TEXT PRIMARY KEY,
    workspace_id TEXT REFERENCES workspaces (id),
    name         TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
    kind         TEXT NOT NULL CHECK (length(kind) BETWEEN 2 AND 64 AND kind NOT GLOB '*[^a-z0-9_]*'),
    target_type  TEXT NOT NULL CHECK (length(target_type) BETWEEN 2 AND 64
                     AND target_type NOT GLOB '*[^a-z0-9_]*'),
    target_id    TEXT NOT NULL DEFAULT '' CHECK (length(target_id) <= 64),
    threshold    REAL NOT NULL DEFAULT 0,
    duration_s   INTEGER NOT NULL DEFAULT 0 CHECK (duration_s BETWEEN 0 AND 86400),
    repeat_s     INTEGER NOT NULL DEFAULT 0 CHECK (repeat_s = 0 OR repeat_s BETWEEN 300 AND 604800),
    enabled      INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
    created      INTEGER NOT NULL,
    updated      INTEGER NOT NULL
) STRICT;
CREATE TABLE api_tokens (
    id           TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL,
    user_id      TEXT NOT NULL,
    name         TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
    token_hash   BLOB NOT NULL UNIQUE CHECK (length(token_hash) = 32),
    permissions  TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(permissions) AND json_type(permissions) = 'array'),
    can_delete   INTEGER NOT NULL DEFAULT 0 CHECK (can_delete IN (0, 1)),
    created_ms   INTEGER NOT NULL,
    expires_ms   INTEGER,
    last_used_ms INTEGER,
    FOREIGN KEY (workspace_id, user_id) REFERENCES workspace_members (workspace_id, user_id) ON DELETE CASCADE
) STRICT;
CREATE TABLE audit_log (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    ts_ms        INTEGER NOT NULL,
    actor        TEXT NOT NULL CHECK (length(actor) BETWEEN 1 AND 64),
    ip           TEXT NOT NULL DEFAULT '' CHECK (length(ip) <= 45),
    workspace_id TEXT REFERENCES workspaces (id),
    action       TEXT NOT NULL CHECK (length(action) BETWEEN 3 AND 64),
    target_type  TEXT NOT NULL DEFAULT '',
    target_id    TEXT NOT NULL DEFAULT '',
    meta         TEXT NOT NULL DEFAULT '{}' CHECK (length(meta) <= 4096)
, token_name TEXT NOT NULL DEFAULT '') STRICT;
CREATE TABLE backup_hub_bucket (
    id         INTEGER PRIMARY KEY CHECK (id = 1),
    endpoint   TEXT NOT NULL,
    bucket     TEXT NOT NULL,
    prefix     TEXT NOT NULL,
    created_ms INTEGER NOT NULL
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
    updated                INTEGER NOT NULL, label TEXT
    CHECK (label IS NULL OR (length(label) BETWEEN 1 AND 80 AND label = trim(label))), shrink_alert INTEGER NOT NULL DEFAULT 1 CHECK (shrink_alert IN (0, 1)),
    CHECK ((retention_pending IS NULL) = (retention_effective_ms IS NULL)),
    CHECK (enabled = 0 OR enabled_ms IS NOT NULL)
) STRICT;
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
CREATE TABLE "backup_repos" (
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
    updated               INTEGER NOT NULL, unreadable_since_ms INTEGER, setup_again INTEGER NOT NULL DEFAULT 0 CHECK (setup_again IN (0, 1)), purge_started_ms INTEGER,
    CHECK ((archived_ms IS NULL) = (archived_reason IS NULL)),
    CHECK ((window_open_ms IS NULL) = (window_command_id IS NULL)),
    CHECK (window_close_ms IS NULL OR window_open_ms IS NOT NULL),
    CHECK (workspace_purged_ms IS NULL OR archived_ms IS NOT NULL),
    CHECK (target_id IS NULL OR storage = 'bucket'),
    CHECK (storage = 'bucket' OR location = 'restic/' || server_id),
    CHECK (move_state IS NULL OR (storage = 'disk' AND target_id IS NULL AND move_started_ms IS NOT NULL)),
    CHECK (moved_ms IS NULL OR (storage = 'bucket' AND move_started_ms IS NOT NULL))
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
CREATE TABLE backup_ssh_keys (
    id          TEXT PRIMARY KEY REFERENCES workspaces (id),
    public_key  TEXT NOT NULL CHECK (length(public_key) BETWEEN 1 AND 200),
    private_key TEXT NOT NULL,
    created_ms  INTEGER NOT NULL
) STRICT;
CREATE TABLE "backup_targets" (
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
CREATE TABLE backup_windows (
    repo_id     TEXT NOT NULL REFERENCES backup_repos (id) ON DELETE CASCADE,
    command_id  TEXT NOT NULL,
    open_ms     INTEGER NOT NULL,
    start_bytes INTEGER NOT NULL CHECK (start_bytes >= 0),
    PRIMARY KEY (repo_id, command_id)
) STRICT, WITHOUT ROWID;
CREATE TABLE container_metrics_1h (
    server_id TEXT NOT NULL,
    container TEXT NOT NULL CHECK (length(CAST(container AS BLOB)) BETWEEN 1 AND 128),
    ts        INTEGER NOT NULL CHECK (ts % 3600 = 0),
    cpu_sum   REAL NOT NULL CHECK (cpu_sum >= 0),
    cpu_max   REAL NOT NULL CHECK (cpu_max BETWEEN 0 AND 100),
    cpu_n     INTEGER NOT NULL CHECK (cpu_n >= 0),
    mem_sum   INTEGER NOT NULL CHECK (mem_sum >= 0),
    mem_max   INTEGER NOT NULL CHECK (mem_max >= 0),
    mem_n     INTEGER NOT NULL CHECK (mem_n >= 0),
    PRIMARY KEY (server_id, ts, container),
    CHECK (cpu_n + mem_n >= 1)
) STRICT, WITHOUT ROWID;
CREATE TABLE container_metrics_1m (
    server_id TEXT NOT NULL,
    container TEXT NOT NULL CHECK (length(CAST(container AS BLOB)) BETWEEN 1 AND 128),
    ts        INTEGER NOT NULL CHECK (ts % 60 = 0),
    cpu_sum   REAL NOT NULL CHECK (cpu_sum >= 0),
    cpu_max   REAL NOT NULL CHECK (cpu_max BETWEEN 0 AND 100),
    cpu_n     INTEGER NOT NULL CHECK (cpu_n >= 0),
    mem_sum   INTEGER NOT NULL CHECK (mem_sum >= 0),
    mem_max   INTEGER NOT NULL CHECK (mem_max >= 0),
    mem_n     INTEGER NOT NULL CHECK (mem_n >= 0),
    PRIMARY KEY (server_id, ts, container),
    CHECK (cpu_n + mem_n >= 1)
) STRICT, WITHOUT ROWID;
CREATE TABLE counters (
    name  TEXT PRIMARY KEY CHECK (length(name) BETWEEN 1 AND 64),
    value INTEGER NOT NULL CHECK (value >= 1)
) STRICT;
CREATE TABLE disk_metrics_1h (
    server_id  TEXT NOT NULL,
    mount          TEXT NOT NULL CHECK (length(CAST(mount AS BLOB)) BETWEEN 1 AND 128),
    ts             INTEGER NOT NULL CHECK (ts % 3600 = 0),
    used_sum       INTEGER NOT NULL CHECK (used_sum >= 0),
    avail_sum      INTEGER NOT NULL CHECK (avail_sum >= 0),
    total_max      INTEGER NOT NULL CHECK (total_max >= 0),
    pct_max        REAL NOT NULL CHECK (pct_max BETWEEN 0 AND 100),
    inodes_pct_max REAL CHECK (inodes_pct_max BETWEEN 0 AND 100),
    n              INTEGER NOT NULL CHECK (n >= 1),
    PRIMARY KEY (server_id, ts, mount)
) STRICT, WITHOUT ROWID;
CREATE TABLE disk_metrics_1m (
    server_id  TEXT NOT NULL,
    mount          TEXT NOT NULL CHECK (length(CAST(mount AS BLOB)) BETWEEN 1 AND 128),
    ts             INTEGER NOT NULL CHECK (ts % 60 = 0),
    used_sum       INTEGER NOT NULL CHECK (used_sum >= 0),
    avail_sum      INTEGER NOT NULL CHECK (avail_sum >= 0),
    total_max      INTEGER NOT NULL CHECK (total_max >= 0),
    pct_max        REAL NOT NULL CHECK (pct_max BETWEEN 0 AND 100),
    inodes_pct_max REAL CHECK (inodes_pct_max BETWEEN 0 AND 100),
    n              INTEGER NOT NULL CHECK (n >= 1),
    PRIMARY KEY (server_id, ts, mount)
) STRICT, WITHOUT ROWID;
CREATE TABLE domain_lookups (
    name       TEXT PRIMARY KEY CHECK (length(name) BETWEEN 1 AND 253 AND name = lower(name)),
    state      TEXT NOT NULL CHECK (state IN ('pending', 'registered', 'absent', 'no_service', 'not_public')),
    expires_ms INTEGER,
    error      TEXT NOT NULL DEFAULT '' CHECK (length(error) <= 40),
    source     TEXT NOT NULL DEFAULT '' CHECK (source IN ('', 'rdap', 'whois')),
    fails      INTEGER NOT NULL DEFAULT 0 CHECK (fails >= 0),
    checked_ms INTEGER NOT NULL,
    next_ms    INTEGER NOT NULL,
    CHECK (state <> 'pending' OR error <> ''),
    CHECK (state = 'registered' OR expires_ms IS NULL)
) STRICT, WITHOUT ROWID;
CREATE TABLE email_sends (
    id           TEXT PRIMARY KEY,
    workspace_id TEXT,
    recipients   INTEGER NOT NULL CHECK (recipients BETWEEN 1 AND 10),
    sent_ms      INTEGER NOT NULL
, source TEXT NOT NULL DEFAULT '') STRICT;
CREATE TABLE error_counts_1h (
    issue_id TEXT NOT NULL REFERENCES error_issues (id) ON DELETE CASCADE,
    ts       INTEGER NOT NULL CHECK (ts % 3600 = 0),
    n        INTEGER NOT NULL CHECK (n >= 1),
    PRIMARY KEY (issue_id, ts)
) STRICT, WITHOUT ROWID;
CREATE TABLE error_event_ids (
    project_id  TEXT NOT NULL,
    event_id    TEXT NOT NULL,
    received_ms INTEGER NOT NULL,
    PRIMARY KEY (project_id, event_id)
) STRICT, WITHOUT ROWID;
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
CREATE TABLE error_issue_releases (
    issue_id     TEXT NOT NULL REFERENCES error_issues (id) ON DELETE CASCADE,
    release      TEXT NOT NULL CHECK (length(CAST(release AS BLOB)) BETWEEN 1 AND 200),
    last_seen_ms INTEGER NOT NULL,
    PRIMARY KEY (issue_id, release)
) STRICT, WITHOUT ROWID;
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
    updated             INTEGER NOT NULL, pending_alert TEXT NOT NULL DEFAULT ''
    CHECK (pending_alert IN ('', 'error_new_issue', 'error_regression')), last_spike_alert_ms INTEGER,
    CHECK ((status = 'resolved') = (resolved_ms IS NOT NULL)),
    CHECK (status = 'resolved' OR resolved_in_release IS NULL),
    CHECK (status = 'ignored' OR (ignored_until_ms IS NULL AND ignore_until_count IS NULL)),
    CHECK (first_seen_ms <= last_seen_ms)
) STRICT;
CREATE TABLE error_project_counts_1h (
    project_id TEXT NOT NULL REFERENCES error_projects (id) ON DELETE CASCADE,
    ts         INTEGER NOT NULL CHECK (ts % 3600 = 0),
    n          INTEGER NOT NULL CHECK (n >= 1),
    PRIMARY KEY (project_id, ts)
) STRICT, WITHOUT ROWID;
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
, last_event_ms INTEGER, rid TEXT CHECK (length(rid) BETWEEN 1 AND 64)) STRICT;
CREATE TABLE error_releases (
    project_id    TEXT NOT NULL REFERENCES error_projects (id) ON DELETE CASCADE,
    release       TEXT NOT NULL CHECK (length(CAST(release AS BLOB)) BETWEEN 1 AND 200),
    first_seen_ms INTEGER NOT NULL,
    last_seen_ms  INTEGER NOT NULL,
    PRIMARY KEY (project_id, release),
    CHECK (first_seen_ms <= last_seen_ms)
) STRICT, WITHOUT ROWID;
CREATE TABLE error_user_hashes (
    issue_id TEXT NOT NULL REFERENCES error_issues (id) ON DELETE CASCADE,
    h        BLOB NOT NULL CHECK (length(h) = 16),
    PRIMARY KEY (issue_id, h)
) STRICT, WITHOUT ROWID;
CREATE TABLE fan_metrics_1h (
    server_id TEXT NOT NULL,
    fan       TEXT NOT NULL CHECK (length(CAST(fan AS BLOB)) BETWEEN 1 AND 64),
    ts        INTEGER NOT NULL CHECK (ts % 3600 = 0),
    rpm_sum   INTEGER NOT NULL CHECK (rpm_sum >= 0),
    rpm_max   INTEGER NOT NULL CHECK (rpm_max BETWEEN 0 AND 100000),
    n         INTEGER NOT NULL CHECK (n >= 1),
    PRIMARY KEY (server_id, ts, fan)
) STRICT, WITHOUT ROWID;
CREATE TABLE fan_metrics_1m (
    server_id TEXT NOT NULL,
    fan       TEXT NOT NULL CHECK (length(CAST(fan AS BLOB)) BETWEEN 1 AND 64),
    ts        INTEGER NOT NULL CHECK (ts % 60 = 0),
    rpm_sum   INTEGER NOT NULL CHECK (rpm_sum >= 0),
    rpm_max   INTEGER NOT NULL CHECK (rpm_max BETWEEN 0 AND 100000),
    n         INTEGER NOT NULL CHECK (n >= 1),
    PRIMARY KEY (server_id, ts, fan)
) STRICT, WITHOUT ROWID;
CREATE TABLE goose_db_version (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		version_id INTEGER NOT NULL,
		is_applied INTEGER NOT NULL,
		tstamp TIMESTAMP DEFAULT (datetime('now'))
	);
CREATE TABLE heartbeat_pings (
    id           INTEGER PRIMARY KEY,
    heartbeat_id TEXT NOT NULL REFERENCES heartbeats (id) ON DELETE CASCADE,
    ts_ms        INTEGER NOT NULL,
    kind         TEXT NOT NULL CHECK (kind IN ('start', 'success', 'fail')),
    rid          TEXT NOT NULL DEFAULT '' CHECK (length(rid) <= 64),
    ip           TEXT NOT NULL DEFAULT '' CHECK (length(ip) <= 64),
    duration_ms  INTEGER CHECK (duration_ms >= 0),
    body         TEXT NOT NULL DEFAULT '' CHECK (length(CAST(body AS BLOB)) <= 500)
) STRICT;
CREATE TABLE heartbeat_status_log (
    heartbeat_id TEXT NOT NULL REFERENCES heartbeats (id) ON DELETE CASCADE,
    ts_ms        INTEGER NOT NULL,
    status       TEXT NOT NULL CHECK (status IN ('new', 'up', 'down', 'paused')),
    PRIMARY KEY (heartbeat_id, ts_ms)
) STRICT, WITHOUT ROWID;
CREATE TABLE heartbeats (
    id               TEXT PRIMARY KEY,
    workspace_id     TEXT NOT NULL REFERENCES workspaces (id),
    name             TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
    schedule_kind    TEXT NOT NULL CHECK (schedule_kind IN ('period', 'cron')),
    period_s         INTEGER NOT NULL DEFAULT 0,
    cron             TEXT NOT NULL DEFAULT '' CHECK (length(cron) <= 100),
    time_zone        TEXT NOT NULL DEFAULT '' CHECK (length(time_zone) <= 64),
    grace_s          INTEGER NOT NULL CHECK (grace_s BETWEEN 60 AND 2678400),
    token_hash       BLOB NOT NULL UNIQUE CHECK (length(token_hash) = 32),
    token            TEXT NOT NULL,
    muted_until_ms   INTEGER,
    status           TEXT NOT NULL CHECK (status IN ('new', 'up', 'down', 'paused')),
    status_since_ms  INTEGER NOT NULL,
    anchor_ms        INTEGER NOT NULL,
    run_started_ms   INTEGER,
    deadline_ms      INTEGER,
    last_ping_ms     INTEGER,
    last_ping_kind   TEXT CHECK (last_ping_kind IN ('start', 'success', 'fail')),
    last_duration_ms INTEGER CHECK (last_duration_ms >= 0),
    created          INTEGER NOT NULL,
    updated          INTEGER NOT NULL, group_id TEXT REFERENCES item_groups (id) ON DELETE SET NULL, rid TEXT CHECK (length(rid) BETWEEN 1 AND 64),
    CHECK (CASE schedule_kind
        WHEN 'period' THEN period_s BETWEEN 60 AND 2678400 AND cron = '' AND time_zone = ''
        ELSE period_s = 0 AND cron <> '' AND time_zone <> '' END),
    CHECK ((last_ping_ms IS NULL) = (last_ping_kind IS NULL)),
    CHECK (status IN ('new', 'up') OR deadline_ms IS NULL),
    CHECK (status <> 'paused' OR run_started_ms IS NULL)
) STRICT;
CREATE TABLE incident_messages (
    id           TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL REFERENCES workspaces (id),
    incident_id  TEXT NOT NULL REFERENCES incidents (id) ON DELETE CASCADE,
    text         TEXT NOT NULL CHECK (length(text) BETWEEN 1 AND 1000),
    rid          TEXT CHECK (length(rid) BETWEEN 1 AND 64),
    created      INTEGER NOT NULL,
    UNIQUE (workspace_id, rid)
) STRICT;
CREATE TABLE incidents (
    id               TEXT PRIMARY KEY,
    workspace_id     TEXT REFERENCES workspaces (id),
    source_type      TEXT NOT NULL CHECK (length(source_type) BETWEEN 2 AND 64),
    source_id        TEXT NOT NULL CHECK (length(source_id) BETWEEN 1 AND 64),
    detail_id        TEXT NOT NULL DEFAULT '' CHECK (length(detail_id) <= 128),
    source_name      TEXT NOT NULL DEFAULT '' CHECK (length(source_name) <= 200),
    kind             TEXT NOT NULL CHECK (length(kind) BETWEEN 2 AND 64),
    rule_id          TEXT REFERENCES alert_rules (id) ON DELETE SET NULL,
    severity         TEXT NOT NULL CHECK (severity IN ('info', 'warning', 'critical')),
    state            TEXT NOT NULL CHECK (state IN ('open', 'resolved')),
    point            INTEGER NOT NULL DEFAULT 0 CHECK (point IN (0, 1)),
    dedupe_key       TEXT NOT NULL CHECK (length(dedupe_key) <= 330),
    cause            TEXT NOT NULL DEFAULT '' CHECK (length(cause) <= 500),
    last_reason      TEXT NOT NULL DEFAULT '' CHECK (length(last_reason) <= 500),
    url              TEXT NOT NULL CHECK (length(url) BETWEEN 1 AND 500),
    value            REAL,
    started_ms       INTEGER NOT NULL,
    resolved_ms      INTEGER,
    last_seen_ms     INTEGER NOT NULL,
    last_notified_ms INTEGER,
    event_count      INTEGER NOT NULL DEFAULT 1 CHECK (event_count >= 1),
    acked            INTEGER NOT NULL DEFAULT 0 CHECK (acked IN (0, 1)),
    created          INTEGER NOT NULL,
    updated          INTEGER NOT NULL, acked_by TEXT NOT NULL DEFAULT '' CHECK (length(acked_by) <= 200), held TEXT NOT NULL DEFAULT '' CHECK (held IN ('', 'opened', 'escalated')), delivered_ms INTEGER,
    CHECK ((workspace_id IS NULL) = (source_type = 'hub')),
    CHECK ((state = 'resolved') = (resolved_ms IS NOT NULL)),
    CHECK (point = 0 OR state = 'resolved')
) STRICT;
CREATE TABLE invites (
    id           TEXT PRIMARY KEY,
    kind         TEXT NOT NULL CHECK (kind IN ('workspace', 'new_workspace', 'ownership', 'hub_admin_legacy')),
    workspace_id TEXT REFERENCES workspaces (id),
    email        TEXT NOT NULL CHECK (email = lower(trim(email)) AND length(email) BETWEEN 3 AND 254),
    role         TEXT NOT NULL CHECK (role IN ('owner', 'developer', 'observer', 'admin')),
    permissions  TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(permissions) AND json_type(permissions) = 'array'),
    token_hash   BLOB NOT NULL UNIQUE CHECK (length(token_hash) = 32),
    created_by   TEXT NOT NULL REFERENCES users (id),
    created_ms   INTEGER NOT NULL,
    expires_ms   INTEGER NOT NULL CHECK (expires_ms > created_ms),
    accepted_ms  INTEGER,
    accepted_by  TEXT REFERENCES users (id),
    revoked_ms   INTEGER,
    CHECK (CASE kind
        WHEN 'workspace' THEN workspace_id IS NOT NULL AND role IN ('developer', 'observer')
        WHEN 'new_workspace' THEN role = 'owner' AND (workspace_id IS NULL OR accepted_ms IS NOT NULL)
        WHEN 'ownership' THEN workspace_id IS NOT NULL AND role = 'owner'
        ELSE workspace_id IS NULL AND role = 'admin' AND (revoked_ms IS NOT NULL OR accepted_ms IS NOT NULL) END),
    CHECK (role = 'developer' OR permissions = '[]'),
    CHECK ((accepted_ms IS NULL) = (accepted_by IS NULL)),
    CHECK (accepted_ms IS NULL OR revoked_ms IS NULL)
) STRICT;
CREATE TABLE item_groups (
    id           TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL REFERENCES workspaces (id),
    name         TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 60),
    created      INTEGER NOT NULL,
    updated      INTEGER NOT NULL,
    UNIQUE (workspace_id, name)
) STRICT;
CREATE TABLE maintenance_run_items (
    run_id      TEXT NOT NULL REFERENCES maintenance_runs (id) ON DELETE CASCADE,
    object_type TEXT NOT NULL CHECK (object_type IN ('site', 'ssl', 'server', 'heartbeat')),
    object_id   TEXT NOT NULL CHECK (length(object_id) BETWEEN 1 AND 64),
    PRIMARY KEY (run_id, object_type, object_id)
) STRICT, WITHOUT ROWID;
CREATE TABLE maintenance_runs (
    id           TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL REFERENCES workspaces (id),
    window_id    TEXT NOT NULL,
    name         TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
    all_objects  INTEGER NOT NULL CHECK (all_objects IN (0, 1)),
    start_ms     INTEGER NOT NULL,
    end_ms       INTEGER NOT NULL, public_text TEXT NOT NULL DEFAULT '' CHECK (length(public_text) <= 500),
    CHECK (end_ms >= start_ms),
    UNIQUE (window_id, start_ms)
) STRICT;
CREATE TABLE maintenance_state (
    task         TEXT PRIMARY KEY CHECK (length(task) BETWEEN 1 AND 64),
    watermark_ms INTEGER NOT NULL
) STRICT, WITHOUT ROWID;
CREATE TABLE maintenance_window_items (
    window_id   TEXT NOT NULL REFERENCES maintenance_windows (id) ON DELETE CASCADE,
    object_type TEXT NOT NULL CHECK (object_type IN ('site', 'server', 'heartbeat', 'group')),
    object_id   TEXT NOT NULL CHECK (length(object_id) BETWEEN 1 AND 64),
    PRIMARY KEY (window_id, object_type, object_id)
) STRICT, WITHOUT ROWID;
CREATE TABLE maintenance_windows (
    id            TEXT PRIMARY KEY,
    workspace_id  TEXT NOT NULL REFERENCES workspaces (id),
    name          TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
    repeat        TEXT NOT NULL CHECK (repeat IN ('once', 'daily', 'weekly', 'monthly')),
    start_local   TEXT NOT NULL CHECK (length(start_local) = 16),
    time_zone     TEXT NOT NULL CHECK (length(time_zone) BETWEEN 1 AND 64),
    duration_min  INTEGER NOT NULL CHECK (duration_min BETWEEN 1 AND 10080),
    weekdays      TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(weekdays)),
    until_date    TEXT CHECK (length(until_date) = 10),
    all_objects   INTEGER NOT NULL CHECK (all_objects IN (0, 1)),
    next_start_ms INTEGER,
    rid           TEXT CHECK (length(rid) BETWEEN 1 AND 64),
    created       INTEGER NOT NULL,
    updated       INTEGER NOT NULL, public_text TEXT NOT NULL DEFAULT '' CHECK (length(public_text) <= 500),
    UNIQUE (workspace_id, rid)
) STRICT;
CREATE TABLE metrics_1h (
    server_id    TEXT NOT NULL,
    ts           INTEGER NOT NULL CHECK (ts % 3600 = 0),
    cpu          REAL,
    cpu_max      REAL,
    load1        REAL,
    load5        REAL,
    load15       REAL,
    mem_used     INTEGER,
    mem_used_max INTEGER,
    mem_total    INTEGER,
    mem_cached   INTEGER,
    swap_used    INTEGER,
    swap_total   INTEGER,
    net_rx       REAL,
    net_tx       REAL,
    disk_read    REAL,
    disk_write   REAL,
    uptime_s     INTEGER,
    n            INTEGER NOT NULL CHECK (n >= 1),
    PRIMARY KEY (server_id, ts)
) STRICT, WITHOUT ROWID;
CREATE TABLE metrics_1m (
    server_id    TEXT NOT NULL,
    ts           INTEGER NOT NULL CHECK (ts % 60 = 0),
    cpu          REAL,
    cpu_max      REAL,
    load1        REAL,
    load5        REAL,
    load15       REAL,
    mem_used     INTEGER,
    mem_used_max INTEGER,
    mem_total    INTEGER,
    mem_cached   INTEGER,
    swap_used    INTEGER,
    swap_total   INTEGER,
    net_rx       REAL,
    net_tx       REAL,
    disk_read    REAL,
    disk_write   REAL,
    uptime_s     INTEGER,
    n            INTEGER NOT NULL CHECK (n >= 1),
    PRIMARY KEY (server_id, ts)
) STRICT, WITHOUT ROWID;
CREATE TABLE metrics_raw (
    server_id  TEXT NOT NULL,
    ts         INTEGER NOT NULL,
    cpu        REAL,
    load1      REAL,
    load5      REAL,
    load15     REAL,
    mem_used   INTEGER,
    mem_total  INTEGER,
    mem_cached INTEGER,
    swap_used  INTEGER,
    swap_total INTEGER,
    net_rx     REAL,
    net_tx     REAL,
    disk_read  REAL,
    disk_write REAL,
    uptime_s   INTEGER,
    PRIMARY KEY (server_id, ts)
) STRICT, WITHOUT ROWID;
CREATE TABLE metrics_state (
    id                INTEGER PRIMARY KEY CHECK (id = 1),
    minute_done       INTEGER NOT NULL CHECK (minute_done % 60 = 0),
    raw_pruned_before INTEGER NOT NULL CHECK (raw_pruned_before % 60 = 0)
) STRICT;
CREATE TABLE "notification_channels" (
    id           TEXT PRIMARY KEY,
    workspace_id TEXT REFERENCES workspaces (id),
    name         TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
    type         TEXT NOT NULL CHECK (type IN ('telegram', 'ntfy', 'webhook', 'email', 'slack', 'discord',
                     'googlechat', 'pushover')),
    enabled      INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
    is_default   INTEGER NOT NULL DEFAULT 1 CHECK (is_default IN (0, 1)),
    config       TEXT NOT NULL,
    last_status  TEXT NOT NULL DEFAULT '' CHECK (last_status IN ('', 'ok', 'failed')),
    last_error   TEXT NOT NULL DEFAULT '' CHECK (length(last_error) <= 500),
    last_sent_ms INTEGER,
    created      INTEGER NOT NULL,
    updated      INTEGER NOT NULL,
    lang         TEXT NOT NULL DEFAULT 'en' CHECK (lang IN ('en', 'ru')),
    tz           TEXT NOT NULL DEFAULT 'UTC' CHECK (length(tz) BETWEEN 1 AND 64)
, created_by TEXT REFERENCES users (id), rid TEXT CHECK (length(rid) BETWEEN 1 AND 64)) STRICT;
CREATE TABLE "notifications_log" (
    id              TEXT PRIMARY KEY,
    workspace_id    TEXT REFERENCES workspaces (id),
    incident_id     TEXT REFERENCES incidents (id) ON DELETE SET NULL,
    channel_id      TEXT REFERENCES notification_channels (id) ON DELETE SET NULL,
    event           TEXT NOT NULL CHECK (event IN ('opened', 'escalated', 'resolved', 'reminder', 'point',
                        'test', 'summary', 'report')),
    state           TEXT NOT NULL CHECK (state IN ('pending', 'sent', 'failed', 'skipped')),
    error           TEXT NOT NULL DEFAULT '' CHECK (length(error) <= 500),
    attempts        INTEGER NOT NULL DEFAULT 0 CHECK (attempts BETWEEN 0 AND 4),
    next_attempt_ms INTEGER,
    sent_ms         INTEGER,
    title           TEXT NOT NULL CHECK (length(title) BETWEEN 1 AND 200),
    body            TEXT NOT NULL CHECK (length(body) <= 4096),
    created         INTEGER NOT NULL,
    updated         INTEGER NOT NULL,
    ref             TEXT NOT NULL DEFAULT '' CHECK (length(ref) <= 64),
    report_id       TEXT REFERENCES report_sendings (id) ON DELETE SET NULL,
    CHECK ((state = 'pending') = (next_attempt_ms IS NOT NULL)),
    CHECK ((state = 'sent') = (sent_ms IS NOT NULL))
) STRICT;
CREATE TABLE report_schedule_channels (
    schedule_id TEXT NOT NULL REFERENCES report_schedules (id) ON DELETE CASCADE,
    channel_id  TEXT NOT NULL REFERENCES notification_channels (id) ON DELETE CASCADE,
    PRIMARY KEY (schedule_id, channel_id)
) STRICT, WITHOUT ROWID;
CREATE TABLE report_schedule_sites (
    schedule_id TEXT NOT NULL REFERENCES report_schedules (id) ON DELETE CASCADE,
    site_id     TEXT NOT NULL REFERENCES sites (id) ON DELETE CASCADE,
    PRIMARY KEY (schedule_id, site_id)
) STRICT, WITHOUT ROWID;
CREATE TABLE report_schedules (
    id           TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL REFERENCES workspaces (id),
    name         TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
    scope        TEXT NOT NULL CHECK (scope IN ('all', 'group', 'chosen')),
    group_id     TEXT REFERENCES item_groups (id) ON DELETE SET NULL,
    period       TEXT NOT NULL CHECK (period IN ('week', 'month')),
    hour         INTEGER NOT NULL CHECK (hour BETWEEN 0 AND 23),
    time_zone    TEXT NOT NULL CHECK (length(time_zone) BETWEEN 1 AND 64),
    lang         TEXT NOT NULL CHECK (lang IN ('en', 'ru')),
    form         TEXT NOT NULL CHECK (form IN ('full', 'summary')),
    next_ms      INTEGER NOT NULL,
    rid          TEXT CHECK (length(rid) BETWEEN 1 AND 64),
    created      INTEGER NOT NULL,
    updated      INTEGER NOT NULL,
    UNIQUE (workspace_id, rid),
    CHECK (scope = 'group' OR group_id IS NULL)
) STRICT;
CREATE TABLE report_sendings (
    id           TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL REFERENCES workspaces (id),
    schedule_id  TEXT NOT NULL,
    first_day    TEXT NOT NULL CHECK (length(first_day) = 10),
    last_day     TEXT NOT NULL CHECK (length(last_day) = 10),
    manual       INTEGER NOT NULL CHECK (manual IN (0, 1)),
    report       TEXT NOT NULL CHECK (json_valid(report)),
    rid          TEXT CHECK (length(rid) BETWEEN 1 AND 64),
    created      INTEGER NOT NULL,
    UNIQUE (workspace_id, rid)
) STRICT;
CREATE TABLE rollup_dirty (
    server_id TEXT NOT NULL,
    minute    INTEGER NOT NULL CHECK (minute % 60 = 0),
    PRIMARY KEY (server_id, minute)
) STRICT, WITHOUT ROWID;
CREATE TABLE server_containers (
    server_id     TEXT NOT NULL REFERENCES servers (id) ON DELETE CASCADE,
    name          TEXT NOT NULL CHECK (length(CAST(name AS BLOB)) BETWEEN 1 AND 128),
    image         TEXT NOT NULL DEFAULT '' CHECK (length(CAST(image AS BLOB)) <= 256),
    state         TEXT NOT NULL CHECK (state IN ('created', 'running', 'paused', 'restarting', 'removing',
                      'exited', 'dead', 'missing')),
    seen_running  INTEGER NOT NULL DEFAULT 0 CHECK (seen_running IN (0, 1)),
    down_since_ms INTEGER,
    updated_ms    INTEGER NOT NULL, gone_ms INTEGER,
    PRIMARY KEY (server_id, name),
    CHECK (state <> 'missing' OR seen_running = 1)
) STRICT, WITHOUT ROWID;
CREATE TABLE servers (
    id                TEXT PRIMARY KEY,
    workspace_id      TEXT NOT NULL REFERENCES workspaces (id),
    name              TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
    tags              TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(tags) AND json_type(tags) = 'array'
                          AND json_array_length(tags) <= 10 AND length(tags) <= 400),
    muted_until_ms    INTEGER,
    token_hash        BLOB UNIQUE CHECK (token_hash IS NULL OR length(token_hash) = 32),
    token_prefix      TEXT NOT NULL DEFAULT '' CHECK (length(token_prefix) IN (0, 12)),
    token_gen         INTEGER NOT NULL DEFAULT 0 CHECK (token_gen >= 0),
    enroll_code_hash  BLOB UNIQUE CHECK (enroll_code_hash IS NULL OR length(enroll_code_hash) = 32),
    enroll_expires_ms INTEGER,
    enrolled_ms       INTEGER,
    connected         INTEGER NOT NULL DEFAULT 0 CHECK (connected IN (0, 1)),
    session_id        TEXT CHECK (session_id IS NULL OR length(session_id) = 26),
    connected_ms      INTEGER,
    last_seen_ms      INTEGER,
    agent_version     TEXT NOT NULL DEFAULT '' CHECK (length(agent_version) <= 32),
    host_info         TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(host_info) AND length(host_info) <= 8192),
    capabilities      TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(capabilities) AND length(capabilities) <= 1024),
    created           INTEGER NOT NULL,
    updated           INTEGER NOT NULL, status TEXT NOT NULL DEFAULT 'pending'
    CHECK (status IN ('pending', 'online', 'offline')), status_since_ms INTEGER, last_sample_ms INTEGER, grace_until_ms INTEGER, docker_enabled INTEGER NOT NULL DEFAULT 0 CHECK (docker_enabled IN (0, 1)), docker_alert_removed INTEGER NOT NULL DEFAULT 0
    CHECK (docker_alert_removed IN (0, 1)), sample_interval_s INTEGER NOT NULL DEFAULT 10
    CHECK (sample_interval_s BETWEEN 5 AND 60), send_interval_s INTEGER NOT NULL DEFAULT 30
    CHECK (send_interval_s BETWEEN 10 AND 300), disk_interval_s INTEGER NOT NULL DEFAULT 60
    CHECK (disk_interval_s BETWEEN 10 AND 3600), mounts_exclude TEXT NOT NULL DEFAULT '["/boot","/boot/*","/snap/*"]'
    CHECK (json_valid(mounts_exclude) AND json_type(mounts_exclude) = 'array'
           AND json_array_length(mounts_exclude) <= 20 AND length(CAST(mounts_exclude AS BLOB)) <= 2700), nic_exclude TEXT NOT NULL DEFAULT '["lo","veth*","docker*","br-*"]'
    CHECK (json_valid(nic_exclude) AND json_type(nic_exclude) = 'array'
           AND json_array_length(nic_exclude) <= 20 AND length(CAST(nic_exclude AS BLOB)) <= 700), group_id TEXT REFERENCES item_groups (id) ON DELETE SET NULL, docker_history INTEGER NOT NULL DEFAULT 0 CHECK (docker_history IN (0, 1)), rid TEXT CHECK (length(rid) BETWEEN 1 AND 64),
    CHECK ((enroll_code_hash IS NULL) = (enroll_expires_ms IS NULL)),
    CHECK ((token_hash IS NULL) = (token_prefix = '')),
    CHECK (connected = 0 OR (session_id IS NOT NULL AND token_hash IS NOT NULL))
) STRICT;
CREATE TABLE sessions (
    id              TEXT PRIMARY KEY,
    user_id         TEXT NOT NULL REFERENCES users (id),
    token_hash      BLOB NOT NULL UNIQUE CHECK (length(token_hash) = 32),
    created_ms      INTEGER NOT NULL,
    last_seen_ms    INTEGER NOT NULL,
    idle_expires_ms INTEGER NOT NULL,
    expires_ms      INTEGER NOT NULL,
    ip              TEXT NOT NULL DEFAULT '' CHECK (length(ip) <= 45),
    user_agent      TEXT NOT NULL DEFAULT '' CHECK (length(user_agent) <= 256),
    revoked_ms      INTEGER,
    CHECK (idle_expires_ms <= expires_ms)
) STRICT;
CREATE TABLE settings (
    id                    TEXT PRIMARY KEY CHECK (id = 'global'),
    public_url            TEXT NOT NULL DEFAULT '',
    machine_url           TEXT NOT NULL DEFAULT '',
    self_backup_cron      TEXT NOT NULL DEFAULT '30 3 * * *',
    self_backup_keep      INTEGER NOT NULL DEFAULT 7   CHECK (self_backup_keep BETWEEN 1 AND 90),
    retention_raw_h       INTEGER NOT NULL DEFAULT 24  CHECK (retention_raw_h BETWEEN 1 AND 720),
    retention_1m_d        INTEGER NOT NULL DEFAULT 7   CHECK (retention_1m_d BETWEEN 1 AND 90),
    retention_1h_d        INTEGER NOT NULL DEFAULT 365 CHECK (retention_1h_d BETWEEN 1 AND 3650),
    retention_checks_d    INTEGER NOT NULL DEFAULT 7   CHECK (retention_checks_d BETWEEN 1 AND 90),
    retention_checks_1h_d INTEGER NOT NULL DEFAULT 365 CHECK (retention_checks_1h_d BETWEEN 1 AND 3650),
    retention_incidents_d INTEGER NOT NULL DEFAULT 365 CHECK (retention_incidents_d BETWEEN 1 AND 3650),
    retention_runs_d      INTEGER NOT NULL DEFAULT 180 CHECK (retention_runs_d BETWEEN 1 AND 3650),
    retention_audit_d     INTEGER NOT NULL DEFAULT 365 CHECK (retention_audit_d BETWEEN 365 AND 3650),
    ssl_warn_d            INTEGER NOT NULL DEFAULT 14  CHECK (ssl_warn_d BETWEEN 1 AND 365),
    ssl_crit_d            INTEGER NOT NULL DEFAULT 3   CHECK (ssl_crit_d BETWEEN 1 AND 365),
    domain_warn_d         INTEGER NOT NULL DEFAULT 30  CHECK (domain_warn_d BETWEEN 1 AND 365),
    domain_crit_d         INTEGER NOT NULL DEFAULT 7   CHECK (domain_crit_d BETWEEN 1 AND 365),
    key_check             TEXT NOT NULL DEFAULT '',
    created               INTEGER NOT NULL,
    updated               INTEGER NOT NULL, netcheck_targets TEXT NOT NULL DEFAULT '1.1.1.1:443,8.8.8.8:443,9.9.9.9:443'
    CHECK (length(netcheck_targets) <= 600), retention_notifications_d INTEGER NOT NULL DEFAULT 90
    CHECK (retention_notifications_d BETWEEN 1 AND 3650), agent_min_version TEXT NOT NULL DEFAULT ''
    CHECK (length(agent_min_version) <= 32), retention_commands_d INTEGER NOT NULL DEFAULT 30
    CHECK (retention_commands_d BETWEEN 1 AND 3650), telegram_bot_token TEXT NOT NULL DEFAULT '', telegram_bot_username TEXT NOT NULL DEFAULT ''
    CHECK (length(telegram_bot_username) <= 64), smtp_host TEXT NOT NULL DEFAULT '' CHECK (length(smtp_host) <= 253), smtp_port INTEGER NOT NULL DEFAULT 587 CHECK (smtp_port BETWEEN 1 AND 65535), smtp_security TEXT NOT NULL DEFAULT 'starttls'
    CHECK (smtp_security IN ('starttls', 'tls')), smtp_user TEXT NOT NULL DEFAULT '' CHECK (length(smtp_user) <= 254), smtp_password TEXT NOT NULL DEFAULT '', smtp_from TEXT NOT NULL DEFAULT '' CHECK (length(smtp_from) <= 254), email_daily_limit INTEGER NOT NULL DEFAULT 300
    CHECK (email_daily_limit BETWEEN 0 AND 10000), recovery_key TEXT NOT NULL DEFAULT '', retention_containers_1h_d INTEGER NOT NULL DEFAULT 30
    CHECK (retention_containers_1h_d BETWEEN 1 AND 3650),
    CHECK (ssl_crit_d < ssl_warn_d),
    CHECK (domain_crit_d < domain_warn_d)
) STRICT;
CREATE TABLE site_checks (
    site_id     TEXT NOT NULL REFERENCES sites (id) ON DELETE CASCADE,
    ts_ms       INTEGER NOT NULL,
    trigger     INTEGER NOT NULL CHECK (trigger BETWEEN 0 AND 3),
    interval_s  INTEGER NOT NULL CHECK (interval_s BETWEEN 30 AND 86400),
    ok          INTEGER NOT NULL CHECK (ok IN (0, 1)),
    status_code INTEGER NOT NULL DEFAULT 0 CHECK (status_code BETWEEN 0 AND 999),
    latency_ms  INTEGER NOT NULL CHECK (latency_ms >= 0),
    error       TEXT NOT NULL DEFAULT '' CHECK (length(error) <= 500),
    PRIMARY KEY (site_id, ts_ms)
) STRICT, WITHOUT ROWID;
CREATE TABLE site_checks_1h (
    site_id   TEXT NOT NULL REFERENCES sites (id) ON DELETE CASCADE,
    ts        INTEGER NOT NULL CHECK (ts % 3600 = 0),
    checks    INTEGER NOT NULL CHECK (checks >= 0),
    fails     INTEGER NOT NULL CHECK (fails BETWEEN 0 AND checks),
    avg_ms    INTEGER NOT NULL CHECK (avg_ms >= 0),
    p95_ms    INTEGER NOT NULL CHECK (p95_ms >= 0),
    max_ms    INTEGER NOT NULL CHECK (max_ms >= 0),
    down_s    INTEGER NOT NULL CHECK (down_s BETWEEN 0 AND 3600),
    paused_s  INTEGER NOT NULL CHECK (paused_s BETWEEN 0 AND 3600),
    unknown_s INTEGER NOT NULL CHECK (unknown_s BETWEEN 0 AND 3600), hist BLOB, maint_s INTEGER NOT NULL DEFAULT 0 CHECK (maint_s BETWEEN 0 AND 3600),
    PRIMARY KEY (site_id, ts),
    CHECK (down_s + paused_s + unknown_s <= 3600)
) STRICT, WITHOUT ROWID;
CREATE TABLE site_state (
    site_id           TEXT PRIMARY KEY REFERENCES sites (id) ON DELETE CASCADE,
    status            TEXT NOT NULL CHECK (status IN ('unknown', 'up', 'down', 'degraded', 'paused')),
    status_since_ms   INTEGER NOT NULL,
    consecutive_fails INTEGER NOT NULL DEFAULT 0 CHECK (consecutive_fails >= 0),
    consecutive_slow  INTEGER NOT NULL DEFAULT 0 CHECK (consecutive_slow >= 0),
    last_check_ms     INTEGER,
    last_ok           INTEGER CHECK (last_ok IN (0, 1)),
    last_latency_ms   INTEGER,
    last_status_code  INTEGER,
    last_error        TEXT NOT NULL DEFAULT '' CHECK (length(last_error) <= 500),
    last_counted_ms   INTEGER,
    CHECK ((last_check_ms IS NULL) = (last_ok IS NULL))
) STRICT, WITHOUT ROWID;
CREATE TABLE site_status_log (
    site_id TEXT NOT NULL REFERENCES sites (id) ON DELETE CASCADE,
    ts_ms   INTEGER NOT NULL,
    status  TEXT NOT NULL CHECK (status IN ('unknown', 'up', 'down', 'degraded', 'paused')),
    PRIMARY KEY (site_id, ts_ms)
) STRICT, WITHOUT ROWID;
CREATE TABLE "sites" (
    id                   TEXT PRIMARY KEY,
    workspace_id         TEXT NOT NULL REFERENCES workspaces (id),
    type                 TEXT NOT NULL DEFAULT 'http' CHECK (type IN ('http', 'tcp', 'ping', 'dns')),
    name                 TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
    url                  TEXT NOT NULL DEFAULT '' CHECK (length(url) <= 2048),
    host                 TEXT NOT NULL DEFAULT '' CHECK (length(host) <= 253 AND host = lower(host)),
    port                 INTEGER CHECK (port BETWEEN 1 AND 65535),
    method               TEXT NOT NULL DEFAULT 'GET' CHECK (method IN ('GET', 'HEAD', 'POST')),
    body                 TEXT NOT NULL DEFAULT '' CHECK (length(CAST(body AS BLOB)) <= 65536),
    headers              TEXT NOT NULL DEFAULT '' CHECK (length(headers) <= 32768),
    interval_s           INTEGER NOT NULL DEFAULT 60 CHECK (interval_s BETWEEN 30 AND 86400),
    timeout_ms           INTEGER NOT NULL DEFAULT 10000 CHECK (timeout_ms BETWEEN 1000 AND 60000),
    expected_status      TEXT NOT NULL DEFAULT '200-399' CHECK (length(expected_status) BETWEEN 3 AND 100),
    keyword              TEXT NOT NULL DEFAULT '' CHECK (length(CAST(keyword AS BLOB)) <= 200),
    keyword_mode         TEXT NOT NULL DEFAULT 'contains' CHECK (keyword_mode IN ('contains', 'not_contains')),
    follow_redirects     INTEGER NOT NULL DEFAULT 1 CHECK (follow_redirects IN (0, 1)),
    tls_skip_verify      INTEGER NOT NULL DEFAULT 0 CHECK (tls_skip_verify IN (0, 1)),
    tags                 TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(tags) AND json_type(tags) = 'array'
                             AND json_array_length(tags) <= 10 AND length(tags) <= 400),
    fail_threshold       INTEGER NOT NULL DEFAULT 2 CHECK (fail_threshold BETWEEN 1 AND 10),
    latency_threshold_ms INTEGER NOT NULL DEFAULT 0
                             CHECK (latency_threshold_ms = 0 OR latency_threshold_ms BETWEEN 100 AND 60000),
    check_ssl            INTEGER NOT NULL CHECK (check_ssl IN (0, 1)),
    check_domain         INTEGER NOT NULL DEFAULT 1 CHECK (check_domain IN (0, 1)),
    paused               INTEGER NOT NULL DEFAULT 0 CHECK (paused IN (0, 1)),
    muted_until_ms       INTEGER,
    config_rev           INTEGER NOT NULL DEFAULT 1 CHECK (config_rev >= 1),
    created              INTEGER NOT NULL,
    updated              INTEGER NOT NULL,
    group_id             TEXT REFERENCES item_groups (id) ON DELETE SET NULL,
    body_sealed          TEXT NOT NULL DEFAULT '',
    dns_type             TEXT NOT NULL DEFAULT ''
                             CHECK (dns_type IN ('', 'A', 'AAAA', 'CNAME', 'MX', 'TXT', 'NS', 'CAA')),
    dns_mode             TEXT NOT NULL DEFAULT '' CHECK (dns_mode IN ('', 'exact', 'contains', 'absent')),
    dns_records          TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(dns_records)
                             AND json_type(dns_records) = 'array' AND json_array_length(dns_records) <= 20
                             AND length(dns_records) <= 16384),
    dns_server           TEXT NOT NULL DEFAULT '' CHECK (length(dns_server) <= 270 AND dns_server = lower(dns_server)), conditions TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(conditions)
    AND json_type(conditions) = 'array' AND json_array_length(conditions) <= 10 AND length(conditions) <= 8192
    AND (type = 'http' OR conditions = '[]')), rid TEXT CHECK (length(rid) BETWEEN 1 AND 64),
    CHECK (timeout_ms < interval_s * 1000),
    CHECK (latency_threshold_ms <= timeout_ms),
    CHECK (method = 'POST' OR body = ''),
    CHECK (method <> 'HEAD' OR keyword = ''),
    CHECK (check_ssl = 0 OR (substr(url, 1, 8) = 'https://' AND tls_skip_verify = 0)),
    -- S11-MIG-2: the target columns of each type.
    CHECK (CASE type
        WHEN 'http' THEN length(url) >= 8 AND host = '' AND port IS NULL
        WHEN 'tcp' THEN url = '' AND host <> '' AND port IS NOT NULL
        ELSE url = '' AND host <> '' AND port IS NULL END),
    CHECK (type = 'http' OR (method = 'GET' AND body = '' AND headers = '' AND keyword = '' AND tls_skip_verify = 0
        AND check_ssl = 0 AND check_domain = 0)),
    -- S22-MIG-2: what a DNS check asks for and expects.
    CHECK (CASE type
        WHEN 'dns' THEN dns_type <> '' AND dns_mode <> '' AND (dns_mode = 'absent') = (json_array_length(dns_records) = 0)
        ELSE dns_type = '' AND dns_mode = '' AND dns_records = '[]' AND dns_server = '' END)
) STRICT;
CREATE TABLE ssl_target_sites (
    ssl_target_id TEXT NOT NULL REFERENCES ssl_targets (id) ON DELETE CASCADE,
    site_id       TEXT NOT NULL REFERENCES sites (id) ON DELETE CASCADE,
    PRIMARY KEY (ssl_target_id, site_id)
) STRICT, WITHOUT ROWID;
CREATE TABLE ssl_targets (
    id                     TEXT PRIMARY KEY,
    workspace_id           TEXT NOT NULL REFERENCES workspaces (id),
    host                   TEXT NOT NULL CHECK (length(host) BETWEEN 1 AND 253 AND host = lower(host)),
    port                   INTEGER NOT NULL DEFAULT 443 CHECK (port BETWEEN 1 AND 65535),
    enabled                INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
    auto_created           INTEGER NOT NULL CHECK (auto_created IN (0, 1)),
    rev                    INTEGER NOT NULL DEFAULT 1 CHECK (rev >= 1),
    muted_until_ms         INTEGER,
    consecutive_conn_fails INTEGER NOT NULL DEFAULT 0 CHECK (consecutive_conn_fails >= 0),
    issuer                 TEXT NOT NULL DEFAULT '' CHECK (length(issuer) <= 200),
    subject                TEXT NOT NULL DEFAULT '' CHECK (length(subject) <= 200),
    sans                   TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(sans) AND length(sans) <= 4096),
    serial                 TEXT NOT NULL DEFAULT '' CHECK (length(serial) <= 128),
    not_before_ms          INTEGER,
    not_after_ms           INTEGER,
    chain_valid            INTEGER CHECK (chain_valid IN (0, 1)),
    hostname_ok            INTEGER CHECK (hostname_ok IN (0, 1)),
    last_checked_ms        INTEGER,
    last_ok_ms             INTEGER,
    error                  TEXT NOT NULL DEFAULT '' CHECK (length(error) <= 500),
    created                INTEGER NOT NULL,
    updated                INTEGER NOT NULL, check_domain INTEGER NOT NULL DEFAULT 1 CHECK (check_domain IN (0, 1)), domain TEXT NOT NULL DEFAULT '' CHECK (length(domain) <= 253), domain_expires_ms INTEGER, domain_error TEXT NOT NULL DEFAULT '' CHECK (length(domain_error) <= 40), domain_checked_ms INTEGER, group_id TEXT REFERENCES item_groups (id) ON DELETE SET NULL,
    CHECK (auto_created = 0 OR muted_until_ms IS NULL)
) STRICT;
CREATE TABLE status_page_items (
    page_id     TEXT NOT NULL REFERENCES status_pages (id) ON DELETE CASCADE,
    kind        TEXT NOT NULL CHECK (kind IN ('site', 'heartbeat', 'server', 'backup_job', 'error_project')),
    object_id   TEXT NOT NULL CHECK (length(object_id) BETWEEN 1 AND 64),
    position    INTEGER NOT NULL CHECK (position BETWEEN 0 AND 99),
    public_name TEXT NOT NULL DEFAULT '' CHECK (length(public_name) <= 80),
    metrics     TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(metrics) AND json_type(metrics) = 'array'),
    PRIMARY KEY (page_id, kind, object_id)
) STRICT, WITHOUT ROWID;
CREATE TABLE status_pages (
    id           TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL REFERENCES workspaces (id),
    code         TEXT NOT NULL UNIQUE CHECK (length(code) BETWEEN 3 AND 64 AND code NOT GLOB '*[^a-z0-9-]*'),
    title        TEXT NOT NULL CHECK (length(title) BETWEEN 1 AND 80),
    intro        TEXT NOT NULL DEFAULT '' CHECK (length(intro) <= 500),
    time_zone    TEXT NOT NULL CHECK (length(time_zone) BETWEEN 1 AND 64),
    enabled      INTEGER NOT NULL DEFAULT 0 CHECK (enabled IN (0, 1)),
    indexed      INTEGER NOT NULL DEFAULT 0 CHECK (indexed IN (0, 1)),
    rid          TEXT CHECK (length(rid) BETWEEN 1 AND 64),
    created      INTEGER NOT NULL,
    updated      INTEGER NOT NULL, hide_incidents INTEGER NOT NULL DEFAULT 0 CHECK (hide_incidents IN (0, 1)), slug TEXT NOT NULL DEFAULT 'status'
    CHECK (length(slug) BETWEEN 3 AND 64 AND slug NOT GLOB '*[^a-z0-9-]*'), lang TEXT NOT NULL DEFAULT 'auto' CHECK (lang IN ('auto', 'en', 'ru')),
    UNIQUE (workspace_id, rid)
) STRICT;
CREATE TABLE telegram_links (
    id           TEXT PRIMARY KEY,
    code_hash    BLOB NOT NULL UNIQUE CHECK (length(code_hash) = 32),
    workspace_id TEXT REFERENCES workspaces (id),
    created_by   TEXT NOT NULL REFERENCES users (id),
    name         TEXT NOT NULL DEFAULT '' CHECK (length(name) <= 80),
    lang         TEXT NOT NULL CHECK (lang IN ('en', 'ru')),
    tz           TEXT NOT NULL CHECK (length(tz) BETWEEN 1 AND 64),
    enabled      INTEGER NOT NULL CHECK (enabled IN (0, 1)),
    is_default   INTEGER NOT NULL CHECK (is_default IN (0, 1)),
    for_group    INTEGER NOT NULL CHECK (for_group IN (0, 1)),
    chat_id      INTEGER,
    channel_id   TEXT,
    error        TEXT NOT NULL DEFAULT '' CHECK (error IN ('', 'channel_limit', 'forbidden')),
    expires_ms   INTEGER NOT NULL,
    created      INTEGER NOT NULL,
    updated      INTEGER NOT NULL,
    CHECK (channel_id IS NULL OR chat_id IS NOT NULL)
) STRICT;
CREATE TABLE telegram_presses (
    id      TEXT PRIMARY KEY CHECK (length(id) BETWEEN 1 AND 64),
    created INTEGER NOT NULL
) STRICT, WITHOUT ROWID;
CREATE TABLE temp_metrics_1h (
    server_id TEXT NOT NULL,
    sensor    TEXT NOT NULL CHECK (length(CAST(sensor AS BLOB)) BETWEEN 1 AND 64),
    ts        INTEGER NOT NULL CHECK (ts % 3600 = 0),
    kind      TEXT NOT NULL CHECK (kind IN ('cpu', 'disk', 'other')),
    temp_sum  INTEGER NOT NULL,
    temp_max  INTEGER NOT NULL CHECK (temp_max BETWEEN -100000 AND 200000),
    n         INTEGER NOT NULL CHECK (n >= 1),
    PRIMARY KEY (server_id, ts, sensor)
) STRICT, WITHOUT ROWID;
CREATE TABLE temp_metrics_1m (
    server_id TEXT NOT NULL,
    sensor    TEXT NOT NULL CHECK (length(CAST(sensor AS BLOB)) BETWEEN 1 AND 64),
    ts        INTEGER NOT NULL CHECK (ts % 60 = 0),
    kind      TEXT NOT NULL CHECK (kind IN ('cpu', 'disk', 'other')),
    temp_sum  INTEGER NOT NULL,
    temp_max  INTEGER NOT NULL CHECK (temp_max BETWEEN -100000 AND 200000),
    n         INTEGER NOT NULL CHECK (n >= 1),
    PRIMARY KEY (server_id, ts, sensor)
) STRICT, WITHOUT ROWID;
CREATE TABLE totp_recovery_codes (
    user_id TEXT NOT NULL REFERENCES users (id),
    hash    BLOB NOT NULL CHECK (length(hash) = 32),
    used_ms INTEGER,
    PRIMARY KEY (user_id, hash)
) STRICT, WITHOUT ROWID;
CREATE TABLE users (
    id            TEXT PRIMARY KEY,
    email         TEXT NOT NULL UNIQUE
                  CHECK (email = lower(trim(email)) AND length(email) BETWEEN 3 AND 254 AND email LIKE '%_@_%'),
    password_hash TEXT NOT NULL CHECK (password_hash LIKE '$argon2id$%'),
    name          TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
    tz            TEXT NOT NULL DEFAULT 'UTC' CHECK (length(tz) BETWEEN 1 AND 64),
    lang          TEXT NOT NULL DEFAULT 'en' CHECK (lang IN ('en', 'ru')),
    is_admin      INTEGER NOT NULL DEFAULT 0 CHECK (is_admin IN (0, 1)),
    disabled      INTEGER NOT NULL DEFAULT 0 CHECK (disabled IN (0, 1)),
    created       INTEGER NOT NULL,
    updated       INTEGER NOT NULL
, totp_secret TEXT NOT NULL DEFAULT '', totp_since INTEGER, totp_step INTEGER NOT NULL DEFAULT 0 CHECK (totp_step >= 0), nav TEXT NOT NULL DEFAULT '{}'
    CHECK (json_valid(nav) AND json_type(nav) = 'object' AND length(nav) <= 4096)) STRICT;
CREATE TABLE workspace_members (
    workspace_id TEXT NOT NULL REFERENCES workspaces (id),
    user_id      TEXT NOT NULL REFERENCES users (id),
    role         TEXT NOT NULL CHECK (role IN ('owner', 'developer', 'observer')),
    permissions  TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(permissions) AND json_type(permissions) = 'array'),
    created      INTEGER NOT NULL,
    updated      INTEGER NOT NULL,
    PRIMARY KEY (workspace_id, user_id),
    CHECK (role = 'developer' OR permissions = '[]')
) STRICT, WITHOUT ROWID;
CREATE TABLE workspaces (
    id       TEXT PRIMARY KEY,
    name     TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
    slug     TEXT NOT NULL UNIQUE CHECK (
                 length(slug) BETWEEN 2 AND 40
                 AND slug NOT GLOB '*[^a-z0-9-]*'
                 AND slug NOT GLOB '-*' AND slug NOT GLOB '*-' AND slug NOT GLOB '*--*'),
    status   TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'suspended', 'deleted')),
    purge_at INTEGER,
    created  INTEGER NOT NULL,
    updated  INTEGER NOT NULL, allow_private_targets INTEGER NOT NULL DEFAULT 0
    CHECK (allow_private_targets IN (0, 1)), limit_channels INTEGER NOT NULL DEFAULT 10
    CHECK (limit_channels BETWEEN 0 AND 1000), purged_ms INTEGER, limit_servers INTEGER NOT NULL DEFAULT 10
    CHECK (limit_servers BETWEEN 0 AND 1000), limit_sites INTEGER NOT NULL DEFAULT 20
    CHECK (limit_sites BETWEEN 0 AND 1000), limit_ssl_targets INTEGER NOT NULL DEFAULT 20
    CHECK (limit_ssl_targets BETWEEN 0 AND 1000), limit_error_projects INTEGER NOT NULL DEFAULT 5
    CHECK (limit_error_projects BETWEEN 0 AND 1000), limit_backup_gb INTEGER NOT NULL DEFAULT 20
    CHECK (limit_backup_gb BETWEEN 0 AND 1000), limit_heartbeats INTEGER NOT NULL DEFAULT 20
    CHECK (limit_heartbeats BETWEEN 0 AND 1000), totp_required INTEGER NOT NULL DEFAULT 0 CHECK (totp_required IN (0, 1)), limit_emails_day INTEGER NOT NULL DEFAULT 100
    CHECK (limit_emails_day BETWEEN 0 AND 1000), allow_hub_storage INTEGER NOT NULL DEFAULT 0
    CHECK (allow_hub_storage IN (0, 1)), limit_status_pages INTEGER NOT NULL DEFAULT 1
    CHECK (limit_status_pages BETWEEN 0 AND 10),
    CHECK ((status = 'deleted') = (purge_at IS NOT NULL))
) STRICT;
CREATE TRIGGER audit_log_keep_365d BEFORE DELETE ON audit_log
WHEN OLD.ts_ms > (CAST(strftime('%s', 'now') AS INTEGER) - 365 * 86400) * 1000
BEGIN SELECT RAISE(ABORT, 'audit entries younger than 365 days cannot be deleted'); END;
CREATE TRIGGER audit_log_no_update BEFORE UPDATE ON audit_log
BEGIN SELECT RAISE(ABORT, 'audit_log is append-only'); END;
CREATE TRIGGER counters_no_delete BEFORE DELETE ON counters
BEGIN SELECT RAISE(ABORT, 'counters are never deleted'); END;
CREATE TRIGGER counters_only_grow BEFORE UPDATE OF value ON counters
WHEN NEW.value <= OLD.value BEGIN SELECT RAISE(ABORT, 'counters only grow'); END;
CREATE TRIGGER item_groups_workspace_immutable BEFORE UPDATE OF workspace_id ON item_groups
WHEN NEW.workspace_id IS NOT OLD.workspace_id BEGIN SELECT RAISE(ABORT, 'group workspace is immutable'); END;
CREATE TRIGGER servers_workspace_immutable BEFORE UPDATE OF workspace_id ON servers
WHEN NEW.workspace_id IS NOT OLD.workspace_id BEGIN SELECT RAISE(ABORT, 'server workspace is immutable'); END;
CREATE TRIGGER settings_no_delete BEFORE DELETE ON settings
BEGIN SELECT RAISE(ABORT, 'settings row is permanent'); END;
CREATE TRIGGER workspaces_no_delete BEFORE DELETE ON workspaces
BEGIN SELECT RAISE(ABORT, 'workspaces are never deleted'); END;
CREATE TRIGGER workspaces_slug_immutable BEFORE UPDATE OF slug ON workspaces
WHEN NEW.slug IS NOT OLD.slug BEGIN SELECT RAISE(ABORT, 'workspace slug is immutable'); END;
