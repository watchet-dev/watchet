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
    PRIMARY KEY (server_id, name),
    CHECK (state <> 'missing' OR seen_running = 1)
) STRICT, WITHOUT ROWID;
