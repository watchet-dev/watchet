-- +goose Up
-- Stage 4: the hourly event counts and the last event of a project (S4-DB-7). They outlive its issues, so they are
-- kept next to the project. Issues deleted before the upgrade are missing from the counts.
CREATE TABLE error_project_counts_1h (
    project_id TEXT NOT NULL REFERENCES error_projects (id) ON DELETE CASCADE,
    ts         INTEGER NOT NULL CHECK (ts % 3600 = 0),
    n          INTEGER NOT NULL CHECK (n >= 1),
    PRIMARY KEY (project_id, ts)
) STRICT, WITHOUT ROWID;

INSERT INTO error_project_counts_1h (project_id, ts, n)
SELECT i.project_id, c.ts, sum(c.n) FROM error_counts_1h c JOIN error_issues i ON i.id = c.issue_id
GROUP BY i.project_id, c.ts;

ALTER TABLE error_projects ADD COLUMN last_event_ms INTEGER;

UPDATE error_projects SET last_event_ms =
    (SELECT max(i.last_received_ms) FROM error_issues i WHERE i.project_id = error_projects.id);
