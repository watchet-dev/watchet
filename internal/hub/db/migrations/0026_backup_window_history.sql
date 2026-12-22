-- +goose Up
-- Stage 5: the cleanup brake compares a maintenance window with those of the last weeks (S5-POL-5), so the size of
-- the repository at the start of each is kept. A window whose large cleanup was allowed says nothing about the next.
CREATE TABLE backup_windows (
    repo_id     TEXT NOT NULL REFERENCES backup_repos (id) ON DELETE CASCADE,
    command_id  TEXT NOT NULL,
    open_ms     INTEGER NOT NULL,
    start_bytes INTEGER NOT NULL CHECK (start_bytes >= 0),
    PRIMARY KEY (repo_id, command_id)
) STRICT, WITHOUT ROWID;

INSERT INTO backup_windows (repo_id, command_id, open_ms, start_bytes)
SELECT id, window_command_id, window_open_ms, window_start_bytes FROM backup_repos
WHERE window_command_id IS NOT NULL AND window_allowed = 0;

-- Stage 14: a repository whose purge began may lack files, so it is never used again (S14-STO-9).
ALTER TABLE backup_repos ADD COLUMN purge_started_ms INTEGER;
