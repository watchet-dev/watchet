# Stage 0 — Database

One SQLite file `<dir>/watchet.db` (O-3), driver `modernc.org/sqlite`, WAL mode, one writer connection, a small
read pool. All SQL lives in `internal/hub/db` and store files (`S0-ARCH-2`).

## Connections and pragmas

| Connection | Count | DSN / pragmas |
|---|---|---|
| Writer | 1 | `_txlock=immediate`, `journal_mode=WAL`, `synchronous=FULL`, `foreign_keys=ON`, `busy_timeout=5000`, `journal_size_limit=67108864`, `wal_autocheckpoint=1000`, `trusted_schema=OFF`, `cache_size=-8000` |
| Read pool | `MaxOpen=4`, `MaxIdle=2` | `query_only=ON`, `foreign_keys=ON`, `busy_timeout=5000`, `trusted_schema=OFF`, `cache_size=-2000` |
| Snapshot | 1, opened per `VACUUM INTO`, closed after | `busy_timeout=5000`, not `query_only` |

On a new file, before the first table: `PRAGMA auto_vacuum=INCREMENTAL` (Stage 1 maintenance runs
`incremental_vacuum`). Page size stays the default 4096. `mmap_size` stays 0 (memory budget).

## Package API (`internal/hub/db`)

```go
type Options struct {
    Path         string
    Clock        clock.Clock
    Log          *slog.Logger
    ReadConns    int           // default 4
    QueueNormal  int           // default 1024
    QueueLow     int           // default 256
    WaitDefault  time.Duration // default 5s: longest wait in the queue when ctx has no deadline
    SlowTx       time.Duration // default 250ms: transactions longer than this are logged at warn
    MinFreeBytes uint64        // from WATCHET_MIN_FREE_MB
}

func Open(ctx context.Context, o Options) (*DB, error)                      // opens and sets pragmas; does not migrate
func (d *DB) Migrate(ctx context.Context, snapshotDir, binVersion string) (MigrateResult, error)
func (d *DB) Write(ctx context.Context, fn func(tx *Tx) error) error         // normal priority
func (d *DB) WriteLow(ctx context.Context, fn func(tx *Tx) error) error      // low priority (background work)
func (d *DB) WriteGrowth(ctx context.Context, fn func(tx *Tx) error) error   // WriteLow, refused on a low disk (S0-DB-18)
func (d *DB) Reader() Querier                                                // the read pool
func (d *DB) Snapshot(ctx context.Context, dstPath string) error             // VACUUM INTO on a snapshot connection
func (d *DB) DiskLow() bool
func (d *DB) Stats() Stats
func (d *DB) Close(ctx context.Context) error

type Querier interface {
    QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
    QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

type Tx struct{ /* wraps *sql.Tx; implements Querier */ }
func (t *Tx) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
func (t *Tx) AfterCommit(f func())
func (t *Tx) Now() time.Time // clock time taken once when the transaction began
func (t *Tx) Context() context.Context // derived from the caller's; carries the in-writer mark; use it for all work inside fn

func NewBatcher[T any](d *DB, o BatcherOptions, write func(tx *Tx, rows []T) error) *Batcher[T]
type BatcherOptions struct { Name string; FlushEvery time.Duration; MaxRows, QueueCap int; Low bool }
func (b *Batcher[T]) Add(row T, done func(error)) error // done may be nil
func (b *Batcher[T]) Start(ctx context.Context)
func (b *Batcher[T]) Stop(ctx context.Context) error

func NewID(c clock.Clock) string                       // ULID, 26 chars, crypto/rand monotonic entropy
func WithOp(ctx context.Context, op string) context.Context // label for stats and slow-tx logs

var ErrBusy, ErrClosed, ErrNested, ErrDiskLow, ErrPanic, ErrNotFound error
```

Store functions take a `Querier` for reads (so they work on the read pool and inside a write transaction) and a
`*Tx` for writes.

## Writer

- **S0-DB-1** All writes go through one connection and run one at a time. `fn` runs inside `BEGIN IMMEDIATE`;
  `nil` → `COMMIT`; an error → `ROLLBACK` and the same error is returned (`errors.Is` works on it).
- **S0-DB-2** A panic inside `fn` rolls back, is logged with its stack, and `Write` returns an error wrapping
  `ErrPanic`; the writer keeps serving (next write succeeds).
- **S0-DB-3** `Write` or `WriteLow` called with `tx.Context()` (or a context derived from it) inside `fn` — a
  nested write — returns `ErrNested` at once instead of deadlocking (test with a 1 s timeout). Code inside `fn`
  uses `tx.Context()`, never the outer context.
- **S0-DB-4** A full queue returns `ErrBusy` at once, per priority (`QueueNormal`, `QueueLow`); `fn` never runs.
- **S0-DB-5** A write waits in the queue until its context deadline, or `WaitDefault` when the context has none;
  on expiry it returns the context error and `fn` never runs. Once `fn` runs, `tx.Context()` is bound to the
  caller's context; cancellation during `fn` rolls back.
- **S0-DB-6** Low-priority writes run only while no normal write is queued; each priority is FIFO. Test: with the
  writer blocked, queue L1, N1, N2 → run order N1, N2, L1.
- **S0-DB-7** `AfterCommit` callbacks run only after a successful `COMMIT`, in registration order, in the caller's
  goroutine before `Write` returns; never after a rollback. A panicking callback is recovered and logged, the
  remaining callbacks still run, and `Write` returns `nil` (the data is committed).
- **S0-DB-8** `Write` returns `nil` only after `COMMIT` returned with `synchronous=FULL` (O-8). Proven end to end
  by `S0-A8` (kill -9 under load, every acknowledged write survives).
- **S0-DB-9** `Tx.Now()` returns the same instant for the whole transaction; stores use it for every timestamp
  they write.
- **S0-DB-10** `Close` runs the writes already queued, refuses new ones with `ErrClosed`, flushes nothing it does
  not own (batchers are stopped by their owners first), then runs `PRAGMA wal_checkpoint(TRUNCATE)` and closes
  every connection.
- **S0-DB-11** `Stats` reports queue depth per priority, commits, rollbacks, busy rejections, and transaction
  duration count/sum/max; a transaction longer than `SlowTx` is logged at warn with its op label and duration.
- **S0-DB-12** A write statement on `Reader()` fails (`query_only`), and the read pool never holds more than
  `ReadConns` connections (test with 20 concurrent readers).
- **S0-DB-13** Another process (the CLI) can write while the hub runs: both use `busy_timeout=5000`; a CLI write
  under hub write load succeeds (acceptance `S0-A12`).

## Batcher

- **S0-DB-14** Rows are flushed in one transaction when `MaxRows` are queued or `FlushEvery` has passed since the
  oldest queued row (fake clock), whichever comes first.
  A batcher may also have a limit on weight: a batch then ends before the row that would take its weight over it, and
  a row heavier than the limit is written alone.
- **S0-DB-15** `done(nil)` is called for every row after its commit. When the batch transaction fails, each row of
  the batch is retried once in its own transaction; rows that fail again get `done(err)`; no row is written twice
  (test: 10 rows with one row violating a constraint → 9 rows stored, one `done(err)`).
- **S0-DB-16** A full queue (`QueueCap`) makes `Add` return `ErrBusy`; the row is not queued and `done` is not
  called.
- **S0-DB-17** `Stop` flushes the queued rows before returning; `Add` after `Stop` returns `ErrClosed`.

## Disk and WAL limits

- **S0-DB-18** Job `disk_check` (every 30 s) reads the free bytes of the data dir's filesystem (`statfs`). Below
  `WATCHET_MIN_FREE_MB`: health component `disk` fails with detail `free <n> MB < <min> MB`, `WriteGrowth` and
  batchers with `Growth` return `ErrDiskLow` without queueing, self-backups refuse to start. `WriteGrowth` is only for
  new data the hub can do without (error events, replayed metrics). `Write` and `WriteLow` go on: an admin can sign in
  and act, and pruning, purges, missed-backup detection, command timeouts, held alerts and reminders do not wait for
  free space (owner, 2026-12-31). The state clears when free space is ≥ the minimum + 10 % (hysteresis). Tested with an injected
  `statfs` func.
- **S0-DB-19** The WAL is capped by `journal_size_limit` (64 MiB) after checkpoints. When the `-wal` file exceeds
  256 MiB, a warning is logged at most once per hour with its size (a sign of a reader holding a snapshot).
- **S0-DB-20** Every read runs with a context deadline: requests carry the router's 15 s deadline, jobs their own
  timeout; store code never uses `context.Background()` (grep in the reviewer checklist) `[review]`.
- **S0-DB-22** No statement reads a table that keeps growing (history, samples, logs, deliveries) whole, or a
  workspace's whole part of it, unless `internal/archtest` lists it with a reason. The test asks SQLite for the plan of
  every SQL literal of the hub on an empty migrated database; a partial index counts as read in part. Statements put
  together at run time are not seen.
- **S0-DB-21** A newly created DB has `PRAGMA auto_vacuum` = 2 (incremental) and `journal_mode` = `wal`.

Writer limits are defaults, measured later: the combined Pi load profile (Stages 2–3) may change
`QueueNormal`, `QueueLow` and `SlowTx` with an owner decision.

## Migrations

goose v3 Provider API with the embedded `migrations/*.sql`, dialect `sqlite3`, one transaction per migration,
version table `goose_db_version`. A migration that must turn foreign keys off to rebuild a table runs outside
goose's transaction and opens its own (S0-MIG-7). Files `NNNN_<what>.sql`, `-- +goose Up` only: forward-only,
rollback = restore the pre-migration snapshot. Go migrations only when data must be transformed.

- **S0-MIG-1** On an empty file all migrations apply, `PRAGMA foreign_key_check` returns no rows, and the schema
  equals the golden file `internal/hub/db/testdata/schema.sql` (every `sqlite_schema` row except internal ones,
  sorted by type and name). Adding a migration means updating the golden file in the same commit.
- **S0-MIG-2** With pending migrations and a DB version > 0, the hub writes `<dir>/pre-<binVersion>-from-v<dbVersion>.db`
  with `VACUUM INTO` before applying them. The image is written to `.<name>.tmp` in the same directory, synced
  and renamed into place, so the final name never holds a partial copy; a temporary file left by a crash is
  removed and the snapshot retaken. An existing file of the final name is kept, not overwritten (a retried
  upgrade must not replace the original snapshot). Once the schema is current, the snapshots of every version get
  the time they were taken into their names (`pre-<binVersion>-from-v<dbVersion>-<UTC>.db`), so a second upgrade to the
  same version after a rollback takes a snapshot of its own, also when the first one failed. Then only the 3 newest `pre-*.db`
  files are kept; a failure of either is logged at warn and retried on the next start, never a start
  failure (`pre-restore-*.db` files are never removed by it).
- **S0-MIG-3** A failing migration exits 1; the log names the failed file and the snapshot path; the DB stays at
  the last migration that succeeded (test with an injected failing migration).
- **S0-MIG-4** A DB whose version is higher than the binary's newest migration is refused (exit 1, message names
  both versions) and nothing is written to it.
- **S0-MIG-5** Released migrations never change: `internal/hub/db/migrations/released.sha256` lists the SHA-256 of
  every migration shipped in a release tag (empty until v0.1.0; the release checklist appends), and a test fails
  when a listed file differs.
- **S0-MIG-6** Upgrade test: a fixture data dir at the previous version (until v0.1.0: migrations up to N-1 plus
  seed rows; from v0.1.0 on: `testdata/upgrade/<version>/` copied from the release) is upgraded by the binary,
  seed rows survive, and a forced failure leaves the snapshot and exits 1.
- **S0-MIG-7** A process killed at any moment of a migration can start again. Goose records a
  `-- +goose NO TRANSACTION` migration in a statement of its own after the migration's `COMMIT`, so such a migration
  inserts its version into `goose_db_version` as the last statement of its own transaction; the second row that
  goose adds changes nothing, since every reader of the table takes the highest or any applied row. `0016`, released
  without that row, can run twice instead. A test reruns every migration of this kind without goose's row.

### DDL

The four Stage 0 migrations, verbatim. `STRICT` tables everywhere (types enforced, PostgreSQL-ready). Time columns
follow the overview: `created`/`updated`/`purge_at` are unix ms; other integer time columns end in `_ms`.
Relation columns are named `<field>_id` (`user` is reserved in PostgreSQL).

`0001_users_sessions.sql`

```sql
-- +goose Up
CREATE TABLE users (
    id            TEXT PRIMARY KEY,
    email         TEXT NOT NULL UNIQUE
                  CHECK (email = lower(trim(email)) AND length(email) BETWEEN 3 AND 254 AND email LIKE '%_@_%'),
    password_hash TEXT NOT NULL CHECK (password_hash LIKE '$argon2id$%'),
    name          TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
    tz            TEXT NOT NULL DEFAULT 'UTC' CHECK (length(tz) BETWEEN 1 AND 64),
    lang          TEXT NOT NULL DEFAULT 'en' CHECK (lang IN ('en', 'ru')),
    is_admin      INTEGER NOT NULL DEFAULT 0 CHECK (is_admin IN (0, 1)),
    disabled      INTEGER NOT NULL DEFAULT 0 CHECK (disabled IN (0, 1)),
    created       INTEGER NOT NULL,
    updated       INTEGER NOT NULL
) STRICT;

CREATE TABLE sessions (
    id              TEXT PRIMARY KEY,
    user_id         TEXT NOT NULL REFERENCES users (id),
    token_hash      BLOB NOT NULL UNIQUE CHECK (length(token_hash) = 32),
    created_ms      INTEGER NOT NULL,
    last_seen_ms    INTEGER NOT NULL,
    idle_expires_ms INTEGER NOT NULL,
    expires_ms      INTEGER NOT NULL,
    ip              TEXT NOT NULL DEFAULT '' CHECK (length(ip) <= 45),
    user_agent      TEXT NOT NULL DEFAULT '' CHECK (length(user_agent) <= 256),
    revoked_ms      INTEGER,
    CHECK (idle_expires_ms <= expires_ms)
) STRICT;
CREATE INDEX sessions_user_active ON sessions (user_id) WHERE revoked_ms IS NULL;
CREATE INDEX sessions_expires ON sessions (expires_ms);
```

`0002_settings.sql`

```sql
-- +goose Up
CREATE TABLE settings (
    id                    TEXT PRIMARY KEY CHECK (id = 'global'),
    public_url            TEXT NOT NULL DEFAULT '',
    machine_url           TEXT NOT NULL DEFAULT '',
    self_backup_cron      TEXT NOT NULL DEFAULT '30 3 * * *',
    self_backup_keep      INTEGER NOT NULL DEFAULT 7   CHECK (self_backup_keep BETWEEN 1 AND 90),
    retention_raw_h       INTEGER NOT NULL DEFAULT 24  CHECK (retention_raw_h BETWEEN 1 AND 720),
    retention_1m_d        INTEGER NOT NULL DEFAULT 7   CHECK (retention_1m_d BETWEEN 1 AND 90),
    retention_1h_d        INTEGER NOT NULL DEFAULT 365 CHECK (retention_1h_d BETWEEN 1 AND 3650),
    retention_checks_d    INTEGER NOT NULL DEFAULT 7   CHECK (retention_checks_d BETWEEN 1 AND 90),
    retention_checks_1h_d INTEGER NOT NULL DEFAULT 365 CHECK (retention_checks_1h_d BETWEEN 1 AND 3650),
    retention_incidents_d INTEGER NOT NULL DEFAULT 365 CHECK (retention_incidents_d BETWEEN 1 AND 3650),
    retention_runs_d      INTEGER NOT NULL DEFAULT 180 CHECK (retention_runs_d BETWEEN 1 AND 3650),
    retention_audit_d     INTEGER NOT NULL DEFAULT 365 CHECK (retention_audit_d BETWEEN 365 AND 3650),
    ssl_warn_d            INTEGER NOT NULL DEFAULT 14  CHECK (ssl_warn_d BETWEEN 1 AND 365),
    ssl_crit_d            INTEGER NOT NULL DEFAULT 3   CHECK (ssl_crit_d BETWEEN 1 AND 365),
    domain_warn_d         INTEGER NOT NULL DEFAULT 30  CHECK (domain_warn_d BETWEEN 1 AND 365),
    domain_crit_d         INTEGER NOT NULL DEFAULT 7   CHECK (domain_crit_d BETWEEN 1 AND 365),
    key_check             TEXT NOT NULL DEFAULT '',
    created               INTEGER NOT NULL,
    updated               INTEGER NOT NULL,
    CHECK (ssl_crit_d < ssl_warn_d),
    CHECK (domain_crit_d < domain_warn_d)
) STRICT;
INSERT INTO settings (id, created, updated)
VALUES ('global', CAST(strftime('%s', 'now') AS INTEGER) * 1000, CAST(strftime('%s', 'now') AS INTEGER) * 1000);
CREATE TRIGGER settings_no_delete BEFORE DELETE ON settings
BEGIN SELECT RAISE(ABORT, 'settings row is permanent'); END;

CREATE TABLE counters (
    name  TEXT PRIMARY KEY CHECK (length(name) BETWEEN 1 AND 64),
    value INTEGER NOT NULL CHECK (value >= 1)
) STRICT;
CREATE TRIGGER counters_only_grow BEFORE UPDATE OF value ON counters
WHEN NEW.value <= OLD.value BEGIN SELECT RAISE(ABORT, 'counters only grow'); END;
CREATE TRIGGER counters_no_delete BEFORE DELETE ON counters
BEGIN SELECT RAISE(ABORT, 'counters are never deleted'); END;
```

`0003_workspaces.sql`

```sql
-- +goose Up
CREATE TABLE workspaces (
    id       TEXT PRIMARY KEY,
    name     TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
    slug     TEXT NOT NULL UNIQUE CHECK (
                 length(slug) BETWEEN 2 AND 40
                 AND slug NOT GLOB '*[^a-z0-9-]*'
                 AND slug NOT GLOB '-*' AND slug NOT GLOB '*-' AND slug NOT GLOB '*--*'),
    status   TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'suspended', 'deleted')),
    purge_at INTEGER,
    created  INTEGER NOT NULL,
    updated  INTEGER NOT NULL,
    CHECK ((status = 'deleted') = (purge_at IS NOT NULL))
) STRICT;
CREATE TRIGGER workspaces_slug_immutable BEFORE UPDATE OF slug ON workspaces
WHEN NEW.slug IS NOT OLD.slug BEGIN SELECT RAISE(ABORT, 'workspace slug is immutable'); END;
CREATE TRIGGER workspaces_no_delete BEFORE DELETE ON workspaces
BEGIN SELECT RAISE(ABORT, 'workspaces are never deleted'); END;

CREATE TABLE workspace_members (
    workspace_id TEXT NOT NULL REFERENCES workspaces (id),
    user_id      TEXT NOT NULL REFERENCES users (id),
    role         TEXT NOT NULL CHECK (role IN ('developer', 'observer')),
    created      INTEGER NOT NULL,
    updated      INTEGER NOT NULL,
    PRIMARY KEY (workspace_id, user_id)
) STRICT, WITHOUT ROWID;
CREATE INDEX workspace_members_user ON workspace_members (user_id);

CREATE TABLE invites (
    id           TEXT PRIMARY KEY,
    workspace_id TEXT REFERENCES workspaces (id),
    email        TEXT NOT NULL CHECK (email = lower(trim(email)) AND length(email) BETWEEN 3 AND 254),
    role         TEXT NOT NULL CHECK (role IN ('admin', 'developer', 'observer')),
    token_hash   BLOB NOT NULL UNIQUE CHECK (length(token_hash) = 32),
    created_by   TEXT NOT NULL REFERENCES users (id),
    created_ms   INTEGER NOT NULL,
    expires_ms   INTEGER NOT NULL CHECK (expires_ms > created_ms),
    accepted_ms  INTEGER,
    accepted_by  TEXT REFERENCES users (id),
    revoked_ms   INTEGER,
    CHECK ((workspace_id IS NULL) = (role = 'admin')),
    CHECK ((accepted_ms IS NULL) = (accepted_by IS NULL)),
    CHECK (accepted_ms IS NULL OR revoked_ms IS NULL)
) STRICT;
CREATE UNIQUE INDEX invites_one_open ON invites (ifnull(workspace_id, ''), email)
WHERE accepted_ms IS NULL AND revoked_ms IS NULL;
CREATE INDEX invites_workspace ON invites (workspace_id, created_ms);
```

`0004_audit_log.sql`

```sql
-- +goose Up
CREATE TABLE audit_log (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    ts_ms        INTEGER NOT NULL,
    actor        TEXT NOT NULL CHECK (length(actor) BETWEEN 1 AND 64),
    ip           TEXT NOT NULL DEFAULT '' CHECK (length(ip) <= 45),
    workspace_id TEXT REFERENCES workspaces (id),
    action       TEXT NOT NULL CHECK (length(action) BETWEEN 3 AND 64),
    target_type  TEXT NOT NULL DEFAULT '',
    target_id    TEXT NOT NULL DEFAULT '',
    meta         TEXT NOT NULL DEFAULT '{}' CHECK (length(meta) <= 4096)
) STRICT;
CREATE INDEX audit_log_workspace ON audit_log (workspace_id, id);
CREATE INDEX audit_log_ts ON audit_log (ts_ms);
CREATE TRIGGER audit_log_no_update BEFORE UPDATE ON audit_log
BEGIN SELECT RAISE(ABORT, 'audit_log is append-only'); END;
CREATE TRIGGER audit_log_keep_365d BEFORE DELETE ON audit_log
WHEN OLD.ts_ms > (CAST(strftime('%s', 'now') AS INTEGER) - 365 * 86400) * 1000
BEGIN SELECT RAISE(ABORT, 'audit entries younger than 365 days cannot be deleted'); END;
```

Notes on the DDL:

- An "open" invite (`accepted_ms` and `revoked_ms` NULL) may be expired; creating a new invite for the same
  workspace and email first sets `revoked_ms` on an expired open one in the same transaction, and answers 409
  `invite_exists` when a live one exists.
- Users and workspaces are never deleted (users are disabled; workspaces go to status `deleted` and Stage 1
  purges their rows), so relation columns use the default `NO ACTION`. Audit rows of a purged workspace stay
  until audit retention (Stage 1) removes them.
- The settings row's `created`/`updated` come from the migration's wall clock; every other timestamp comes from
  `Tx.Now()`.

## Store rules

- **S0-STORE-1** IDs come from `db.NewID` (ULID from the injected clock and `crypto/rand` entropy); two IDs made in
  the same millisecond sort in creation order.
- **S0-STORE-2** `created`, `updated` and every `_ms` column are written from `Tx.Now()`; no request type contains
  them.
- **S0-STORE-3** Every store function for workspace data takes the workspace id and filters by it; a test for each
  such function passes an id that exists in another workspace and gets `db.ErrNotFound`. The one exception is a
  lookup by the SHA-256 of a bearer secret (session token, invite token; later enrollment code and agent token):
  the secret is the scope, so it is global and returns only ids (invite id + workspace id); everything after it
  goes through the scoped functions.
- **S0-STORE-4** `counters.Next(ctx, tx, name)` returns 1 for a new name and the previous value + 1 afterwards
  (`INSERT … ON CONFLICT(name) DO UPDATE SET value = value + 1 RETURNING value`); 100 concurrent callers get 100
  distinct, contiguous values.
- **S0-STORE-5** The triggers above hold: a test runs each forbidden statement (slug change, workspace delete,
  settings delete, counter decrease and delete, audit update, deletion of a recent audit row) and expects an
  abort, and deletes an audit row older than 365 days successfully.
- **S0-STORE-6** Keyset paging (`httpx.Page`): cursor = base64url (no padding) of a JSON object holding the sort
  key values of the last item and a format version; a malformed cursor or one with wrong types → 400
  `bad_request`; paging through a list while rows are inserted never returns an item twice and never skips an
  item that existed when the first page was read.
