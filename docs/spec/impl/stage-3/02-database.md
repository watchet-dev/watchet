# Stage 3 — Database

One migration, `internal/hub/db/migrations/0008_metrics.sql`, under the Stage 0 migration rules
([`../stage-0/02-database.md`](../stage-0/02-database.md#migrations)): forward-only, golden schema updated in the
same commit, pre-migration snapshot, upgrade test from a Stage 2 fixture.

## DDL

```sql
-- +goose Up
ALTER TABLE servers ADD COLUMN status TEXT NOT NULL DEFAULT 'pending'
    CHECK (status IN ('pending', 'online', 'offline'));
ALTER TABLE servers ADD COLUMN status_since_ms INTEGER;
ALTER TABLE servers ADD COLUMN last_sample_ms INTEGER;
ALTER TABLE servers ADD COLUMN grace_until_ms INTEGER;
ALTER TABLE servers ADD COLUMN docker_enabled INTEGER NOT NULL DEFAULT 0 CHECK (docker_enabled IN (0, 1));
ALTER TABLE servers ADD COLUMN docker_alert_removed INTEGER NOT NULL DEFAULT 0
    CHECK (docker_alert_removed IN (0, 1));
ALTER TABLE servers ADD COLUMN sample_interval_s INTEGER NOT NULL DEFAULT 10
    CHECK (sample_interval_s BETWEEN 5 AND 60);
ALTER TABLE servers ADD COLUMN send_interval_s INTEGER NOT NULL DEFAULT 30
    CHECK (send_interval_s BETWEEN 10 AND 300);
ALTER TABLE servers ADD COLUMN disk_interval_s INTEGER NOT NULL DEFAULT 60
    CHECK (disk_interval_s BETWEEN 10 AND 3600);
ALTER TABLE servers ADD COLUMN mounts_exclude TEXT NOT NULL DEFAULT '["/boot","/boot/*","/snap/*"]'
    CHECK (json_valid(mounts_exclude) AND json_type(mounts_exclude) = 'array'
           AND json_array_length(mounts_exclude) <= 20 AND length(CAST(mounts_exclude AS BLOB)) <= 2700);
ALTER TABLE servers ADD COLUMN nic_exclude TEXT NOT NULL DEFAULT '["lo","veth*","docker*","br-*"]'
    CHECK (json_valid(nic_exclude) AND json_type(nic_exclude) = 'array'
           AND json_array_length(nic_exclude) <= 20 AND length(CAST(nic_exclude AS BLOB)) <= 700);

CREATE TABLE metrics_raw (
    server_id  TEXT NOT NULL,
    ts         INTEGER NOT NULL,
    cpu        REAL,
    load1      REAL,
    load5      REAL,
    load15     REAL,
    mem_used   INTEGER,
    mem_total  INTEGER,
    mem_cached INTEGER,
    swap_used  INTEGER,
    swap_total INTEGER,
    net_rx     REAL,
    net_tx     REAL,
    disk_read  REAL,
    disk_write REAL,
    uptime_s   INTEGER,
    PRIMARY KEY (server_id, ts)
) STRICT, WITHOUT ROWID;

CREATE TABLE metrics_1m (
    server_id    TEXT NOT NULL,
    ts           INTEGER NOT NULL CHECK (ts % 60 = 0),
    cpu          REAL,
    cpu_max      REAL,
    load1        REAL,
    load5        REAL,
    load15       REAL,
    mem_used     INTEGER,
    mem_used_max INTEGER,
    mem_total    INTEGER,
    mem_cached   INTEGER,
    swap_used    INTEGER,
    swap_total   INTEGER,
    net_rx       REAL,
    net_tx       REAL,
    disk_read    REAL,
    disk_write   REAL,
    uptime_s     INTEGER,
    n            INTEGER NOT NULL CHECK (n >= 1),
    PRIMARY KEY (server_id, ts)
) STRICT, WITHOUT ROWID;

CREATE TABLE metrics_1h (
    server_id    TEXT NOT NULL,
    ts           INTEGER NOT NULL CHECK (ts % 3600 = 0),
    cpu          REAL,
    cpu_max      REAL,
    load1        REAL,
    load5        REAL,
    load15       REAL,
    mem_used     INTEGER,
    mem_used_max INTEGER,
    mem_total    INTEGER,
    mem_cached   INTEGER,
    swap_used    INTEGER,
    swap_total   INTEGER,
    net_rx       REAL,
    net_tx       REAL,
    disk_read    REAL,
    disk_write   REAL,
    uptime_s     INTEGER,
    n            INTEGER NOT NULL CHECK (n >= 1),
    PRIMARY KEY (server_id, ts)
) STRICT, WITHOUT ROWID;

CREATE TABLE disk_metrics_1m (
    server_id  TEXT NOT NULL,
    mount          TEXT NOT NULL CHECK (length(CAST(mount AS BLOB)) BETWEEN 1 AND 128),
    ts             INTEGER NOT NULL CHECK (ts % 60 = 0),
    used_sum       INTEGER NOT NULL CHECK (used_sum >= 0),
    avail_sum      INTEGER NOT NULL CHECK (avail_sum >= 0),
    total_max      INTEGER NOT NULL CHECK (total_max >= 0),
    pct_max        REAL NOT NULL CHECK (pct_max BETWEEN 0 AND 100),
    inodes_pct_max REAL CHECK (inodes_pct_max BETWEEN 0 AND 100),
    n              INTEGER NOT NULL CHECK (n >= 1),
    PRIMARY KEY (server_id, ts, mount)
) STRICT, WITHOUT ROWID;

CREATE TABLE disk_metrics_1h (
    server_id  TEXT NOT NULL,
    mount          TEXT NOT NULL CHECK (length(CAST(mount AS BLOB)) BETWEEN 1 AND 128),
    ts             INTEGER NOT NULL CHECK (ts % 3600 = 0),
    used_sum       INTEGER NOT NULL CHECK (used_sum >= 0),
    avail_sum      INTEGER NOT NULL CHECK (avail_sum >= 0),
    total_max      INTEGER NOT NULL CHECK (total_max >= 0),
    pct_max        REAL NOT NULL CHECK (pct_max BETWEEN 0 AND 100),
    inodes_pct_max REAL CHECK (inodes_pct_max BETWEEN 0 AND 100),
    n              INTEGER NOT NULL CHECK (n >= 1),
    PRIMARY KEY (server_id, ts, mount)
) STRICT, WITHOUT ROWID;

CREATE TABLE rollup_dirty (
    server_id TEXT NOT NULL,
    minute    INTEGER NOT NULL CHECK (minute % 60 = 0),
    PRIMARY KEY (server_id, minute)
) STRICT, WITHOUT ROWID;

CREATE TABLE metrics_state (
    id                INTEGER PRIMARY KEY CHECK (id = 1),
    minute_done       INTEGER NOT NULL CHECK (minute_done % 60 = 0),
    raw_pruned_before INTEGER NOT NULL CHECK (raw_pruned_before % 60 = 0)
) STRICT;
INSERT INTO metrics_state (id, minute_done, raw_pruned_before) VALUES (1, 0, 0);

CREATE TABLE server_containers (
    server_id     TEXT NOT NULL REFERENCES servers (id) ON DELETE CASCADE,
    name          TEXT NOT NULL CHECK (length(CAST(name AS BLOB)) BETWEEN 1 AND 128),
    image         TEXT NOT NULL DEFAULT '' CHECK (length(CAST(image AS BLOB)) <= 256),
    state         TEXT NOT NULL CHECK (state IN ('created', 'running', 'paused', 'restarting', 'removing',
                      'exited', 'dead', 'missing')),
    seen_running  INTEGER NOT NULL DEFAULT 0 CHECK (seen_running IN (0, 1)),
    down_since_ms INTEGER,
    updated_ms    INTEGER NOT NULL,
    gone_ms       INTEGER,                      -- migration 0043: a container that is gone, when it last ran (S3-CTR-7)
    PRIMARY KEY (server_id, name),
    CHECK (state <> 'missing' OR seen_running = 1)
) STRICT, WITHOUT ROWID;
```

The time-series tables have no foreign key to `servers` (a cascade would need an index on `server_id` alone);
the purge hook of `S3-MNT-3` deletes their rows by primary-key range in the delete transaction.
`ts` and `minute` are Unix seconds (a sample's `ts` is the agent's clock); every other time is Unix milliseconds of
the hub clock.

## Rules

- **S3-DB-0** WP-01 moves the hard-coded newest schema version in the existing migration tests
  (`internal/hub/db/migrate_test.go`, `test/acceptance/storage_test.go`) from 7 to 8.
- **S3-DB-1** Migration 0008 applies on a Stage 2 database (upgrade fixture with seed rows in every Stage 0–2
  table, including servers with tokens): seed rows survive, the new `servers` columns have their defaults (every
  existing server `pending`), `PRAGMA foreign_key_check` is empty, and the schema equals the updated golden file.
- **S3-DB-2** Every store function for these tables takes the server id together with its workspace id and
  checks the pair through `servers` (or filters by it), except the minute job, prune and purge, which work across
  servers by design; the Stage 0 cross-workspace test pattern (`S0-STORE-3`) covers every read route's store call.
- **S3-DB-3** The constraints hold: a minute row with `ts` not on a minute, an hour row not on an hour, `n` 0, a
  disk `pct_max` over 100, a mount of 129 bytes (also `/` followed by 64 two-byte `é`, 65 characters), a container
  name of 129 bytes in multibyte characters, a container state outside the list, a `missing` row with
  `seen_running` 0, a second `metrics_state` row, and the `servers` interval ranges are each rejected by SQLite
  (one test per constraint).
- **S3-DB-4** Only `internal/hub/hostmetrics` writes these tables and the `servers` columns of this migration (plus
  the migration and Block B's PATCH of the registered writable columns): an architecture test fails when another
  package's SQL names them.
- **S3-DB-5** Storage (`S3-7`), behind build tag `storagetest` (`make test-storage`, run by the implementer in
  WP-01 and recorded in the evidence file, not in every CI run): a fixture of 10 servers with 2 mounts each, written through the stores, holding 24 h
  of raw samples at 10 s, 7 days of minute rows and 365 days of hour rows; the test prints the `dbstat` pages per
  table and fails above 80 MB for `metrics_raw` + `metrics_1m` + `disk_metrics_1m` and above 50 MB for
  `metrics_1h` + `disk_metrics_1h`. These bounds replace the original estimate (≈ 28 MB + 13 MB/year), which
  left out the per-row cost of the 26-byte server id in every key and of SQLite page overhead (about 200 bytes per
  metrics row). The owner kept the text key (2026-12-05): an integer series id would save about 10–15 %.
- **S3-DB-7** Migration 0033 adds the temperature tiers, two empty tables with the rules of the disk tables (`S3-DB-2`…
  `S3-DB-4`); `temp_sum` and `temp_max` are thousandths of a degree:

  ```sql
  CREATE TABLE temp_metrics_1m (
      server_id TEXT NOT NULL,
      sensor    TEXT NOT NULL CHECK (length(CAST(sensor AS BLOB)) BETWEEN 1 AND 64),
      ts        INTEGER NOT NULL CHECK (ts % 60 = 0),
      kind      TEXT NOT NULL CHECK (kind IN ('cpu', 'disk', 'other')),
      temp_sum  INTEGER NOT NULL,
      temp_max  INTEGER NOT NULL CHECK (temp_max BETWEEN -100000 AND 200000),
      n         INTEGER NOT NULL CHECK (n >= 1),
      PRIMARY KEY (server_id, ts, sensor)
  ) STRICT, WITHOUT ROWID;
  ```

  `temp_metrics_1h` is the same with `ts % 3600 = 0`. `S3-DB-5` counts both tables with two sensors per server.
- **S3-DB-6** A self-backup restore needs no hook: the restored database is consistent, the minute loop resumes
  from its restored `minute_done` (`S3-ROL-3`), and latest cache and streaks start empty as after any start. Test:
  restore a backup taken while samples were arriving → the loop continues without missing or duplicate minute
  rows.
