-- +goose Up
-- Stage 9: the hub's own Telegram bot, the links that connect a chat to it, and the language and time zone of
-- every channel. The channel type stays 'telegram': a hub bot channel is told apart by its config.

ALTER TABLE settings ADD COLUMN telegram_bot_token TEXT NOT NULL DEFAULT '';
ALTER TABLE settings ADD COLUMN telegram_bot_username TEXT NOT NULL DEFAULT ''
    CHECK (length(telegram_bot_username) <= 64);

ALTER TABLE notification_channels ADD COLUMN lang TEXT NOT NULL DEFAULT 'en' CHECK (lang IN ('en', 'ru'));
ALTER TABLE notification_channels ADD COLUMN tz TEXT NOT NULL DEFAULT 'UTC' CHECK (length(tz) BETWEEN 1 AND 64);

-- One row per issued link; the code itself is never stored. channel_id has no foreign key: deleting the channel
-- must not be blocked by the short-lived link row.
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
CREATE INDEX telegram_links_expiry ON telegram_links (expires_ms);
