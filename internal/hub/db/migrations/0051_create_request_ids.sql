-- +goose Up
-- The id a client gave the request that created the row (S0-HTTP-20): the same request again finds the first row
-- instead of adding a second one. A hub channel has no workspace; a deleted error project gives its id free.
ALTER TABLE sites ADD COLUMN rid TEXT CHECK (length(rid) BETWEEN 1 AND 64);
ALTER TABLE notification_channels ADD COLUMN rid TEXT CHECK (length(rid) BETWEEN 1 AND 64);
ALTER TABLE heartbeats ADD COLUMN rid TEXT CHECK (length(rid) BETWEEN 1 AND 64);
ALTER TABLE servers ADD COLUMN rid TEXT CHECK (length(rid) BETWEEN 1 AND 64);
ALTER TABLE error_projects ADD COLUMN rid TEXT CHECK (length(rid) BETWEEN 1 AND 64);
CREATE UNIQUE INDEX sites_rid ON sites (workspace_id, rid) WHERE rid IS NOT NULL;
CREATE UNIQUE INDEX notification_channels_rid ON notification_channels (coalesce(workspace_id, ''), rid) WHERE rid IS NOT NULL;
CREATE UNIQUE INDEX heartbeats_rid ON heartbeats (workspace_id, rid) WHERE rid IS NOT NULL;
CREATE UNIQUE INDEX servers_rid ON servers (workspace_id, rid) WHERE rid IS NOT NULL;
CREATE UNIQUE INDEX error_projects_rid ON error_projects (workspace_id, rid) WHERE rid IS NOT NULL AND deleted_ms IS NULL;
