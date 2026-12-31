-- +goose Up
-- The releases a project's errors came from, and those each issue occurred in. Only the newest events of an issue are
-- stored, so neither can be read from the events.
CREATE TABLE error_releases (
    project_id    TEXT NOT NULL REFERENCES error_projects (id) ON DELETE CASCADE,
    release       TEXT NOT NULL CHECK (length(CAST(release AS BLOB)) BETWEEN 1 AND 200),
    first_seen_ms INTEGER NOT NULL,
    last_seen_ms  INTEGER NOT NULL,
    PRIMARY KEY (project_id, release),
    CHECK (first_seen_ms <= last_seen_ms)
) STRICT, WITHOUT ROWID;

CREATE TABLE error_issue_releases (
    issue_id     TEXT NOT NULL REFERENCES error_issues (id) ON DELETE CASCADE,
    release      TEXT NOT NULL CHECK (length(CAST(release AS BLOB)) BETWEEN 1 AND 200),
    last_seen_ms INTEGER NOT NULL,
    PRIMARY KEY (issue_id, release)
) STRICT, WITHOUT ROWID;

-- What is known of the past: the stored events and the first and last release of each issue.
INSERT INTO error_issue_releases (issue_id, release, last_seen_ms)
SELECT issue_id, release, max(seen_ms) FROM (
    SELECT issue_id, release, received_ms AS seen_ms FROM error_events WHERE release <> ''
    UNION ALL
    SELECT id, first_release, min(created, last_received_ms) FROM error_issues WHERE first_release <> ''
    UNION ALL
    SELECT id, last_release, last_received_ms FROM error_issues WHERE last_release <> ''
) GROUP BY issue_id, release;

INSERT INTO error_releases (project_id, release, first_seen_ms, last_seen_ms)
SELECT project_id, release, min(seen_ms), max(seen_ms) FROM (
    SELECT i.project_id, e.release, e.received_ms AS seen_ms FROM error_events e
    JOIN error_issues i ON i.id = e.issue_id WHERE e.release <> ''
    UNION ALL
    SELECT project_id, first_release, min(created, last_received_ms) FROM error_issues WHERE first_release <> ''
    UNION ALL
    SELECT project_id, last_release, last_received_ms FROM error_issues WHERE last_release <> ''
) GROUP BY project_id, release;

DELETE FROM error_releases WHERE (project_id, release) IN (
    SELECT project_id, release FROM (
        SELECT project_id, release, row_number() OVER (PARTITION BY project_id ORDER BY last_seen_ms DESC, release) AS n
        FROM error_releases
    ) WHERE n > 1000
);
