-- +goose Up
-- Fans of a server in revolutions per minute (S25-FAN-3); 0 is a fan that stands still.
CREATE TABLE fan_metrics_1m (
    server_id TEXT NOT NULL,
    fan       TEXT NOT NULL CHECK (length(CAST(fan AS BLOB)) BETWEEN 1 AND 64),
    ts        INTEGER NOT NULL CHECK (ts % 60 = 0),
    rpm_sum   INTEGER NOT NULL CHECK (rpm_sum >= 0),
    rpm_max   INTEGER NOT NULL CHECK (rpm_max BETWEEN 0 AND 100000),
    n         INTEGER NOT NULL CHECK (n >= 1),
    PRIMARY KEY (server_id, ts, fan)
) STRICT, WITHOUT ROWID;

CREATE TABLE fan_metrics_1h (
    server_id TEXT NOT NULL,
    fan       TEXT NOT NULL CHECK (length(CAST(fan AS BLOB)) BETWEEN 1 AND 64),
    ts        INTEGER NOT NULL CHECK (ts % 3600 = 0),
    rpm_sum   INTEGER NOT NULL CHECK (rpm_sum >= 0),
    rpm_max   INTEGER NOT NULL CHECK (rpm_max BETWEEN 0 AND 100000),
    n         INTEGER NOT NULL CHECK (n >= 1),
    PRIMARY KEY (server_id, ts, fan)
) STRICT, WITHOUT ROWID;
