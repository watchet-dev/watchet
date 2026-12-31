-- +goose Up
-- The conditions an HTTP check puts on the response (S23-MIG-1); stored checks have none.
ALTER TABLE sites ADD COLUMN conditions TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(conditions)
    AND json_type(conditions) = 'array' AND json_array_length(conditions) <= 10 AND length(conditions) <= 8192
    AND (type = 'http' OR conditions = '[]'));
