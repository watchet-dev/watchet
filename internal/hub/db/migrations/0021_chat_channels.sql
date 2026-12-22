-- +goose NO TRANSACTION
-- +goose Up
-- Stage 16: Slack, Discord, Google Chat and Pushover channels, and the Telegram buttons. SQLite cannot alter a
-- CHECK, so notification_channels is rebuilt to allow the new types. alert_rule_channels references it with
-- ON DELETE CASCADE and notifications_log with ON DELETE SET NULL: with foreign keys on, dropping the old table
-- would change their rows, and the pragma that turns them off is ignored inside a transaction. So this migration
-- runs outside Goose's transaction and opens its own, as 0016 does.
PRAGMA foreign_keys = OFF;
BEGIN IMMEDIATE;
CREATE TABLE notification_channels_new (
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
) STRICT;
INSERT INTO notification_channels_new (id, workspace_id, name, type, enabled, is_default, config, last_status,
                                       last_error, last_sent_ms, created, updated, lang, tz)
SELECT id, workspace_id, name, type, enabled, is_default, config, last_status, last_error, last_sent_ms, created,
       updated, lang, tz
FROM notification_channels;
DROP TABLE notification_channels;
ALTER TABLE notification_channels_new RENAME TO notification_channels;
CREATE INDEX notification_channels_workspace ON notification_channels (workspace_id, created);

-- The ID the service gave a sent message, such as a Telegram message_id (S16-TG-1).
ALTER TABLE notifications_log ADD COLUMN ref TEXT NOT NULL DEFAULT '' CHECK (length(ref) <= 64);

-- The Telegram name of whoever acknowledged an incident with a button (S16-TG-3).
ALTER TABLE incidents ADD COLUMN acked_by TEXT NOT NULL DEFAULT '' CHECK (length(acked_by) <= 200);

-- Button presses handled in the last 24 hours, so a press delivered again changes nothing (S16-TG-6).
CREATE TABLE telegram_presses (
    id      TEXT PRIMARY KEY CHECK (length(id) BETWEEN 1 AND 64),
    created INTEGER NOT NULL
) STRICT, WITHOUT ROWID;
CREATE INDEX telegram_presses_created ON telegram_presses (created);
-- The version row is written here too: a kill between this COMMIT and Goose's own row would otherwise leave a
-- database on which the migration cannot run again. Goose adds a second row, which it allows (S0-MIG-7).
INSERT INTO goose_db_version (version_id, is_applied) VALUES (21, 1);
COMMIT;
PRAGMA foreign_keys = ON;
