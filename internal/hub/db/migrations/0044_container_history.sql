-- +goose Up
-- CPU and memory history of Docker containers (S25-CH-1): off until a server turns it on.
ALTER TABLE servers ADD COLUMN docker_history INTEGER NOT NULL DEFAULT 0 CHECK (docker_history IN (0, 1));
ALTER TABLE settings ADD COLUMN retention_containers_1h_d INTEGER NOT NULL DEFAULT 30
    CHECK (retention_containers_1h_d BETWEEN 1 AND 3650);

CREATE TABLE container_metrics_1m (
    server_id TEXT NOT NULL,
    container TEXT NOT NULL CHECK (length(CAST(container AS BLOB)) BETWEEN 1 AND 128),
    ts        INTEGER NOT NULL CHECK (ts % 60 = 0),
    cpu_sum   REAL NOT NULL CHECK (cpu_sum >= 0),
    cpu_max   REAL NOT NULL CHECK (cpu_max BETWEEN 0 AND 100),
    cpu_n     INTEGER NOT NULL CHECK (cpu_n >= 0),
    mem_sum   INTEGER NOT NULL CHECK (mem_sum >= 0),
    mem_max   INTEGER NOT NULL CHECK (mem_max >= 0),
    mem_n     INTEGER NOT NULL CHECK (mem_n >= 0),
    PRIMARY KEY (server_id, ts, container),
    CHECK (cpu_n + mem_n >= 1)
) STRICT, WITHOUT ROWID;

CREATE TABLE container_metrics_1h (
    server_id TEXT NOT NULL,
    container TEXT NOT NULL CHECK (length(CAST(container AS BLOB)) BETWEEN 1 AND 128),
    ts        INTEGER NOT NULL CHECK (ts % 3600 = 0),
    cpu_sum   REAL NOT NULL CHECK (cpu_sum >= 0),
    cpu_max   REAL NOT NULL CHECK (cpu_max BETWEEN 0 AND 100),
    cpu_n     INTEGER NOT NULL CHECK (cpu_n >= 0),
    mem_sum   INTEGER NOT NULL CHECK (mem_sum >= 0),
    mem_max   INTEGER NOT NULL CHECK (mem_max >= 0),
    mem_n     INTEGER NOT NULL CHECK (mem_n >= 0),
    PRIMARY KEY (server_id, ts, container),
    CHECK (cpu_n + mem_n >= 1)
) STRICT, WITHOUT ROWID;
