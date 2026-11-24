-- +goose Up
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
CREATE TRIGGER workspaces_slug_immutable BEFORE UPDATE OF slug ON workspaces
WHEN NEW.slug IS NOT OLD.slug BEGIN SELECT RAISE(ABORT, 'workspace slug is immutable'); END;
CREATE TRIGGER workspaces_no_delete BEFORE DELETE ON workspaces
BEGIN SELECT RAISE(ABORT, 'workspaces are never deleted'); END;

CREATE TABLE workspace_members (
    workspace_id TEXT NOT NULL REFERENCES workspaces (id),
    user_id      TEXT NOT NULL REFERENCES users (id),
    role         TEXT NOT NULL CHECK (role IN ('developer', 'observer')),
    created      INTEGER NOT NULL,
    updated      INTEGER NOT NULL,
    PRIMARY KEY (workspace_id, user_id)
) STRICT, WITHOUT ROWID;
CREATE INDEX workspace_members_user ON workspace_members (user_id);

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
CREATE UNIQUE INDEX invites_one_open ON invites (ifnull(workspace_id, ''), email)
WHERE accepted_ms IS NULL AND revoked_ms IS NULL;
CREATE INDEX invites_workspace ON invites (workspace_id, created_ms);
