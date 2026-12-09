-- +goose Up
ALTER TABLE site_checks_1h ADD COLUMN hist BLOB;

ALTER TABLE backup_jobs ADD COLUMN label TEXT
    CHECK (label IS NULL OR (length(label) BETWEEN 1 AND 80 AND label = trim(label)));
