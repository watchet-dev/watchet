-- +goose Up
-- Stage 21: public status pages, incident messages and scheduled uptime reports (S21-MIG-1).
ALTER TABLE workspaces ADD COLUMN limit_status_pages INTEGER NOT NULL DEFAULT 1
    CHECK (limit_status_pages BETWEEN 0 AND 10);

CREATE TABLE status_pages (
    id           TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL REFERENCES workspaces (id),
    slug         TEXT NOT NULL UNIQUE CHECK (length(slug) BETWEEN 3 AND 64 AND slug NOT GLOB '*[^a-z0-9-]*'),
    title        TEXT NOT NULL CHECK (length(title) BETWEEN 1 AND 80),
    intro        TEXT NOT NULL DEFAULT '' CHECK (length(intro) <= 500),
    lang         TEXT NOT NULL CHECK (lang IN ('en', 'ru')),
    time_zone    TEXT NOT NULL CHECK (length(time_zone) BETWEEN 1 AND 64),
    enabled      INTEGER NOT NULL DEFAULT 0 CHECK (enabled IN (0, 1)),
    indexed      INTEGER NOT NULL DEFAULT 0 CHECK (indexed IN (0, 1)),
    rid          TEXT CHECK (length(rid) BETWEEN 1 AND 64),
    created      INTEGER NOT NULL,
    updated      INTEGER NOT NULL,
    UNIQUE (workspace_id, rid)
) STRICT;
CREATE INDEX status_pages_workspace ON status_pages (workspace_id, created, id);

-- A deleted object leaves the page when it is read (S21-BLK-1).
CREATE TABLE status_page_items (
    page_id     TEXT NOT NULL REFERENCES status_pages (id) ON DELETE CASCADE,
    kind        TEXT NOT NULL CHECK (kind IN ('site', 'heartbeat', 'server', 'backup_job', 'error_project')),
    object_id   TEXT NOT NULL CHECK (length(object_id) BETWEEN 1 AND 64),
    position    INTEGER NOT NULL CHECK (position BETWEEN 0 AND 99),
    public_name TEXT NOT NULL DEFAULT '' CHECK (length(public_name) <= 80),
    metrics     TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(metrics) AND json_type(metrics) = 'array'),
    PRIMARY KEY (page_id, kind, object_id)
) STRICT, WITHOUT ROWID;

CREATE TABLE incident_messages (
    id           TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL REFERENCES workspaces (id),
    incident_id  TEXT NOT NULL REFERENCES incidents (id) ON DELETE CASCADE,
    text         TEXT NOT NULL CHECK (length(text) BETWEEN 1 AND 1000),
    rid          TEXT CHECK (length(rid) BETWEEN 1 AND 64),
    created      INTEGER NOT NULL,
    UNIQUE (workspace_id, rid)
) STRICT;
CREATE INDEX incident_messages_incident ON incident_messages (incident_id, created, id);

ALTER TABLE maintenance_windows ADD COLUMN public_text TEXT NOT NULL DEFAULT '' CHECK (length(public_text) <= 500);
ALTER TABLE maintenance_runs ADD COLUMN public_text TEXT NOT NULL DEFAULT '' CHECK (length(public_text) <= 500);

CREATE TABLE report_schedules (
    id           TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL REFERENCES workspaces (id),
    name         TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
    scope        TEXT NOT NULL CHECK (scope IN ('all', 'group', 'chosen')),
    group_id     TEXT REFERENCES item_groups (id) ON DELETE SET NULL,
    period       TEXT NOT NULL CHECK (period IN ('week', 'month')),
    hour         INTEGER NOT NULL CHECK (hour BETWEEN 0 AND 23),
    time_zone    TEXT NOT NULL CHECK (length(time_zone) BETWEEN 1 AND 64),
    lang         TEXT NOT NULL CHECK (lang IN ('en', 'ru')),
    form         TEXT NOT NULL CHECK (form IN ('full', 'summary')),
    next_ms      INTEGER NOT NULL,
    rid          TEXT CHECK (length(rid) BETWEEN 1 AND 64),
    created      INTEGER NOT NULL,
    updated      INTEGER NOT NULL,
    UNIQUE (workspace_id, rid),
    CHECK (scope = 'group' OR group_id IS NULL)
) STRICT;
CREATE INDEX report_schedules_next ON report_schedules (next_ms);
CREATE INDEX report_schedules_workspace ON report_schedules (workspace_id, created, id);
CREATE INDEX report_schedules_group ON report_schedules (group_id) WHERE group_id IS NOT NULL;

CREATE TABLE report_schedule_sites (
    schedule_id TEXT NOT NULL REFERENCES report_schedules (id) ON DELETE CASCADE,
    site_id     TEXT NOT NULL REFERENCES sites (id) ON DELETE CASCADE,
    PRIMARY KEY (schedule_id, site_id)
) STRICT, WITHOUT ROWID;
CREATE INDEX report_schedule_sites_site ON report_schedule_sites (site_id);

CREATE TABLE report_schedule_channels (
    schedule_id TEXT NOT NULL REFERENCES report_schedules (id) ON DELETE CASCADE,
    channel_id  TEXT NOT NULL REFERENCES notification_channels (id) ON DELETE CASCADE,
    PRIMARY KEY (schedule_id, channel_id)
) STRICT, WITHOUT ROWID;
CREATE INDEX report_schedule_channels_channel ON report_schedule_channels (channel_id);

-- A sent period keeps its figures for the retries of its deliveries. Each period goes out once (S21-SCH-2);
-- "Send now" is manual and may repeat one (S21-SCH-4).
CREATE TABLE report_sendings (
    id           TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL REFERENCES workspaces (id),
    schedule_id  TEXT NOT NULL,
    first_day    TEXT NOT NULL CHECK (length(first_day) = 10),
    last_day     TEXT NOT NULL CHECK (length(last_day) = 10),
    manual       INTEGER NOT NULL CHECK (manual IN (0, 1)),
    report       TEXT NOT NULL CHECK (json_valid(report)),
    rid          TEXT CHECK (length(rid) BETWEEN 1 AND 64),
    created      INTEGER NOT NULL,
    UNIQUE (workspace_id, rid)
) STRICT;
CREATE UNIQUE INDEX report_sendings_period ON report_sendings (schedule_id, first_day, last_day) WHERE manual = 0;
CREATE INDEX report_sendings_workspace ON report_sendings (workspace_id, created, id);
CREATE INDEX report_sendings_created ON report_sendings (created);

-- SQLite cannot alter a CHECK, so the delivery log is rebuilt to allow the event `report`. No table references it.
CREATE TABLE notifications_log_new (
    id              TEXT PRIMARY KEY,
    workspace_id    TEXT REFERENCES workspaces (id),
    incident_id     TEXT REFERENCES incidents (id) ON DELETE SET NULL,
    channel_id      TEXT REFERENCES notification_channels (id) ON DELETE SET NULL,
    event           TEXT NOT NULL CHECK (event IN ('opened', 'escalated', 'resolved', 'reminder', 'point',
                        'test', 'summary', 'report')),
    state           TEXT NOT NULL CHECK (state IN ('pending', 'sent', 'failed', 'skipped')),
    error           TEXT NOT NULL DEFAULT '' CHECK (length(error) <= 500),
    attempts        INTEGER NOT NULL DEFAULT 0 CHECK (attempts BETWEEN 0 AND 4),
    next_attempt_ms INTEGER,
    sent_ms         INTEGER,
    title           TEXT NOT NULL CHECK (length(title) BETWEEN 1 AND 200),
    body            TEXT NOT NULL CHECK (length(body) <= 4096),
    created         INTEGER NOT NULL,
    updated         INTEGER NOT NULL,
    ref             TEXT NOT NULL DEFAULT '' CHECK (length(ref) <= 64),
    report_id       TEXT REFERENCES report_sendings (id) ON DELETE SET NULL,
    CHECK ((state = 'pending') = (next_attempt_ms IS NOT NULL)),
    CHECK ((state = 'sent') = (sent_ms IS NOT NULL))
) STRICT;
INSERT INTO notifications_log_new (id, workspace_id, incident_id, channel_id, event, state, error, attempts,
    next_attempt_ms, sent_ms, title, body, created, updated, ref)
SELECT id, workspace_id, incident_id, channel_id, event, state, error, attempts,
    next_attempt_ms, sent_ms, title, body, created, updated, ref FROM notifications_log;
DROP TABLE notifications_log;
ALTER TABLE notifications_log_new RENAME TO notifications_log;
CREATE INDEX notifications_log_channel ON notifications_log (channel_id, created);
CREATE INDEX notifications_log_due ON notifications_log (next_attempt_ms) WHERE state = 'pending';
CREATE INDEX notifications_log_incident ON notifications_log (incident_id, channel_id, created, id);
CREATE INDEX notifications_log_workspace ON notifications_log (workspace_id, created DESC, id DESC);
CREATE INDEX notifications_log_report ON notifications_log (report_id) WHERE report_id IS NOT NULL;
