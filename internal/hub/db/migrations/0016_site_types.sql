-- +goose NO TRANSACTION
-- +goose Up
-- Stage 11: TCP and ping checks (S11-MIG-1). SQLite cannot alter a CHECK, so sites is rebuilt. Five tables
-- reference it with ON DELETE CASCADE: with foreign keys on, dropping the old table would delete their rows, and
-- the pragma that turns them off is ignored inside a transaction. So this migration runs outside Goose's
-- transaction and opens its own; Goose runs it on one connection. A failure leaves the transaction open and the
-- hub stops, which rolls it back.
PRAGMA foreign_keys = OFF;
BEGIN IMMEDIATE;
CREATE TABLE sites_new (
    id                   TEXT PRIMARY KEY,
    workspace_id         TEXT NOT NULL REFERENCES workspaces (id),
    type                 TEXT NOT NULL DEFAULT 'http' CHECK (type IN ('http', 'tcp', 'ping')),
    name                 TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
    url                  TEXT NOT NULL DEFAULT '' CHECK (length(url) <= 2048),
    host                 TEXT NOT NULL DEFAULT '' CHECK (length(host) <= 253 AND host = lower(host)),
    port                 INTEGER CHECK (port BETWEEN 1 AND 65535),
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
    check_domain         INTEGER NOT NULL DEFAULT 1 CHECK (check_domain IN (0, 1)),
    paused               INTEGER NOT NULL DEFAULT 0 CHECK (paused IN (0, 1)),
    muted_until_ms       INTEGER,
    config_rev           INTEGER NOT NULL DEFAULT 1 CHECK (config_rev >= 1),
    created              INTEGER NOT NULL,
    updated              INTEGER NOT NULL,
    CHECK (timeout_ms < interval_s * 1000),
    CHECK (latency_threshold_ms <= timeout_ms),
    CHECK (method = 'POST' OR body = ''),
    CHECK (method <> 'HEAD' OR keyword = ''),
    CHECK (check_ssl = 0 OR (substr(url, 1, 8) = 'https://' AND tls_skip_verify = 0)),
    -- S11-MIG-2: the target columns of each type.
    CHECK (CASE type
        WHEN 'http' THEN length(url) >= 8 AND host = '' AND port IS NULL
        WHEN 'tcp' THEN url = '' AND host <> '' AND port IS NOT NULL
        ELSE url = '' AND host <> '' AND port IS NULL END),
    CHECK (type = 'http' OR (method = 'GET' AND body = '' AND headers = '' AND keyword = '' AND tls_skip_verify = 0
        AND check_ssl = 0 AND check_domain = 0))
) STRICT;
INSERT INTO sites_new (id, workspace_id, type, name, url, method, body, headers, interval_s, timeout_ms,
                       expected_status, keyword, keyword_mode, follow_redirects, tls_skip_verify, tags, fail_threshold,
                       latency_threshold_ms, check_ssl, check_domain, paused, muted_until_ms, config_rev, created,
                       updated)
SELECT id, workspace_id, 'http', name, url, method, body, headers, interval_s, timeout_ms,
       expected_status, keyword, keyword_mode, follow_redirects, tls_skip_verify, tags, fail_threshold,
       latency_threshold_ms, check_ssl, check_domain, paused, muted_until_ms, config_rev, created, updated
FROM sites;
DROP TABLE sites;
ALTER TABLE sites_new RENAME TO sites;
CREATE INDEX sites_workspace ON sites (workspace_id, name, id);
COMMIT;
PRAGMA foreign_keys = ON;
