-- +goose Up
-- gone_ms is set on a container that is gone from its server: when it last ran (S3-CTR-7). The row is hidden.
ALTER TABLE server_containers ADD COLUMN gone_ms INTEGER;
