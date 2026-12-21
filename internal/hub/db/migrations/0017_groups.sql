-- +goose Up
-- Stage 17: groups of sites, standalone SSL targets, servers and heartbeat monitors (S17-MIG-1). Deleting a group
-- leaves its items without one.
CREATE TABLE item_groups (
    id           TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL REFERENCES workspaces (id),
    name         TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 60),
    created      INTEGER NOT NULL,
    updated      INTEGER NOT NULL,
    UNIQUE (workspace_id, name)
) STRICT;
CREATE TRIGGER item_groups_workspace_immutable BEFORE UPDATE OF workspace_id ON item_groups
WHEN NEW.workspace_id IS NOT OLD.workspace_id BEGIN SELECT RAISE(ABORT, 'group workspace is immutable'); END;

ALTER TABLE sites ADD COLUMN group_id TEXT REFERENCES item_groups (id) ON DELETE SET NULL;
ALTER TABLE ssl_targets ADD COLUMN group_id TEXT REFERENCES item_groups (id) ON DELETE SET NULL;
ALTER TABLE servers ADD COLUMN group_id TEXT REFERENCES item_groups (id) ON DELETE SET NULL;
ALTER TABLE heartbeats ADD COLUMN group_id TEXT REFERENCES item_groups (id) ON DELETE SET NULL;
CREATE INDEX sites_group ON sites (group_id);
CREATE INDEX ssl_targets_group ON ssl_targets (group_id);
CREATE INDEX servers_group ON servers (group_id);
CREATE INDEX heartbeats_group ON heartbeats (group_id);
