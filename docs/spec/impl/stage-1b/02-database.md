# Stage 1 Block B — Database

One migration, `internal/hub/db/migrations/0006_agents.sql`, under the Stage 0 migration rules
([`../stage-0/02-database.md`](../stage-0/02-database.md#migrations)): forward-only, golden schema updated in the
same commit, pre-migration snapshot, upgrade test from a Block A fixture.

## DDL

```sql
-- +goose Up
ALTER TABLE workspaces ADD COLUMN limit_servers INTEGER NOT NULL DEFAULT 10
    CHECK (limit_servers BETWEEN 0 AND 1000);

ALTER TABLE settings ADD COLUMN agent_min_version TEXT NOT NULL DEFAULT ''
    CHECK (length(agent_min_version) <= 32);
ALTER TABLE settings ADD COLUMN retention_commands_d INTEGER NOT NULL DEFAULT 30
    CHECK (retention_commands_d BETWEEN 1 AND 3650);

CREATE TABLE servers (
    id                TEXT PRIMARY KEY,
    workspace_id      TEXT NOT NULL REFERENCES workspaces (id),
    name              TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
    tags              TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(tags) AND json_type(tags) = 'array'
                          AND json_array_length(tags) <= 10 AND length(tags) <= 400),
    muted_until_ms    INTEGER,
    token_hash        BLOB UNIQUE CHECK (token_hash IS NULL OR length(token_hash) = 32),
    token_prefix      TEXT NOT NULL DEFAULT '' CHECK (length(token_prefix) IN (0, 12)),
    token_gen         INTEGER NOT NULL DEFAULT 0 CHECK (token_gen >= 0),
    enroll_code_hash  BLOB UNIQUE CHECK (enroll_code_hash IS NULL OR length(enroll_code_hash) = 32),
    enroll_expires_ms INTEGER,
    enrolled_ms       INTEGER,
    connected         INTEGER NOT NULL DEFAULT 0 CHECK (connected IN (0, 1)),
    session_id        TEXT CHECK (session_id IS NULL OR length(session_id) = 26),
    connected_ms      INTEGER,
    last_seen_ms      INTEGER,
    agent_version     TEXT NOT NULL DEFAULT '' CHECK (length(agent_version) <= 32),
    host_info         TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(host_info) AND length(host_info) <= 8192),
    capabilities      TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(capabilities) AND length(capabilities) <= 1024),
    created           INTEGER NOT NULL,
    updated           INTEGER NOT NULL,
    CHECK ((enroll_code_hash IS NULL) = (enroll_expires_ms IS NULL)),
    CHECK ((token_hash IS NULL) = (token_prefix = '')),
    CHECK (connected = 0 OR (session_id IS NOT NULL AND token_hash IS NOT NULL))
) STRICT;
CREATE INDEX servers_workspace ON servers (workspace_id, name, id);
CREATE TRIGGER servers_workspace_immutable BEFORE UPDATE OF workspace_id ON servers
WHEN NEW.workspace_id IS NOT OLD.workspace_id BEGIN SELECT RAISE(ABORT, 'server workspace is immutable'); END;

CREATE TABLE agent_commands (
    id               TEXT PRIMARY KEY CHECK (length(id) = 26),
    server_id        TEXT NOT NULL REFERENCES servers (id) ON DELETE CASCADE,
    name             TEXT NOT NULL CHECK (length(name) BETWEEN 3 AND 65),
    args             TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(args) AND length(args) <= 65536),
    state            TEXT NOT NULL CHECK (state IN ('pending', 'sent', 'acked', 'done', 'failed',
                         'outcome_unknown')),
    timeout_s        INTEGER NOT NULL CHECK (timeout_s BETWEEN 1 AND 86400),
    redeliver        INTEGER NOT NULL DEFAULT 0 CHECK (redeliver IN (0, 1)),
    until_ms         INTEGER,
    result           TEXT CHECK (result IS NULL OR (json_valid(result) AND length(result) <= 65536)),
    error            TEXT NOT NULL DEFAULT '' CHECK (length(error) <= 500),
    created          INTEGER NOT NULL,
    sent_ms          INTEGER,
    acked_ms         INTEGER,
    last_progress_ms INTEGER,
    finished_ms      INTEGER,
    CHECK (until_ms IS NULL OR redeliver = 1),
    CHECK ((state IN ('done', 'failed', 'outcome_unknown')) = (finished_ms IS NOT NULL))
) STRICT;
CREATE INDEX agent_commands_server ON agent_commands (server_id, state);
CREATE INDEX agent_commands_recent ON agent_commands (server_id, created DESC, id DESC);
CREATE INDEX agent_commands_finished ON agent_commands (finished_ms) WHERE finished_ms IS NOT NULL;
```

## Rules

- **S1-DB-7** Migration 0006 applies on a Block A database (upgrade fixture with seed rows in every Stage 0 and
  Block A table): seed rows survive, `limit_servers` and the settings columns have their defaults, `PRAGMA
  foreign_key_check` is empty, and the schema equals the updated golden file.
- **S1-DB-8** Every store function for `servers` and `agent_commands` takes the workspace id (commands: through a
  join on `servers.workspace_id`) or the authenticated `Peer`, and filters by it; the Stage 0 cross-workspace test
  pattern (`S0-STORE-3`) covers each one.
- **S1-DB-9** `servers.token_hash`, `token_gen`, `enroll_code_hash`, `session_id` and `connected` are written only by
  `servers` and `gateway`; `agent_commands` only by `gateway` (plus `maintenance` prune and the server delete
  cascade). An architecture test fails when any other package's SQL names them.
- **S1-DB-10** The constraints hold: a second row with one `token_hash`; a code hash without an expiry; a
  connected row without a session; a `workspace_id` change; `until_ms` without `redeliver`; a final state without
  `finished_ms` — each rejected by SQLite (one test per constraint).
- **S1-DB-11** No token, code or their hashes appear in any API response (except the code in the create and rotate
  responses and the token in the enroll response), log line, audit meta or self-backup
  manifest; the hashes are stored only as 32-byte BLOBs (extends the Stage 0 canary test, `S1-A16`).
