-- +goose Up
-- The sweep of unanswered commands runs every 5 s: it reads the unfinished ones, not the whole history.
CREATE INDEX agent_commands_active ON agent_commands (state) WHERE finished_ms IS NULL;
