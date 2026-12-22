-- +goose Up
-- Who added a notification channel, so that removing the member can offer to turn their channels off (S0-MEM-6). The
-- audit log knows it for channels added before; NULL when its row is already pruned.
ALTER TABLE notification_channels ADD COLUMN created_by TEXT REFERENCES users (id);
UPDATE notification_channels SET created_by = (
    SELECT u.id FROM audit_log a JOIN users u ON u.id = a.actor
    WHERE a.workspace_id IS notification_channels.workspace_id AND a.action = 'channel.create'
      AND a.target_id = notification_channels.id
    ORDER BY a.id LIMIT 1);
