-- +goose Up
-- Tokens that scripts sign in with (Stage 26). A token dies with the membership it belongs to: a removed member and a
-- purged workspace take their tokens along.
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
CREATE INDEX api_tokens_member ON api_tokens (workspace_id, user_id);
CREATE INDEX api_tokens_user ON api_tokens (user_id);

-- The name of the token an action was made with, empty for the interface (S26-AUD-1).
ALTER TABLE audit_log ADD COLUMN token_name TEXT NOT NULL DEFAULT '';
