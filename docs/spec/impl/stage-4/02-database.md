# Stage 4: Database

One migration, `internal/hub/db/migrations/0009_errors.sql`, under the Stage 0 migration rules
([`../stage-0/02-database.md`](../stage-0/02-database.md#migrations)): forward-only, golden schema updated in the
same commit, pre-migration snapshot, upgrade test from a Stage 3 fixture.

## DDL

```sql
-- +goose Up
ALTER TABLE workspaces ADD COLUMN limit_error_projects INTEGER NOT NULL DEFAULT 5
    CHECK (limit_error_projects BETWEEN 0 AND 1000);

CREATE TABLE error_projects (
    id                    TEXT PRIMARY KEY,
    workspace_id          TEXT NOT NULL REFERENCES workspaces (id),
    int_id                INTEGER NOT NULL UNIQUE CHECK (int_id BETWEEN 1 AND 2147483647),
    name                  TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
    platform              TEXT NOT NULL DEFAULT 'other'
                              CHECK (platform IN ('laravel', 'php', 'javascript', 'node', 'python', 'go', 'other')),
    public_key            TEXT NOT NULL UNIQUE
                              CHECK (length(public_key) = 32 AND public_key NOT GLOB '*[^0-9a-f]*'),
    user_hash_key         TEXT NOT NULL,
    allowed_origins       TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(allowed_origins)
                              AND json_type(allowed_origins) = 'array' AND json_array_length(allowed_origins) <= 20
                              AND length(allowed_origins) <= 6000),
    rate_limit_per_min    INTEGER NOT NULL DEFAULT 60 CHECK (rate_limit_per_min BETWEEN 1 AND 600),
    retention_d           INTEGER NOT NULL DEFAULT 30 CHECK (retention_d BETWEEN 1 AND 90),
    storage_budget_mb     INTEGER NOT NULL DEFAULT 200 CHECK (storage_budget_mb BETWEEN 10 AND 1024),
    max_issues            INTEGER NOT NULL DEFAULT 1000 CHECK (max_issues BETWEEN 10 AND 10000),
    paused                INTEGER NOT NULL DEFAULT 0 CHECK (paused IN (0, 1)),
    muted_until_ms        INTEGER,
    scrub_enabled         INTEGER NOT NULL DEFAULT 1 CHECK (scrub_enabled IN (0, 1)),
    ip_mode               TEXT NOT NULL DEFAULT 'truncate' CHECK (ip_mode IN ('truncate', 'full', 'none')),
    keep_email            INTEGER NOT NULL DEFAULT 0 CHECK (keep_email IN (0, 1)),
    keep_extra            INTEGER NOT NULL DEFAULT 0 CHECK (keep_extra IN (0, 1)),
    alert_include_message INTEGER NOT NULL DEFAULT 0 CHECK (alert_include_message IN (0, 1)),
    min_alert_level       TEXT NOT NULL DEFAULT 'error'
                              CHECK (min_alert_level IN ('fatal', 'error', 'warning', 'info', 'debug')),
    alert_envs            TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(alert_envs) AND json_type(alert_envs) = 'array'
                              AND json_array_length(alert_envs) <= 10 AND length(alert_envs) <= 1000),
    stored_bytes          INTEGER NOT NULL DEFAULT 0 CHECK (stored_bytes >= 0),
    dropped_rate          INTEGER NOT NULL DEFAULT 0 CHECK (dropped_rate >= 0),
    dropped_size          INTEGER NOT NULL DEFAULT 0 CHECK (dropped_size >= 0),
    dropped_invalid       INTEGER NOT NULL DEFAULT 0 CHECK (dropped_invalid >= 0),
    dropped_flood         INTEGER NOT NULL DEFAULT 0 CHECK (dropped_flood >= 0),
    dropped_budget        INTEGER NOT NULL DEFAULT 0 CHECK (dropped_budget >= 0),
    digest_window_ms      INTEGER NOT NULL DEFAULT 0,
    digest_count          INTEGER NOT NULL DEFAULT 0 CHECK (digest_count >= 0),
    deleted_ms            INTEGER,
    created               INTEGER NOT NULL,
    updated               INTEGER NOT NULL
) STRICT;
CREATE INDEX error_projects_workspace ON error_projects (workspace_id, name, id);

CREATE TABLE error_issues (
    id                  TEXT PRIMARY KEY,
    project_id          TEXT NOT NULL REFERENCES error_projects (id),
    fingerprint         TEXT NOT NULL CHECK (length(fingerprint) = 64 AND fingerprint NOT GLOB '*[^0-9a-f]*'),
    grouping_version    INTEGER NOT NULL DEFAULT 1 CHECK (grouping_version >= 1),
    title               TEXT NOT NULL CHECK (length(CAST(title AS BLOB)) BETWEEN 1 AND 200),
    culprit             TEXT NOT NULL DEFAULT '' CHECK (length(CAST(culprit AS BLOB)) <= 200),
    level               TEXT NOT NULL CHECK (level IN ('fatal', 'error', 'warning', 'info', 'debug')),
    platform            TEXT NOT NULL CHECK (platform IN ('php', 'javascript', 'node', 'python', 'go', 'other')),
    status              TEXT NOT NULL DEFAULT 'unresolved' CHECK (status IN ('unresolved', 'resolved', 'ignored')),
    first_seen_ms       INTEGER NOT NULL,
    last_seen_ms        INTEGER NOT NULL,
    event_count         INTEGER NOT NULL DEFAULT 0 CHECK (event_count >= 0),
    user_count          INTEGER NOT NULL DEFAULT 0 CHECK (user_count BETWEEN 0 AND 1000),
    environments        TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(environments)
                            AND json_type(environments) = 'array' AND json_array_length(environments) <= 10),
    first_release       TEXT NOT NULL DEFAULT '' CHECK (length(CAST(first_release AS BLOB)) <= 200),
    last_release        TEXT NOT NULL DEFAULT '' CHECK (length(CAST(last_release AS BLOB)) <= 200),
    last_env            TEXT NOT NULL DEFAULT '' CHECK (length(CAST(last_env AS BLOB)) <= 200),
    resolved_ms         INTEGER,
    resolved_in_release TEXT CHECK (resolved_in_release IS NULL OR length(CAST(resolved_in_release AS BLOB))
                            BETWEEN 1 AND 200),
    ignored_until_ms    INTEGER,
    ignore_until_count  INTEGER CHECK (ignore_until_count IS NULL OR ignore_until_count >= 1),
    last_received_ms    INTEGER NOT NULL,
    regressed_ms        INTEGER,
    regression_count    INTEGER NOT NULL DEFAULT 0 CHECK (regression_count >= 0),
    created             INTEGER NOT NULL,
    updated             INTEGER NOT NULL,
    CHECK ((status = 'resolved') = (resolved_ms IS NOT NULL)),
    CHECK (status = 'resolved' OR resolved_in_release IS NULL),
    CHECK (status = 'ignored' OR (ignored_until_ms IS NULL AND ignore_until_count IS NULL)),
    CHECK (first_seen_ms <= last_seen_ms)
) STRICT;
CREATE UNIQUE INDEX error_issues_fingerprint ON error_issues (project_id, fingerprint);
CREATE INDEX error_issues_list ON error_issues (project_id, status, last_seen_ms DESC, id);
CREATE INDEX error_issues_received ON error_issues (project_id, last_received_ms);

CREATE TABLE error_events (
    project_id  TEXT NOT NULL,
    id          TEXT NOT NULL CHECK (length(id) = 32 AND id NOT GLOB '*[^0-9a-f]*'),
    issue_id    TEXT NOT NULL REFERENCES error_issues (id) ON DELETE CASCADE,
    ts_ms       INTEGER NOT NULL,
    received_ms INTEGER NOT NULL,
    level       TEXT NOT NULL CHECK (level IN ('fatal', 'error', 'warning', 'info', 'debug')),
    release     TEXT NOT NULL DEFAULT '' CHECK (length(CAST(release AS BLOB)) <= 200),
    environment TEXT NOT NULL DEFAULT '' CHECK (length(CAST(environment AS BLOB)) <= 200),
    message     TEXT NOT NULL DEFAULT '' CHECK (length(CAST(message AS BLOB)) <= 200),
    size        INTEGER NOT NULL CHECK (size BETWEEN 1 AND 66560),
    data        BLOB NOT NULL CHECK (length(data) = size),
    PRIMARY KEY (project_id, id)
) STRICT;
CREATE INDEX error_events_issue ON error_events (issue_id, ts_ms DESC, id DESC);
CREATE INDEX error_events_received ON error_events (project_id, received_ms);

CREATE TABLE error_event_ids (
    project_id  TEXT NOT NULL,
    event_id    TEXT NOT NULL,
    received_ms INTEGER NOT NULL,
    PRIMARY KEY (project_id, event_id)
) STRICT, WITHOUT ROWID;
CREATE INDEX error_event_ids_received ON error_event_ids (received_ms);

CREATE TABLE error_counts_1h (
    issue_id TEXT NOT NULL REFERENCES error_issues (id) ON DELETE CASCADE,
    ts       INTEGER NOT NULL CHECK (ts % 3600 = 0),
    n        INTEGER NOT NULL CHECK (n >= 1),
    PRIMARY KEY (issue_id, ts)
) STRICT, WITHOUT ROWID;

CREATE TABLE error_user_hashes (
    issue_id TEXT NOT NULL REFERENCES error_issues (id) ON DELETE CASCADE,
    h        BLOB NOT NULL CHECK (length(h) = 16),
    PRIMARY KEY (issue_id, h)
) STRICT, WITHOUT ROWID;
```

`error_issues.platform` keeps the event's platform (`S4-NRM-1`); `error_projects.platform` is the hint chosen at
create, which also allows `laravel`. `error_events.message` is the event's title (`S4-NRM-7`) for the event list.
`error_counts_1h.ts` is Unix seconds of the hour start; every other time is Unix milliseconds of the hub clock.
`error_issues.pending_alert` (migration `0028_error_pending_alert.sql`: `''`, `error_new_issue` or `error_regression`,
default `''`) is the alert an issue still waits to send (`S4-ALR-7`).
`error_projects.last_event_ms` and the table below (migration `0030_error_project_activity.sql`, `S4-DB-7`) hold a
project's activity; `last_event_ms` is NULL until the first event.

```sql
CREATE TABLE error_project_counts_1h (
    project_id TEXT NOT NULL REFERENCES error_projects (id) ON DELETE CASCADE,
    ts         INTEGER NOT NULL CHECK (ts % 3600 = 0),
    n          INTEGER NOT NULL CHECK (n >= 1),
    PRIMARY KEY (project_id, ts)
) STRICT, WITHOUT ROWID;
```

`error_events` and `error_event_ids` have no foreign key to `error_projects`: project rows are removed by the
maintenance task after their children (`S4-MNT-1`).

## Rules

- **S4-DB-0** WP-01 moves the hard-coded newest schema version in the existing migration tests
  (`internal/hub/db/migrate_test.go`, `test/acceptance/storage_test.go` and the backup manifest test) from 8 to 9,
  and the synthetic success and failure migrations to versions 10 and 11.
- **S4-DB-1** Migration 0009 applies on a Stage 3 database (upgrade fixture with seed rows in every Stage 0–3
  table): seed rows survive, every workspace gets `limit_error_projects` 5, `PRAGMA foreign_key_check` is empty, and
  the schema equals the updated golden file.
- **S4-DB-2** Every store function takes the project id together with its workspace id and checks the pair
  through `error_projects` (or filters by it), except ingest (which resolves the project by `int_id` first),
  maintenance and purge, which work across projects by design; issue and event reads also check that the issue
  belongs to the project. The Stage 0 cross-workspace test pattern (`S0-STORE-3`) covers every read route's store
  call.
- **S4-DB-3** The constraints hold: one test per constraint (a key with an upper-case letter, a fingerprint of 63
  characters, a title of 201 bytes in multibyte characters, a resolved issue without `resolved_ms`, an unresolved
  issue with `resolved_in_release`, an `ignored_until_ms` on an unresolved issue, a count row off the hour, a hash
  of 15 bytes, `data` of another length than `size`, each enum outside its list, each range at both ends).
- **S4-DB-4** Only `internal/hub/errtrack` writes these tables (plus the migration, and the Stage 1 limits route
  for `limit_error_projects`): an architecture test fails when another package's SQL names them.
- **S4-DB-5** Size bounds by construction, counting the burst and the prune lag (the hourly task runs at :05 and
  may take up to an hour more after a failed run): `error_event_ids` holds the accepted events of at most the last
  26 h, so at most 600 (burst) + 600 × 60 × 26 = 936 600 rows at the global rate; each issue holds at most 50
  events, at most `retention_d` × 24 + 2 count rows, at most 1000 user hashes and at most 100 releases (`S24-REL-2`); a
  project holds at most 1000 releases, at most
  `retention_d` × 24 + 2 rows in `error_project_counts_1h` and at most `max_issues` + 1 issues (the largest `max_issues` within retention, `S4-STO-7`). A test drives the stores on the
  fake clock at every cap up to the moment just before a prune, with the prune delayed by one run, and asserts the
  row counts never pass these bounds.
- **S4-DB-6** `user_hash_key` is registered with the secrets keyring through `app.RegisterSecrets`
  (`Keyring.RegisterField("error_projects", "user_hash_key")`, `S4-WIRE-1`), so it is sealed with the row id as
  context, covered by the start-up key check and the backup key inventory, and re-encrypted by the key CLI's
  rotation; a test runs the key CLI's status and rotation with an error project present. It holds 32 random bytes; it never leaves the hub and is never returned by a route.
- **S4-DB-7** Migration 0030 adds `error_project_counts_1h` and `error_projects.last_event_ms` and fills them from
  the issues that exist: each project's hourly counts are the sums over its issues, and its last event is the latest
  `last_received_ms` among them, NULL for a project without issues. The constraints of the table hold.
