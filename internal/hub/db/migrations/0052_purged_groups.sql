-- +goose Up
-- The purge of a deleted workspace left its groups behind (S1-MNT-4). It deletes them now; these are the ones of
-- workspaces purged before.
DELETE FROM item_groups WHERE workspace_id IN (SELECT id FROM workspaces WHERE purged_ms IS NOT NULL);
