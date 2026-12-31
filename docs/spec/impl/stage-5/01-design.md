# Stage 5: Design

Package APIs, behaviour rules and wiring. Field names refer to the DDL in [02-database.md](02-database.md); route
contracts are in [03-api.md](03-api.md). The brief says what and why; this file says exactly how.

## Packages and wiring

| Package | Owns | May import |
|---|---|---|
| `internal/hub/backups` | machine authenticator `restic`, storage endpoint, policy, trash, byte counters, budgets, read tokens, repositories, sources, jobs, runs, snapshots, scheduler, result handlers, missed detector, maintenance scheduling, retention, alert sources and kinds, maintenance task, purge hooks, CLI service functions, dashboard key, self metrics, stores | Stage 0 packages, `alerting`, `maintenance`, `quota`, `dashboard`, `workspaces`, `servers`, `gateway` |
| `internal/hub/backups/api` | session and hub routes 131–145 | Stage 0 packages, `backups` |
| `internal/agent/backup` | local source file, status report, `backup` module, restic runner, dump argv builders, `dump-check`, `docker-exec` | `internal/proto`, `internal/redact`, `internal/clock`, `internal/version`, `internal/agent/cmd`, `internal/agent/module`, `internal/agent/docker`, standard library |
| `internal/agent/backup/setup` | `backup setup`, `backup password` | `internal/agent/backup`, `internal/agent/docker`, `internal/agent/config`, `internal/agent/release` (S8-BAK-1; the agent version comes in `Options`), standard library |

- **S5-WIRE-1** `app.App` gains `Backups *backups.Service`, built after `Errors`. `app.Modules()` gains a
  `backupsModule` after `errorsModule` whose `Register` calls `Backups.Register`: machine auth `restic`, alert
  sources `backup_job` and `backup_repo`, the kinds of `S5-ALR-2`, quota column `backup_gb`, maintenance task
  `backups`, workspace purge hook `backups`, server purge hook `backups` (`servers.RegisterPurge`), config section
  `backup`, report `backup.agent_status`, result handlers and the sent hook (`S5-GW-3`, `S5-GW-4`), the jobs of
  `S5-SCH-*`, `S5-BUD-*`, `S5-RET-3`, the dashboard key, access actions, rate limits and metrics; then the routes.
  `Start`, before the HTTP server accepts requests: creates `<dir>/restic` and `<dir>/restic-trash` (0700) when
  missing; refuses to start ("restic and restic-trash must be on one filesystem") when their `st_dev` differ;
  empties every repository's `.tmp/` directory; scans the byte counters (`S5-BUD-5`); closes every open window
  (`S5-POL-6`).
- **S5-WIRE-2** Dependency direction is enforced by an architecture test: `backups` does not import
  `backups/api`, `sites`, `hostmetrics` or `errtrack`; `internal/agent/backup` imports only the packages listed
  above; nothing outside `backups` writes its tables (`S5-DB-4`).
- **S5-WIRE-3** Agent: the release agent registers module `backup` and its two commands only when the restic
  binary exists at `/usr/local/lib/watchet-agent/restic` (the test build reads `WATCHET_AGENT_RESTIC` instead)
  and `/etc/watchet-agent/secrets`, which `--backup` creates and uninstall removes, exists;
  then `hello.capabilities` holds `backup`. `cmd/agent` dispatches `backup setup`, `backup password`, `dump-check`
  and `docker-exec` (`S1-AGT-1`'s usage line gains them).

## Hub configuration

- **S5-CFG-1** `app.LoadConfig` reads, from the environment only:

  | Variable | Default | Range |
  |---|---|---|
  | `WATCHET_BACKUP_MIN_KEEP_DAYS` | 14 | 1–365 |
  | `WATCHET_BACKUP_MIN_KEEP_LAST` | 3 | 1–100 |
  | `WATCHET_BACKUP_TRASH_DAYS` | 30 | 1–365 |
  | `WATCHET_BACKUP_MIN_FREE_GB` | 5 | 1–100000, and `× 1024` greater than `WATCHET_MIN_FREE_MB` |

  An invalid value → config error naming the variable, exit 2. None of them is a setting or changeable through a
  route.

## Additions to earlier stages

### Gateway (`internal/hub/gateway`)

```go
func (g *Gateway) SendTx(ctx context.Context, tx *db.Tx, serverID, name string, args any, opt SendOpts) (string, error)
func (g *Gateway) OnSent(name string, h func(ctx context.Context, tx *db.Tx, peer Peer, commandID string) error) error
```

- **S5-GW-1** `AuthenticateHTTP` also accepts `Authorization: Basic <base64(user:password)>` where `user` is a
  server id and `password` an agent token (`wta_<43>`); the token's server must equal `user`. Any mismatch,
  malformed header or unknown token → the same 401 as `S1-GW-1`. The workspace check and the cancel registration
  of `S1-GW-2` apply unchanged. The WebSocket route keeps accepting `Bearer` only.
- **S5-GW-2** `SendTx` validates as `S1-CMD-1`; when the agent is not connected and `Redeliver` is false it returns
  `ErrAgentOffline` and inserts nothing. Otherwise it inserts the `pending` row through `tx` and registers
  `tx.AfterCommit`, which then does what `S1-CMD-2` does after its commit (mark `sent`, write the frame, the frame
  failure rule). A rolled-back transaction sends nothing.
- **S5-GW-3** `OnResult` handlers also run for final states the hub sets: `outcome_unknown` by the sweeper
  (`S1-CMD-4`), `failed` by `Until` (`S1-CMD-5`), `failed` at hub start (`S1-CMD-7`) and `failed` after a frame
  write failure (`S1-CMD-2`). Each runs in the transaction that sets the state, with `CommandResult{ID, Name,
  State, Error}` (`Result` nil) and `Peer{WorkspaceID, ServerID}` of the command's server. A handler error rolls
  that transition back; the sweeper retries it at its next run and logs the error. A later agent result after
  `outcome_unknown` runs the handler again (`S1-CMD-3`). The sweeper also sets `failed` ("not delivered") on a
  `pending` row of a command sent without `Redeliver` that is older than 30 s (its `AfterCommit` never ran, for
  example the hub stopped between commit and send), and runs the handlers for it. Tested with a test command for
  each path.
- **S5-GW-4** `OnSent(name, h)`: `h` runs in the write that sets a command of that name to `sent` (`S1-CMD-2`) and
  in a write the redelivery of `S1-CMD-6` now makes for every row it resends (setting `state` sent and `sent_ms`
  = now), before the frame is written. A handler error → the frame is not written and the row keeps its previous
  state; it is retried as `S1-CMD-6` says.

### Agent commands (`internal/agent/cmd`)

- **S5-CMD-1** `Spec` gains `Queue string`. A command whose spec names a queue is deduplicated, journaled `started`
  and acked as `S1-AGT-9`, then waits in that queue, first in first out. A waiting command holds none of the 4
  running slots; leaving the queue it takes one (waiting for it). A queue holds at most 128 waiting commands, more
  than the 100 sources of a server (`S5-SRC-1`), whose jobs can all be due at one time; the 129th gets the `busy`
  result. Its context, with `timeout_s`, starts when it leaves the queue. While it waits the
  framework sends `command_progress {"state":"queued","position":n}` at once and every 60 s (the 5 s throttle of
  `S1-AGT-12` still applies). Commands without a queue behave exactly as before.
- **S5-CMD-2** Recovery on start (`S1-AGT-11`) puts `Rerun` entries of a queued command back into their queue in
  journal order (`Sequence`).

### Router (`internal/hub/httpx`)

```go
func LongRead(d time.Duration) RouteOption // raises the read deadline of the route's requests
```

- **S5-HTTP-1** `LongRead(d)` sets the request's read deadline to now + `d` through `http.ResponseController`
  before the handler runs; routes without it keep `ReadTimeout` 30 s. A test route with `LongRead(2 s)` reads a body
  sent over 1.5 s while a route without it, on a server whose `ReadTimeout` the test lowers to 1 s, is cut.
- **S5-HTTP-2** The Stage 0 error code table gains: 411 `length_required` (an upload without `Content-Length`), 503
  `agent_offline` (a command route whose agent is not connected), 507 `storage_quota` (workspace byte budget), 507
  `storage_reserve` (hub free-space reserve). Bodies follow `S0-HTTP-8`.

### Docker client (`internal/agent/docker`)

- **S5-DCK-1** `Client.Exec(ctx, container string, argv, env []string, stdin io.Reader, stdout, stderr io.Writer)
  (exitCode int, err error)`: `POST /containers/{name}/exec` with `AttachStdin` (when `stdin` is not nil),
  `AttachStdout`, `AttachStderr`, `Cmd` = argv, `Env` = env, `Tty` false; `POST /exec/{id}/start` with the
  connection hijacked (`Connection: Upgrade`, `Upgrade: tcp`); `stdin` is copied into the connection and then the
  write side is closed (`CloseWrite`); the multiplexed stream (8-byte frame headers) is split into `stdout` and
  `stderr` without buffering more than one frame of at most 1 MiB; at EOF `GET /exec/{id}/json` gives `ExitCode`.
  A container that is missing or not running → an error naming it. The context ending closes the connection. Docker
  lets the process go on after that, so `docker-exec` (`S5-DMP-3`) starts the tool through `sh`, which reports its
  process number on the first line of stderr, and a run that ends early stops that process through another exec.
  `dump-check` and the test dump of setup send SIGTERM first and SIGKILL 8 or 10 s later, so there is time for it. A
  container without a shell (`sh -c :` fails) runs the tool directly, and nothing can stop it early.
  Tested against a fake Docker API on a unix socket that sends interleaved and split frames and echoes stdin.

## Storage constants

Provisional values, constants in `backups`.

| Name | Value |
|---|---|
| largest object | 128 MiB |
| requests in flight per credential (one server's agent token, one read token) | 4 |
| reads in flight with read tokens (GET of a file or a list) per workspace, in the whole hub | 12, 32 |
| request deadline (read, write, context) | 15 min; a read token's request also ends at the token's expiry |
| read-token revalidation during a stream | every 30 s |
| copy buffer per request | 256 KiB |
| window closes after the maintenance command's final state | 10 min |
| window lasts at most | 6 h |
| large-cleanup brake | deletes in one window above max(half of the smallest window start of the last 8 days, 100 MiB), or less than half of the largest window start of the last 28 days left (`S5-POL-5`) |
| storage a maintenance window may take over the workspace's limit | max(10 % of the limit, 128 MiB) (`S5-BUD-7`) |
| `backup_unexpected_delete` | at most one per repository per hour |
| read token lifetime | 1 h, up to 24 h while in use (`S5-TOK-2`); rows kept 30 d after expiry |
| counters flush / rescan / free-space check | every minute / every hour / every minute |
| maintenance schedule | Sunday 04:00 UTC; `restic check --read-data-subset=5%` |

## Storage endpoint (`backups`)

Routes 147–153 (03-api.md), policy `Machine("restic")`, `Hosts(MachineHost)`, `BodyLimit(128 MiB)`, `RawBody()`,
`LongRead(15 min)`, `LongWrite(15 min)`, `Deadline(15 min)`. The hub implements the restic REST backend protocol
(v1 and v2 list formats) over a directory that is at the same time a valid restic local repository.

### Authenticator `restic`

- **S5-AUTH-1** Credentials are HTTP basic only. A username of the form `read-<id>` is a read token
  (`S5-TOK-2`); anything else goes to `gateway.AuthenticateHTTP` (`S5-GW-1`). Failures → 401 with
  `WWW-Authenticate: Basic realm="watchet"` and one body for every case.
- **S5-AUTH-2** The path's `{server}` must be the agent's own server id (`peer.ServerID`) or the server id of the
  read token's repository; another id → 403 `forbidden`. The agent credential reaches only a repository that is
  not archived (a deleted server has no valid token anyway, `S1-SRV-5`).
- **S5-AUTH-3** In-flight limit: at most 4 requests per credential (agent: per server id; read token: per token
  id) are handled at once; the 5th → 429 `rate_limited` with `Retry-After: 1`. Reads (GET) with read tokens also
  share 12 per workspace and 32 in the hub, refused the same way: a workspace can issue any number of tokens, and an
  answer that is taken slowly holds memory. Agents do not share them, so restores never hold up a backup.
  The slot is released by the authenticator's cleanup when the request ends.

### Protocol

- **S5-RST-1** Layout under `<dir>/restic/<server>/`: `config`, `keys/<name>`, `locks/<name>`,
  `snapshots/<name>`, `index/<name>`, `data/<name[0:2]>/<name>`, plus the hub's own `.tmp/`. Types are `data`,
  `keys`, `locks`, `snapshots`, `index`; a name is 64 lower-case hex characters. Another type → 404; a malformed
  name → 400 `bad_request`. The directory is readable by `restic -r <path>` with nothing from the hub (`S5-A4`).
- **S5-RST-2** Create: `POST /{server}/?create=true` (agent only) creates the repository directory with every
  type directory and the 256 `data/` subdirectories (0700); an existing repository → 200, nothing changes;
  without `create=true` → 400. It also creates the repository row when missing (`S5-REPO-1`).
- **S5-RST-3** Config: `HEAD` and `GET /{server}/config` → 200 with `Content-Length` (and the body for `GET`), 404
  when absent. `POST /{server}/config` is an upload (`S5-RST-5`) without the hash check; when it lands,
  `initialized_ms` is set.
- **S5-RST-4** List: `GET /{server}/{type}/` → v1 `["<name>", …]` with `Content-Type: application/json`, or, when
  `Accept` contains `application/vnd.x.restic.rest.v2`, `[{"name":"<name>","size":<n>}, …]` with that content type.
  `data` lists every subdirectory. The response is encoded while the directories are read, so the hub never holds
  more than one directory listing; `.tmp/` and the trash never appear. A missing type directory → `[]`.
- **S5-RST-5** Upload: `POST /{server}/{type}/{name}` (agent only):
  1. no `Content-Length` → 411 `length_required`; over 128 MiB, or over 1 MiB for a lock → 413
     before reading;
  2. the name already exists: `config` → 403; any other type → the body is read and hashed and discarded; a hash
     equal to the name → 200, nothing written (a retry of an upload that landed); else 400 `bad_request`;
  3. the budget and reserve checks (`S5-BUD-1`, `S5-BUD-2`) reserve the bytes the upload counts (`S5-BUD-6`);
  4. the body is copied into a new file `.tmp/<random>` (0600, `O_EXCL`) through a reader limited to
     `Content-Length`, with SHA-256 computed while writing; a short body, a read error or the deadline → the temp
     file is removed and the request ends (400 when an answer is still possible);
  5. a hash other than the name (every type but `config`) → 400 `bad_request` "hash mismatch", temp removed;
  6. `fsync` the file, acquire the repository lock, set its modification time to the hub's now (the receipt
     time), then `os.Link` it to its
     final path; the link failing because the name now exists → the step 2 rule; remove the temp name; `fsync`
     the directory; 200.

  A file is therefore never replaced: concurrent uploads of one name give one landed file. The reservation turns
  into used bytes on success and is released otherwise.
- **S5-RST-6** Download: `GET /{server}/{type}/{name}` with `Range` support through `http.ServeContent` (206,
  416), `HEAD` → 200 with `Content-Length`; missing → 404. The file is streamed from disk.
- **S5-RST-7** Delete: `DELETE /{server}/{type}/{name}` or `DELETE /{server}/config`, in this order: the credential and type rules of the
  `S5-POL-1` table (a read token, `config` or `keys/` → 403); then a file absent from the repository → 200 with
  nothing moved, no event and no alert (a retried delete, or one already in the trash), so restic never sees a
  failure for it; then the window, floor and brake rules (`S5-POL-2`…`5`); accepted → 200.
- **S5-RST-8** Every error answer except to `HEAD` has the Stage 0 JSON body; no answer names a path on disk. The
  handler holds at most one 256 KiB copy buffer per request (`S5-2`).

### Policy

- **S5-POL-1** Object rules:

  | Request | Agent credential | Read token |
  |---|---|---|
  | create repository, upload `config` (when absent), upload `keys/`, `locks/`, `snapshots/`, `index/`, `data/` | yes | 403 |
  | `GET`/`HEAD` of anything, list | yes | yes |
  | delete `config` or `keys/` | 403 | 403 |
  | delete `locks/` | yes, removed at once | 403 |
  | delete `snapshots/`, `index/`, `data/` | inside an open window only, under the rules below, into the trash | 403 |

- **S5-POL-2** Windows. `OnSent("backup.maintain")` (`S5-GW-4`) for a server opens its repository's window in that
  transaction: `window_command_id` = the command, `window_open_ms` = now, `window_close_ms` NULL,
  `window_start_bytes` = the repository's used bytes (`S5-BUD-5`), `window_deleted_bytes` 0, `window_held` 0,
  `window_allowed` = `large_cleanup_allowed`, and `large_cleanup_allowed` = 0. The start is also kept in
  `backup_windows` for the brake of the next 28 days (`S5-POL-5`); a window with `window_allowed` is not kept and
  deletes the earlier ones, since the repository is meant to shrink in it. One command id gets at most one
  window: a redelivery of the command whose id is already `window_command_id` changes nothing, whether that window
  is still open or has ended. A window is open while `window_open_ms` is set, now < `window_open_ms` + 6 h and
  (`window_close_ms` is NULL or now < `window_close_ms`); it is closing while `window_close_ms` > now. While a
  window is open or closing, no maintenance command is claimed or accepted for that repository (the weekly claim
  skips it, run-now → 409 `backup_running`). The `OnResult("backup.maintain")` handler applies only when the
  result's command id equals `window_command_id`; it sets `window_close_ms` = min(the current `window_close_ms`
  when set, now + 10 min, `window_open_ms` + 6 h). A result for another command id changes no window. Window
  state is mirrored in memory after each commit; the policy reads the memory.
- **S5-POL-3** A delete of `snapshots/`, `index/` or `data/` outside an open window → 403 `forbidden`, and
  `backup_unexpected_delete` (`S5-ALR-2`) unless the repository's `last_unexpected_ms` is within the last hour;
  `last_unexpected_ms` = now when it fires.
- **S5-POL-4** Floor: a delete of `snapshots/<name>` whose file modification time (its receipt time,
  `S5-RST-5`) is later than now − `WATCHET_BACKUP_MIN_KEEP_DAYS` days → 403 and the same alert rule as
  `S5-POL-3`, also inside a window.
- **S5-POL-5** Brake (over several weeks: owner, 2026-12-22): inside a window, unless `window_allowed`, a delete of a
  file that counts `s` bytes (`S5-BUD-6`) is refused when `window_held` is set or when one of these holds:
  - `window_deleted_bytes + s` > max(`low` / 2, 100 MiB), `low` the smallest start of the repository's windows opened
    in the last 8 days, this one included: junk uploaded for a week does not raise what a window may delete;
  - the used bytes that would be left < `high` / 2 and `high` − left > 100 MiB, `high` the largest start of the
    windows opened in the last 28 days: windows that each stay under the first limit do not empty a repository week by
    week.

  A plain sum of the deleted bytes over the weeks would stop ordinary retention, which replaces about a whole
  repository in four weeks. The first refusal sets `window_held` and sends `backup_mass_delete`; every later delete
  of that window is refused silently. An accepted delete adds `s` to `window_deleted_bytes`, which is saved every
  minute, at the stop of the hub and after each 100 MiB: a killed hub forgets less than that.
- **S5-POL-6** In its `selfbackup.OnRestore` hook (Stage 0 05-operations.md) the hub gives every window that is still
  effectively open or closing (`window_open_ms` set and `window_close_ms` NULL or > now) `window_close_ms` = now (one
  write), so no window survives a restore. The start of the hub does so only for a window whose command is final or gone
  (owner, 2026-12-31): a maintenance that runs through a restart goes on, within the 6 h, the brake and the floor, which
  are all kept in the database.
- **S5-POL-7** Trash: an accepted delete renames the file to
  `<dir>/restic-trash/<server>/<YYYY-MM-DD>/<type>/<name>` (UTC date of the delete; `data` without its
  subdirectory; directories 0700). If the name already exists there, keep the copy with the earlier modification
  time and discard the duplicate so historical reads retain the first receipt. The rename preserves modification
  time. Counters subtract `s` from used bytes and reflect the actual change to trash bytes (`S5-BUD-5`).
- **S5-POL-8** The policy decisions of one repository are serialized by a context-aware lock, so the brake and
  the floor see every earlier accepted delete. Tests: each cell of the `S5-POL-1` table for both credentials; a
  window opened by `OnSent` and not by any agent message; closing after result + 10 min, on `outcome_unknown`, after
  6 h with progress still arriving, and at the restart after its command ended; the floor by receipt time, never by the snapshot's own
  time; the brake at exactly the limit and one byte over, over several weeks, and never at a repository under
  ordinary retention; the allowance used by one window only; one alert per hour.

### Budgets and limits

- **S5-BUD-1** `quota.Register("backup_gb", 20)` adds `limit_backup_gb` to the Stage 1 limits route (0–1000). A
  workspace's usage = used + trash bytes of every repository whose `workspace_id` is the workspace and
  `workspace_purged_ms` is NULL (archived ones included) + the reservations of uploads in flight. An upload of `L`
  bytes (counted as in `S5-BUD-6`) is admitted when usage + `L` ≤ `limit_backup_gb` GiB, else 507 `storage_quota`;
  a maintenance window may go over it (`S5-BUD-7`).
- **S5-BUD-2** Reserve: reserve = max(`WATCHET_BACKUP_MIN_FREE_GB` GiB, 10 % of the data filesystem's size). An upload
  is refused with 507 `storage_reserve` when free bytes (`statfs` at admission) − every reservation in flight − `L` <
  reserve. Job `backups_storage` (every minute) opens `backup_storage_low` when free < reserve and resolves it when
  free ≥ reserve. The same holds for inodes: with fewer free than 10 % of the filesystem's inodes uploads are refused
  with `storage_reserve` and the alert is open, its reason naming the inodes; a filesystem that reports zero inodes
  (btrfs) has no such limit. Because the reserve exceeds `WATCHET_MIN_FREE_MB` (`S5-CFG-1`), uploads stop before the
  SQLite writer's disk guard (`S0-DB-18`) can trip.
- **S5-BUD-3** Deadline: every storage request ends at its 15-minute deadline; an upload cut by it leaves no file
  and releases its reservation.
- **S5-BUD-4** Isolation: a refused or slow upload of one workspace takes no lock or slot another workspace's
  upload needs (budgets per workspace, slots per credential, policy mutex per repository). `S5-A6` checks it.
- **S5-BUD-5** Counters: at start the hub sums what the regular files count (`S5-BUD-6`) of each repository directory
  (not `.tmp/`) and of its trash directory into memory; every landed upload, accepted delete and trash expiry updates
  them. Job `backups_flush` (every minute) writes changed `used_bytes`, `trash_bytes` and `window_deleted_bytes` in
  one `db.WriteLow`. The hourly reconcile (`S5-HK-2`) rescans and replaces them, and drops those of a repository that
  is gone from the database, so a CLI trash restore or purge is reflected within an hour. A repository that cannot be read
  at start does not stop the hub: it is logged and keeps the counters of the database until the reconcile; the same goes
  for its `.tmp/` directory, which is left as it is. A rescan of one repository
  holds its policy mutex (`S5-POL-8`) and an upload counts its landed file under the same mutex, so a rescan never
  drops or doubles an upload or delete that completes during it; reservations in flight are kept apart from the scanned
  numbers.
- **S5-BUD-6** An object in hub storage, live or in the trash, counts max(its size, 4 KiB): on the disk a tiny file still
  takes a block and an inode, in the hub bucket a place in every listing of the maintenance. Reservations, landed uploads, deletes, the trash, the scan at start and the hourly reconcile
  count alike. The used and trash bytes that the pages, the API and the metrics show are these counted bytes, so they
  add up to the quota; sizes of single files (restic's listings, a snapshot's dump size, `dumps trash list`) are real.
  An object in a workspace's own storage counts its size. A lock that the hub bucket's default retention keeps after its
  delete counts in the trash at once. Packs are far larger than a block, so in an ordinary repository only the
  snapshot, index and lock files and small packs count more: about 11 KiB for each kept backup.
- **S5-BUD-7** (owner, 2026-12-22) Cleaning a full repository needs room first: restic writes a lock, repacked data and
  new indexes before it deletes, and the deleted files stay in the budget as trash. While a repository's window is open
  (`S5-POL-2`), its uploads of `locks/`, `index/` and `data/` are admitted up to `limit_backup_gb` GiB + max(10 % of
  the limit, 128 MiB), at least one largest object; `snapshots/` and everything outside a window keep the limit of
  `S5-BUD-1`, and the disk reserve of `S5-BUD-2` holds for all. The allowance is relative to the limit, not to the
  usage, so windows one after another cannot grow a workspace without end; a workspace whose limit was lowered far
  below its usage has to get a higher limit for its cleanup. Tested with the real restic at exactly the limit.

### Read tokens

- **S5-TOK-1** Issue (route 142): see 03-api.md. The token is `wtr_` + 43 base64url characters (32 random bytes),
  stored only as its SHA-256 (`S0-TOK-1`), shown once.
- **S5-TOK-2** Auth: username `read-<id>` with `<id>` a ULID, password the token; the row by id, the hash
  compared in constant time; then, on every request: `expires_ms` > now; when `user_id` is set, the user is not
  disabled, is a `developer` member of the repository's workspace, and the workspace is `active`. Any failure → 401
  (`S5-AUTH-1`). `last_used_ms` is written at most once per minute per token (`db.WriteLow`), and with
  it `expires_ms` moves to an hour from that use, at most 24 h from the issue (owner, 2026-12-31: a large dump takes
  hours to download). A request of a read
  token has the deadline min(15 min, `expires_ms`); a download that streams longer than 30 s rechecks these
  conditions every 30 s and ends the response when one fails.
- **S5-TOK-3** A read token allows only `GET` and `HEAD` (`S5-POL-1`), on its repository only, archived or not.
- **S5-TOK-4** Rows whose `expires_ms` is more than 30 d in the past are pruned by the maintenance task.
- **S5-TOK-5** Point-in-time view. A token issued with `as_of_ms` = `T` (route 142) sees the repository as it was
  at `T`, so a restore is not misled by files a compromised agent uploaded later (a poisoned index, a malformed
  key, a fake snapshot):
  - `config`, `keys/`: files with modification time ≤ `T`;
  - `snapshots/`, `index/`, `data/`: the repository's files with modification time ≤ `T`, plus the trash files
    with modification time ≤ `T` in trash days whose date ≥ the UTC date of `T` (deleted at or after `T`); a name
    present in both is served from the repository;
  - `locks/`: always empty, so `restic` reading through the token never waits on a lock the agent left.

  List, `GET` and `HEAD` all apply the view; a file outside it → 404. A token without `as_of_ms` sees the live
  repository (locks included). Tests: a fixture repository where after `T` a snapshot was forgotten and pruned
  (files in the trash), a new index file with garbage content and a new key were uploaded, and a lock was left;
  `restic restore` through an as-of-`T` token restores the forgotten snapshot byte for byte, and the garbage index,
  the new key and the lock are invisible.

### Repositories and archive

- **S5-REPO-1** One repository per server: the row is inserted (`INSERT … ON CONFLICT (server_id) DO NOTHING`)
  by the first of an accepted agent request to the endpoint or a `backup.agent_status` report of that server (a report
  inserts none while hub storage is off for the workspace, `S14-HST-3`), with
  the server's workspace, name, `location` = `restic/<server id>`. Server ids are never reused, so a server never
  gets a second repository; a new enrollment of the same host is a new server and a new repository.
- **S5-REPO-2** Server delete (`servers.RegisterPurge("backups", …)`, in the delete transaction of `S1-SRV-5`):
  `archived_ms` = now, `archived_reason` `server_deleted`, `server_name` = the server's name, the window closed;
  `ResolveAll` for the repository and for each of its jobs; the sources, jobs and runs go with the server row
  (cascade); snapshot rows stay with `job_id` NULL. Files are not touched. A test deletes a server with a
  repository and checks the directory and the snapshot list are intact.
- **S5-REPO-3** Workspace purge (`maintenance.RegisterPurge("backups", …)`, registered after `servers`, so the
  servers' hook has archived every repository first): `workspace_purged_ms` = now on every repository of the
  workspace; read tokens with a `user_id` deleted. Idempotent.
- **S5-REPO-4** An archived repository gets no maintenance, counts toward its live workspace's budget, and is
  readable by developers through read tokens; after a workspace purge only through the CLI
  (`S5-CLI-2`).

### Hub CLI (`watchet dumps`)

Each command writes its audit row with actor `cli` (`S0-CLI-2`) and works while the hub runs.

- **S5-CLI-1** `watchet dumps repo list`: one line per repository: id, workspace slug, server name, `archived` or
  `active`, used and trash bytes (from the rows); audit `backup_repo.list` once with the repository count.
- **S5-CLI-2** `watchet dumps repo read-token <repo-id>`: inserts a read token with `user_id` NULL, valid as in `S5-TOK-2`,
  prints `RESTIC_REPOSITORY`, `RESTIC_REST_USERNAME`, `RESTIC_REST_PASSWORD` lines and the expiry; audit
  `backup_repo.read_token` (meta `repo_id`, `expires_ms`). Unknown id → exit 1.
- **S5-CLI-3** `watchet dumps repo purge <repo-id> --yes`: only an archived repository (else exit 1 "repository is
  not archived"); marks the row (`purge_started_ms`, `S14-STO-9`), removes `<dir>/restic/<server>` and
  `<dir>/restic-trash/<server>`, then the row (snapshots and tokens by cascade); audit `backup_repo.purge` (meta
  `workspace_id`, `server_name`, `bytes`). Without `--yes` → usage error.
- **S5-CLI-4** `watchet dumps trash list <server-id>`: per trash day, the file count and bytes; audit
  `backup_repo.trash_list` once with the server id and day count.
- **S5-CLI-5** `watchet dumps trash restore <server-id> [--since <YYYY-MM-DD>]`: moves the files of every trash day
  ≥ `--since` (all days when absent) back to their repository paths; a name that exists in the repository is
  skipped and counted; prints moved and skipped counts and "run `restic check` on the repository"; audit
  `backup_repo.trash_restore` (meta counts). Modification times are kept, so the floor still applies to restored
  snapshots.

## Sources, jobs and the agent report (`backups`)

- **S5-SRC-1** Report `backup.agent_status` (`gateway.OnReport`), data `{restic_version, repo:{initialized,
  password_confirmed_at}, sources:[{name, type, docker, database, error, tool_version}]}`: at most 100 sources;
  `name` `^[a-z0-9_-]{1,40}$`, unique; `type` `postgres`|`mysql`|`sqlite`; `docker` ≤ 128 bytes; `database` ≤ 255;
  `error` ≤ 500 (cut); `tool_version` and `restic_version` ≤ 200; `password_confirmed_at` null or Unix seconds.
  Invalid data → the report is acked, ignored and logged at warn with the field name.
- **S5-SRC-2** The handler, in the report's transaction: ensures the repository (`S5-REPO-1`), unless hub storage is
  off for the workspace (`S14-HST-3`); sets
  `restic_version`, `password_confirmed_ms`, `server_name`; upserts each source by `(server_id, name)` with
  `present` 1; sets `present` 0 (and `absent_ms` = now when it was 1) on the server's sources not listed; creates
  a job with the defaults (`enabled` 0) for each new source; `ResolveAll` for the job of each source that turned
  `present` 0. A server keeps at most 100 source rows: when new names would pass it, the absent sources with the
  oldest `absent_ms` are deleted first (their jobs and runs by cascade, their snapshot rows kept with `job_id`
  NULL); when absent ones do not free enough room, the new names past the cap are ignored and logged at warn.
  Applying the same report twice changes nothing but `updated`.
- **S5-SRC-3** Config section `backup` = `{"repo_url": "<machine URL>/api/watchet/restic/<server id>/"}`; `null`
  while the machine URL is not set. The agent needs nothing else from the hub: jobs travel in commands.
- **S5-SRC-4** When the agent cannot use its source file (`S5-CONF-6`), the report has `sources` null and
  `sources_error` (≤ 500, cut). The hub then keeps the server's sources and jobs as they are, puts the error on every
  source that is `present`, and resolves no alert: scheduled runs go on, fail on the agent with that error and open
  `backup_failed`. The next report with a list replaces the errors. `sources` null without `sources_error` is invalid
  data (`S5-SRC-1`). An empty list means the server has no sources, from an agent of any version: one from before
  `sources_error` also sends it for a file broken at its start, which the hub cannot tell apart.

## Scheduler (`backups`)

- **S5-SCH-1** Schedules are 5-field cron expressions parsed by `jobs.Cron(expr, time.UTC)`: UTC whatever zone the
  agent reports in `host_info.tz` (the agent reports `UTC`). A slot is a time the schedule yields; interval(s) = next
  slot after `s` − `s`; grace(s) = max(interval(s) / 2, 2 h). A schedule whose consecutive slots in the next 30 days
  are ever less than 1 h apart, or that has no slot in the next 366 days, is invalid (400 on PATCH). The SPA labels
  a schedule in UTC; a daily or weekly one also shows its time in the user's zone when that differs, and the next
  run is shown in the user's time.
- **S5-SCH-2** Claim: job `backups_schedule` (every 30 s). For each enabled job whose source is `present`, the latest slot
  `s` ≤ now with `s` ≥ `schedule_from_ms` is claimable when now ≥ `s` + jitter(job, s) and now < `s` + grace(s),
  with jitter = FNV-1a 64 of `job id + ":" + s` mod 300 s. A claim is one `db.Write`: insert the run (`trigger`
  `schedule`, `slot_ms` = `s`, `status` `queued`) and `SendTx` `backup.run` `{run_id, job_id, source, slot_ms}`
  with `SendOpts{TimeoutS: timeout_s, Redeliver: true, Until: s + grace(s)}`, storing the command id on the run.
  The unique index on `(job_id, slot_ms)` makes a second claim of a slot fail; that failure is not an error. After
  a hub restart a slot still within its grace is claimed; older slots are left to the missed detector.
- **S5-SCH-3** Run now (route 138): a body `{"request_id"}` (optional, 1–64 characters `[A-Za-z0-9_-]`) that equals
  the `request_id` of an existing run of the job → 202 with the original `{run_id}`, no new run or audit row; 409
  `backup_running` when a run of the job is `queued` or `running`; 409 `invalid_state` when the source is not
  `present`; otherwise one `db.Write`: insert the run (`trigger` `manual`, `request_id`) and `SendTx` without
  `Redeliver` (`TimeoutS` = `timeout_s`); `ErrAgentOffline` → rollback, 503 `agent_offline`.
- **S5-SCH-4** A run is `queued` until the first `command_progress` with state `running` (`OnProgress`, one
  `db.WriteLow` setting `status` `running` and `started_ms`), then final through the result handler (`S5-RES-*`).
- **S5-SCH-5** Missed detector: job `backups_missed` (every 5 min). For each enabled job whose source is `present`, the slots `s` with
  `s` > `missed_checked_ms`, `s` ≥ `schedule_from_ms` and `s` + grace(s) ≤ now, oldest first and only those whose
  grace ended in the last 7 days (the slot of a monthly schedule is over two weeks old by then): the slot is satisfied when a run of either trigger has `status` `success` and `finished_ms` in
  [`s`, `s` + grace(s)], or the job's `last_success_ms` lies there, as the run may be pruned by then (a scheduled run that ends after its grace does not satisfy it; its success resolves the
  alert later through `S5-RES-1`). Unsatisfied → `Open` `backup_missed` (Reason "backup due at <time>
  did not complete", the time in UTC) and `missed_since_ms` = `s` when NULL. Then
  `missed_checked_ms` = `s`. Alerts follow the deadline by at most 5 min plus the job's own run (`S5-7`). A suspended
  workspace runs no backups, so its slots are not missed ones (`S5-SCH-6`).
- **S5-SCH-6** Enabling a job sets `enabled_ms` and `schedule_from_ms` = now; a schedule change sets
  `schedule_from_ms` = now; both also set `missed_checked_ms` = now. So an edit counts from the next slot.
  When a workspace becomes active again, `missed_checked_ms` = now on its enabled jobs, in the transaction of the
  change; a slot still within its grace is claimed as usual.
- **S5-SCH-7** Tests on the fake clock: one claim per slot under concurrent ticks; jitter inside 0–299 s and
  stable; hourly, daily and weekly schedules; a schedule with no slot within a year refused; a schedule edit
  between two slots; an agent offline at the slot that returns within the grace runs it once; one that stays away
  gets `failed: agent offline` from `Until` and then `backup_missed`.

## Results (`backups`)

- **S5-RES-1** `OnResult("backup.run")` finds the run by `command_id` (none → nothing, info log). A `done` result
  with `ok` true is validated: `snapshot.id` 64 hex, `snapshot.short_id` 8 hex, `snapshot.file` a source name plus `.dump`,
  `.sql` or `.sqlite`, sizes and `duration_ms` ≥ 0, `time` Unix seconds, `log_tail` ≤ 4 KiB (cut); invalid → the
  run is `failed` with error `invalid result`. A valid one: run `success` with `finished_ms`, `duration_ms`,
  `snapshot_id`, `dump_bytes`, `added_bytes`, `log_tail`; job `last_status` `success`, `last_run_ms`,
  `last_success_ms`, `last_size_bytes`, `missed_since_ms` NULL; snapshot row inserted (`ON CONFLICT DO NOTHING`)
  with `received_ms` = the modification time of `snapshots/<id>`. A repository on the hub disk without that file (a
  disk that fails to answer is no proof of that) makes the run `failed` with the error `the snapshot is not in the hub's storage` (owner, 2026-12-31); one in a bucket or on
  an SFTP server is not read here (`S14-STO-7`). Then
  `Resolve` `backup_failed` and `backup_missed` of the job.
- **S5-RES-2** A `failed` result, a `done` result with `ok` false (`S5-AGT-4`), or a hub-set final state
  (`S5-GW-3`): run `failed` (or `outcome_unknown`) with `finished_ms` = now, `duration_ms` (from the result when
  present, else now − `started_ms` when set), `log_tail` from the result when present, and `error` = the result's
  `error`, else the command's error (`agent offline`, `agent did not report`, `hub restarted`), redacted and cut to
  500 bytes. When the hub answered one of the agent's uploads of that server with 507 in the run's lifetime, the
  error is "storage refused by hub: workspace storage limit reached" (`storage_quota`) or "storage refused by hub:
  hub disk space low" (`storage_reserve`), from the last 507 reason the hub keeps in memory per server. Job
  `last_status` and `last_run_ms`; `Open` `backup_failed` with that error as `Reason`, unless the job is disabled or its
  source is gone: no later run would close the alert, and the run list shows the failure (owner, 2026-12-31).
- **S5-RES-3** Late results: a result for a run that is already final applies when it is `success` (the run, job,
  snapshot and resolves of `S5-RES-1`) or when the run is `outcome_unknown`; a run that is `success` never changes
  again. The same result twice changes nothing.
- **S5-RES-4** A result for a job that no longer exists (server deleted) changes nothing.

## Repository maintenance (`backups`)

- **S5-MAI-1** Schedule: for each initialized repository (`initialized_ms` set; an empty one has nothing to clean, and
  its maintenance would only fail) that is not archived and whose server is live, the slot is Sunday
  04:00 UTC (`0 4 * * 0`); the SPA shows it in the repository facts with the user's local time next to
  it. Job `backups_maintain` (every minute) claims the latest slot `s` ≤ now with now < `s` + 24 h, unless the
  repository's maintenance command is not final or its window is open or closing, by a conditional update
  (`maint_slot_ms` NULL or < `s`) in one `db.Write` with
  `SendTx` `backup.maintain`, `SendOpts{TimeoutS: 14400, Redeliver: true, Until: next slot}`, storing
  `maint_command_id`.
- **S5-MAI-2** Args: `{policies:[{source, keep:{last, daily, weekly, monthly}}], keep_within_days,
  check_subset_pct}`: one policy per job of the repository, enabled or not and present or not, with its effective
  retention (`S5-RET-*`) and `keep.last` raised to at least `WATCHET_BACKUP_MIN_KEEP_LAST`; `keep_within_days` =
  `WATCHET_BACKUP_MIN_KEEP_DAYS` + 1; `check_subset_pct` 5.
- **S5-MAI-3** Run maintenance now (route 140): a body `{"request_id"}` (as `S5-SCH-3`) equal to the repository's
  `maint_request_id` → 202 with the original `{command_id}`, no new command or audit row; 409 `backup_running` when the repository's
  maintenance command is not final or its window is open or closing (`S5-POL-2`); 409 `invalid_state` for an
  archived repository; otherwise one `db.Write` with `SendTx` without `Redeliver`, `maint_command_id` and
  `maint_request_id`; offline → 503 `agent_offline`.
- **S5-MAI-4** `OnResult("backup.maintain")` (also for hub-set finals): `last_maintenance_ms` = now,
  `last_maintenance_ok` = a `done` result with `ok` true; when the result has `check_ok` true or false:
  `last_check_ms`, `last_check_ok`; the window closes (`S5-POL-2`); `Open`/`Resolve` `backup_maintenance_failed`
  and, when the check ran, `backup_check_failed`. A failure's reason ends with ": <detail>": the agent's `error`
  (`check_error` for the check), or the command's hub error when no result decodes (owner, 2026-12-16: a reason with
  only the time gave nothing to act on). After commit job `backups_maintained` reconciles that
  repository (`S5-HK-2`); the result is acknowledged and other commands go on without waiting for its storage.
- **S5-MAI-5** A maintenance command can wait in the agent's queue behind a backup (`S5-CMD-1`) while its window
  runs; when the window ends before the deletes, they are refused and the maintenance fails with an alert; the next
  week's run repeats it.
- **S5-MAI-6** (owner, 2026-12-16) `Repo` carries `maintenance_alerts_open` (an open `backup_maintenance_failed` or
  `backup_check_failed` of the repository) and, while `last_maintenance_ok` is false and the maintenance command is
  final, `last_maintenance_error` and `last_maintenance_log`: the `error` (as in `S5-MAI-4`) and `log_tail` of that
  command's result, read from `agent_commands`; empty strings otherwise, also once the command row is pruned. Both
  alerts are resolved by hand through route 156 (`S5-API-12`).

## Retention (`backups`)

- **S5-RET-1** A retention is `{last, daily, weekly, monthly}`, integers 0–1000, at least one above 0; default
  `{3, 7, 4, 6}`.
- **S5-RET-2** PATCH (route 134) with a retention: when no field is lower than the current `retention`, it applies
  at once and clears any pending one. Otherwise `retention` becomes the per-field maximum of current and requested
  (raises apply at once), `retention_pending` = the requested one, `retention_effective_ms` = now + 7 d, and, in the
  same transaction, `Engine.Notify` `backup_retention_lowered` and the audit row with `{from, to}`. A new lower
  request while one is pending replaces it and restarts the 7 days; a request equal to the pending one changes
  nothing (no new period, notification or audit row), so a retried PATCH is harmless. A raise also holds for a
  maintenance that already exists: one that waits for its server gets the new policies in the same transaction. One that
  was sent keeps its arguments, so while they keep less than the current retention of one of their sources, its deletes
  of `snapshots/` are refused with 403 and no alert; it fails with a reason that names the raise, and the next one
  deletes by the new retention.
- **S5-RET-3** Job `backups_retention` (every 10 min) applies each pending retention whose
  `retention_effective_ms` ≤ now: `retention` = pending, pending cleared, audit `backup_job.retention_applied`
  (actor `system`).
- **S5-RET-4** Route 135 cancels a pending retention (409 `invalid_state` when none), audited.
- **S5-RET-5** `enabled` false applies at once and changes no retention; the job's retention keeps applying in
  maintenance (`S5-MAI-2`).

## Alerts (`backups`)

- **S5-ALR-1** Sources: `backup_job` (`Channels` nil; `MutedUntil` = the server's `muted_until_ms`; `Exists` = a job
  of a live server in that workspace) and `backup_repo` (`Channels` nil; `MutedUntil` = the server's while it
  exists, else zero; `Exists` = a repository of that workspace). Reads through the read pool.
- **S5-ALR-2** Kinds, all `DefaultOn`:

  | Kind | Source | Severity | Form |
  |---|---|---|---|
  | `backup_failed` | `backup_job` | critical | state; open `S5-RES-2`, resolve `S5-RES-1` |
  | `backup_missed` | `backup_job` | critical | state; open `S5-SCH-5`, resolve `S5-RES-1` |
  | `backup_check_failed` | `backup_repo` | critical | state; `S5-MAI-4`, by hand `S5-API-12` |
  | `backup_repository_missing` | `backup_repo` | critical | state; `S5-HK-5` |
  | `backup_maintenance_failed` | `backup_repo` | warning | state; `S5-MAI-4`, by hand `S5-API-12` |
  | `backup_unexpected_delete` | `backup_repo` | critical | point, mandatory; `S5-POL-3`, `S5-POL-4`, `S5-HK-6` |
  | `backup_mass_delete` | `backup_repo` | critical | point, mandatory; `S5-POL-5` |
  | `backup_large_cleanup_allowed` | `backup_repo` | info | point, mandatory; route 141 |
  | `backup_retention_lowered` | `backup_job` | info | point, mandatory; `S5-RET-2` |
  | `backup_read_access` | `backup_repo` | info | point, mandatory; route 142 (a CLI token, `S5-CLI-2`, sends none: its audit row records it); `S5-ALR-5` |
  | `backup_storage_low` | `hub` | critical | state, hub level; `S5-BUD-2` |
  | `backup_bucket_unversioned` | `hub` | critical | state, hub level; `S14-HUB-4` |
  | `backup_source_removed` | `backup_job` | warning | point; `S5-ALR-6` |

- **S5-ALR-3** Event fields: `SourceName` = `<source> @ <server name>` (job) or the server name (repository);
  `URL` = `/w/<slug>/backups/<job id>` or `/w/<slug>/backups?repo=<repo id>`, `/admin/settings` for the hub kind;
  `Reason` fixed texts with names and times, plus the run's redacted error (≤ 300 bytes) for `backup_failed`.
  No reason carries a password, token or dump content.
- **S5-ALR-4** `ResolveAll` for a job when it is disabled, when its source turns `present` 0 and when its server is
  deleted; for a repository when it is archived.
- **S5-ALR-5** Rotating the agent token of a server (`S1-SRV-4`) whose repository holds an initialized restic
  repository raises `backup_read_access`, in the rotation's transaction, naming the user: the agent that takes the new
  token can read the backups as a read token can. A server without backups raises nothing.
- **S5-ALR-6** An agent report without a source whose job is enabled sends `backup_source_removed` for the job in the
  report's transaction, after its open alerts are closed (`S5-ALR-4`): the job makes no backups from then on. The next
  reports without the source send nothing; a disabled job sends nothing.

## Housekeeping (`backups`)

- **S5-HK-1** `maintenance.Register(Task{Name: "backups", Prune})`, chunks of at most 5000 rows, each its own
  `db.WriteLow`: `backup_runs` with `created_ms` older than `settings.retention_runs_d`, except the runs an enabled
  job still reads (the run of its latest slot until that slot's grace ends, `S5-SCH-2`, and a success finished at or
  after the first slot the missed detector has yet to check, `S5-SCH-5`); read tokens expired more
  than 30 d ago; snapshot rows with `present` 0 and `absent_ms` older than `WATCHET_BACKUP_TRASH_DAYS`; trash day
  day directories whose day has ended at least `WATCHET_BACKUP_TRASH_DAYS` days ago (the end of UTC day `D` +
  `TRASH_DAYS` days ≤ now; files removed under the repository's policy mutex, waited for no longer than the task may
  run, trash counters lowered, the count
  logged), so every trashed file stays at least `TRASH_DAYS` full days. A workspace's own bucket has no hub trash
  and is left out.
  Idempotent, resumes after a failed run.
- **S5-HK-2** Reconcile (job `backups_reconcile`, hourly, and for one repository after a maintenance result):
  rescans the counters (`S5-BUD-5`); sets `present` from the existence of `snapshots/<id>` (`absent_ms` = now when
  it turns 0, NULL when 1); `unknown_snapshots` = files under `snapshots/` with no row. Row updates in chunks. The
  hourly job takes the repositories in hub storage first, at most 15 min each, as the trash cleanup does. One in a
  workspace's own bucket gets at most 5 min; when the
  time runs out, the others of that bucket wait for the next hour, and those of other buckets go on. The reconcile
  after a maintenance has the same limit; one that a restart of the hub cuts off is left to the hourly job.
- **S5-HK-3** Self-backup restore hook (`selfbackup.OnRestore`): closes every open or closing window in the
  restored database (`S5-POL-6`) and prints the count; counters are rescanned at the next start anyway.
- **S5-HK-4** The same hook holds the delayed changes of the restored database, which may have been cancelled after
  the backup was made and whose waiting time has passed: an approved storage change (`S14-TGT-3`) goes back to
  proposed and needs a new approval, a waiting retention reduction (`S5-RET-2`) is dropped, and the report has a line
  with the count of each. Neither deletes a dump or loses the proposal.
- **S5-HK-5** An initialized repository outside the hub disk whose `config` is not in its storage is missing, not empty: a
  server whose disk is not mounted and an emptied bucket both answer every request. Its reconcile ends with an error
  before it counts or lists anything, so counters, `present` and the snapshot rows stay until the repository is back, and
  `backup_repository_missing` is open until then. An archived repository keeps its records too, without an
  incident, which nothing would close: that of a deleted server silently, the old one of a storage change (`S14-TGT-5`)
  with the error of the job. One that `repo purge` deletes is not checked.
- **S5-HK-6** A snapshot received less than `WATCHET_BACKUP_MIN_KEEP_DAYS` days ago cannot be deleted through the hub
  (`S5-POL-4`). When a reconcile finds such snapshots gone, it sends `backup_unexpected_delete` with their number, in the
  transaction that marks them absent, so each is told once. Older ones are only marked, and a repository that is being
  purged sends nothing.

## Agent: local source file (`internal/agent/backup`)

- **S5-CONF-1** `/etc/watchet-agent/databases.yaml` (test builds: `WATCHET_AGENT_DATABASES`) is read in a fixed subset
  of YAML, parsed by the agent's own reader (no YAML module): UTF-8; `#` comments on their own line or after a space;
  one top-level key `sources:`; a list of items, each `- key: value` followed by `key: value` lines at the item's
  indentation; scalar values plain, single-quoted (`''` for a quote) or double-quoted (only `\"` and `\\` escapes);
  spaces only. Tabs, anchors, flow collections, multi-line scalars and any other key → a file error with the line
  number; then no source runs and the report carries the error (`S5-CONF-6`). A test parses the example below and a
  file with each refused construct.

  ```yaml
  sources:
    - name: shop            # unique per server, [a-z0-9_-]{1,40}
      type: postgres        # postgres | mysql | sqlite
      database: shop
      host: 127.0.0.1       # or socket: /var/run/postgresql
      port: 5432
      user: watchet_backup
      password_file: /etc/watchet-agent/secrets/host-pg.pw   # written by `backup setup`
    - name: blog
      type: mysql
      docker: blog-db       # run the dump tool inside this container via the Docker API
      database: blog
      user: watchet_backup
      password_file: /etc/watchet-agent/secrets/docker-blog-db.pw
    - name: app
      type: sqlite
      path: /srv/app/data/app.db
  ```

- **S5-CONF-2** Fields: `name` (required, `^[a-z0-9_-]{1,40}$`, unique), `type` (`postgres`|`mysql`|`sqlite`).
  `postgres`/`mysql`: `database` (1–255 bytes, no control characters, not starting with `-`), exactly one of `host` (only `127.0.0.1`,
  `::1` or `localhost`; local hosts only, O-18), `socket` (absolute path) or `docker` (a container name,
  `^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`); `port` 1–65535 (defaults 5432, 3306; with `host`, or with a PostgreSQL
  `socket` directory containing `.s.PGSQL.<port>`); `user` (default
  `watchet_backup`); `password_file` (an absolute path under `/etc/watchet-agent/secrets/`; required except for a
  `docker` postgres source using local trust, `S5-SET-5`). `sqlite`: `path` (absolute) only. An unknown key, a
  missing or invalid field → that source's `error`; other sources work. Every entry sharing a duplicate name
  is invalid for lookup. The agent reports that name once with the duplicate error when a valid type is available.
  Names and types the wire report cannot represent are counted in a bounded local warning.
- **S5-CONF-3** The file is read at start and on `SIGHUP` (`systemctl reload watchet-agent`, `E14`); then the agent
  sends `backup.agent_status` (durable). A change applies to the next run, never to one already running. Until the
  first read, the restic version check (`S5-AGT-7`) and the `cat config` probe (`S5-CONF-5`) have finished, the
  module is not ready: a `backup.*` command that arrives then waits for readiness inside its queue (at most 60 s,
  then result `ok` false, error `backup module not ready`).
- **S5-CONF-4** `tool_version` per source: the output's first line of `pg_dump --version`, `mariadb-dump
  --version` or `mysqldump --version` (the first that exists; inside the container for `docker` sources), `sqlite3
  --version`; 10 s timeout; missing tool → `error` "<tool> not found". A version is cached until the next reload; a
  failed check is not: a run of the source checks again (the container may have been down when the agent started), and
  a check that passes then clears the source's `error` with a new `backup.agent_status`. The file is not read again.
- **S5-CONF-5** `password_confirmed_at` is the time stored in `/etc/watchet-agent/secrets/restic.confirmed`
  (`S5-PWD-2`); `initialized` is the result of `restic cat config` at module start and after each reload (exit 0 →
  true).
- **S5-CONF-6** A file that is there but cannot be read or parsed is not an empty one, and what it still lists may be
  incomplete. When an earlier read since the agent's start gave sources, the report lists those, each with the error.
  Otherwise `sources` is null and `sources_error` has the error (`S5-SRC-4`); a hub without that field finds the
  report invalid and leaves its sources alone. Until the file is fixed, a run of any source ends with `ok` false and
  the file's error. A missing file is an empty list.

## Agent: `backup` module (`internal/agent/backup`)

- **S5-AGT-1** Module `backup` (`S5-WIRE-3`): `ApplyConfig("backup")` accepts a `repo_url` whose origin equals the
  agent's hub URL origin (`S1-AGT-2`) and whose path is `/api/watchet/restic/<own server id>/`; anything else is
  refused and the previous value kept. Commands `backup.run` and `backup.maintain`, both `Queue: "restic"`,
  `Recovery: Rerun` (restic never leaves a half snapshot; forget and prune are safe to repeat).
- **S5-AGT-2** restic runs with an environment built from nothing but: `PATH`, `HOME=/var/cache/watchet-agent`,
  `TMPDIR=/var/cache/watchet-agent/tmp`, `RESTIC_REPOSITORY=rest:<repo_url>`, `RESTIC_REST_USERNAME=<server id>`,
  `RESTIC_REST_PASSWORD=<agent token>`, `RESTIC_PASSWORD_FILE=/etc/watchet-agent/secrets/restic.pw`,
  `RESTIC_CACHE_DIR=/var/cache/watchet-agent/restic`, `GOGC=50`, `RESTIC_CACERT=<file>` when the agent has a CA
  file (`S1-AGT-2`; `backup setup` takes it from agent.env), plus the dump variables of `S5-DMP-*`; argv
  starts `nice -n 10 ionice -c3 <restic> -o rest.connections=2 --json` (`nice`/`ionice` left out when missing,
  logged once). A missing or unreadable `restic.pw` → result `failed`, error `repository password file missing`.
- **S5-AGT-3** `backup.run {run_id, job_id, source, slot_ms}`: a source not in the file or with an `error` →
  `ok` false, error `source not configured` or the source error (that of a tool check only when the check fails
  again, `S5-CONF-4`). Otherwise, when the command is a `Rerun` after an
  agent restart (`S5-CMD-2`), `restic snapshots --json --tag watchet-run:<run_id>` first: a snapshot found → its
  data is the result and no new backup runs. Otherwise the backup of `S5-DMP-4`; progress `{state:"running",
  bytes}` at once and every 60 s from restic's `--json` status lines (`bytes_done`). Result (always state `done`,
  so the log reaches the hub): `{ok, error, snapshot:{id, short_id, time, size, file}, dump_bytes, added_bytes,
  duration_ms, log_tail}`; on success `ok` true, `error` empty and the snapshot fields from restic's summary line
  (`snapshot_id`, `total_bytes_processed`, `data_added`); on failure `ok` false, `error` set, no `snapshot`.
- **S5-AGT-4** Timeout: the module's own deadline is `timeout_s` − 35 s from leaving the queue; when it passes,
  SIGINT to restic's process group, after 30 s SIGKILL to the group; result `ok` false, error `timeout`, with the
  log tail. So the result reaches the hub before the framework's `timeout_s` ends the command.
- **S5-AGT-5** Error mapping, first match: exit 12 → `wrong repository password`; exit 10 → `repository not
  initialized`; restic's output shows an HTTP 507 answer → `storage refused by hub` (the hub adds the reason,
  `S5-RES-2`); `dump-check` exit 3 → `framing check failed: <reason>`; `dump-check` exit 2 → `dump tool exited
  with code <n>`; another failure → `restic exited with code <n>`. `log_tail` = the last 4 KiB of restic's stderr
  and the dump's stderr. Masking runs on the whole stream before the tail is cut, so a secret split by the cut
  never leaks a part: the agent's own masker replaces every occurrence of each secret it holds (agent token,
  repository password, DB passwords read for the run; any length of 8 bytes or more, which every secret is) with
  `[redacted]`, then `internal/redact` runs on the result.
- **S5-AGT-6** `backup.maintain {policies, keep_within_days, check_subset_pct}`: `restic unlock` (an error is
  logged only); per policy `restic forget --tag watchet-src:<source> --group-by host --keep-last … --keep-daily …
  --keep-weekly … --keep-monthly … --keep-within <keep_within_days>d --json` (a zero field is left out; the tag
  filter selects one source and the run tag never splits the group). restic exits 0 even when the hub refused a
  delete, so after each forget the module lists `restic snapshots --json --tag watchet-src:<source>` and checks
  that every id forget reported as removed is gone; one still present → that step failed ("deletes refused by
  hub"). One `restic prune` only when every forget step succeeded. A prune removal diagnostic with HTTP 403
  fails the step ("deletes refused by hub") even if restic exits 0. Run `restic check --read-data-subset=<pct>%` unless
  the repository cannot be opened. Result (state `done`): `{ok, forgotten, pruned_bytes, check_ok, check_error,
  error, log_tail}`; `ok` false when any step failed, `error` names the first failed step; `check_ok` null when the
  check did not run. Progress `{state:"running", step}` every 60 s. Deadline and masking as `S5-AGT-4`,
  `S5-AGT-5`.
- **S5-AGT-7** At module start restic's version (`restic version`) below 0.17.1 → every source gets the error
  "restic 0.17.1 or newer required" and both commands fail with it. The same holds when the cache directory
  cannot be created or cleaned: the error is "cannot use <cache>: <reason>; run the install command again or sudo
  chown watchet-agent: <cache>", it takes precedence over the version error, the agent logs it as a warning and
  every other module keeps running (owner, 2026-12-12). A restic that could not be started or ended with an error →
  "cannot run restic: <reason>". Until the check succeeds, every reload and every command repeats it;
  once it does, the sources are checked and reported again.
- **S5-AGT-8** Restic events and diagnostics are read line by line with a 64 KiB line limit; longer lines are
  skipped. The module decodes `forget --json` and `snapshots --json` arrays as streams, with a 64 KiB limit per
  snapshot item or JSON token. The module holds no dump data (`S5-1`).

## Agent: dumps (`internal/agent/backup`)

- **S5-DMP-1** Dump argv per source (argv arrays, never a shell):

  | Source | Argv | Secrets |
  |---|---|---|
  | postgres, `host`/`socket` | `pg_dump -Fc --no-owner -h <host or socket dir> -p <port> -U <user> -d "dbname='<database>'"` | `PGPASSFILE` = a 0600 temp file with the escaped `host:port:database:user:password` line |
  | postgres, `docker` | `watchet-agent docker-exec [--env PGPASSWORD] <container> -- pg_dump -Fc --no-owner -U <user> -d "dbname='<database>'"` | `PGPASSWORD` in the environment, only with a `password_file` |
  | mysql, `host`/`socket` | `<mariadb-dump or mysqldump> --defaults-extra-file=<tmp> --single-transaction --quick --no-tablespaces --routines --triggers --events <database>` | the 0600 temp file holds `[client]` `user`, `password`, `host`/`port` or `socket` |
  | mysql, `docker` | `watchet-agent docker-exec --env MYSQL_PWD <container> -- <tool> --user=<user> --single-transaction --quick --no-tablespaces --routines --triggers --events <database>` | `MYSQL_PWD` in the environment |
  | sqlite | `sqlite3 -bail <path> ".timeout 30000" ["BEGIN; SELECT …"] ".backup <tmp>"`, then `sqlite3 <tmp> "PRAGMA integrity_check"` must print `ok`; an idle WAL database as below | — |

  The MySQL tool is the first of `mariadb-dump`, `mysqldump` that exists (inside the container for `docker`).
  `mysqldump` is never given `--databases`, so the dump restores into any database name. The database is passed
  as one argv element: for PostgreSQL inside a connection string (`'` and `\` escaped with `\`), so a name is
  never read as an option or a connection string of its own; for MySQL as the last argument, and a name starting
  with `-` is refused at `S5-CONF-2`.

  The last connection to a SQLite database in WAL mode removes its `-wal` and `-shm`, and `sqlite3` can open it again
  only by creating them, which the agent's read access does not allow. So when the file's header says WAL and there is
  no `-wal` next to the file (symlinks resolved), the first command reads it as
  `file:<path, percent-encoded>?mode=ro&immutable=1`. That copy counts only when size, modification time and the
  absence of `-wal` are the same after it. A copy during which the database changed, and a plain one that failed while
  the database became idle, are repeated, each time as the file is then; after 3 tries the dump fails. The test dump
  of `S5-SET-12` does the same.

  `.backup` starts over whenever another process commits. In WAL mode with a `-wal` present it runs inside a read
  transaction, which blocks no writer. Without WAL that transaction locks the writers out, so only the last try uses
  it (owner, 2026-12-31). A try before it gets a quarter of the remaining time; a lock error is followed by the next
  try, the end of that time by the last one. A last try that meets a lock fails with "the sqlite database is locked by
  another process". A path that is not a regular file fails with "the sqlite database is not a regular file" before
  `sqlite3` starts, and is never opened in a way that waits.
- **S5-DMP-2** `watchet-agent dump-check --type postgres|mysql|sqlite (--file <f> | -- <argv>)`: runs `argv` (or
  reads `f`), copies its stdout to its own stdout through a 256 KiB buffer, keeps the first 16 bytes and the last
  4 KiB, and passes stderr through. Marks: postgres starts with `PGDMP`; sqlite with `SQLite format 3\0`; mysql's
  last non-empty line starts with `-- Dump completed`. Exit 2 with "dump tool exited with code <n>" when the child
  failed; exit 3 with "framing check failed: <missing head|missing trailer>" when the mark is missing; else 0.
- **S5-DMP-3** `watchet-agent docker-exec [--env NAME]… <container> -- <argv>`: `Client.Exec` (`S5-DCK-1`) with
  each `NAME=<value of NAME in its own environment>`; stdout and stderr streamed; exits with the exec's exit code;
  a missing container → exit 125 with a message naming it.
- **S5-DMP-4** Backup argv: `restic backup --stdin-from-command --stdin-filename <name>.<dump|sql|sqlite> --host
  <server id> --tag watchet-src:<name> --tag watchet-run:<run_id> -- <self> dump-check --type <type> -- <dump
  argv>`; for sqlite the `.backup` and integrity check run first and the command is `<self> dump-check --type
  sqlite --file <tmp>`. `forget` selects a source by its `watchet-src` tag and groups by host (`S5-AGT-6`); the
  `watchet-run` tag lets a rerun find a snapshot that already landed (`S5-AGT-3`).
- **S5-DMP-5** Temp files live in `/var/cache/watchet-agent/tmp`, are created 0600 with `O_EXCL`, removed when the
  run ends and at module start.
- **S5-DMP-6** No secret in argv: a test runs a backup per source type with canary passwords and an agent token
  canary and asserts that no `/proc/<pid>/cmdline` of the agent's children (restic, `dump-check`, `docker-exec`, the
  dump tools) contains a canary.
- **S5-DMP-7** Unit tests: argv builders per type and placement (no `--databases`, `--no-tablespaces` present, no
  secret); `dump-check` with a missing head, a missing trailer, a failing tool and a good stream of 1 GiB generated
  on the fly with constant memory; `docker-exec` exit codes; temp file modes.
- **S5-DMP-8** Before a SQLite copy the free space of the target's file system must hold the database with its `-wal`
  and a reserve: 1 GiB or a twentieth of the file system, whichever is more, but never more than the copy itself. Else
  the run fails with "not enough free space in <dir> for a copy of the database: needs X, free Y" and nothing is
  written. The test dump of `S5-SET-12` lies under `/var/tmp`, not in `/tmp`, which is often kept in memory.
- **S5-DMP-9** `pg_dump` as `watchet_backup` to a loopback address gets `PGREQUIREAUTH=!password`: while PostgreSQL is
  down, any local program can listen on its port and ask for the password in clear text. libpq before 16 ignores the
  variable. Other users and hosts are left alone, since a server may ask for clear text on purpose.

## Agent: `backup setup` and `backup password` (`internal/agent/backup/setup`)

```bash
sudo watchet-agent backup setup [--laravel <dir>]… [--repo-password-file <f>] [--dry-run] [--yes] [--rotate]
                                [--existing-user <name> --password-file <f>]
sudo watchet-agent backup password [--confirm]
```

- **S5-SET-1** Root only (else exit 1). Reads `/etc/watchet-agent/agent.env`, calls `GET
  /api/watchet/agent/self` (route 146) with the agent token to learn the server id and `repo_url`; the hub
  unreachable → exit 1 before anything is changed. Every SQL statement goes to the client's stdin, never argv;
  admin credentials stay in memory and in child environments only.
- **S5-SET-2** Discovery: Docker containers (Docker API as root) whose image name, without registry, tag or
  digest, ends in `postgres`, `mysql` or `mariadb`; host servers by the sockets `/var/run/postgresql/.s.PGSQL.*`
  and `/var/run/mysqld/mysqld.sock`; each PostgreSQL socket port identifies a separate server. Laravel `.env`
  files in the `--laravel` directories and under `/srv` and
  `/var/www` down to depth 3. `.env` parsing: `KEY=value` lines, optional `export `, single or double quotes,
  `#` comments on their own line or after an unquoted value and a space; values with `${` are unresolvable.
  `DB_CONNECTION` `pgsql` → postgres, `mysql`/`mariadb` → mysql, `sqlite` → sqlite (`DB_DATABASE` or
  `database/database.sqlite` under the project). `DB_HOST` `127.0.0.1`, `localhost` or `::1` → the host server;
  equal to a discovered container's name or its `com.docker.compose.service` label → that container; anything
  else → listed as skipped, "remote database hosts are not supported". System databases (`postgres`, `template*`,
  `mysql`, `sys`, `information_schema`, `performance_schema`) are skipped. A database name, project path or SQLite
  path that is not valid UTF-8 or holds a control character (ESC included), and a container whose `POSTGRES_USER`
  does, are skipped with a note, so nothing discovered can drive the operator's terminal.
- **S5-SET-3** Confirmation: the list is printed numbered (server, database, planned source name); the answer is
  `all`, `none` or a comma list of numbers; `--yes` takes all; no terminal and no `--yes` → exit 1 "use --yes".
  Source names: the database name lower-cased, other characters → `-`, cut to 40, `-2`, `-3`… on collision with
  the file or each other.
- **S5-SET-16** Commands that setup runs as root or as a database's administrator have no home directory
  (`HOME=/nonexistent`), and its restic runs use no cache: the agent's cache belongs to the service account, which must
  neither pass settings to a client that runs as root nor find files of root there. A restic cache with another owner,
  left by a setup before this rule, is removed before the repository is opened.
- **S5-SET-17** New sources of a PostgreSQL on the host, from the rules of `pg_hba_file_rules` in their order: the first
  `local` rule for `watchet_backup` and each database takes a password (or is `trust`) → `socket`, also for a project
  with `DB_HOST=127.0.0.1`. Else, with a loopback `host` rule that uses `scram-sha-256` or `md5`, a server that
  listens there and a `pg_dump` of 16 or newer (S5-DMP-9) → `host: 127.0.0.1`; the Debian and Ubuntu packages
  (`peer` on the socket) come to this. A rule that only PostgreSQL can
  evaluate (a group, a regular expression, `samenet`, `hostssl`) must allow the same methods to be passed over. Else setup
  prints `local all watchet_backup scram-sha-256` to put first in `pg_hba.conf`, creates nothing and exits 3; but a project
  that connects over TCP itself keeps its connection when the loopback rules let `watchet_backup` in. An entry that
  `databases.yaml` already has is not changed; one on a socket that takes no password gets a note with the same line.
  The same database and
  port on the socket and on a loopback address is one source, so a rerun recognizes its own entry.
- **S5-SET-18** Without `restic.pw` and `--repo-password-file`, setup first opens the repository on the hub with a
  throwaway password. An existing repository → setup asks for the old password through `--repo-password-file` and exits
  1; it makes, prints and writes no new password.
- **S5-SET-19** A PostgreSQL database with large objects that `watchet_backup` may not read: setup names the database and
  prints the SQL that grants them (owner, 2026-12-31). `pg_read_all_data` does not cover large objects.
- **S5-SET-4** Admin access, per DB server: host PostgreSQL → `psql` run as OS user `postgres` (process
  credentials, not `sudo`) over the selected socket directory and port; host MySQL/MariaDB → `mariadb` or `mysql` as root over the
  socket without a password; Docker PostgreSQL → `psql -U <POSTGRES_USER or postgres>` through `Exec`; Docker
  MySQL/MariaDB → `mariadb`/`mysql -uroot` through `Exec` with `MYSQL_PWD` = `MYSQL_ROOT_PASSWORD` or
  `MARIADB_ROOT_PASSWORD` from the container's environment (container inspect). Failure, or a version below
  PostgreSQL 14, MySQL 8.0.20 or MariaDB 11.4 → the printed SQL of `S5-SET-10` for that server. `psql` runs with
  `search_path=pg_catalog`, so nothing that a database's owner created in it runs with the superuser's rights.
- **S5-SET-5** PostgreSQL: the `pg_hba` check runs first. Docker PostgreSQL whose first `local` rule matching
  `watchet_backup` and the selected databases has method `trust` → the role gets no password and dumps run over the
  container's socket. Otherwise the role gets a 32-character random password (`[A-Za-z0-9]`). SQL: `CREATE ROLE
  watchet_backup LOGIN [PASSWORD …]` (exists → `ALTER ROLE … PASSWORD` only with `--rotate`), `GRANT
  pg_read_all_data TO watchet_backup`, `GRANT CONNECT ON DATABASE <db> TO watchet_backup` per selected database
  (identifiers quoted). When a selected database has a table with row-level security enabled, `ALTER ROLE
  watchet_backup BYPASSRLS` too (`pg_dump` refuses such a table otherwise); without the admin rights for it, the
  printed SQL (`S5-SET-10`) includes the statement and the test dump of that source fails with "table <t> has
  row-level security; grant BYPASSRLS to watchet_backup".
- **S5-SET-6** `pg_hba` check, from `pg_hba_file_rules` (rows without `error`, in order): a rule is dangerous when
  its type is `host`, `hostssl`, `hostnossl`, `hostgssenc` or `hostnogssenc`, its databases include `all`,
  `sameuser`, `samerole` or a selected database, its users include `all`, `watchet_backup` or a `+group`, its
  address is not limited to loopback (`127.0.0.0/8`, `::1/128`; `samehost`, `samenet`, host names and `all` are not
  loopback), and its method is `trust`, or a password method (`password`, `md5`, `scram-sha-256`) while the role
  has a password; unless an earlier `reject` rule for user `watchet_backup` covers all addresses of that family.
  Any dangerous rule → setup prints the two `reject` lines to put first in `pg_hba.conf`, for a server on the host
  under two lines that keep `127.0.0.1` and `::1` with `scram-sha-256` (S5-SET-17), and the reload command,
  and stops for that server. Tests: the official image's rules with and without a password, a Debian default, a
  `host all all 0.0.0.0/0 md5` rule, the same rule after the reject lines.
- **S5-SET-7** MySQL/MariaDB: an existing `watchet_backup` user with a host other than `localhost` and `127.0.0.1`
  → refused ("drop it first"). `CREATE USER IF NOT EXISTS 'watchet_backup'@'localhost' IDENTIFIED BY …`, and
  `@'127.0.0.1'` too for a host server reached over TCP; `GRANT SELECT, SHOW VIEW, TRIGGER, EVENT, SHOW_ROUTINE ON
  *.*` (MySQL) or `… SHOW CREATE ROUTINE ON *.*` (MariaDB); `ALTER USER … IDENTIFIED BY` only with `--rotate`.
  Never a `'%'` host. `TRIGGER` and `EVENT` are kept although they are more than read rights (`TRIGGER` lets the
  user create and drop triggers, `EVENT` events): `mysqldump --triggers --events` cannot read their definitions
  without them, and a dump without triggers and events would restore an incomplete database. `backups.md` states
  it. The user can write no data and change no table (`S5-A9` checks `INSERT`, `UPDATE`, `DELETE`, `CREATE TABLE`
  and `DROP TABLE` fail).
- **S5-SET-8** SQLite: the agent user is added to the database file's group (`usermod -a -G`), the file (and
  `-wal` when present) gets `g+r`, `-shm` `g+rw`, the directory `g+rx`. The group is checked against an allowlist
  (owner, 2026-12-16): the primary group of the file's owner and a web server group (`www-data`, `nginx`, `apache`,
  `http`) are accepted; group `root` and a privileged group (`shadow`, `disk`, `adm`, `sudo`, `wheel`, `docker` and
  the others in `privilegedGroups`) are always refused; any other group is accepted only when the operator types its
  name (a y/N answer is not enough), and with `--yes` it is refused with a note to rerun setup without `--yes`. The
  group membership is added last, only after every permission change succeeded. A SQLite path from a project's
  `.env` must resolve, symlinks followed, to a file inside that project; otherwise the candidate is skipped with a
  note. Before the changes setup resolves the path again and refuses it unless it is still the file discovery
  checked; it opens the file, `-wal`, `-shm` and the directory inside the project (`os.Root`) and changes the modes
  through those descriptors, so a directory swapped for a symlink cannot redirect them; a file with another hard
  link is refused. The changes are printed and asked (y/N, or the typed group name) unless `--yes`. A changed group
  membership makes setup restart the agent instead of reloading it.
- **S5-SET-9** Writes, atomic (temp, fsync, rename): DB passwords to `/etc/watchet-agent/secrets/<key>.pw` (`key` =
  `host-postgres` for port 5432, `host-mysql` for 3306 and for the server behind the MySQL socket, whatever its port,
  `host-postgres-<port>` and `host-mysql-<port>` for other ports, and for 3306 when the server behind the socket does not
  use it, or `docker-<container>`; a server found only through a
  project's dotenv file never gets the password of another one),
  0640 root:watchet-agent; new sources appended to
  `databases.yaml` as text in the subset of `S5-CONF-1`, existing entries and comments kept byte for byte, a name
  already in the file kept as it is; the file 0640 root:watchet-agent. An existing entry is tested with its own user
  and password file (`S5-SET-12`), which the agent goes on using.
- **S5-SET-10** Printed SQL (no admin access, old version, `--dry-run`): the exact statements of `S5-SET-5` or
  `S5-SET-7` with `<password>` in place of the password, the `pg_hba` lines where they apply, and the command
  `sudo watchet-agent backup setup --existing-user watchet_backup --password-file <f>`. A discovered server
  whose databases cannot be listed remains selectable. Its printed plan uses `<database>` and includes
  `--database <database>` in the follow-up command when the name is unknown. Every discovered value in a printed
  command (database names, users, hosts, paths) is one shell word, in single quotes when it holds anything beyond
  letters, digits and `@%+=:,./_-`; a server found only through a Laravel project gets its `DB_HOST` as `psql -h`.
  Setup exits 3 when any selected server needs such manual steps, 0 otherwise.
- **S5-SET-11** `--existing-user <name> --password-file <f>`: for the servers without admin access, the sources
  use that user and a copy of that password (one trailing newline removed; at least 8 bytes, else exit 1, so the
  masker of `S5-AGT-5` always applies). A server found only through a project's dotenv file gets it only from its own
  `<key>.pw`, or from a file outside the secrets directory when it is the only selected server without admin access.
  Repeat `--database <name>` to name each database on a selected server
  whose admin listing failed. The test dump decides. Everything setup prints passes the same masker
  with every password it read or generated, except the one deliberate print of a generated repository password
  (`S5-PWD-2`).
- **S5-SET-12** Test dump: per selected source, the real dump through `dump-check` to `/dev/null`, run with the
  process credentials and groups of user `watchet-agent`, timeout 10 min. Temporary artifacts are created in
  a root-controlled directory and assigned through their open file descriptors. Prints `shop (PostgreSQL 16.4): ok, 12
  MB, 3.1 s` or the error. Then `systemctl reload watchet-agent` (or restart, `S5-SET-8`; skipped with a note when
  systemd is absent).
- **S5-SET-13** `--dry-run` prints discovery, checks and planned changes with secrets masked and changes nothing:
  no SQL that writes, no file, no repository init.
- **S5-SET-14** Rerun: nothing is rotated without `--rotate`; grants are applied again (idempotent); existing sources
  are kept; the repository is checked, not created (`S5-PWD-3`), unless the hub has an empty one for the server
  (`S14-TGT-13`): that one is initialized with the password the server has. With sources and a repository password on
  the server this comes before the discovery, so it needs no database that setup can reach and none is selected;
  `--dry-run` skips it. A test runs setup twice and compares users, grants, files and the repository. With `--rotate`
  or `--existing-user` the new password also goes to the password file of every existing entry of that server with the
  same user. An entry that names another user, no password file, `restic.pw` or a file that an entry of another server
  or user names too is not brought up to date: when it was selected or has the same user, setup prints the `user` and
  `password_file` lines to put into it, skips its test dump and exits 3.
- **S5-SET-15** PostgreSQL gets the password of `watchet_backup` as a SCRAM-SHA-256 verifier, in the SQL setup runs and
  in the saved `.sql` file: a server that logs statements then has no password in its log. A password outside printable
  ASCII is sent as it is, because PostgreSQL normalizes it before hashing.

### Repository password

- **S5-PWD-1** First run without `/etc/watchet-agent/secrets/restic.pw`: 32 random bytes, base64url without padding
  (43 characters), or the content of `--repo-password-file` (one trailing newline removed; 20–1024 bytes; no other
  control character). Written atomically 0640 root:watchet-agent; the secrets directory is 0750
  root:watchet-agent.
- **S5-PWD-2** A generated password is printed once with the warning "This password is the only key to your backups.
  Watchet does not have it and cannot recover it. Store it in your password manager now."; interactively setup asks for
  its last 4 characters (3 attempts) and on success writes `restic.confirmed` (RFC 3339 time, 0640); `--yes` skips the
  question and leaves it unconfirmed. A password from `--repo-password-file` is not printed and counts as confirmed.
  `backup password` prints it (root only); `--confirm` writes `restic.confirmed`.
- **S5-PWD-3** Repository init through the hub with the env of `S5-AGT-2`: `restic cat config`; exit 10 → `restic
  init`; exit 12 → stop with "the repository on the hub was created with another password; run setup with
  --repo-password-file <the old password>"; exit 0 → nothing.
- **S5-PWD-4** The password exists only in `restic.pw` and in restic's process environment through
  `RESTIC_PASSWORD_FILE`; never in argv, a report, a config section, a log line, a run row, the hub database or
  any hub file.
- **S5-PWD-5** Canary: an integration run with a canary repository password and a canary agent token through setup,
  backup, maintenance and restore greps the hub database file, every file under the hub data directory, the hub's
  and agent's log output, the agent's spool and journal, and the children's `/proc/<pid>/cmdline`; the password
  appears nowhere outside `restic.pw` (it cannot appear inside the encrypted repository files).

## Installer (`internal/installer`)

- **S5-INS-1** `--backup`: the restic release `restic_<v>_linux_<amd64|arm64|arm>.bz2` from
  `https://github.com/restic/restic/releases/download/v<v>/` with `curl -fsS -L --max-redirs 5 --proto '=https'
  --proto-redir '=https'` (GitHub answers with a redirect to its download host); its SHA-256
  compared with the value rendered from `installer.ResticSHA256` (one per arch, compiled into the script); mismatch →
  exit 1, neither restic nor the agent installed; `bzip2 -d`; installed 0755 root as
  `/usr/local/lib/watchet-agent/restic` (`.new` then
  `mv`); skipped when that file already reports the pinned version. `bzip2` missing → exit 1 "bzip2 is required for
  --backup".
- **S5-INS-2** Creates `/etc/watchet-agent/secrets/` (0750 root:watchet-agent) and `/var/cache/watchet-agent/`
  (0700 watchet-agent), writes the drop-in `/etc/systemd/system/watchet-agent.service.d/backup.conf` with
  `[Service]`, `ReadWritePaths=/var/cache/watchet-agent` and `ExecReload=/bin/kill -HUP $MAINPID` (`E14`), then
  `daemon-reload` before the restart of
  `S1-INS-6`.
- **S5-INS-3** At the end, when `/dev/tty` can be opened, the script asks "Run watchet-agent backup setup now?
  [y/N]" reading from `/dev/tty` and runs it on `y`; otherwise it prints the command. It warns that Docker sources
  need `--docker`.
- **S5-INS-4** Without `--backup` nothing of this runs and an existing restic is left alone; the script still
  passes `shellcheck -s sh`; the golden script is updated. The installer test serves the release through a fixture
  that answers the first request with a 302 to a second https path, so the redirect flags are exercised.
- **S5-INS-5** The restic pin: the newest restic release at WP-01 time (at least 0.17.1); version and per-arch
  SHA-256 in `internal/installer/restic.go`, the version in `docs/deps.md` with its license (BSD-2) and why
  (dump encryption and transfer on the agent). The test suite downloads the same pinned release for the build
  host's arch into `.cache/restic/<v>/` (`make restic-bin`), verifying the SHA-256.

## Self metrics and dashboard

- **S5-OBS-1** Registered through `App.RegisterMetrics`: `watchet_backup_requests_total{op="create|read|list|
  delete",result="ok|refused|error"}` (`refused` = 403, 411, 413, 429, 507), `watchet_backup_storage_bytes{kind=
  "used|trash"}` (hub-wide), `watchet_backup_uploads_in_flight`. The limiter names `backups.run_now`,
  `backups.maintain` and `backups.read_token` join `watchet_ratelimit_rejected_total`. Labels are fixed sets only
  (`S0-OBS-2`).
- **S5-DSH-1** Dashboard key `backups`: `{jobs, ok, failed, missed, running, latest}` over the enabled jobs of live
  servers of the workspace: `jobs` their count, `ok` with `last_status` `success`, `failed` with `failed` or
  `outcome_unknown`, `missed` with `missed_since_ms` set, `running` with a run `queued` or `running`; a job whose
  source is no longer in the agent's report (`present` 0) counts as `missed`, never as `ok`; `latest` = at
  most 5 runs of those jobs by `created_ms` descending (ties by id descending), each
  `{run_id, job_id, name, server, status, at_ms}`, `name` the job's label or its source name, `at_ms` the first set
  of `finished_ms`, `started_ms`, `created_ms` (owner, 2026-12-12: the card lists the latest runs).
