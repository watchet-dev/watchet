# Stage 0 — Operations: jobs, health, metrics, backup, CLI, serving, deployment, CI

## Jobs (`internal/hub/jobs`)

```go
type Schedule interface { Next(after time.Time) time.Time; String() string }
func Cron(expr string, loc *time.Location) (Schedule, error) // 5 fields, robfig/cron standard parser; descriptors (@daily) refused
func Every(d time.Duration) Schedule

type Job struct {
    Name     string        // [a-z_]{2,32}, unique
    Schedule Schedule
    Timeout  time.Duration
    Run      func(ctx context.Context) error
    OwnAlert bool          // S0-JOB-8
}
func NewRunner(c clock.Clock, log *slog.Logger) *Runner
func (r *Runner) Register(j Job) error                     // before Start only
func (r *Runner) Reschedule(name string, s Schedule) error
func (r *Runner) RunNow(ctx context.Context, name string) error // runs now and waits; ErrRunning if a run is in progress
func (r *Runner) Status() []Status // Name, Schedule, Running, NextRun, LastStart, LastFinish, LastErr, Runs, Failures, Skipped
func (r *Runner) Late(from time.Time) (late []Late, undecided []string) // S0-JOB-8
func (r *Runner) Start(ctx context.Context)
func (r *Runner) Stop(ctx context.Context) error
```

- **S0-JOB-1** A job runs when the (fake) clock reaches its next time; the next time is computed from the schedule
  after each run starts.
- **S0-JOB-2** At most one run per job at a time: a due time reached while it runs is skipped and counted in
  `Skipped`; `RunNow` during a run returns `ErrRunning`.
- **S0-JOB-3** A run gets a context with the job's timeout; an error, a timeout or a panic is recorded in
  `LastErr` and `Failures` (a panic with its stack in the log) and the runner continues.
- **S0-JOB-4** Runs missed while the hub was down are not replayed: after start the first run is the schedule's
  next time after now.
- **S0-JOB-5** `Stop` cancels running jobs' contexts and returns when they finish or its context ends.
- **S0-JOB-7** A job that works through objects (backups, heartbeats, windows, domains, incidents) goes through them with
  `jobs.Each`: every object has its own transaction, and one that fails or panics does not stop those after it. The run
  still counts as failed, and its error names up to 5 of them.
- **S0-JOB-8** `Late(from)` returns the jobs that do not get their work done: the last 3 runs or more failed and the first
  of them ended at least 5 minutes ago, or the run in progress is 5 minutes past its timeout. Failed runs and not the
  time since the last success decide, so a paused process or a clock that jumps makes no job late. Failures before
  `from` do not count. A job with `OwnAlert` (`selfbackup`, `disk_check`, `maintenance_hourly`, the address refresh,
  `backups_reconcile`, `backups_targets`) is late only by a run that does not end: its failures are told in another way.

Stage 0 jobs:

| Job | Schedule | Timeout | Does |
|---|---|---|---|
| `selfbackup` | `settings.self_backup_cron`, UTC | 10 min | self-backup + keep (§ Self-backup) |
| `health_probe` | every 10 s | 8 s | DB write probe and component checks (§ Health) |
| `disk_check` | every 30 s | 5 s | free-space guard (`S0-DB-18`) |
| `sessions_gc` | every 6 h | 1 min | deletes sessions whose `expires_ms` or `revoked_ms` is more than 30 d in the past, 500 per transaction |
| `heartbeat` | every 60 s, only when `WATCHET_HEARTBEAT_URL` is set | 10 s | § Heartbeat |

- **S0-JOB-6** `sessions_gc` deletes exactly the sessions described and nothing else (fake clock fixture with
  active, idle-expired, absolutely expired and revoked sessions at the boundaries).

## Health (`internal/hub/health`)

```go
type Check func(ctx context.Context) error // nil = ok; the error text becomes `detail` and must hold no workspace data
func (r *Registry) Register(name string, c Check) error // [a-z_]{2,32}, unique, before start
func (r *Registry) Snapshot() Snapshot                 // cached state; Stage 1 opens hub_health from it
```

- **S0-HLT-1** `GET /api/watchet/health` answers from cached state only (no DB access per request):
  `200 {"ok":true,"version":"…","db_ok":true,"components":{"disk":{"ok":true,"detail":""}}}`; `503` with
  `ok:false` when `db_ok` is false or any component fails. `Cache-Control: no-store`. Stage 0 registers `disk`.
  Only a signed-in hub admin gets this body; anyone else gets `{"ok":…}` alone with the same status, so the
  version and the failure details stay private.
- **S0-HLT-2** Job `health_probe` runs a no-op `db.Write` with a 5 s deadline and every registered check with a
  2 s timeout. A check that does not return within a second after its timeout (a read on a stalled disk) counts as
  failed and is not started again before it returns, so the run always ends and the status never stays green behind it.
  The DB and each component turn failing only after 3 consecutive failed evaluations and recover
  after one success (R-28: one slow probe under contention is not a failure). Test with a blocked writer fixture
  and the fake clock: 200 after one and two failures, 503 after the third, 200 after one success.
- **S0-HLT-3** A failing component's `detail` is the check's error text passed through `redact.String`, at most 200
  bytes.
- **S0-HLT-4** `watchet healthcheck` requests `http://127.0.0.1:<port>/api/watchet/health` (the listen port; host
  `127.0.0.1` also when listening on `0.0.0.0` or `::`) with a 3 s timeout and exits 0 only on 200 with `"ok":true`,
  1 otherwise (running hub, stopped hub, unhealthy hub).

## Self metrics and system (`internal/hub/settings`)

- **S0-OBS-1** `GET /api/watchet/self/metrics` (policy `Machine(metrics)`): token unset → 404 for every caller;
  missing or wrong `Authorization: Bearer` → 401 (constant-time comparison); valid → 200
  `text/plain; version=0.0.4` in Prometheus text format, written by hand (no client library).
- **S0-OBS-2** Metrics exposed: `watchet_build_info{version,commit}`, `watchet_uptime_seconds`,
  `watchet_process_resident_memory_bytes` (from `/proc/self/status` `VmRSS` on Linux), `watchet_go_heap_bytes`,
  `watchet_go_goroutines`, `watchet_db_write_queue{priority}`, `watchet_db_commits_total`,
  `watchet_db_rollbacks_total`, `watchet_db_busy_total`, `watchet_db_write_seconds_sum|_count|_max`,
  `watchet_http_responses_total{class}` (`2xx…5xx`), `watchet_auth_logins_total{result}` (`ok|fail|throttled`),
  `watchet_ratelimit_rejected_total{limiter}`, `watchet_job_last_success_timestamp_seconds{job}`,
  `watchet_job_failures_total{job}`, `watchet_disk_free_bytes`, `watchet_disk_low`. Label values come only from
  fixed sets: no user, workspace, path or IP ever becomes a label.
- **S0-OBS-3** `GET /api/watchet/system` (admin) returns `{version, commit, build_date, go_version, sqlite_version,
  started_ms, uptime_s, rss_bytes, goroutines, data_dir, data_dir_bytes, db_bytes, wal_bytes, disk_free_bytes,
  disk_low, config:[{key, value, source}], url_locks:{public_url, machine_url}, keyring:{active_kid, kids},
  jobs:[Status], writer:{queue_normal, queue_low, commits, rollbacks, busy, slow}}`; secret config values are
  shown as `set`/`unset`, the heartbeat URL as its host only; every config key declares how it is shown, and a key
  that does not is shown as `set`/`unset` (owner, 2026-12-15); `data_dir_bytes` is cached for 60 s.

## Heartbeat (`internal/hub/heartbeat`)

- **S0-HB-1** While `WATCHET_HEARTBEAT_URL` is set and the cached health is ok, job `heartbeat` sends `GET` to it
  every 60 s: 10 s timeout, at most 3 redirects, no cookies, `User-Agent: watchet/<version>`. While the health is
  failing nothing is sent, so the external service alerts.
- **S0-HB-2** Heartbeat failures are logged at warn at most once per 10 min with the URL reduced to its host, and
  never affect health.
- **S0-HB-3** With the heartbeat unset the hub opens no outbound connection at all (NFR S0-6): enforced statically
  by `S0-ARCH-7` and checked in acceptance by sampling the process's sockets (`/proc/<pid>/net/tcp{,6}` against its
  socket inodes) every 100 ms through `S0-A1`…`S0-A4`: no remote address other than loopback.

## Self-backup and restore (`internal/hub/selfbackup`)

```go
func (s *Service) Create(ctx context.Context, trigger string) (Info, error) // "api" | "schedule" | "cli"
func (s *Service) List() ([]Info, error)                                     // Info{Name, Size, Created}
func (s *Service) OnRestore(f func(ctx context.Context, tx *db.Tx, report io.Writer) error) // before start
func Restore(ctx context.Context, dataDir string, archive string, keys *secrets.Keyring, hooks []RestoreHook, out io.Writer) error // CLI only
type RestoreHook func(ctx context.Context, tx *db.Tx, report io.Writer) error
func (a *App) RestoreHooks() []selfbackup.RestoreHook // app package: runs every module's Register without Start and returns the OnRestore hooks in order
```

Archive `<dir>/backups/watchet-<YYYYMMDDTHHMMSSZ>.tar.gz` (a `-2`, `-3` … suffix if the name exists), entries in
this order: `manifest.json`, `watchet.db`.

```json
{"format":1,"version":"0.1.0","commit":"abc1234","created_ms":1764000000000,"last_migration":4,
 "sqlite_version":"3.50.1","key_id":"<active kid>","key_ids":["<every kid used in the DB>"],
 "db_size":123456,"db_sha256":"<hex>"}
```

- **S0-BAK-1** `Create`: `db.Snapshot` (`VACUUM INTO`) to a temp file in `<dir>/backups/`, `PRAGMA quick_check` on
  the copy must return `ok`, the manifest is built, the archive is written to a temp name, `fsync`ed, renamed,
  the directory `fsync`ed, the temp DB removed. Writers keep working during the snapshot (test: writes during a
  backup succeed and the backup is consistent). Order against the audit row: the archive is complete and
  `fsync`ed under its temp name before the audit transaction; the rename follows the commit. A rename failure after
  the commit is returned as an error and logged; the audit row stays as the record of an attempt, and the temp
  file is removed. The same order applies to `backup download` (S0-BAK-10).
- **S0-BAK-2** `self_backup_keep` is a number of days (owner, 2026-12-31): after each successful backup the newest archive
  of each of the newest `self_backup_keep` UTC days that have one stays, and so do the newest `self_backup_keep`
  archives, whatever their day; the others that match the name pattern go. Many archives of one day therefore push out no
  earlier day. Other files in `backups/` are never touched, but
  for the hub's own folder of a backup that was killed (`.backup-*`): the next backup and the next start remove it. The
  start also removes from the data dir what a killed restore (`.restore-*`), pre-migration copy (`.pre-*.db.tmp`) or key
  generation (`.encryption-key-*`) left, and a restore what an earlier one left.
- **S0-BAK-3** One backup at a time: a second `Create` while one runs → `backup_running` (409 over HTTP). Free space
  below `2 × db size + WATCHET_MIN_FREE_MB`, or the disk guard active → `disk_low` (503) and nothing written. A
  snapshot larger than the restore cap of `S0-BAK-7` (10 GiB) → `backup_too_large` (409): nothing written, no
  archive removed, and a scheduled run counts as a failed job.
- **S0-BAK-4** An archive holds exactly `manifest.json` and `watchet.db` as regular files, mode `0600`, and never
  the key file or any key material: a test helper unpacks every archive any test produces and checks.
- **S0-BAK-5** The `selfbackup` job uses `settings.self_backup_cron` in UTC; each backup writes
  `selfbackup.create` with its trigger (actor `system` for the schedule).
- **S0-BAK-6** No HTTP route serves an archive: `GET /api/watchet/self-backups/<name>` and any other path → 404;
  `watchet backup download` is the only way out (O-12).
- **S0-BAK-7** `Restore` validates before touching anything: the data dir lock can be taken (a running hub →
  refuse); the archive has exactly the two entries, both regular files with plain names, `watchet.db` ≤ 10 GiB
  uncompressed (read through a counting reader that stops at the cap); `manifest.json` ≤ 64 KiB, `format` = 1;
  the DB's SHA-256 matches; every manifest `key_ids` entry is in the keyring (else refuse, listing the missing
  kids); the DB's migration version is ≥ 4 (the audit log exists) and ≤ the binary's newest; `PRAGMA
  quick_check` = `ok`. An archive of an older schema keeps it, so a newer binary can restore the backup taken before
  an upgrade and the older one then opens it.
- **S0-BAK-8** Restore is a security transition: in one transaction on the restored DB it deletes every session,
  revokes every open invite, gives every deleted workspace that is not purged yet its full 7 days again and names it in
  the report (it may have been restored after the backup), runs every `OnRestore` hook in registration order (each may write lines to the
  report), sets every `counters` value to max(restored value + 10 000, value in the replaced DB + 1) — the
  replaced DB's value counts only when one exists; with a clean data dir the gap of 10 000 is the guarantee
  (documented: identifiers issued after the backup are not reused while fewer than 10 000 were issued) — and
  writes `hub.restored`. The CLI collects the hooks with `App.RestoreHooks()` before calling `Restore`; then it prints the report and the
  standing reminder that agent tokens and DSN keys rotated after the backup are valid again.
- **S0-BAK-9** The replaced DB is kept as `<dir>/pre-restore-<UTC>.db` (written with `VACUUM INTO` from the old DB
  before the swap); the restored DB is moved into place with a rename, and pending migrations run on the next
  start with the usual snapshot. SQLite would replay a `watchet.db-wal` left beside the restored DB, so none stays
  there: before the rename `watchet.db-shm` is removed, and a WAL whose DB was moved or deleted by hand is kept as
  `pre-restore-<UTC>.db-wal`, under a name no kept DB has, and named in the report. A replaced DB that SQLite cannot
  read (damaged, or no database) does not stop the restore: it is renamed with its WAL to `pre-restore-<UTC>.db` as it
  is, the report says so, and the counters go by the gap of `S0-BAK-8` alone. A restore cut at any point can be run
  again.
- **S0-BAK-10** `watchet backup download <name> --out <file>` accepts only names matching the archive pattern (no
  path separators), writes `<file>` with mode `0600`, refuses to overwrite without `--force`, and writes
  `selfbackup.download`.
- **S0-BAK-11** `POST /api/watchet/self-backups` has 10 minutes, as the scheduled job does, instead of the general
  request deadline, so a database that takes longer to copy than an ordinary request is still backed up.
- **S0-BAK-12** A scheduled self-backup that fails opens the hub-level alert `selfbackup_failed` (warning, URL
  `/admin/backups`) with the error as its reason; the next one that succeeds resolves it. It is no health component: the
  hub itself works, and its public health stays green.

## CLI (`cmd/hub`, `internal/hub/cli`)

Every command takes `--dir` and the config env like `serve`. Exit codes: 0 success, 1 failure, 2 usage error.

| Command | Hub may run | Does |
|---|---|---|
| `serve` | — | the server |
| `version` | yes | `watchet <version> (commit <c>, built <d>, <go version>)` |
| `healthcheck` | yes | `S0-HLT-4` |
| `user list` | yes | email, name, admin, disabled, created — never hashes |
| `user create-admin <email> --name <name> [--password-stdin]` | yes | the first admin and any later one (04 `S0-SETUP-2`) |
| `user reset-password <email> [--password-stdin]` | yes | sets a new password: generated (20 Crockford base32 chars, printed once) or the first stdin line (validated); revokes all sessions |
| `user make-admin <email>` | yes | `is_admin = 1` |
| `user reset-2fa <email>` | yes | turns two-factor sign-in off, admins included: deletes the secret and the recovery codes, revokes all sessions, audits `user.reset_2fa` (`S18-RST-2`) |
| `user disable <email>` | yes | `disabled = 1`, revokes sessions, notifies the workspaces the user owns (`S6-ADM-5`); refused for the last enabled admin |
| `backup create --out <file> [--force]` | yes | an archive at `<file>` (`S0-BAK-1/4`, trigger `cli`) |
| `backup list` | yes | archives in `<dir>/backups/` |
| `backup download <name> --out <file> [--force]` | yes | `S0-BAK-10` |
| `backup restore <file>` | no | `S0-BAK-7…9` |
| `key generate` / `key status` / `key reencrypt` | yes / yes / no | `S0-KEY-11` |

- **S0-CLI-1** Each command's success output, failure message and exit code are covered by acceptance tests
  (including: unknown email → 1, missing argument → 2, `restore` and `reencrypt` while the hub runs → 1).
- **S0-CLI-2** Every command that changes data writes its audit row with actor `cli`.
- **S0-CLI-3** No command takes a password or key as an argument (argv is visible in `ps`); secrets come from
  stdin.
- **S0-CLI-4** `user reset-password` and `user disable` while the hub runs take effect on the user's next request
  (401), without restarting the hub.

## SPA handler (`internal/hub/webui`, `web/`)

- **S0-WEB-1** `web/embed.go` declares `//go:embed all:build` and exports `Build fs.FS`; `web/build/.gitkeep` is
  committed and `.gitignore` ignores every other file in `web/build/`. Without `index.html`, `GET /` answers 200
  with a built-in page saying the UI is not built (`make web`), with the same headers as `index.html`.
- **S0-WEB-2** Only `GET` and `HEAD` (others → 405). `/api/…` and `/dl/…` never reach this handler. An existing
  file is served; a missing path whose last segment has no `.` → `index.html` (200); a missing path with an
  extension → 404; no directory listings.
- **S0-WEB-3** Files under `/_app/immutable/` get `Cache-Control: public, max-age=31536000, immutable`; all others,
  `index.html` included, `no-cache`. `ETag` = quoted first 16 hex chars of the content's SHA-256, computed at start;
  a matching `If-None-Match` → 304.
- **S0-WEB-4** When `<file>.br` exists and `Accept-Encoding` allows `br` (q > 0) it is served with
  `Content-Encoding: br`; else `<file>.gz` with `gzip`; else the file. `Vary: Accept-Encoding` on every response
  with a compressed variant; `Content-Type` from the original extension. The SPA build writes both variants of
  the text files it outputs, HTML, JS, CSS and JSON among them (adapter-static `precompress`).
- **S0-WEB-5** HTML responses carry `Content-Security-Policy: default-src 'self'; script-src 'self' <hashes>;
  style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; frame-ancestors 'none';
  base-uri 'self'; form-action 'self'; object-src 'none'`; every SPA response carries `X-Frame-Options: DENY`,
  `X-Content-Type-Options: nosniff`, `Referrer-Policy: same-origin`, and HSTS when the public URL is https.
- **S0-WEB-6** `<hashes>` are the `'sha256-…'` values of every inline `<script>` (no `src`) in the embedded
  `index.html`, computed at start, so the SvelteKit bootstrap runs under the CSP without `'unsafe-inline'`
  (fixture test: the hash of a fixture's inline script is in the header; editing the script changes it).
- **S0-WEB-7** Encoded traversal (`/..%2f`, `/%2e%2e/`, backslashes, NUL) never reads outside the embedded FS
  (table test).
- **S0-WEB-8** A path no SPA route takes shows "Page not found" with a link to the overview, inside the app shell
  (catch-all route of the `(app)` group); a guest goes through the sign-in redirect first, like on every app page.
  Detail pages keep their own "not found" states (added 2026-12-12) `[manual]`.

## Agent binary (`cmd/agent`)

Release builds of the agent and their download are specified in [Stage 8](../stage-8/00-releases.md).

- **S0-DIST-5** `watchet-agent version` prints the same version line format as the hub; any other argument prints
  usage and exits 2; the agent binary is CGO-free and ≤ 15 MB stripped (NFR S0-2).

## Deployment (`compose.yaml`, `deploy/Dockerfile`, `docs/install.md`)

One install path: Docker, from the released image (Stage 8) or built locally from the checkout. No systemd unit;
TLS and a reverse proxy are the operator's, with reference configs in `test/proxy`.

- **S0-DEP-1** `deploy/Dockerfile`: multi-stage, base images pinned by digest. The build stage compiles the
  checkout (`make web`, then the hub with the `VERSION`/`COMMIT`/`DATE` build args); the
  final stage is `gcr.io/distroless/static-debian12:nonroot` (UID 65532) holding only `/watchet`; `ENV
  WATCHET_HTTP=0.0.0.0:8090 WATCHET_DATA_DIR=/data`; `VOLUME /data`; `EXPOSE 8090`; `HEALTHCHECK CMD
  ["/watchet","healthcheck"]` with a start period of 5 minutes for the migration of a large database (a longer one
  goes on, the container only shows as unhealthy meanwhile); `ENTRYPOINT ["/watchet"]`, `CMD ["serve"]`.
  `test/proxy` checks with `docker inspect` that the image's user is 65532 and that the container turns healthy.
- **S0-DEP-2** `compose.yaml` in the repo root: one service `watchet` built from `deploy/Dockerfile` (image
  `watchet:local` unless `WATCHET_IMAGE` names another) with `user: ${WATCHET_UID}:${WATCHET_GID}` (the Makefile
  passes the caller's ids, so the files in the data dir belong to the person who runs it),
  `restart: unless-stopped`, `mem_limit: 200m`, `read_only: true`, `tmpfs: /tmp`, `cap_drop: [ALL]`,
  `security_opt: [no-new-privileges:true]`, a log of at most three files of 10 MB, the bind mount
  `${WATCHET_DATA:-./data}:/data`, the port `${WATCHET_PORT:-9090}:8090`, `WATCHET_PUBLIC_URL` defaulting to
  `http://localhost:${WATCHET_PORT:-9090}`, and an optional `.env`. `test/proxy` starts it on a temp data dir and
  checks these settings with `docker inspect`, that the data files belong to the given UID, and that an admin
  created with `make prod-admin`'s command signs in through the published port.
- **S0-DEP-8** The checkout runs two hubs from `compose.yaml` as two Compose projects (owner, 2026-11-25):
  **prod** (project `watchet`, image `watchet:prod`, port `WATCHET_PORT` or 9090, data `./data`) is built from
  `git archive origin/main` after `git fetch`, so the folder's branch and uncommitted changes never reach it;
  **dev** (project `watchet-dev`, image `watchet:dev`, port `WATCHET_DEV_PORT` or 9091, data `./data-dev`, no
  heartbeat) is built from the folder as it is. The dev public URL is `WATCHET_DEV_PUBLIC_URL`, else the prod URL
  with the dev port `[review]`.
- **S0-DEP-3** `test/proxy/Caddyfile` (single origin) and `test/proxy/Caddyfile.split` stay as the reference
  reverse-proxy configs for a later public install, used by the proxy test: `{$WATCHET_DOMAIN} { encode zstd
  gzip; reverse_proxy watchet:8090 }`, no access log; in the split file the UI host proxies everything and the
  machine host proxies only the machine path list and answers 404 for the rest. A test checks that every route
  with host class `MachineHost` in `Routes()` is matched by the split file's list.
- **S0-DEP-5** `docs/install.md` is written for someone who has never seen the project and covers: one hub from
  the released image (Stage 8) with a pinned version, behind Caddy as in `test/proxy` (`compose.yaml` with the
  settings of S0-DEP-2, the `Caddyfile`, `WATCHET_TRUSTED_PROXIES`), the private-network variant without a proxy,
  the first admin; the data dir on a local disk (SSD or VPS disk, not an SD card, not NFS/SMB) and why; backing up
  the key file separately; the everyday `docker compose` commands; upgrade (back up, change the tag, pull);
  restore; moving the hub (stop, copy the directory, start); key rotation (`S0-KEY-13`); the heartbeat
  recommendation. `CONTRIBUTING.md` covers, for contributors, the two hubs of S0-DEP-8 (`make prod`, `make dev`,
  the `.env` keys `WATCHET_PORT`, `WATCHET_PUBLIC_URL`, `WATCHET_DATA` and their `WATCHET_DEV_*` counterparts,
  the `prod-` and `dev-` targets) `[review]`.
- **S0-DEP-6** A fresh install by `docs/install.md` from a published release on a host with a domain: the
  compose file and `Caddyfile` as written, the first admin, sign-in from another machine, settings, a self-backup,
  `backup list` and `backup download` `[manual]`.

Make targets for the hubs (all through `docker compose`): `prod` and `dev` (create the data dir, build, start,
wait until healthy, print the address), and for each hub with a `prod-` or `dev-` prefix: `down`, `restart`,
`logs` (follow), `ps`, `admin` (asks for email, name and the password twice, then runs `watchet user
create-admin … --password-stdin` in the container), `backup` (a self-backup now), `backups` (list them),
`cli ARGS='…'` for any other CLI command and `cli-offline ARGS='…'` for one that needs the hub stopped.

## Make targets

`build` (hub for the host) · `agents` (the release files in `dist/release/`, S8-BLD-1) · `build-all` (hub for
linux/amd64, linux/arm64, darwin/arm64) · `test` (`go test -race -shuffle=on -count=1 ./...` with coverage) · `test-shard`
and `merge-shards` (`test` in parts, for CI) · `lint` ·
`itest` (acceptance, tag `itest`) · `proxytest` (tag `proxytest`, needs Docker) · `memtest` (`go test -tags
memtest ./tools/memtest`) · `fuzz` (every fuzz target for `FUZZTIME`, default 30 s) · `trace` · `size` (`go test
-tags size ./tools/size` after `build-all`) · `web` (runs the frontend build when `web/package.json`
exists, else prints that it is skipped) · `run` (`go run ./cmd/hub serve --dev --dir ./wt_data`) · `verify` (lint,
test, coverage gates, trace, itest, size; no fuzz, owner 2026-12-16).

## CI (`.github/workflows/ci.yml`)

- **S0-CI-1** On pull requests to `main` and pushes to `main`, and only in `watchet-dev/watchet` (owner, 2026-12-15),
  `ci.yml` runs in parallel jobs: `test` (`make test-shard`: the packages of `make test` in `SHARDS` parts, with
  `-race`; part 1 also runs `test-sites` and `test-hostproc`), `acceptance` (`itest`, `memtest`), `lint`, `web`
  (`webcheck`, `web`, `notices` and a build of the hub image, which is started once and published nowhere) and, after
  the first two, `trace` (`make merge-shards`: the results of the parts together, which fails when a package finished
  in no part, and the coverage gates; `make trace CI_ONLY=1` over all results, which requires every untagged ID except
  those of `CI_UNTESTED` in the `Makefile`). `tools/shard.sh` puts every package into exactly one part. A new push to
  a pull request cancels the run of its previous one; a run of `main` is never cancelled. `fuzz` with 60 s per target
  runs nightly and when started by hand (owner, 2026-12-16), and so does `lint`, whose `govulncheck` can fail without
  a change, and `pointers`: `test-shard` and `test-sites` once more with the compiler's checks of unsafe pointers in the
  packages of `modernc.org` (SQLite), which the race detector turns on and `CHECKPTR=0` leaves out of the other jobs.
  Only runs of `main` save build caches, without the entries they did not use. No job runs `size`, `test-storage`,
  `acceptance-stage5`, `itest-backup`, `itest-s3`, `itest-sftp`, `proxytest` and `installtest`: they are steps of
  `make verify` only.
- **S0-CI-2** Every third-party action is pinned by commit SHA; the default token permission is `contents: read`;
  `ci.yml` and `release.yml` are the only workflows, and only `release.yml` gets write permissions: `contents:
  write` for the release and `packages: write` for the image (checked by a test in `internal/archtest` that reads the
  workflow files line by line).
- **S0-CI-3** Coverage gates (statement coverage from `go test -coverprofile`): `internal/` overall ≥ 70 %;
  `internal/hub/auth`, `internal/hub/access`, `internal/hub/secrets`, `internal/hub/httpx`, `internal/redact` each
  ≥ 85 %; `make test` fails below a gate `[review]`.
- **S0-CI-4** `make size` runs `go test -tags size ./tools/size`, which fails when the hub exceeds 45 MB or a
  stripped release agent (S8-BLD-1) exceeds 15 MB (its tests carry `S0-2` in their names).
