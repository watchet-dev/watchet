-- +goose Up
-- Stage 15: the hub's SMTP settings for email channels, and the daily email limits of the hub and of each
-- workspace. Webhook, ntfy and email channels need no table change: notification_channels.type allows them.

ALTER TABLE settings ADD COLUMN smtp_host TEXT NOT NULL DEFAULT '' CHECK (length(smtp_host) <= 253);
ALTER TABLE settings ADD COLUMN smtp_port INTEGER NOT NULL DEFAULT 587 CHECK (smtp_port BETWEEN 1 AND 65535);
ALTER TABLE settings ADD COLUMN smtp_security TEXT NOT NULL DEFAULT 'starttls'
    CHECK (smtp_security IN ('starttls', 'tls'));
ALTER TABLE settings ADD COLUMN smtp_user TEXT NOT NULL DEFAULT '' CHECK (length(smtp_user) <= 254);
ALTER TABLE settings ADD COLUMN smtp_password TEXT NOT NULL DEFAULT '';
ALTER TABLE settings ADD COLUMN smtp_from TEXT NOT NULL DEFAULT '' CHECK (length(smtp_from) <= 254);
ALTER TABLE settings ADD COLUMN email_daily_limit INTEGER NOT NULL DEFAULT 300
    CHECK (email_daily_limit BETWEEN 0 AND 10000);

ALTER TABLE workspaces ADD COLUMN limit_emails_day INTEGER NOT NULL DEFAULT 100
    CHECK (limit_emails_day BETWEEN 0 AND 1000);

-- One row per email attempt, reserved before the hub connects and deleted when the attempt fails; rows older than
-- a day only matter for no limit and are pruned. workspace_id is NULL for the hub's own channels and has no foreign
-- key: a deleted workspace's emails still count against the hub for the rest of the day.
CREATE TABLE email_sends (
    id           TEXT PRIMARY KEY,
    workspace_id TEXT,
    recipients   INTEGER NOT NULL CHECK (recipients BETWEEN 1 AND 10),
    sent_ms      INTEGER NOT NULL
) STRICT;
CREATE INDEX email_sends_time ON email_sends (sent_ms);
CREATE INDEX email_sends_workspace ON email_sends (workspace_id, sent_ms);
