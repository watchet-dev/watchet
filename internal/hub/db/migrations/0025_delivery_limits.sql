-- +goose Up
-- When a message of the incident first reached a channel, NULL while none did (S1-DSH-3).
ALTER TABLE incidents ADD COLUMN delivered_ms INTEGER;
-- A message whose delivery rows are pruned already counts as delivered.
UPDATE incidents SET delivered_ms = last_notified_ms
WHERE last_notified_ms IS NOT NULL AND (
    EXISTS (SELECT 1 FROM notifications_log n WHERE n.incident_id = incidents.id AND n.state = 'sent')
    OR NOT EXISTS (SELECT 1 FROM notifications_log n WHERE n.incident_id = incidents.id)
);

-- The object an email was about, as "type:id", '' for a test or a summary (S15-LIM-4).
ALTER TABLE email_sends ADD COLUMN source TEXT NOT NULL DEFAULT '';
