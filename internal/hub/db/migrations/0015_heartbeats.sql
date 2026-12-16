-- +goose Up
-- Stage 10: heartbeat monitors, their ping log and status log, the heartbeats quota and permission.
ALTER TABLE workspaces ADD COLUMN limit_heartbeats INTEGER NOT NULL DEFAULT 20
    CHECK (limit_heartbeats BETWEEN 0 AND 1000);

CREATE TABLE heartbeats (
    id               TEXT PRIMARY KEY,
    workspace_id     TEXT NOT NULL REFERENCES workspaces (id),
    name             TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
    schedule_kind    TEXT NOT NULL CHECK (schedule_kind IN ('period', 'cron')),
    period_s         INTEGER NOT NULL DEFAULT 0,
    cron             TEXT NOT NULL DEFAULT '' CHECK (length(cron) <= 100),
    time_zone        TEXT NOT NULL DEFAULT '' CHECK (length(time_zone) <= 64),
    grace_s          INTEGER NOT NULL CHECK (grace_s BETWEEN 60 AND 2678400),
    token_hash       BLOB NOT NULL UNIQUE CHECK (length(token_hash) = 32),
    token            TEXT NOT NULL,
    muted_until_ms   INTEGER,
    status           TEXT NOT NULL CHECK (status IN ('new', 'up', 'down', 'paused')),
    status_since_ms  INTEGER NOT NULL,
    anchor_ms        INTEGER NOT NULL,
    run_started_ms   INTEGER,
    deadline_ms      INTEGER,
    last_ping_ms     INTEGER,
    last_ping_kind   TEXT CHECK (last_ping_kind IN ('start', 'success', 'fail')),
    last_duration_ms INTEGER CHECK (last_duration_ms >= 0),
    created          INTEGER NOT NULL,
    updated          INTEGER NOT NULL,
    CHECK (CASE schedule_kind
        WHEN 'period' THEN period_s BETWEEN 60 AND 2678400 AND cron = '' AND time_zone = ''
        ELSE period_s = 0 AND cron <> '' AND time_zone <> '' END),
    CHECK ((last_ping_ms IS NULL) = (last_ping_kind IS NULL)),
    CHECK (status IN ('new', 'up') OR deadline_ms IS NULL),
    CHECK (status <> 'paused' OR run_started_ms IS NULL)
) STRICT;
CREATE INDEX heartbeats_workspace ON heartbeats (workspace_id, name, id);
CREATE INDEX heartbeats_deadline ON heartbeats (deadline_ms) WHERE deadline_ms IS NOT NULL;

CREATE TABLE heartbeat_pings (
    id           INTEGER PRIMARY KEY,
    heartbeat_id TEXT NOT NULL REFERENCES heartbeats (id) ON DELETE CASCADE,
    ts_ms        INTEGER NOT NULL,
    kind         TEXT NOT NULL CHECK (kind IN ('start', 'success', 'fail')),
    rid          TEXT NOT NULL DEFAULT '' CHECK (length(rid) <= 64),
    ip           TEXT NOT NULL DEFAULT '' CHECK (length(ip) <= 64),
    duration_ms  INTEGER CHECK (duration_ms >= 0),
    body         TEXT NOT NULL DEFAULT '' CHECK (length(CAST(body AS BLOB)) <= 500)
) STRICT;
CREATE INDEX heartbeat_pings_time ON heartbeat_pings (heartbeat_id, ts_ms, id);
CREATE INDEX heartbeat_pings_rid ON heartbeat_pings (heartbeat_id, rid, kind) WHERE rid <> '';

CREATE TABLE heartbeat_status_log (
    heartbeat_id TEXT NOT NULL REFERENCES heartbeats (id) ON DELETE CASCADE,
    ts_ms        INTEGER NOT NULL,
    status       TEXT NOT NULL CHECK (status IN ('new', 'up', 'down', 'paused')),
    PRIMARY KEY (heartbeat_id, ts_ms)
) STRICT, WITHOUT ROWID;

-- S10-PERM-1: whoever may manage sites may manage heartbeats. Keys stay in registry order, and
-- heartbeats.manage follows sites.manage there.
UPDATE workspace_members SET permissions = replace(permissions, '"sites.manage"', '"sites.manage","heartbeats.manage"')
WHERE role = 'developer' AND EXISTS (SELECT 1 FROM json_each(permissions) WHERE value = 'sites.manage');
UPDATE invites SET permissions = replace(permissions, '"sites.manage"', '"sites.manage","heartbeats.manage"')
WHERE role = 'developer' AND accepted_ms IS NULL AND revoked_ms IS NULL
  AND EXISTS (SELECT 1 FROM json_each(permissions) WHERE value = 'sites.manage');
