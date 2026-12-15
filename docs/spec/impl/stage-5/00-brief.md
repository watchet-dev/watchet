# Stage 5 Backups: implementation brief

You are implementing the backend of Stage 5 of watchet: database backups into client-encrypted restic repositories
on the hub. That is the agent side (the local source file, `watchet-agent backup setup` and `backup password`, the
dump helpers, the `backup` module that runs backups and maintenance through restic, the installer's `--backup`) and
the hub side (the restic REST storage endpoint with its deletion policy, trash, budgets and read tokens; repository,
source, job, run and snapshot records; the scheduler with slot claims, redelivery and the missed detector; weekly
maintenance; pending retention; alerts; archive on delete and purge; the `watchet dumps` CLI; session routes,
dashboard key and self metrics). Together with Stages 0–4 it is release v0.4. This brief is your entry point. Read it
fully before writing anything.

Stages 0, 1 (Blocks A and B), 2, 3 and 4 are built and merged. This stage builds on them and changes none of their
contracts except the additions listed under "Changes to earlier stages".

## Reading order

1. [`../../../architecture.md`](../../../architecture.md): goal, glossary, canonical values, conventions,
   extension points and owner decisions (O-n).
2. The user guide [`../../../backups.md`](../../../backups.md) for what the feature does for its users, and the "Later"
   section at the end of this brief for what is planned but not built.
3. The Stage 0 implementation spec you build on: [`../stage-0/00-brief.md`](../stage-0/00-brief.md) "Ground rules",
   [`../stage-0/01-architecture.md`](../stage-0/01-architecture.md) "Architecture rules", "Shared package APIs",
   [`../stage-0/02-database.md`](../stage-0/02-database.md) "Migrations", `S0-DB-18`,
   [`../stage-0/03-api.md`](../stage-0/03-api.md) "Router and policies", "Conventions", "Error codes", "Access
   action table", [`../stage-0/04-security.md`](../stage-0/04-security.md) "Redaction",
   [`../stage-0/05-operations.md`](../stage-0/05-operations.md) "Jobs", "CLI", "Self metrics and system",
   [`../stage-0/06-verification.md`](../stage-0/06-verification.md) "Test levels", "`apptest` harness".
4. Stage 1: [`../stage-1/01-design.md`](../stage-1/01-design.md) "Alert engine", "Maintenance", "Quotas",
   "Dashboard"; [`../stage-1b/01-design.md`](../stage-1b/01-design.md) "Gateway", "Command framework", "Servers",
   "Agent", "Install script".
5. Stage 3, for the agent module, the Docker client and the combined load profile:
   [`../stage-3/01-design.md`](../stage-3/01-design.md) "Agent modules", "Docker", "Maintenance, purge and
   lifecycle"; [`../stage-3/04-verification.md`](../stage-3/04-verification.md) "NFR proof".
6. This directory, in order:
   - [01-design.md](01-design.md): packages, earlier-stage additions, storage endpoint, policy, budgets, read
     tokens, repositories and archive, scheduler, results, maintenance, retention, alerts, agent module, dumps,
     `backup setup`, installer, wiring;
   - [02-database.md](02-database.md): migration 0010 with full DDL, store rules;
   - [03-api.md](03-api.md): session, hub and machine routes, types, validation, access matrix;
   - [04-verification.md](04-verification.md): harness additions, acceptance scenarios, NFR proof, evidence,
     reviewer checklist, Definition of Done;
   - [05-work-packages.md](05-work-packages.md): the ordered work packages you execute.

## Scope

**In:** `internal/hub/backups` (storage endpoint, policy, trash, byte counters, budgets, read tokens, repositories,
sources, jobs, runs, snapshots, scheduler, result handlers, missed detector, maintenance scheduling, retention,
alerts, maintenance task, purge hooks, dashboard key, self metrics), `internal/hub/backups/api` (session routes),
`internal/hub/cli` (`watchet dumps …`); `internal/agent/backup` (source file, status report, module, queue use,
restic runner), `internal/agent/backup/setup` (`backup setup`, `backup password`), the agent subcommands
`dump-check` and `docker-exec`; the earlier-stage additions E1–E13; migration 0010; the installer's `--backup`;
the restic pin; acceptance tests, the DB integration suite with disposable containers, the `backups` memtest
profile and the backup load of the combined profile; docs.

**Out:** the SPA (§8 "UI", Playwright e2e); S3 storage, Object Lock and client buckets **(later)**; a new repository
after a password leak **(later)**; off-site copy, restore by the agent or from the UI, file backups, hooks,
MongoDB/Redis; decrypting dumps on the hub or in the browser, ever (O-19); grants for PostgreSQL < 14, MySQL < 8.0.20
and MariaDB < 11.4 and the interactive admin-password prompt (printed SQL instead); release acceptance on an amd64 host.

## Owner decisions for this stage

| Date | Decision |
|---|---|
| 2026-11-23 | `backup setup` creates a read-only `watchet_backup` user; database dumps only; the hub fires schedules and never runs commands; restore = read token + documented restic command. |
| 2026-11-23 | The schedule stays on the hub: the repository lives on the hub, so a backup cannot complete while the hub is down anyway, and the agent keeps no offline config. While the hub is down nothing fires; the external heartbeat covers that, and the missed detector flags the gap after restart. |
| 2026-11-24 | O-19: the repository password is the client's; retention runs on the agent within limits the hub enforces. |
| 2026-12-07 | The restic REST protocol is implemented in the hub on the standard library (`S5-RST-*`); `github.com/restic/rest-server` is not used and `go.mod` gains no module. |
| 2026-12-07 | S3 storage (Object Lock, the old-pack drill), a new repository after a password leak and release acceptance on an amd64 host are **(later)**. Stage 5 stores dumps on the hub disk only. |
| 2026-12-07 | The DB integration suite starts disposable containers from official images with `docker run` (names `watchet-it-*`, no published ports) and removes them; databases shared on the host are never used. The Debian host-style test image is built by the owner from an exact command. |
| 2026-12-07 | `backup setup` builds everything of the original stage spec's setup section except the interactive admin-password prompt and the grants for old versions (PostgreSQL < 14, MySQL < 8.0.20, MariaDB < 11.4): those cases print the exact SQL and the `--existing-user` command. |
| 2026-12-07 | Backend only, like Stages 0–4; the SPA is a separate track. |

## Ground rules

All Stage 0 ground rules apply unchanged ([`../stage-0/00-brief.md`](../stage-0/00-brief.md#ground-rules)), with
`S5-` IDs and `docs/evidence/stage-5.md` in place of the Stage 0 ones. In short: numbered requirements with tests
named by ID, tests first, no unlisted dependencies (Stage 5 needs none beyond the current `go.mod`; restic is a
binary, not a module), never weaken a check, no secrets in logs or errors, time through `internal/clock`, SQL only
in store files, routes only through `httpx.Router`, stay in scope, one commit per work package, spec files are
read-only for you.

Additions for this stage:

1. **The hub never decrypts.** No hub code runs restic, opens a repository file's content beyond its length and
   SHA-256, or stores, logs or returns a repository password. The canary tests (`S5-A4`, `S5-PWD-5`) check it.
2. **No secret in argv.** Agent child processes get passwords and tokens only through environment variables or
   0600 files; argv holds names, paths and flags. A test reads `/proc/<pid>/cmdline` of every child of a canary run
   (`S5-DMP-6`).
3. **Storage writes are streamed and atomic.** An upload is written to a temp file through a size-limited reader,
   hashed while written, and linked into place only when complete and verified; nothing is ever overwritten
   (`S5-RST-*`, `S5-POL-*`).
4. **Deletion bounds are enforced by the hub, not trusted from the agent.** Every delete rule is checked in the
   storage endpoint from the hub's own records (`S5-POL-*`); agent-reported data is display data.
5. **Registries freeze at start**: the backups module registers its machine authenticator, sources, kinds, quota
   column, maintenance task, purge hooks, server purge hook, config section, report, command handlers, jobs,
   dashboard key, actions, rate limits and metrics in `Register` (`S5-WIRE-1`).

## Stop conditions

As in Stage 0: a contradiction, an untestable requirement, a missing dependency/env/table/route, an NFR missed
after reasonable effort, or a security requirement that looks wrong stops that item. Write it under "Questions and
deviations" in `docs/evidence/stage-5.md` with a proposal and continue with the next independent item. A missed
numeric limit is reported with its measured value and cause, never optimized without the owner's word (all limits
are provisional, owner rule 2026-12-05). A restic behaviour that differs from what this spec assumes (paths, status
codes, flags, JSON fields of the pinned version) is a stop condition for that item, reported with the observed
behaviour.

## Changes to earlier stages

Each is an addition; no existing route, message or command changes behaviour. The text of the Stage 0 and Stage 1
specs gains a one-line pointer to the requirement in the same commit as this spec.

| # | Change | Requirement | Why |
|---|---|---|---|
| E1 | `gateway.AuthenticateHTTP` also accepts `Authorization: Basic` with username = the server id and password = the agent token | `S5-GW-1` | restic's REST backend sends HTTP basic credentials |
| E2 | `gateway.SendTx(ctx, tx, …)` inserts the command row in the caller's transaction and sends the frame after commit | `S5-GW-2` | a slot claim and its command commit together |
| E3 | `OnResult` handlers also run for final states the hub sets itself (`outcome_unknown`, `failed` by `Until`, hub restart or frame failure), in the same transaction | `S5-GW-3` | a run must leave `running` when its command ends without a result |
| E4 | `gateway.OnSent(name, h)` runs in the write that marks a command `sent` (first send and each redelivery), before the frame is written | `S5-GW-4` | the maintenance window opens when the agent can first see the command |
| E5 | Agent command `Spec.Queue`: commands of one queue run one at a time; a waiting command does not count toward the 4 running commands; at most 10 wait; the timeout starts when it leaves the queue; queued progress every 60 s | `S5-CMD-1`, `S5-CMD-2` | one restic process per host, backups and maintenance share it |
| E6 | Route option `httpx.LongRead(d)`: raises the read deadline of that route | `S5-HTTP-1` | uploads of up to 128 MiB over slow links |
| E7 | Error codes 411 `length_required`, 507 `storage_quota`, 507 `storage_reserve` | `S5-HTTP-2` | restic uploads; budget and reserve refusals |
| E8 | Quota column `backup_gb` (`limit_backup_gb`, default 20) through `quota.Register` | `S5-BUD-1` | Stage 1 quota registry; the limits route edits it |
| E9 | Hub config `WATCHET_BACKUP_MIN_KEEP_DAYS`, `WATCHET_BACKUP_MIN_KEEP_LAST`, `WATCHET_BACKUP_TRASH_DAYS`, `WATCHET_BACKUP_MIN_FREE_GB` | `S5-CFG-1` | server config, not changeable from the UI (O-13) |
| E10 | Installer `--backup` replaces the "not supported" warning of `S1-INS-2` | `S5-INS-*` | the original stage spec, §9 |
| E11 | Hub CLI command `watchet dumps …` | `S5-CLI-*` | `watchet backup` already belongs to self-backups (Stage 0) |
| E12 | Machine route `GET /api/watchet/agent/self` | `S5-API-9` | `backup setup` learns the server id and repository URL |
| E13 | Agent subcommands `backup`, `dump-check`, `docker-exec`; the Stage 3 Docker client gains `Exec` (with stdin) | `S5-DMP-*`, `S5-SET-*`, `S5-DCK-1` | the original stage spec, §1 and §2; setup feeds SQL to the client's stdin |
| E14 | The agent handles `SIGHUP`: it rereads the module files that support it (here `databases.yaml`) and keeps running; the unit gets `ExecReload=/bin/kill -HUP $MAINPID` through the backup drop-in | `S5-CONF-3`, `S5-INS-2` | `systemctl reload watchet-agent` after setup; until now `SIGHUP` would stop the agent |
| E15 | The command sweeper also fails a `pending` row of a command sent without `Redeliver` that is older than 30 s | `S5-GW-3` | a hub stop between commit and `AfterCommit` would leave a run `queued` for ever |

## Changes from the original stage spec

The original product spec of this stage (`docs/spec/stage-5-backups.md`) is in the git history. These
changes were made to it together with this spec; they are listed so a reviewer comparing with older copies
knows they are deliberate.

| # | Change | Why |
|---|---|---|
| 1 | Backend only; §8 UI and the UI tasks wait for the SPA | owner, 2026-12-07 |
| 2 | The REST backend is the hub's own (`S5-RST-*`), not `restic/rest-server` | owner, 2026-12-07; the policy layer intercepts every operation anyway |
| 3 | The hub CLI is `watchet dumps repo list|read-token|purge` and `watchet dumps trash list|restore` | `watchet backup` is the self-backup command |
| 4 | Settings `backup_maintenance_cron`, `backup_check_subset_pct` and `backup_storage_min_free_gb` are not built: maintenance runs Sunday 04:00 in each server's time zone, the check reads 5 %, the reserve comes from `WATCHET_BACKUP_MIN_FREE_GB` | fewer moving parts while values are provisional (as Stage 4 #7) |
| 5 | The maintenance result carries no snapshot list. A snapshot row comes only from a run result; its `present` flag follows the file under `snapshots/`, which the hub sees itself; files without a row count as `unknown_snapshots` | the snapshot id is the file name, so the hub needs no agent list; this also removes result paging |
| 6 | A maintenance window opens when the hub marks the `backup.maintain` command sent (`S5-GW-4`), closes 10 min after its final state or 6 h after opening; one command id gets one window; a hub restart or a database restore closes every open window | "when it actually sends" made exact; no window survives a restart, and a redelivery cannot reopen one |
| 7 | A delete of a snapshot under the floor is refused and alerts also inside a window; the agent gets `keep_within_days` = floor + 1 | an honest agent never asks; one day of margin for the agent's clock |
| 8 | `enabled=false` applies at once and is not a retention change; only a lower retention field is pending for 7 days | a disabled job keeps its retention in maintenance, so disabling deletes nothing |
| 9 | `backup setup` has no admin-password prompt and no grants for PostgreSQL < 14, MySQL < 8.0.20, MariaDB < 11.4: it prints the SQL and the `--existing-user` command | owner, 2026-12-07 |
| 10 | A Docker PostgreSQL whose `pg_hba.conf` has a `local` `trust` rule for the role gets a `watchet_backup` role without a password, used over the container's socket; the `pg_hba` check then refuses only `trust` rules that are not limited to loopback | the official image ends with `host all all all scram-sha-256`; a role without a password cannot pass a password method from anywhere |
| 11 | Docker MySQL/MariaDB dumps get the password through `MYSQL_PWD` in the exec environment | no temp file can be written inside the container without a shell |
| 12 | Byte counters live in memory, are persisted every minute and rescanned from disk every hour | one DB write per uploaded pack would load the single writer |
| 13 | Uploads need `Content-Length` (411 otherwise); every name except `config` must equal the SHA-256 of the body | restic names are content hashes; budgets are checked before the body is read |
| 14 | Read tokens are checked on every request against the issuer's current role and the workspace status, and again every 30 s during a long download | a removed developer's token dies within 30 s |
| 15 | The admin storage route is `GET /api/watchet/hub/backups/storage` | [conventions](../../../architecture.md#conventions): hub-level routes live under `/api/watchet/hub/` |
| 16 | `S5-A7` and the release acceptance run on the Pi; the amd64 rerun comes later | owner, 2026-12-07 |
| 17 | `S5-8` (new): the combined Pi load profile gains backup uploads; `S5-9` (new): the restic child's memory on the Pi is measured and reported, no limit is set | the profile lists backup uploads; the spec review asked for the restic memory budget |
| 18 | What the hub guarantees against a compromised agent is narrowed: no snapshot younger than the floor is deleted, nothing the agent deletes leaves the trash for `TRASH_DAYS`, and no file is replaced; the hub cannot check what is inside a new encrypted file, so an agent can add a garbage index, key or snapshot. Recovery from that goes through a point-in-time read token (`S5-TOK-5`, route 142 `as_of_ms`), which sees the repository as it was before the compromise, trash included | the stage file's "the floor protects recent snapshots" read as if restic would always restore them; it would not with a poisoned index in the live view |
| 19 | The MySQL/MariaDB backup user keeps `TRIGGER` and `EVENT`, which also allow creating and dropping triggers and events | `mysqldump --triggers --events` needs them; without them a restore misses triggers and events. Stated in `docs/backups.md` |

## Work packages

Execute in order. Details in [05-work-packages.md](05-work-packages.md).

| WP | Delivers |
|---|---|
| 01 | Evidence file, Makefile targets, restic pin and `make restic-bin`, migration 0010, stores, golden schema, upgrade fixture, hub config |
| 02 | Earlier-stage additions E1–E7, E12, E14, E15 |
| 03 | Storage endpoint: REST protocol, atomic writes, hash check, auth by agent credential |
| 04 | Policy: object rules, windows, floor, brake, trash; byte counters, budgets, reserve, per-credential limits; the alert sources and kinds the policy raises |
| 05 | Read tokens (with the point-in-time view), repositories, archive, `watchet dumps` CLI |
| 06 | Agent: source file, status report, dump helpers, `docker-exec`, Docker `Exec` |
| 07 | Agent `backup` module: queue, `backup.run`, `backup.maintain`, timeouts, masking |
| 08 | `backup setup` and `backup password` |
| 09 | Hub: scheduler, slot claims, Run now, result handlers, missed detector, maintenance scheduling, retention |
| 10 | Alerts, maintenance task, reconcile, purge hooks |
| 11 | Session routes, dashboard key, self metrics, wiring |
| 12 | Installer `--backup` |
| 13 | DB integration suite, acceptance suite, memtest profiles, docs, evidence, Definition of Done |

## Report format

After each work package, in English:

```
WP-NN <title>: done | partial | blocked
IDs covered: S5-…, S5-… (tests seen failing first: yes/no per test file)
Checks: <command> → <last lines of output>
Not done / not verified: …
Deviations and questions: … (also in docs/evidence/stage-5.md)
Commit: <hash> <subject>
```

At the end of the stage: the output of `make verify`, the `[pi]` and `[manual]` items with their state, and every
`//nolint` / `#nosec` you added with its reason.

## Later

- Serving restic from the hub at install; today the installer downloads the pinned release from GitHub.
- External storage targets (O-13, O-14, O-16). Dumps are expected to live in S3-compatible storage, with the hub
  disk as the first target; everything in this spec applies to both.
  - `hub`: a hub S3 bucket with versioning, where a delete leaves a non-current version (the S3 form of the
    trash) and a lifecycle rule removes non-current versions after the trash period. Object Lock is decided with
    the S3 work: restic packs referenced by new snapshots outlive the lock of their creation date.
  - `client`: the client's own S3-compatible bucket (endpoint, region, bucket, prefix, access keys), under the
    client's policies; its endpoint is workspace egress, probe included. On workspace deletion the hub only
    forgets the credentials; what is in the bucket is the client's.
  - Only the hub holds storage credentials; agents talk to the hub endpoint and never receive storage keys, so a
    compromised server cannot reach the storage directly. For S3 targets the hub bridges its endpoint to the
    bucket.
  - Changing a workspace's target (the classic exfiltration move is to point new dumps at an attacker's bucket):
    a developer proposes it with a confirm token and the hub tests write, read, list and delete with a probe
    object; a hub admin approves with a confirm token, and every developer is notified at both steps; it takes
    effect 24 h after approval and any developer or admin can cancel until then. Existing dumps stay under their
    retention; new dumps go to the new target; copying old dumps (`restic copy`, run where the password is) is a
    separate action.
