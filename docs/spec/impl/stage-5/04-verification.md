# Stage 5: Verification

Test levels, harness rules and the evidence format are Stage 0's
([`../stage-0/06-verification.md`](../stage-0/06-verification.md#test-levels)). This file lists what Stage 5
adds.

## Harness additions

- **restic for tests.** `make restic-bin` downloads the pinned release (`S5-INS-5`) for the build host's arch into
  `.cache/restic/<v>/restic`, verifying its SHA-256; tests find it through `WATCHET_TEST_RESTIC`. No test uses a
  restic from `PATH`.
- **Agent test seams** (build tag `agenttest` only, never in the release agent; an architecture test on the tag
  guard): `WATCHET_AGENT_RESTIC` (restic path), `WATCHET_AGENT_ETC` (replaces `/etc/watchet-agent`, so
  `databases.yaml`, `secrets/` and `agent.env` live in a temp dir), `WATCHET_AGENT_CACHE` (replaces
  `/var/cache/watchet-agent`). With `WATCHET_AGENT_ETC` set, `backup setup` skips its root check, `chown`, `usermod`
  and `systemctl` steps and prints them instead; everything else runs.
- **DB containers.** Package `test/backup/dbtest` starts disposable containers with `docker run -d --rm` from
  official images (`postgres:16`, `mysql:8.4`, `mariadb:11.4`), named `watchet-it-<test>-<random>`, labelled
  `watchet-it=1`, without published ports, on a per-test network; it waits for readiness, removes them in
  `t.Cleanup`, and at suite start removes containers left by a crashed run (by label). It never touches
  containers or networks it did not start.
- **Host-style images.** `test/backup/hostdb/debian.Dockerfile` (Debian 13: PostgreSQL with peer auth, MariaDB with
  `unix_socket` root, `sqlite3`, `bzip2`) and `test/backup/hostdb/ubuntu.Dockerfile` (Ubuntu 24.04: MySQL 8.0 with
  `auth_socket` root). The owner builds them with `make itest-images` (image builds are the owner's); the suite
  skips nothing silently: a missing image fails the host-style tests with the command to build it. Inside them the
  tests run the agent binary as real root.
- **Raw storage client.** `backupstest.Client` sends REST requests to an endpoint with a chosen credential (agent,
  read token, another server's agent, none), method, path, body and headers, and records status and timing.
- **Fake agent.** Stage 1's `gatewaytest` agent gains handlers for `backup.run` and `backup.maintain` that answer
  scripted progress, results or silence, for L2 scheduler and result tests on the fake clock.
- **L2 storage server.** In-process hub (`apptest`) whose router is served by an `httptest.Server`, so the real
  restic binary talks to it while the hub runs on the fake clock (receipt times, windows, floors and expiry are
  controlled by the test).
- **L3 hub.** The `alerttest` build of Stage 1 with its fake Bot API; Stage 5 adds no hub build tag.
- Makefile targets: `itest-backup` (build tag `dbtest`: the DB container suites, `S5-A1`, `S5-A8`, `S5-A9`),
  `acceptance-stage5` (L3: `S5-A2`, `S5-A4`, `S5-A7`), `itest-images` (prints and runs the two image
  builds; owner). `make verify` runs `itest-backup` and `acceptance-stage5`.
- `tools/memtest` profile `backups` (`S5-1`, `S5-9`) and the backup load of the `combined` profile (`S5-8`).

## Unit and in-process tests (L1, L2)

Each `S5-*` requirement in 01–03 has at least one test named by its ID. The tests the original stage spec asked for map
to these IDs as follows; the reviewer checks the mapping (checklist item 3).

| Behavior | IDs |
|---|---|
| read tokens refused for observers, non-member admins, other workspaces, without a fresh confirm; audit and one notification; no write, delete, other repository, or use after an unused hour; point-in-time view | `S5-MAT-1`, `S5-API-6`, `S5-TOK-1`…`5`, `S5-AUTH-2` |
| endpoint policy per object type and credential; overwrite; deletes outside a window and the hourly alert; window open, close, 6 h; brake and allowance; floor by receipt time; trash path and expiry | `S5-POL-1`…`8`, `S5-RST-5`, `S5-HK-1` |
| rotated or revoked agent token rejected and its open upload cancelled ≤ 1 s | `S5-GW-1` (with `S1-GW-12`) |
| budgets: workspace limit with trash and archives, free-space reserve, per-server concurrency, upload deadline | `S5-BUD-1`…`7`, `S5-AUTH-3` |
| no route deletes a snapshot or repository; server delete and workspace purge only archive; lower retention pending, cancellable, notified, audited; floor in every maintenance policy; archived repos skip maintenance; CLI purge and trash restore audited | `S5-REPO-2`…`4`, `S5-RET-*`, `S5-MAI-2`, `S5-CLI-*`, `S5-MAT-1` |
| password: `restic.pw` 0640, printed once, `--repo-password-file`, wrong password on rerun stops, canary absent everywhere | `S5-PWD-1`…`5` |
| slot claim uniqueness; redelivery until slot + grace; progress keeps a long run from `outcome_unknown`; slot and grace maths incl. DST and edits; results and alerts in one transaction; reconcile | `S5-SCH-*`, `S5-CMD-1`, `S5-RES-*`, `S5-HK-2` |
| agent: discovery, grant SQL, `pg_hba` check, secrets modes, yaml merge, yaml validation, argv builders, `dump-check`, exit and timeout mapping, masking, shared queue, floor in policy | `S5-SET-2`…`9`, `S5-CONF-*`, `S5-DMP-*`, `S5-AGT-*`, `S5-CMD-*` |
| integration per DB kind, host and Docker: run → read token → restic → restore → equal counts; truncated dump; maintenance; corrupted pack | `S5-A9` |
| `backup setup` integration | `S5-A8` |

## Acceptance scenarios

L3 unless marked: the real hub binary (`alerttest` build, fake Bot API) on loopback with the real clock, the
`agenttest` agent binary with the pinned restic, a workspace with a Telegram channel and a server enrolled through
the Stage 1 routes; the machine URL is the hub's loopback URL.

- **S5-A1** Backup and restore (`dbtest`). A Docker PostgreSQL 16 container with a seeded database; `watchet-agent
  backup setup --yes` → the repository password is printed once and `restic.pw` is 0640; the source appears on
  route 131 within 10 s. PATCH `enabled` true, Run now → the run reaches `success` and route 137 lists one snapshot.
  Read token (route 142 with a fresh confirm token) → on the test runner, `restic --no-lock dump <short_id>
  /<file>` with `RESTIC_REPOSITORY`, `RESTIC_REST_USERNAME`, `RESTIC_REST_PASSWORD` and the saved password file
  writes the dump; `pg_restore` into a new database of a second container gives equal row counts per table; the
  fake Bot API received exactly one `backup_read_access` message.
- **S5-A2** Failure. A source whose database does not exist (the dump tool exits non-zero) → Run now → `failed`
  with the tool's stderr in `log_tail`, `backup_failed` open, one message. Creating the database and Run now →
  `success`, the incident resolved and one recovery message.
- **S5-A3** Agent offline at the slot (L2, fake clock, fake agent). Daily slot; the agent disconnects before it and
  reconnects 1 h later (within the 12 h grace) → the command is redelivered, the run succeeds, no incident. Next
  day it stays away past the grace → the run becomes `failed` "agent offline", `backup_failed` opens, and
  `backup_missed` opens at most 5 min after the deadline.
- **S5-A4** Recovery without the hub. After `S5-A1`, stop the hub; copy `<dir>/restic/<server>/` to a temp dir;
  `restic -r <copy> --no-lock dump latest /<file>` with the client's password file restores a dump equal to the
  one of `S5-A1`; neither `watchet.db` nor the key file is read (they are moved away first). The canary search of
  `S5-PWD-5` and a search of every byte under the hub data directory for a canary string seeded in the dumped
  database find nothing (`S5-3`, `S5-5`).
- **S5-A5** Deletion protection (L2 storage server, fake clock, real restic; hub with the default
  `WATCHET_BACKUP_MIN_KEEP_DAYS` 14 and `_MIN_KEEP_LAST` 3). The fake agent's `backup.maintain` handler runs the
  real restic steps of `S5-AGT-6` with the command's args. Every clock move below is an explicit fake-clock
  advance.
  1. Twenty backups of a generated SQLite source, one per fake day: for day `d` the clock is set to day `d` 03:00
     UTC and the backup runs with `restic backup --time <day d 03:00>`, so restic's snapshot time and the hub's
     receipt time agree.
  2. A developer PATCHes retention from the default `{last:3, daily:7, weekly:4, monthly:6}` to `{last:1, daily:1,
     weekly:0, monthly:0}` → `retention` unchanged (per-field maximum), `retention_pending` the requested object,
     `retention_effective_ms` now + 7 d, one `backup_retention_lowered`, an audit row with `{from, to}`.
  3. Agent credential, no window: `DELETE` of a snapshot, an index and a data file → 403 each and one
     `backup_unexpected_delete`; a fourth delete in the same hour → 403 and no alert; after an advance of 61 min
     one more → one alert. A `DELETE` of a lock → 200.
  4. Floor sides, inside a window opened by route 140: a raw `DELETE` of a snapshot received 14 d − 1 min ago →
     403 and `backup_unexpected_delete`; one received 14 d + 1 min ago → 200 into the trash.
  5. The same maintenance's forget removes exactly the snapshots that restic's policy with the effective retention
     and `--keep-within 15d` selects (all received more than 14 d ago); prune moves packs into the trash without an
     alert; the result is `ok`; `watchet dumps trash restore` brings the files back and `restic check` passes.
  6. Advance 7 d; `backups_retention` applies the pending retention (audit `backup_job.retention_applied`); the
     next maintenance keeps the floor's snapshots and `keep.last` 3.
  7. Brake, on a second hub with `WATCHET_BACKUP_MIN_KEEP_DAYS` 1 and a fresh repository: ten backups of 20 MiB of
     incompressible data, one per fake day, retention `{last:1}` (raised to 3 by `_MIN_KEEP_LAST`). Maintenance
     would remove more than both half the repository's bytes and 100 MiB. The brake refuses deletes, emits one
     `backup_mass_delete` and opens `backup_maintenance_failed`. The result has `ok` false and "deletes refused by
     hub". Allow (route 141) → the next maintenance completes and the incident resolves.
  8. Deleting the server archives the repository: files, snapshot rows and read tokens for developers remain.
- **S5-A6** Budget (L2; owner 2026-12-16: the arithmetic needs no restic run over 1 GiB). Workspace W1 with
  `limit_backup_gb` 1 holds 1 GiB − 64 bytes (a sparse file) and has a 32-byte upload in flight → an upload of 33
  bytes gets 507 `storage_quota`, one of 32 bytes (ending exactly at the limit) lands, and after the slow upload
  lands one more byte gets 507; an upload of workspace W2 lands while W1's upload is in flight. The agent's
  mapping of a 507 (`S5-AGT-5`) and the failed run with "workspace storage limit reached" and its one
  `backup_failed` (`S5-RES-2`) have their own tests.
- **S5-A7** Compromised server. Time `T` is taken after the last good backup. With the agent token and the
  repository password, a script using restic and the raw client deletes every file of every type, overwrites
  `config`, a key and a pack, and uploads its own key, an index file with garbage content (its name the SHA-256 of
  that content) and a lock → every delete of `config`, keys, snapshots, index and data and every overwrite is
  refused (403 or 400); deletes of lock files succeed (locks hold no data); the uploads land; no file that existed
  at `T` changes (listing and hashes of every non-lock file equal before and after, plus the new files); the
  workspace gets one `backup_unexpected_delete`. From another directory, with the password kept outside the
  server, a developer's read token issued with `as_of_ms` = `T` restores the newest dump without any action by the
  hub owner, and `restic check` through that token passes.
- **S5-A8** `backup setup` (`dbtest`). Host-style Debian image (PostgreSQL peer, MariaDB `unix_socket`), Ubuntu
  image (MySQL `auth_socket`), Docker PostgreSQL 16 (official `pg_hba`, local trust), MySQL 8.4 and MariaDB 11.4
  with root passwords in their env, a Laravel project whose `.env` names one of them, a SQLite file: `backup setup
  --yes` creates `watchet_backup` everywhere; as that user `INSERT`, `UPDATE`, `DELETE`, `CREATE TABLE` and `DROP
  TABLE` fail and a connection from a second container on the same network fails; a PostgreSQL database with a
  row-level-security table gets `BYPASSRLS` and its dump holds every row; every test dump is ok. A PostgreSQL with `host all all 0.0.0.0/0 md5` first in
  `pg_hba.conf` → refused with the two reject lines, and accepted after adding them. A server without admin access
  prints the SQL and exits 3; `--existing-user` with that SQL applied finishes it. A second run changes nothing
  (users, grants, files, repository compared).
- **S5-A9** Restore drill per kind (`dbtest`). Host sources inside the host-style images (PostgreSQL 17 and
  MariaDB 11.8 on Debian 13, MySQL 8.0 on Ubuntu 24.04, SQLite), Docker sources (PostgreSQL 16, MySQL 8.4,
  MariaDB 11.4), each: run → snapshot → read token →
  restic on the runner → `pg_restore` / `mysql` / `sqlite3` into a fresh database under another name → equal row
  counts and an equal checksum query per table. A dump tool replaced by one that stops half way → `framing check
  failed`, no new snapshot file. Maintenance with a policy keeps the configured set and the floor, prunes into the
  trash without alerts, and passes the check; a byte flipped in a data pack on disk and a check of 100 % →
  `backup_check_failed`.

## NFR proof

- **S5-1** Memory on the Pi: `tools/memtest` profile `backups` on the reference Pi 5 with the production container
  limits: the agent idle with 4 sources for 10 minutes ≤ 20 MB; the agent during a backup of a 1 GiB dump ≤ 25 MB,
  the restic and dump tool RSS measured and reported separately; hub RSS growth during 4 concurrent uploads of
  128 MiB ≤ 10 MB `[pi]`.
- **S5-2** Streaming: an L2 test uploads a 128 MiB object and downloads it again while
  `runtime.MemStats.TotalAlloc` grows by less than 2 MiB each; the reviewer checks that no storage path reads a
  body or a file with `io.ReadAll` or an unbounded buffer (checklist item 2).
- **S5-3** No secret in argv, logs, rows or responses: `S5-PWD-5`, `S5-DMP-6`, `S5-API-10` and `S5-A4` carry it.
- **S5-4** A compromised agent's limits: it cannot delete a snapshot received within the floor, delete anything
  outside a window (lock files excepted, they hold no data), delete more than the brake allows in a window, replace
  any file, or remove a trashed file before `TRASH_DAYS`; it can add files the hub cannot inspect, which a
  point-in-time read token (`S5-TOK-5`) leaves out. `S5-A5`, `S5-A7`, `S5-TOK-5` and the `S5-POL-*` tests carry
  it.
- **S5-5** A full copy of the hub reveals no dump contents: `S5-A4` carries it.
- **S5-6** Budget isolation: `S5-A6` and `S5-BUD-4` carry it.
- **S5-7** Missed alert ≤ 10 min after the deadline: the `S5-SCH-5` test asserts it on the fake clock.
- **S5-8** Combined Pi load profile: the `combined` profile of `S3-8` (with the `S4-7` ingest) gains a
  backup load: default phase, one server backing up a generated 256 MiB SQLite source every hour; maximum phase,
  three servers each backing up 1 GiB at the same time once in the hour. Every `S3-8` and `S4-7` gate holds with the
  same limits, every backup succeeds, and hub RSS stays within its limit, on the reference Pi 5 `[pi]`.
- **S5-9** restic memory: the `backups` profile records restic's peak RSS during the 1 GiB backup,
  during a prune of a 5 GiB repository and during a 5 % check, on the Pi `[pi]`. No limit is set; the numbers
  go to the evidence file, and a value over 512 MiB is brought to the owner (a 1 GB client server).

## Evidence file

`docs/evidence/stage-5.md`, created in WP-01 with the Stage 4 template (Pi measurements, manual checks, automated
checks, questions and deviations).

- **S5-REL-1** Release acceptance: `make acceptance-stage5` and `make itest-backup` (against the arm64 build, real
  DB containers) pass on the reference Pi 5; command, commit, duration and result in the evidence file `[pi]`. The
  amd64 rerun comes later.
- **S5-MAN-1** Live: the Pi's own agent reinstalled with `--backup --docker`; `backup setup` against a throwaway
  Docker PostgreSQL started for this check (never a database shared on the host); enable, Run now; on a
  workstation the restore commands of `docs/backups.md` (bash or zsh) with a read token restore the dump, and
  `pg_restore` gives equal row counts `[manual]`.
- **S5-MAN-2** Alerts in Telegram: `backup_failed`, `backup_missed`, `backup_check_failed`,
  `backup_unexpected_delete` and `backup_storage_low` reach a real Telegram group, and the state kinds send their
  recovery `[manual]`.

## Reviewer checklist

Stage 0's checklist items 1, 2, 4, 5, 6, 7, 11 apply as written. In addition:

1. Migration 0010 is byte-for-byte the DDL in 02-database.md (whitespace aside) and the golden schema matches.
2. Upload and download bodies and repository files are streamed through bounded buffers; no `io.ReadAll` or
   unbounded buffer on the storage path or in `dump-check`.
3. Every row of the table above maps to a named test.
4. Every delete path of the storage endpoint goes through the policy of `S5-POL-*` under the repository mutex; no
   code path writes over an existing file (`os.Link` only, never `os.Rename` onto a repository path or `O_TRUNC`).
5. No hub code runs restic or reads a repository file beyond its size, modification time and SHA-256.
6. No agent child gets a secret in argv; every secret goes through env or a 0600 temp file; every log line and
   `log_tail` passes `internal/redact`.
7. The earlier-stage additions E1–E13 change no existing behaviour: the Stage 0, 1 and 3 tests pass unchanged.
8. The matrix test table equals the matrix in 03-api.md.
9. `go.mod` gains no module; restic is pinned with its SHA-256 per arch.
10. [docs/backups.md](../../../backups.md) matches the built behavior, and the Stage 0 and Stage 1 pointers hold.
11. The DB test suites start only `watchet-it-*` containers and remove them.

## Definition of Done

1. Every work package is committed with its report; nothing "partial" without an owner decision in the evidence
   file.
2. `make verify` is green with trace enforcing every untagged `S5-` ID (`S5-` joins `VERIFY_REQUIRED`).
3. Hand-over by the implementer: every `[pi]` and `[manual]` ID (`S5-1`, `S5-8`, `S5-9`,
   `S5-REL-1`, `S5-MAN-1`, `S5-MAN-2`) is evidenced or listed as a pending owner run in the final report. Release
   acceptance needs all of them evidenced (`make verify RELEASE=1`).
4. The reviewer checklist is "yes" or each "no" has an owner decision.
5. `docs/backups.md` describes `--backup`, `backup setup` (what it changes, the printed SQL, `--existing-user`, the
   `pg_hba` lines, SQLite groups and WAL), `databases.yaml` and its YAML subset, the repository password and why
   watchet cannot recover it, schedules and time zones, retention, the floor, the pending period and the trash,
   maintenance and its window, budgets and the reserve, read tokens and the restore commands for bash/zsh and
   PowerShell per DB type, `watchet dumps` (trash restore, purge, read tokens for purged workspaces), recovery from a
   copy of `<dir>/restic` without the hub, and how to copy `<dir>/restic` off-host by hand; `docs/agent.md` and
   `docs/install.md` link it; README links it; `CHANGELOG.md` has an Unreleased entry; the trace link check and
   `docs-check.sh` pass.
