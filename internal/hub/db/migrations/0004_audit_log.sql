-- +goose Up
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
CREATE INDEX audit_log_workspace ON audit_log (workspace_id, id);
CREATE INDEX audit_log_ts ON audit_log (ts_ms);
CREATE TRIGGER audit_log_no_update BEFORE UPDATE ON audit_log
BEGIN SELECT RAISE(ABORT, 'audit_log is append-only'); END;
CREATE TRIGGER audit_log_keep_365d BEFORE DELETE ON audit_log
WHEN OLD.ts_ms > (CAST(strftime('%s', 'now') AS INTEGER) - 365 * 86400) * 1000
BEGIN SELECT RAISE(ABORT, 'audit entries younger than 365 days cannot be deleted'); END;
