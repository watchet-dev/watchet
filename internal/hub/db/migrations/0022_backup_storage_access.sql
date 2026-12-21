-- +goose Up
-- Stage 14: a workspace's own bucket has a name shown instead of its address (buckets stored before take the
-- bucket's name, cut to 60 characters), and hub admins decide which workspaces may keep dumps in hub storage: off
-- for new workspaces, on for the workspaces that exist, so their backups go on.

ALTER TABLE backup_targets ADD COLUMN name TEXT NOT NULL DEFAULT '' CHECK (length(name) <= 60);
UPDATE backup_targets SET name = substr(bucket, 1, 60) WHERE kind = 'bucket';
ALTER TABLE workspaces ADD COLUMN allow_hub_storage INTEGER NOT NULL DEFAULT 0
    CHECK (allow_hub_storage IN (0, 1));
UPDATE workspaces SET allow_hub_storage = 1;
