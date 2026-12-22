-- +goose Up
-- The alert an issue still waits to send: '' for none, else its kind until an event passes the project's level and
-- environment filters (S4-ALR-7). Issues from before the upgrade have none.
ALTER TABLE error_issues ADD COLUMN pending_alert TEXT NOT NULL DEFAULT ''
    CHECK (pending_alert IN ('', 'error_new_issue', 'error_regression'));
