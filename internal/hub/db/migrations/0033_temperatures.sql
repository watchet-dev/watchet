-- +goose Up
-- Temperature sensors of a server in thousandths of a degree Celsius (S3-DB-7).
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

CREATE TABLE temp_metrics_1h (
    server_id TEXT NOT NULL,
    sensor    TEXT NOT NULL CHECK (length(CAST(sensor AS BLOB)) BETWEEN 1 AND 64),
    ts        INTEGER NOT NULL CHECK (ts % 3600 = 0),
    kind      TEXT NOT NULL CHECK (kind IN ('cpu', 'disk', 'other')),
    temp_sum  INTEGER NOT NULL,
    temp_max  INTEGER NOT NULL CHECK (temp_max BETWEEN -100000 AND 200000),
    n         INTEGER NOT NULL CHECK (n >= 1),
    PRIMARY KEY (server_id, ts, sensor)
) STRICT, WITHOUT ROWID;
