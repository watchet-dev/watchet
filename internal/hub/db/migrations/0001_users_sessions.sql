-- +goose Up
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
CREATE INDEX sessions_user_active ON sessions (user_id) WHERE revoked_ms IS NULL;
CREATE INDEX sessions_expires ON sessions (expires_ms);
