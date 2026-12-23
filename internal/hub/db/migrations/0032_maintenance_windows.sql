-- +goose Up
-- Stage 20: maintenance windows, their runs, and the downtime inside them (S20-MIG-1).
CREATE TABLE maintenance_windows (
    id            TEXT PRIMARY KEY,
    workspace_id  TEXT NOT NULL REFERENCES workspaces (id),
    name          TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
    repeat        TEXT NOT NULL CHECK (repeat IN ('once', 'daily', 'weekly', 'monthly')),
    start_local   TEXT NOT NULL CHECK (length(start_local) = 16),
    time_zone     TEXT NOT NULL CHECK (length(time_zone) BETWEEN 1 AND 64),
    duration_min  INTEGER NOT NULL CHECK (duration_min BETWEEN 1 AND 10080),
    weekdays      TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(weekdays)),
    until_date    TEXT CHECK (length(until_date) = 10),
    all_objects   INTEGER NOT NULL CHECK (all_objects IN (0, 1)),
    next_start_ms INTEGER,
    rid           TEXT CHECK (length(rid) BETWEEN 1 AND 64),
    created       INTEGER NOT NULL,
    updated       INTEGER NOT NULL,
    UNIQUE (workspace_id, rid)
) STRICT;
CREATE INDEX maintenance_windows_next ON maintenance_windows (next_start_ms) WHERE next_start_ms IS NOT NULL;

CREATE TABLE maintenance_window_items (
    window_id   TEXT NOT NULL REFERENCES maintenance_windows (id) ON DELETE CASCADE,
    object_type TEXT NOT NULL CHECK (object_type IN ('site', 'server', 'heartbeat', 'group')),
    object_id   TEXT NOT NULL CHECK (length(object_id) BETWEEN 1 AND 64),
    PRIMARY KEY (window_id, object_type, object_id)
) STRICT, WITHOUT ROWID;

-- window_id is no foreign key: runs that started outlive their window (S20-RUN-4).
CREATE TABLE maintenance_runs (
    id           TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL REFERENCES workspaces (id),
    window_id    TEXT NOT NULL,
    name         TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
    all_objects  INTEGER NOT NULL CHECK (all_objects IN (0, 1)),
    start_ms     INTEGER NOT NULL,
    end_ms       INTEGER NOT NULL,
    CHECK (end_ms >= start_ms),
    UNIQUE (window_id, start_ms)
) STRICT;
CREATE INDEX maintenance_runs_workspace ON maintenance_runs (workspace_id, end_ms, id);

CREATE TABLE maintenance_run_items (
    run_id      TEXT NOT NULL REFERENCES maintenance_runs (id) ON DELETE CASCADE,
    object_type TEXT NOT NULL CHECK (object_type IN ('site', 'ssl', 'server', 'heartbeat')),
    object_id   TEXT NOT NULL CHECK (length(object_id) BETWEEN 1 AND 64),
    PRIMARY KEY (run_id, object_type, object_id)
) STRICT, WITHOUT ROWID;

-- Downtime inside a run, apart from down_s (S20-UP-1).
ALTER TABLE site_checks_1h ADD COLUMN maint_s INTEGER NOT NULL DEFAULT 0 CHECK (maint_s BETWEEN 0 AND 3600);
CREATE INDEX incidents_held ON incidents (id) WHERE held <> '';
