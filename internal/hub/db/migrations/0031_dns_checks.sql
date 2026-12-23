-- +goose NO TRANSACTION
-- +goose Up
-- Stage 22: DNS record checks (S22-MIG-1). SQLite cannot alter a CHECK, so sites is rebuilt to allow the type. Five
-- tables reference it with ON DELETE CASCADE: with foreign keys on, dropping the old table would delete their rows, and
-- the pragma that turns them off is ignored inside a transaction. So this migration runs outside Goose's transaction
-- and opens its own, as 0016 does.
PRAGMA foreign_keys = OFF;
BEGIN IMMEDIATE;
CREATE TABLE sites_new (
    id                   TEXT PRIMARY KEY,
    workspace_id         TEXT NOT NULL REFERENCES workspaces (id),
    type                 TEXT NOT NULL DEFAULT 'http' CHECK (type IN ('http', 'tcp', 'ping', 'dns')),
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
    group_id             TEXT REFERENCES item_groups (id) ON DELETE SET NULL,
    body_sealed          TEXT NOT NULL DEFAULT '',
    dns_type             TEXT NOT NULL DEFAULT ''
                             CHECK (dns_type IN ('', 'A', 'AAAA', 'CNAME', 'MX', 'TXT', 'NS', 'CAA')),
    dns_mode             TEXT NOT NULL DEFAULT '' CHECK (dns_mode IN ('', 'exact', 'contains', 'absent')),
    dns_records          TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(dns_records)
                             AND json_type(dns_records) = 'array' AND json_array_length(dns_records) <= 20
                             AND length(dns_records) <= 16384),
    dns_server           TEXT NOT NULL DEFAULT '' CHECK (length(dns_server) <= 270 AND dns_server = lower(dns_server)),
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
        AND check_ssl = 0 AND check_domain = 0)),
    -- S22-MIG-2: what a DNS check asks for and expects.
    CHECK (CASE type
        WHEN 'dns' THEN dns_type <> '' AND dns_mode <> '' AND (dns_mode = 'absent') = (json_array_length(dns_records) = 0)
        ELSE dns_type = '' AND dns_mode = '' AND dns_records = '[]' AND dns_server = '' END)
) STRICT;
INSERT INTO sites_new (id, workspace_id, type, name, url, host, port, method, body, headers, interval_s,
                       timeout_ms, expected_status, keyword, keyword_mode, follow_redirects, tls_skip_verify,
                       tags, fail_threshold, latency_threshold_ms, check_ssl, check_domain, paused,
                       muted_until_ms, config_rev, created, updated, group_id, body_sealed)
SELECT id, workspace_id, type, name, url, host, port, method, body, headers, interval_s, timeout_ms,
       expected_status, keyword, keyword_mode, follow_redirects, tls_skip_verify, tags, fail_threshold,
       latency_threshold_ms, check_ssl, check_domain, paused, muted_until_ms, config_rev, created, updated,
       group_id, body_sealed
FROM sites;
DROP TABLE sites;
ALTER TABLE sites_new RENAME TO sites;
CREATE INDEX sites_workspace ON sites (workspace_id, name, id);
CREATE INDEX sites_group ON sites (group_id);
-- The version row is written here too: a kill between this COMMIT and Goose's own row would otherwise leave a
-- database on which the migration cannot run again. Goose adds a second row, which it allows (S0-MIG-7).
INSERT INTO goose_db_version (version_id, is_applied) VALUES (31, 1);
COMMIT;
PRAGMA foreign_keys = ON;
