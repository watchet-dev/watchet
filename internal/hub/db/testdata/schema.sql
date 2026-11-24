CREATE INDEX audit_log_ts ON audit_log (ts_ms);
CREATE INDEX audit_log_workspace ON audit_log (workspace_id, id);
CREATE UNIQUE INDEX invites_one_open ON invites (ifnull(workspace_id, ''), email)
WHERE accepted_ms IS NULL AND revoked_ms IS NULL;
CREATE INDEX invites_workspace ON invites (workspace_id, created_ms);
CREATE INDEX sessions_expires ON sessions (expires_ms);
CREATE INDEX sessions_user_active ON sessions (user_id) WHERE revoked_ms IS NULL;
CREATE INDEX workspace_members_user ON workspace_members (user_id);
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
) STRICT;
CREATE TABLE counters (
    name  TEXT PRIMARY KEY CHECK (length(name) BETWEEN 1 AND 64),
    value INTEGER NOT NULL CHECK (value >= 1)
) STRICT;
CREATE TABLE goose_db_version (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		version_id INTEGER NOT NULL,
		is_applied INTEGER NOT NULL,
		tstamp TIMESTAMP DEFAULT (datetime('now'))
	);
CREATE TABLE invites (
    id           TEXT PRIMARY KEY,
    workspace_id TEXT REFERENCES workspaces (id),
    email        TEXT NOT NULL CHECK (email = lower(trim(email)) AND length(email) BETWEEN 3 AND 254),
    role         TEXT NOT NULL CHECK (role IN ('admin', 'developer', 'observer')),
    token_hash   BLOB NOT NULL UNIQUE CHECK (length(token_hash) = 32),
    created_by   TEXT NOT NULL REFERENCES users (id),
    created_ms   INTEGER NOT NULL,
    expires_ms   INTEGER NOT NULL CHECK (expires_ms > created_ms),
    accepted_ms  INTEGER,
    accepted_by  TEXT REFERENCES users (id),
    revoked_ms   INTEGER,
    CHECK ((workspace_id IS NULL) = (role = 'admin')),
    CHECK ((accepted_ms IS NULL) = (accepted_by IS NULL)),
    CHECK (accepted_ms IS NULL OR revoked_ms IS NULL)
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
    updated               INTEGER NOT NULL,
    CHECK (ssl_crit_d < ssl_warn_d),
    CHECK (domain_crit_d < domain_warn_d)
) STRICT;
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
) STRICT;
CREATE TABLE workspace_members (
    workspace_id TEXT NOT NULL REFERENCES workspaces (id),
    user_id      TEXT NOT NULL REFERENCES users (id),
    role         TEXT NOT NULL CHECK (role IN ('developer', 'observer')),
    created      INTEGER NOT NULL,
    updated      INTEGER NOT NULL,
    PRIMARY KEY (workspace_id, user_id)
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
    updated  INTEGER NOT NULL,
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
CREATE TRIGGER settings_no_delete BEFORE DELETE ON settings
BEGIN SELECT RAISE(ABORT, 'settings row is permanent'); END;
CREATE TRIGGER workspaces_no_delete BEFORE DELETE ON workspaces
BEGIN SELECT RAISE(ABORT, 'workspaces are never deleted'); END;
CREATE TRIGGER workspaces_slug_immutable BEFORE UPDATE OF slug ON workspaces
WHEN NEW.slug IS NOT OLD.slug BEGIN SELECT RAISE(ABORT, 'workspace slug is immutable'); END;
