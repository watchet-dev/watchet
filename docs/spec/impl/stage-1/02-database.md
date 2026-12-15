# Stage 1 Block A — Database

One migration, `internal/hub/db/migrations/0005_alerting.sql`, under the Stage 0 migration rules
([`../stage-0/02-database.md`](../stage-0/02-database.md#migrations)): forward-only, golden schema updated in the
same commit, pre-migration snapshot, upgrade test from a Stage 0 fixture.

## DDL

```sql
-- +goose Up
ALTER TABLE workspaces ADD COLUMN allow_private_targets INTEGER NOT NULL DEFAULT 0
    CHECK (allow_private_targets IN (0, 1));
ALTER TABLE workspaces ADD COLUMN limit_channels INTEGER NOT NULL DEFAULT 10
    CHECK (limit_channels BETWEEN 0 AND 1000);
ALTER TABLE workspaces ADD COLUMN purged_ms INTEGER;

ALTER TABLE settings ADD COLUMN netcheck_targets TEXT NOT NULL DEFAULT '1.1.1.1:443,8.8.8.8:443,9.9.9.9:443'
    CHECK (length(netcheck_targets) <= 600);
ALTER TABLE settings ADD COLUMN retention_notifications_d INTEGER NOT NULL DEFAULT 90
    CHECK (retention_notifications_d BETWEEN 1 AND 3650);

CREATE TABLE notification_channels (
    id           TEXT PRIMARY KEY,
    workspace_id TEXT REFERENCES workspaces (id),
    name         TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
    type         TEXT NOT NULL CHECK (type IN ('telegram', 'ntfy', 'webhook', 'email')),
    enabled      INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
    is_default   INTEGER NOT NULL DEFAULT 1 CHECK (is_default IN (0, 1)),
    config       TEXT NOT NULL,
    last_status  TEXT NOT NULL DEFAULT '' CHECK (last_status IN ('', 'ok', 'failed')),
    last_error   TEXT NOT NULL DEFAULT '' CHECK (length(last_error) <= 500),
    last_sent_ms INTEGER,
    created      INTEGER NOT NULL,
    updated      INTEGER NOT NULL
) STRICT;
CREATE INDEX notification_channels_workspace ON notification_channels (workspace_id, created);

CREATE TABLE alert_rules (
    id           TEXT PRIMARY KEY,
    workspace_id TEXT REFERENCES workspaces (id),
    name         TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
    kind         TEXT NOT NULL CHECK (length(kind) BETWEEN 2 AND 64 AND kind NOT GLOB '*[^a-z0-9_]*'),
    target_type  TEXT NOT NULL CHECK (length(target_type) BETWEEN 2 AND 64
                     AND target_type NOT GLOB '*[^a-z0-9_]*'),
    target_id    TEXT NOT NULL DEFAULT '' CHECK (length(target_id) <= 64),
    threshold    REAL NOT NULL DEFAULT 0,
    duration_s   INTEGER NOT NULL DEFAULT 0 CHECK (duration_s BETWEEN 0 AND 86400),
    repeat_s     INTEGER NOT NULL DEFAULT 0 CHECK (repeat_s = 0 OR repeat_s BETWEEN 300 AND 604800),
    enabled      INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
    created      INTEGER NOT NULL,
    updated      INTEGER NOT NULL
) STRICT;
CREATE UNIQUE INDEX alert_rules_key ON alert_rules (ifnull(workspace_id, ''), kind, target_type, target_id);

CREATE TABLE alert_rule_channels (
    rule_id    TEXT NOT NULL REFERENCES alert_rules (id) ON DELETE CASCADE,
    channel_id TEXT NOT NULL REFERENCES notification_channels (id) ON DELETE CASCADE,
    PRIMARY KEY (rule_id, channel_id)
) STRICT, WITHOUT ROWID;
CREATE INDEX alert_rule_channels_channel ON alert_rule_channels (channel_id);

CREATE TABLE incidents (
    id               TEXT PRIMARY KEY,
    workspace_id     TEXT REFERENCES workspaces (id),
    source_type      TEXT NOT NULL CHECK (length(source_type) BETWEEN 2 AND 64),
    source_id        TEXT NOT NULL CHECK (length(source_id) BETWEEN 1 AND 64),
    detail_id        TEXT NOT NULL DEFAULT '' CHECK (length(detail_id) <= 128),
    source_name      TEXT NOT NULL DEFAULT '' CHECK (length(source_name) <= 200),
    kind             TEXT NOT NULL CHECK (length(kind) BETWEEN 2 AND 64),
    rule_id          TEXT REFERENCES alert_rules (id) ON DELETE SET NULL,
    severity         TEXT NOT NULL CHECK (severity IN ('info', 'warning', 'critical')),
    state            TEXT NOT NULL CHECK (state IN ('open', 'resolved')),
    point            INTEGER NOT NULL DEFAULT 0 CHECK (point IN (0, 1)),
    dedupe_key       TEXT NOT NULL CHECK (length(dedupe_key) <= 330),
    cause            TEXT NOT NULL DEFAULT '' CHECK (length(cause) <= 500),
    last_reason      TEXT NOT NULL DEFAULT '' CHECK (length(last_reason) <= 500),
    url              TEXT NOT NULL CHECK (length(url) BETWEEN 1 AND 500),
    value            REAL,
    started_ms       INTEGER NOT NULL,
    resolved_ms      INTEGER,
    last_seen_ms     INTEGER NOT NULL,
    last_notified_ms INTEGER,
    event_count      INTEGER NOT NULL DEFAULT 1 CHECK (event_count >= 1),
    acked            INTEGER NOT NULL DEFAULT 0 CHECK (acked IN (0, 1)),
    created          INTEGER NOT NULL,
    updated          INTEGER NOT NULL,
    CHECK ((workspace_id IS NULL) = (source_type = 'hub')),
    CHECK ((state = 'resolved') = (resolved_ms IS NOT NULL)),
    CHECK (point = 0 OR state = 'resolved')
) STRICT;
CREATE UNIQUE INDEX incidents_open ON incidents (dedupe_key) WHERE state = 'open';
CREATE INDEX incidents_workspace ON incidents (workspace_id, state, started_ms DESC);
CREATE INDEX incidents_source ON incidents (source_type, source_id, started_ms DESC);
CREATE INDEX incidents_resolved ON incidents (resolved_ms) WHERE state = 'resolved';

CREATE TABLE notifications_log (
    id              TEXT PRIMARY KEY,
    workspace_id    TEXT REFERENCES workspaces (id),
    incident_id     TEXT REFERENCES incidents (id) ON DELETE SET NULL,
    channel_id      TEXT REFERENCES notification_channels (id) ON DELETE SET NULL,
    event           TEXT NOT NULL CHECK (event IN ('opened', 'escalated', 'resolved', 'reminder', 'point',
                        'test', 'summary')),
    state           TEXT NOT NULL CHECK (state IN ('pending', 'sent', 'failed', 'skipped')),
    error           TEXT NOT NULL DEFAULT '' CHECK (length(error) <= 500),
    attempts        INTEGER NOT NULL DEFAULT 0 CHECK (attempts BETWEEN 0 AND 4),
    next_attempt_ms INTEGER,
    sent_ms         INTEGER,
    title           TEXT NOT NULL CHECK (length(title) BETWEEN 1 AND 200),
    body            TEXT NOT NULL CHECK (length(body) <= 4096),
    created         INTEGER NOT NULL,
    updated         INTEGER NOT NULL,
    CHECK ((state = 'pending') = (next_attempt_ms IS NOT NULL)),
    CHECK ((state = 'sent') = (sent_ms IS NOT NULL))
) STRICT;
CREATE INDEX notifications_log_due ON notifications_log (next_attempt_ms) WHERE state = 'pending';
CREATE INDEX notifications_log_workspace ON notifications_log (workspace_id, created DESC, id DESC);
CREATE INDEX notifications_log_incident ON notifications_log (incident_id, channel_id, created, id);
CREATE INDEX notifications_log_channel ON notifications_log (channel_id, created);

CREATE TABLE maintenance_state (
    task         TEXT PRIMARY KEY CHECK (length(task) BETWEEN 1 AND 64),
    watermark_ms INTEGER NOT NULL
) STRICT, WITHOUT ROWID;
```

## Rules

- **S1-DB-1** Migration 0005 applies on a Stage 0 database (upgrade fixture with seed rows in every Stage 0 table):
  seed rows survive, the new workspace columns have their defaults, `PRAGMA foreign_key_check` is empty, and the
  schema equals the updated golden file.
- **S1-DB-2** `notification_channels.config` is registered with `secrets.RegisterField` and stored only as a
  secrets envelope with context (table, column, row id); a plaintext token never reaches the DB, WAL or a
  self-backup (extends the Stage 0 canary test with a Telegram bot token).
- **S1-DB-3** Every store function for workspace rows of these tables takes the workspace id (NULL for hub-level
  rows, passed as `*string`) and filters by it; the Stage 0 cross-workspace test pattern (`S0-STORE-3`) covers
  each one.
- **S1-DB-4** `incidents` and `notifications_log` are written only by `alerting` and `notify` (plus
  `maintenance` for prune and purge): an architecture test fails when any other package's SQL names them.
- **S1-DB-5** Deleting a channel in the same transaction first sets its `pending` log rows to `skipped`
  (`channel_deleted`), then deletes the row (join rows cascade, log rows keep history with `channel_id` NULL).
- **S1-DB-6** The constraints hold: a second open incident for one `dedupe_key`, a hub incident with a workspace,
  a resolved incident without `resolved_ms`, a pending row without `next_attempt_ms`, and a second rule for one
  `(workspace, kind, target_type, target_id)` are each rejected by SQLite (one test per constraint).
