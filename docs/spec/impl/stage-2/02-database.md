# Stage 2 — Database

One migration, `internal/hub/db/migrations/0007_sites.sql`, under the Stage 0 migration rules
([`../stage-0/02-database.md`](../stage-0/02-database.md#migrations)): forward-only, golden schema updated in the
same commit, pre-migration snapshot, upgrade test from a Stage 1 Block B fixture.

## DDL

```sql
-- +goose Up
ALTER TABLE workspaces ADD COLUMN limit_sites INTEGER NOT NULL DEFAULT 20
    CHECK (limit_sites BETWEEN 0 AND 1000);
ALTER TABLE workspaces ADD COLUMN limit_ssl_targets INTEGER NOT NULL DEFAULT 20
    CHECK (limit_ssl_targets BETWEEN 0 AND 1000);

CREATE TABLE sites (
    id                   TEXT PRIMARY KEY,
    workspace_id         TEXT NOT NULL REFERENCES workspaces (id),
    name                 TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
    url                  TEXT NOT NULL CHECK (length(url) BETWEEN 8 AND 2048),
    method               TEXT NOT NULL DEFAULT 'GET' CHECK (method IN ('GET', 'HEAD', 'POST')),
    body                 TEXT NOT NULL DEFAULT '' CHECK (length(CAST(body AS BLOB)) <= 65536),
    headers              TEXT NOT NULL DEFAULT '' CHECK (length(headers) <= 32768),
    interval_s           INTEGER NOT NULL DEFAULT 60 CHECK (interval_s BETWEEN 30 AND 86400),
    timeout_ms           INTEGER NOT NULL DEFAULT 10000 CHECK (timeout_ms BETWEEN 1000 AND 60000),
    expected_status      TEXT NOT NULL DEFAULT '200-399' CHECK (length(expected_status) BETWEEN 3 AND 100),
    keyword              TEXT NOT NULL DEFAULT '' CHECK (length(CAST(keyword AS BLOB)) <= 200),
    keyword_mode         TEXT NOT NULL DEFAULT 'contains' CHECK (keyword_mode IN ('contains', 'not_contains')),
    follow_redirects     INTEGER NOT NULL DEFAULT 1 CHECK (follow_redirects IN (0, 1)),
    tls_skip_verify      INTEGER NOT NULL DEFAULT 0 CHECK (tls_skip_verify IN (0, 1)),
    tags                 TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(tags) AND json_type(tags) = 'array'
                             AND json_array_length(tags) <= 10 AND length(tags) <= 400),
    fail_threshold       INTEGER NOT NULL DEFAULT 2 CHECK (fail_threshold BETWEEN 1 AND 10),
    latency_threshold_ms INTEGER NOT NULL DEFAULT 0
                             CHECK (latency_threshold_ms = 0 OR latency_threshold_ms BETWEEN 100 AND 60000),
    check_ssl            INTEGER NOT NULL CHECK (check_ssl IN (0, 1)),
    paused               INTEGER NOT NULL DEFAULT 0 CHECK (paused IN (0, 1)),
    muted_until_ms       INTEGER,
    config_rev           INTEGER NOT NULL DEFAULT 1 CHECK (config_rev >= 1),
    created              INTEGER NOT NULL,
    updated              INTEGER NOT NULL,
    CHECK (timeout_ms < interval_s * 1000),
    CHECK (latency_threshold_ms <= timeout_ms),
    CHECK (method = 'POST' OR body = ''),
    CHECK (method <> 'HEAD' OR keyword = ''),
    CHECK (check_ssl = 0 OR (substr(url, 1, 8) = 'https://' AND tls_skip_verify = 0))
) STRICT;
CREATE INDEX sites_workspace ON sites (workspace_id, name, id);

CREATE TABLE site_state (
    site_id           TEXT PRIMARY KEY REFERENCES sites (id) ON DELETE CASCADE,
    status            TEXT NOT NULL CHECK (status IN ('unknown', 'up', 'down', 'degraded', 'paused')),
    status_since_ms   INTEGER NOT NULL,
    consecutive_fails INTEGER NOT NULL DEFAULT 0 CHECK (consecutive_fails >= 0),
    consecutive_slow  INTEGER NOT NULL DEFAULT 0 CHECK (consecutive_slow >= 0),
    last_check_ms     INTEGER,
    last_ok           INTEGER CHECK (last_ok IN (0, 1)),
    last_latency_ms   INTEGER,
    last_status_code  INTEGER,
    last_error        TEXT NOT NULL DEFAULT '' CHECK (length(last_error) <= 500),
    last_counted_ms   INTEGER,
    CHECK ((last_check_ms IS NULL) = (last_ok IS NULL))
) STRICT, WITHOUT ROWID;

CREATE TABLE site_status_log (
    site_id TEXT NOT NULL REFERENCES sites (id) ON DELETE CASCADE,
    ts_ms   INTEGER NOT NULL,
    status  TEXT NOT NULL CHECK (status IN ('unknown', 'up', 'down', 'degraded', 'paused')),
    PRIMARY KEY (site_id, ts_ms)
) STRICT, WITHOUT ROWID;

CREATE TABLE site_checks (
    site_id     TEXT NOT NULL REFERENCES sites (id) ON DELETE CASCADE,
    ts_ms       INTEGER NOT NULL,
    trigger     INTEGER NOT NULL CHECK (trigger BETWEEN 0 AND 3),
    interval_s  INTEGER NOT NULL CHECK (interval_s BETWEEN 30 AND 86400),
    ok          INTEGER NOT NULL CHECK (ok IN (0, 1)),
    status_code INTEGER NOT NULL DEFAULT 0 CHECK (status_code BETWEEN 0 AND 999),
    latency_ms  INTEGER NOT NULL CHECK (latency_ms >= 0),
    error       TEXT NOT NULL DEFAULT '' CHECK (length(error) <= 500),
    PRIMARY KEY (site_id, ts_ms)
) STRICT, WITHOUT ROWID;

CREATE TABLE site_checks_1h (
    site_id   TEXT NOT NULL REFERENCES sites (id) ON DELETE CASCADE,
    ts        INTEGER NOT NULL CHECK (ts % 3600 = 0),
    checks    INTEGER NOT NULL CHECK (checks >= 0),
    fails     INTEGER NOT NULL CHECK (fails BETWEEN 0 AND checks),
    avg_ms    INTEGER NOT NULL CHECK (avg_ms >= 0),
    p95_ms    INTEGER NOT NULL CHECK (p95_ms >= 0),
    max_ms    INTEGER NOT NULL CHECK (max_ms >= 0),
    down_s    INTEGER NOT NULL CHECK (down_s BETWEEN 0 AND 3600),
    paused_s  INTEGER NOT NULL CHECK (paused_s BETWEEN 0 AND 3600),
    unknown_s INTEGER NOT NULL CHECK (unknown_s BETWEEN 0 AND 3600),
    PRIMARY KEY (site_id, ts),
    CHECK (down_s + paused_s + unknown_s <= 3600)
) STRICT, WITHOUT ROWID;
-- migration 0011 (2026-12-09): ALTER TABLE site_checks_1h ADD COLUMN hist BLOB;  (S2-UP-5)

CREATE TABLE ssl_targets (
    id                     TEXT PRIMARY KEY,
    workspace_id           TEXT NOT NULL REFERENCES workspaces (id),
    host                   TEXT NOT NULL CHECK (length(host) BETWEEN 1 AND 253 AND host = lower(host)),
    port                   INTEGER NOT NULL DEFAULT 443 CHECK (port BETWEEN 1 AND 65535),
    enabled                INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
    auto_created           INTEGER NOT NULL CHECK (auto_created IN (0, 1)),
    rev                    INTEGER NOT NULL DEFAULT 1 CHECK (rev >= 1),
    muted_until_ms         INTEGER,
    consecutive_conn_fails INTEGER NOT NULL DEFAULT 0 CHECK (consecutive_conn_fails >= 0),
    issuer                 TEXT NOT NULL DEFAULT '' CHECK (length(issuer) <= 200),
    subject                TEXT NOT NULL DEFAULT '' CHECK (length(subject) <= 200),
    sans                   TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(sans) AND length(sans) <= 4096),
    serial                 TEXT NOT NULL DEFAULT '' CHECK (length(serial) <= 128),
    not_before_ms          INTEGER,
    not_after_ms           INTEGER,
    chain_valid            INTEGER CHECK (chain_valid IN (0, 1)),
    hostname_ok            INTEGER CHECK (hostname_ok IN (0, 1)),
    last_checked_ms        INTEGER,
    last_ok_ms             INTEGER,
    error                  TEXT NOT NULL DEFAULT '' CHECK (length(error) <= 500),
    created                INTEGER NOT NULL,
    updated                INTEGER NOT NULL,
    CHECK (auto_created = 0 OR muted_until_ms IS NULL)
) STRICT;
CREATE UNIQUE INDEX ssl_targets_key ON ssl_targets (workspace_id, host, port);

CREATE TABLE ssl_target_sites (
    ssl_target_id TEXT NOT NULL REFERENCES ssl_targets (id) ON DELETE CASCADE,
    site_id       TEXT NOT NULL REFERENCES sites (id) ON DELETE CASCADE,
    PRIMARY KEY (ssl_target_id, site_id)
) STRICT, WITHOUT ROWID;
CREATE UNIQUE INDEX ssl_target_sites_site ON ssl_target_sites (site_id);
```

`sans` is a JSON array of at most 100 names, each cut to 253 bytes, the whole cut to fit 4096 bytes by dropping
trailing names. `ssl_target_sites_site` is unique: a site links to at most one target.

## Rules

- **S2-DB-0** WP-01 moves the hard-coded newest schema version in the existing migration tests
  (`internal/hub/db/migrate_test.go`, `test/acceptance/storage_test.go`) from 6 to 7, and registers
  `sites.headers` in `app.RegisterSecrets`, so startup, restore and the key commands know the field.
- **S2-DB-1** Migration 0007 applies on a Block B database (upgrade fixture with seed rows in every Stage 0 and
  Stage 1 table): seed rows survive, the new workspace columns have their defaults, `PRAGMA foreign_key_check`
  is empty, and the schema equals the updated golden file.
- **S2-DB-2** `sites.headers` is registered with `secrets.RegisterField("sites", "headers")` and stored only as a
  secrets envelope with context (table, column, row id) of the JSON object `{name: value}`, or `''` when the site
  has no headers; a header value never reaches the DB, WAL or a self-backup in plaintext (extends the Stage 0
  canary test with a header value), and a self-backup restored with its key decrypts the headers again.
- **S2-DB-3** Every store function for these tables takes the workspace id and filters by it (directly, or through
  the parent `sites` / `ssl_targets` row for child tables); the Stage 0 cross-workspace test pattern (`S0-STORE-3`)
  covers each one.
- **S2-DB-4** Only `internal/hub/sites` writes these tables (plus the migration): an architecture test fails when
  another package's SQL names them.
- **S2-DB-5** Each create writes the `site_state` row (`unknown`, `status_since_ms` = now) and the first
  `site_status_log` row in the same transaction as the `sites` row.
- **S2-DB-6** The constraints hold: `timeout_ms ≥ interval_s × 1000`, a body on GET, a keyword on HEAD, `check_ssl`
  on an http URL or with `tls_skip_verify`, a second target for one `(workspace, host, port)`, a site linked to two
  targets, a muted auto-created target, and rollup seconds over 3600 are each rejected by SQLite (one test per
  constraint).
- **S2-DB-7** Storage (S2-4): a fixture of 20 sites with 7 days of raw checks at 60 s and 365 days of hourly rows,
  written through the stores, gives a database whose `site_checks` and `site_checks_1h` pages (`dbstat`) total at
  most 40 MB and 12 MB.
