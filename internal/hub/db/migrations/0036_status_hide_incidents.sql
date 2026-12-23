-- +goose Up
-- A status page may leave its incidents out (S21-INC-3); stored pages go on showing them.
ALTER TABLE status_pages ADD COLUMN hide_incidents INTEGER NOT NULL DEFAULT 0 CHECK (hide_incidents IN (0, 1));
