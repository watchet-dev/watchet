-- +goose Up
-- How a user arranged the sidebar: {"order": [...], "hidden": [...]}, {} for the standard menu (S0-NAV-3).
ALTER TABLE users ADD COLUMN nav TEXT NOT NULL DEFAULT '{}'
    CHECK (json_valid(nav) AND json_type(nav) = 'object' AND length(nav) <= 4096);
