-- +goose Up
-- When the last alert about a spike of the issue was opened: at most one in six hours.
ALTER TABLE error_issues ADD COLUMN last_spike_alert_ms INTEGER;
