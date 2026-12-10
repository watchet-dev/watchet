-- +goose Up
-- Stage 6: workspace owner, per-member permissions and invite kinds. SQLite cannot alter a CHECK, so both
-- tables are rebuilt. Nothing references either table, so the rename, copy and drop keep every foreign key.

ALTER TABLE workspace_members RENAME TO workspace_members_old;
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
-- Every existing developer keeps every permission (S6-MIG-1).
INSERT INTO workspace_members (workspace_id, user_id, role, permissions, created, updated)
SELECT workspace_id, user_id, role,
       CASE role WHEN 'developer' THEN '["members.remove","members.manage","invites.manage","servers.manage","servers.commands","sites.manage","errors.projects","errors.triage","alerts.manage","backups.manage","backups.restore"]'
                 ELSE '[]' END,
       created, updated
FROM workspace_members_old;
DROP TABLE workspace_members_old;
CREATE INDEX workspace_members_user ON workspace_members (user_id);
CREATE UNIQUE INDEX workspace_members_one_owner ON workspace_members (workspace_id) WHERE role = 'owner';
-- The earliest developer of each workspace becomes its owner (D-9).
UPDATE workspace_members SET role = 'owner', permissions = '[]'
WHERE role = 'developer' AND (workspace_id, user_id) IN (
    SELECT workspace_id, user_id FROM (
        SELECT workspace_id, user_id,
               row_number() OVER (PARTITION BY workspace_id ORDER BY created, user_id) AS n
        FROM workspace_members WHERE role = 'developer')
    WHERE n = 1);

-- Open hub admin invitations are revoked (D-13); accepted ones stay as history that no code accepts.
INSERT INTO audit_log (ts_ms, actor, action, target_type, target_id, meta)
SELECT CAST((julianday('now') - 2440587.5) * 86400000 AS INTEGER), 'system', 'invite.revoke', 'invite', id,
       json_object('email', email, 'role', role, 'reason', 'hub_admin_invite_removed')
FROM invites
WHERE workspace_id IS NULL AND accepted_ms IS NULL AND revoked_ms IS NULL;

ALTER TABLE invites RENAME TO invites_old;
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
INSERT INTO invites (id, kind, workspace_id, email, role, permissions, token_hash, created_by, created_ms, expires_ms,
                     accepted_ms, accepted_by, revoked_ms)
SELECT id, CASE WHEN workspace_id IS NULL THEN 'hub_admin_legacy' ELSE 'workspace' END, workspace_id, email, role,
       CASE role WHEN 'developer' THEN '["members.remove","members.manage","invites.manage","servers.manage","servers.commands","sites.manage","errors.projects","errors.triage","alerts.manage","backups.manage"]'
                 ELSE '[]' END,
       token_hash, created_by, created_ms, expires_ms, accepted_ms, accepted_by,
       CASE WHEN workspace_id IS NULL AND accepted_ms IS NULL AND revoked_ms IS NULL
            THEN CAST((julianday('now') - 2440587.5) * 86400000 AS INTEGER) ELSE revoked_ms END
FROM invites_old;
DROP TABLE invites_old;
CREATE UNIQUE INDEX invites_one_open ON invites (ifnull(workspace_id, ''), email)
WHERE accepted_ms IS NULL AND revoked_ms IS NULL;
CREATE INDEX invites_workspace ON invites (workspace_id, created_ms);
