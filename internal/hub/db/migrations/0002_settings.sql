-- +goose Up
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
INSERT INTO settings (id, created, updated)
VALUES ('global', CAST(strftime('%s', 'now') AS INTEGER) * 1000, CAST(strftime('%s', 'now') AS INTEGER) * 1000);
CREATE TRIGGER settings_no_delete BEFORE DELETE ON settings
BEGIN SELECT RAISE(ABORT, 'settings row is permanent'); END;

CREATE TABLE counters (
    name  TEXT PRIMARY KEY CHECK (length(name) BETWEEN 1 AND 64),
    value INTEGER NOT NULL CHECK (value >= 1)
) STRICT;
CREATE TRIGGER counters_only_grow BEFORE UPDATE OF value ON counters
WHEN NEW.value <= OLD.value BEGIN SELECT RAISE(ABORT, 'counters only grow'); END;
CREATE TRIGGER counters_no_delete BEFORE DELETE ON counters
BEGIN SELECT RAISE(ABORT, 'counters are never deleted'); END;
