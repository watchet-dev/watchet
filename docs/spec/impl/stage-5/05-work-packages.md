# Stage 5: Work packages

Execute in order. Each package: write the listed tests first and see them fail, implement, run its check, make
one commit, report (format in [00-brief.md](00-brief.md#report-format)). After each package append the IDs it
finished to `IMPLEMENTED` in the `Makefile` one by one (not prefixes: several areas span packages), so `make trace`
enforces them from then on. On the Pi pass `RACE=0` to every check (`-race` cannot run there).

---

## WP-01 Setup, migration, stores, config

**Creates:** `docs/evidence/stage-5.md`; `Makefile` targets `acceptance-stage5`, `itest-backup`, `itest-images`,
`restic-bin` (`itest-images` and `itest-backup` may stay stubs that fail with "not yet" until WP-13); the restic pin
(`internal/hub/agentdist/restic.go`: version and per-arch SHA-256, `S5-INS-5`) and a working `make restic-bin`,
which every later package's real-restic tests use, with its `docs/deps.md` line;
`internal/hub/db/migrations/0010_backups.sql`; golden schema; upgrade fixture from a Stage 4 DB; the schema-version
bump in the existing migration tests; `internal/hub/backups/store.go` with the store functions for every new
table; the `backup_gb` quota column; the hub config of `S5-CFG-1`.
**IDs:** S5-DB-0…5, S5-CFG-1, S5-INS-5, S5-BUD-1 (registration only; the admission check is WP-04).
**Tests first:** upgrade fixture; one test per constraint; cross-workspace store reads; the architecture test for
table writers; each config variable at both ends of its range, and `WATCHET_BACKUP_MIN_FREE_GB` not above
`WATCHET_MIN_FREE_MB`; the size bounds of `S5-DB-5`.
**Check:** `go test -race ./internal/hub/db/... ./internal/hub/backups/... ./internal/hub/app/...`, `make lint`,
`make trace`.

## WP-02 Earlier-stage additions

**Creates:** E1–E7, E12, E14 and E15: basic credentials in `AuthenticateHTTP`, `SendTx`, `OnResult` for hub-set
finals, the sweeper fallback for undelivered `pending` rows, `OnSent` with the redelivery write, the agent command
queue and its recovery, the agent's `SIGHUP` reload hook (modules register a reload function; the agent keeps
running), `httpx.LongRead`, the new error codes, route 146; the one-line pointers in the Stage 0 and Stage 1 specs.
**IDs:** S5-GW-1…4, S5-CMD-1, S5-CMD-2, S5-HTTP-1, S5-HTTP-2, S5-API-9.
**Tests first:** basic credentials (right server, other server, malformed, Bearer still accepted, revoke cancels an
open request ≤ 1 s); `SendTx` committed, rolled back, offline without redelivery; each hub-set final runs the
handler in its transaction, a handler error retried by the next sweep; a `pending` row without `Redeliver` older
than 30 s → `failed` with the handler run; `SIGHUP` calls each registered reload function and does not stop the
agent; `OnSent` on first send and on redelivery,
a failing hook keeps the frame unsent; queue order, 4 running slots untouched by waiting commands, the 11th
waiting gets `busy`, timeout from leaving the queue, queued progress every 60 s, recovery order; `LongRead`; route
146 for an agent and for every session actor. Every existing gateway, agent command and router test unchanged and
green.
**Check:** `go test -race ./internal/hub/gateway/... ./internal/agent/cmd/... ./internal/hub/httpx/...`,
`make lint`, `make trace`.

## WP-03 Storage endpoint

**Creates:** routes 147–153 with their options, the machine authenticator `restic` (agent credential only; read
tokens in WP-05), the in-flight limit, the REST protocol over the on-disk layout, atomic uploads with the hash
check and receipt time, downloads with ranges, list v1 and v2, repository creation and the repository row.
**IDs:** S5-AUTH-1…3, S5-RST-1…8, S5-REPO-1, S5-WIRE-1 (start-up checks part).
**Tests first:** each route's success and error shape; another server's id → 403; the 5th concurrent request →
429; a name that is not 64 hex → 400; an upload without `Content-Length` → 411, over 128 MiB → 413 before reading;
a short body, a cut connection and the deadline leave no file; a hash mismatch → 400; the same name uploaded twice
concurrently → one file; a retry of a landed upload → 200 and nothing written; `config` twice → 403; ranges 206 and
416; list v1 and v2 across `data/` subdirectories; the start-up `st_dev` check and the `.tmp/` cleanup; real
restic `init`, `backup` of a small file and `snapshots` against the L2 storage server.
**Check:** `go test -race ./internal/hub/backups/...`, `make trace`.

## WP-04 Policy and budgets

**Creates:** the object rules, windows from `OnSent` and the maintenance result, the floor, the brake and the
allowance flag, the unexpected-delete rate, the trash, the restart and restore close; byte counters with scan,
flush and in-memory updates; workspace budget and reservations; the free-space reserve and `backups_storage`; the
alert sources `backup_job` and `backup_repo` and every kind of `S5-ALR-2` registered here, so the policy's alerts
are real calls (tests use a fake `Opener` recording each call).
**IDs:** S5-POL-1…8, S5-BUD-2…5, S5-BUD-1 (admission), S5-ALR-1, S5-ALR-2, S5-2.
**Tests first (fake clock):** every cell of the agent column of the `S5-POL-1` table (the read-token column is
WP-05); window open; a redelivery of the same command id inside and after its window opens nothing new; no
maintenance claim while a window is open or closing; a result of another command id changes no window; close at
min(deadline, result + 10 min, open + 6 h), on `outcome_unknown`, after 6 h with progress still arriving, at
restart and in the restore hook (a window whose close is in the future included); a DELETE of an absent file →
200 without alert inside and outside a window; floor by
receipt time inside and outside a window; brake at the limit and one byte over, held for the rest of the window,
one `backup_mass_delete`; allowance taken by one window only; one unexpected-delete alert per hour; trash path,
same-day collision keeping the earlier modification time with counters matching the retained copy; a rescan
racing uploads and deletes neither drops nor doubles one; budget with trash and archived repositories and reservations
in flight, limit 0; reserve with reservations; two workspaces uploading while one is at its limit; counters equal
a disk walk after random sequences; the 128 MiB `TotalAlloc` bound.
**Check:** `go test -race ./internal/hub/backups/...`, `make trace`.

## WP-05 Read tokens, repositories, CLI

**Creates:** read-token auth on the endpoint, the point-in-time view, the request deadline and 30 s revalidation,
the server purge hook (archive), the workspace purge hook, `watchet dumps repo list|read-token|purge` and `watchet
dumps trash list|restore`.
**IDs:** S5-TOK-2…5, S5-REPO-2…4, S5-CLI-1…5.
**Tests first:** the read-token column of the `S5-POL-1` table; a token for its repository only, `GET`/`HEAD` only,
expired, issuer disabled, demoted to observer, removed from the workspace, workspace suspended; a long download
cut within 30 s of the issuer's removal and at the token's expiry; `last_used_ms` throttled; the as-of view per
type (files after `T` hidden, trash days at or after `T` shown, locks empty, the repository copy preferred) and the
real-restic restore of `S5-TOK-5`; server delete archives with
files and snapshot rows intact and the jobs gone; workspace purge marks repositories and drops user tokens,
twice; CLI purge refuses a live repository and needs `--yes`; trash restore with `--since`, skipping existing names,
modification times kept; each CLI audit row with actor `cli`.
**Check:** `go test -race ./internal/hub/backups/... ./internal/hub/cli/...`, `make trace`.

## WP-06 Agent: source file and dumps

**Creates:** the YAML subset reader, source validation, tool versions, `password_confirmed_at` and `initialized`
reading, the `backup.agent_status` report on start and `SIGHUP`, the dump argv builders, `dump-check`, `docker-exec`,
`Client.Exec`, temp-file handling; the agent test seams. **IDs:** S5-CONF-1…5, S5-DMP-1…3, S5-DMP-5, S5-DMP-7, S5-DCK-1,
S5-WIRE-3. **Tests first:** the `S5-CONF-1` example and each refused YAML construct with its line; each field rule;
per-source errors next to working sources; `SIGHUP` reload; argv per type and placement without secrets; `dump-check`
marks, exit codes and the constant-memory 1 GiB stream; `docker-exec` against the fake Docker API with split frames and
exit codes; temp files 0600 and removed. **Check:** `go test -race ./internal/agent/...`, `make lint`, `make trace`.

## WP-07 Agent `backup` module

**Creates:** the module, its config section handling, the restic environment and argv, `backup.run` with progress
and result parsing, the timeout and signals, the restic version check, the readiness gate, the rerun lookup by run tag, the module deadline, result objects with `ok`, error mapping
and masking, `backup.maintain` with the forget verification.
**IDs:** S5-AGT-1…8, S5-DMP-4, S5-DMP-6.
**Tests first:** with a fake restic script recording argv, env and stdin: env built from nothing but the listed
variables; argv per source with both tags; progress at once and every 60 s; summary parsing; each error mapping
(an HTTP 507 in restic's output → `storage refused by hub`); masking of every held secret in `log_tail`, including
one split by the 4 KiB cut; SIGINT then SIGKILL of the process group at `timeout_s` − 35 s and a result with `ok`
false and the log tail before the framework timeout; a rerun whose snapshot already landed returns it without a
new backup; a command arriving before readiness waits and then runs, or fails after 60 s; maintenance steps and
their order on failures; a forget whose removed ids are still listed fails the step and skips prune; restic 0.17.0
refused; a `repo_url` of another origin or server refused. With the real restic
against the L2 storage server: one backup per type from generated data; the canary argv test of `S5-DMP-6`.
**Check:** `go test -race ./internal/agent/...`, `make trace`.

## WP-08 `backup setup` and `backup password`

**Creates:** discovery, the confirmation prompt, admin access paths, version gates, the PostgreSQL role and
`pg_hba` check, MySQL/MariaDB user, SQLite group access, secrets and `databases.yaml` append, printed SQL,
`--existing-user`, the test dump, reload or restart, `--dry-run`, the repository password and init, `backup
password [--confirm]`.
**IDs:** S5-SET-1…14, S5-PWD-1…4.
**Tests first:** Docker image name matching (registry, tag, digest); `.env` parsing (quotes, comments, `export`,
`${…}`); host mapping and remote hosts skipped; system databases skipped; name derivation and collisions; the
answer forms of the prompt and `--yes` without a terminal; grant SQL per kind and version (no `'%'` host, an
existing `'%'` user refused); `BYPASSRLS` granted when a selected database has a row-level-security table, and the
diagnostic without admin rights; an `--existing-user` password under 8 bytes refused; no read or generated
password in setup's output except the deliberate print; every `pg_hba` case of `S5-SET-6`; the trust case without
a password; secrets and
file modes; the YAML append keeps the existing text byte for byte; printed SQL with `<password>` and exit 3;
`--dry-run` writes nothing; generated and supplied passwords, the 4-character confirmation, `--yes` unconfirmed,
`backup password` root only; init on exit 10, stop on exit 12; a rerun changes nothing.
**Check:** `go test -race ./internal/agent/...`, `make trace`.
**Note:** the container tests of `S5-A8` belong to WP-13; this package uses fakes for Docker, `psql` and `mysql`.

## WP-09 Hub scheduler, results, maintenance, retention

**Creates:** config section `backup`, report handler, job creation, jobs `backups_schedule`, `backups_missed`,
`backups_maintain`, `backups_retention`, slot claims with `SendTx`, Run now and maintenance now as service
functions, `OnProgress` status, result handlers for both commands, the pending retention logic.
**IDs:** S5-SRC-1…3, S5-SCH-1…7, S5-RES-1…4, S5-MAI-1…5, S5-RET-1…5, S5-7, S5-A3.
**Tests first (fake clock, fake agent):** the report upsert, `present` 0 and job creation, an invalid report acked
and ignored; the 100-source cap retiring the oldest absent sources first; every case of `S5-SCH-7`; claims racing;
a scheduled success after its grace does not satisfy the slot; Run now 409 and 503, a repeated `request_id`
returns the same run; queued → running → final; each result path including `ok` false, hub-set finals, late
results and the 507 reason rewrite; maintenance claim per server zone, none while a window is open or closing,
args with the floor and `keep_within_days`, maintenance now 409 for active and archived and a repeated
`request_id`; pending retention raise, lower, mixed, replaced,
cancelled, applied by the job; the missed alert ≤ 10 min after the deadline.
**Check:** `go test -race ./internal/hub/backups/...`, `make trace`.

## WP-10 Alerts, housekeeping

**Creates:** every `Open`/`Resolve`/`Notify` call site not made in WP-04 with its fields, `ResolveAll` points, the
`backups` maintenance task, reconcile, the restore hook's report.
**IDs:** S5-ALR-3, S5-ALR-4, S5-HK-1…3.
**Tests first:** each kind opens, resolves or notifies once from its trigger with its source, URL and reason;
mute through the server's `muted_until_ms` for state kinds and not for mandatory points; a suspended workspace
records nothing; `ResolveAll` on disable, source removal, server delete; prune of runs, tokens, absent snapshots and
trash days with counters (a trash day expires only when its end + `TRASH_DAYS` ≤ now); reconcile of present, absent and unknown snapshot files; the restore hook closes windows.
**Check:** `go test -race ./internal/hub/backups/... ./internal/hub/alerting/...`, `make trace`.

## WP-11 Session routes, dashboard, metrics, wiring

**Creates:** `internal/hub/backups/api` routes 131–145, validation, access actions, audit rows, rate limits,
route 142's token issue (`S5-TOK-1`), the dashboard key, self metrics, the access matrix rows, `App.Backups` and
the module.
**IDs:** S5-API-1…8, S5-API-10, S5-VAL-1, S5-VAL-2, S5-TOK-1, S5-MAT-1, S5-DSH-1, S5-OBS-1, S5-WIRE-1, S5-WIRE-2.
**Tests first:** each validation rule and its 400; reads across workspaces → 404; archived repositories and their
snapshots listed; PATCH side effects and audit `{from, to}`; route 141 idempotent; route 142 without and with a
stale or foreign confirm token, for an observer and a non-member admin, the notification and audit, `no-store`;
storage sums; hub storage for admins only; dashboard counts; each metric; the dependency architecture test.
**Check:** `go test -race ./internal/hub/...`, `make trace`.

## WP-12 Installer

**Creates:** `--backup` in `install-agent.sh.tmpl` rendering the pin of WP-01, the drop-in with `ExecReload`, the
secrets and cache directories, the setup offer, the golden script.
**IDs:** S5-INS-1…4.
**Tests first:** the rendered script with the pinned hashes per arch; `shellcheck -s sh`; the installer test
container runs `--backup` with a local file server standing in for GitHub that answers with a redirect first (a
mismatching hash installs nothing, a
present pinned version skips the download, missing `bzip2` stops); without `--backup` nothing changes.
**Check:** `go test -race ./internal/hub/agentdist/...`, `make installtest`,
`make trace`.
**Note:** if the installer test image needs a rebuild, give the owner the exact command and continue with WP-13
meanwhile.

## WP-13 Integration, acceptance, profiles, docs

**Creates:** `test/backup/dbtest`, the host-style Dockerfiles, `make itest-images`, the `dbtest` suites (`S5-A1`,
`S5-A8`, `S5-A9`), `test/acceptance/backups_test.go` (`S5-A2`, `S5-A4`, `S5-A7`) behind
`make acceptance-stage5`, the L2 scenarios `S5-A5` and `S5-A6`, the canary run of `S5-PWD-5`,
`tools/memtest` profile `backups` and the backup load of `combined`, `docs/backups.md`, links from README,
`docs/agent.md` and `docs/install.md`,
the CHANGELOG entry, evidence rows.
**IDs:** S5-A1…9, S5-PWD-5, S5-1…9, S5-REL-1 (`[pi]`, owner), S5-MAN-1, S5-MAN-2 (`[manual]`).
**Check:** `make verify`; once every Stage 5 ID passes, add `S5-` to `VERIFY_REQUIRED` and run it again.
**Note:** the host-style images are built by the owner (`make itest-images`); ask for it at the start of this
package and work on the Docker-source suites meanwhile.
**Done when:** the Definition of Done in [04-verification.md](04-verification.md#definition-of-done) holds except
the owner's `[pi]`/`[manual]` rows, which are listed in the final report as pending.
