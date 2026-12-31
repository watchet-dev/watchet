# Stage 0 — Work packages

History of how Stage 0 was built. Since the revision of 2026-11-25 (see [00-brief.md](00-brief.md)) WP-10 no
longer builds setup and WP-16 builds the local Docker run instead of systemd, Caddy and the release pipeline.

Execute in order. Each package: write the listed tests first and see them fail, implement, run its check, make
one commit, report (format in [00-brief.md](00-brief.md#report-format)). "IDs" are the requirements the package
must leave covered; `make trace PREFIX=<prefixes>` shows what is still open. Requirements implemented in one
package but proven end to end later (L3/L4) are listed under "Proven in".

---

## WP-01 Repo skeleton, tooling, traceability

**Creates:** `go.mod` (module `github.com/watchet-dev/watchet`, `go 1.25`, pinned `toolchain`), `cmd/hub/main.go`
(subcommand dispatch; `version` works, others print "not implemented" and exit 2 until their WP),
`cmd/agent/main.go` (`version`), `internal/version`, `internal/proto/doc.go`, `web/embed.go`,
`web/build/.gitkeep`, `Makefile` (every target from 05-operations.md; targets whose code does not exist yet print
"pending WP-NN" and exit 0 except inside `verify`, where they fail), `.golangci.yml`, `.gitignore`,
`docs/deps.md`, `docs/evidence/stage-0.md` (template from 06-verification.md), `internal/archtest`,
`tools/trace`, `.github/workflows/ci.yml` (lint, test, build jobs).

`.golangci.yml`: linters `errcheck`, `govet`, `ineffassign`, `staticcheck`, `unused`, `bodyclose`,
`contextcheck`, `depguard`, `errorlint`, `gosec`, `nilerr`, `revive`, `sqlclosecheck`; formatter `gofumpt` with
`goimports`; `depguard` rule: `cmd/agent/**` and `internal/agent/**` may not import `github.com/watchet-dev/watchet/internal/hub`,
`database/sql`, `modernc.org/sqlite`. `.gitignore`: `/wt_data/`, `/dist/`, `web/build/*` except `.gitkeep`,
`internal/hub/agentdist/bin/`, `internal/hub/agentdist/checksums_gen.go`, `*.db`, `*.db-wal`, `*.db-shm`,
`encryption.key`, `.env*`.

`tools/trace` behaviour (see [../README.md](../README.md#requirement-ids-and-traceability)):

- **S0-TRC-1** Definitions are bold IDs at the start of a list item in `docs/spec/impl/**/*.md`; an ID defined twice
  fails with both locations.
- **S0-TRC-2** References in `docs/spec/impl/**`, test names and the evidence file to an undefined ID fail.
- **S0-TRC-3** Every untagged ID needs at least one passing test naming it in the `go test -json` files given
  (`-results a.json,b.json`); a failed or skipped test naming an ID fails that ID.
  `-except S0-2,S0-A14` names the IDs whose tests these results leave out: one without a test passes, one with a
  passing test fails, so that the list stays true. It replaced `IMPLEMENTED` and `VERIFY_REQUIRED`, the lists of required
  IDs that the plans of the first stages mention.
- **S0-TRC-4** `[pi]` and `[manual]` IDs need an evidence row with result, date and commit: missing → "pending"
  (exit 0), or a failure with `-release`; `[review]` IDs are printed for the reviewer; `[out]` IDs are ignored.
- **S0-TRC-5** Relative Markdown links in `README.md` and `docs/**/*.md` must resolve to an existing file and, when
  they carry `#anchor`, to a heading with that GitHub-style slug.
- **S0-TRC-6** `-prefix S0-DB-,S0-MIG-` limits the report to those IDs (used per work package).
- Each of the rules above has a fixture-directory test.

**IDs:** S0-ARCH-1…10, S0-TRC-1…6, S0-CI-2, S0-CI-3 (the gate script; it gates once code exists).
**Check:** `make lint test trace` → green (trace shows the later IDs as uncovered; that is expected now).
**Done when:** a clean clone runs `make build lint test`; CI's three jobs run on push; the architecture tests fail
on a planted violation of each rule (shown in the report, then removed).

## WP-02 Clock, rate limiter, redaction

**Creates:** `internal/clock`, `internal/hub/ratelimit`, `internal/redact` (+ `FuzzRedact`).
**IDs:** S0-CLK-1, S0-CLK-2, S0-RL-1…4, S0-RED-1…4 (unit level).
**Tests first:** fake clock ordering and ticker drop; bucket arithmetic with the fake clock; eviction bound;
`IPKey` table; redaction of tokens in messages, nested attrs and errors; key-name rules; registered secrets as
substrings; `redact.URL` table.
**Check:** `go test -race ./internal/clock/... ./internal/hub/ratelimit/... ./internal/redact/...`, `make lint`.

## WP-03 DB layer

**Creates:** `internal/hub/db` (open, pragmas, writer with two priorities, read pool, `Tx`, `AfterCommit`, batcher,
`NewID`, `WithOp`, stats, disk guard with injectable `statfs`, `Snapshot`).
**IDs:** S0-DB-1…7, S0-DB-9…12, S0-DB-14…21, S0-STORE-1.
**Tests first:** each writer rule with a blocking-writer fixture; nested write detection under a 1 s timeout;
priority order; `AfterCommit` order and panic; batcher flush by size and by time, poison row, full queue, stop;
pragmas read back from both connection kinds; disk guard hysteresis; ULID ordering within one millisecond.
**Proven in:** S0-DB-8 and S0-DB-13 (WP-15).
**Check:** `go test -race ./internal/hub/db/...`, `make lint`.

## WP-04 Migrations and stores

**Creates:** `internal/hub/db/migrations/0001…0004` (verbatim from 02-database.md), migration runner with
pre-migration snapshot and version checks, `testdata/schema.sql` golden, `released.sha256` (empty), store files:
users, sessions (auth), settings + counters, workspaces + members + invites, audit (access).
**IDs:** S0-MIG-1…5, S0-STORE-2…5.
**Tests first:** fresh migrate + golden + `foreign_key_check`; snapshot naming, no overwrite, keep 3; injected
failing migration; newer-DB refusal; every trigger; counters under 100 concurrent writers; cross-workspace
lookups → `ErrNotFound` for every workspace-scoped store function; N-1 upgrade fixture.
**Proven in:** S0-MIG-6 end to end (WP-15).
**Check:** `go test -race ./internal/hub/...`, `make lint`.

## WP-05 Secrets and keys

**Creates:** `internal/hub/secrets` (key file parse, permission check, atomic generation, env keyring, kid, HKDF,
envelope v1, field registry, key check, Mask) + `FuzzEnvelopeOpen`, `FuzzKeyringParse`.
**IDs:** S0-KEY-1…10, S0-KEY-12 (unit part: no key material in errors or `Stringer` output).
**Tests first:** kid derivation vector (fixed key → fixed kid, written in the test); file format table (valid,
two actives, bad hex, duplicate, 16 olds); permission table (0600 ok; 0640, 0604, symlink, other owner refused);
concurrent generation by two goroutines → one key; refuse generation when the DB has a key check; envelope round
trip; additional data moved to another row/column/table fails; tampered byte fails; unknown kid fails; key check
reseal on rotation; missing kid report text.
**Check:** `go test -race ./internal/hub/secrets/...`, `make fuzz FUZZTIME=10s PKG=./internal/hub/secrets`.

## WP-06 Config, app bootstrap, logging, jobs, health, shutdown

**Creates:** `internal/hub/app` (config, App, Module, registry, startup sequence, data dir lock, umask, memory
defaults, logger with `redact.NewHandler`, shutdown sequence), `internal/hub/jobs`, `internal/hub/health`
(registry, `health_probe` job, `/api/watchet/health` handler), `disk_check` job wiring, `FuzzOrigin`.
**IDs:** S0-CFG-1…5, S0-RUN-1, S0-RUN-2, S0-LOG-1, S0-LOG-3, S0-LOG-4, S0-JOB-1…5, S0-HLT-1…3.
**Tests first:** config precedence table over every key; invalid values and exit code 2 without secret echo;
origin rule table; memory defaults only when unset; module start/stop order and failure unwinding; frozen
registries; job runner rules with the fake clock; health 3-strike rule with a blocked writer.
**Proven in:** S0-RUN-3…7 (WP-15).
**Check:** `go test -race ./internal/hub/app/... ./internal/hub/jobs/... ./internal/hub/health/...`, `make lint`.

## WP-07 HTTP router and conventions

**Creates:** `internal/hub/httpx` (router with mandatory policies, workspace sub-router, host check, setup gate,
client IP, CSRF wrapper, content-type and body limit, `Decode`, `JSON`, `Error` rendering, 404/405 JSON, request
id, security headers, server construction with limits, `ParsePage` + cursor), `FuzzDecode`, `FuzzClientIP`,
`FuzzCursor`, `FuzzHost`.
**IDs:** S0-HTTP-1, S0-HTTP-3…18, S0-STORE-6, S0-LOG-2.
**Tests first:** zero-policy and duplicate registration panic; CSRF table (same-origin, cross-site, missing
headers, Origin mismatch) for every unsafe method; 415/413/400 decode table; error body shape and request id;
404/405 JSON; header set on every API response; host table (public, machine, loopback from loopback, loopback
from remote, foreign, before public URL known); setup gate; client IP table (untrusted peer, trusted chain,
all-trusted, garbage, IPv6, multiple header lines); paging stability under inserts; request log only for 5xx and
slow requests with the route pattern.
**Check:** `go test -race ./internal/hub/httpx/...`, `make lint`.

## WP-08 Auth

**Creates:** `internal/hub/auth` (tokens, argon2id with semaphore and rehash, dummy hash, sessions store and
service, cookie modes, `session_touch` batcher, throttling limiters and the email delay, confirm token store).
**IDs:** S0-TOK-1, S0-AUTH-1…9, S0-AUTH-11, S0-AUTH-12, S0-AUTH-17…20 (service level).
**Tests first:** token format and uniqueness; PHC encode/decode and parameter upgrade; semaphore limit and 5 s
give-up with an injected slow hasher; one dummy verification for unknown and disabled users; session validity
table (revoked, idle, absolute, disabled user); 51st session revokes the oldest; touch coalescing every 5 min;
cookie attributes in https and http modes; confirm binding (session, action, target), expiry, single use, burn
on mismatch, cap of 1000.
**Proven in:** S0-AUTH-10, S0-AUTH-13…16 at L2 (WP-10) and L3/L4 (WP-15, WP-16); the Pi measurements S0-AUTH-21,
S0-AUTH-22 (WP-16).
**Check:** `go test -race ./internal/hub/auth/...`, `make lint`.

## WP-09 Access, audit writer, test harness

**Creates:** `internal/hub/access` (policies, `RegisterMachineAuth`, action table, `RegisterAction`, `Can`,
`Require`, `RequireConfirm`, `Audit` with typed meta and the redaction backstop), the `Machine(metrics)`
authenticator, `internal/hub/apptest` (06-verification.md § apptest).
**IDs:** S0-ACC-1, S0-ACC-2, S0-HTTP-19, S0-RED-5, S0-RED-6.
**Tests first:** `Require` re-check with a membership removed between router and transaction; all-or-nothing
write with a failure after the audit insert; `RegisterAction` errors; audit meta redaction backstop; harness
self-test (setup, login, confirm, fake clock advance, restart keeps data).
**Check:** `go test -race ./internal/hub/access/... ./internal/hub/apptest/...`, `make lint`.

## WP-10 Setup, sign-in, sessions, account

**Creates:** `internal/hub/setup` (code generation and normalization, logging with `redact.Allow`, status and
setup routes), `internal/hub/account` (routes 4–12), `FuzzSetupCode`.
**IDs:** S0-SETUP-1…3 (revised: the CLI `create-admin`), S0-AUTH-10, S0-AUTH-13…16 (L2).
**Tests first (L2):** setup happy path, wrong code, expired code (fake clock + 1 h), rate limit, concurrent setups,
rollback on failure keeps the code valid, public URL from env vs body; sign-in errors identical for every failure;
each revocation path; cross-origin sign-in refused; each limiter row with `Retry-After`; the email delay never
locks the right password; throttled requests do not hash.
**Check:** `go test -race ./internal/hub/...`, `make lint`.

## WP-11 Workspaces, members, invites, join, users, audit routes

**Creates:** `internal/hub/workspaces` (routes 15–35 except settings, hooks, counters), `internal/hub/users`
(routes 36–37), `internal/hub/access/matrix_test.go` with the matrix from 03-api.md and the T1/T2 test routes.
**IDs:** S0-WS-1…8, S0-MEM-1…5, S0-INV-1…9, S0-USR-1…3, S0-AUD-1…3, S0-MAT-1…5, S0-HTTP-2.
**Tests first (L2):** the matrix (all five MAT rules); slug derivation table and collisions; every status
transition and its refusal; suspended and deleted behaviour; self-action refusals; last developer and last admin
under concurrency; invite create/duplicate/expired-replace/already-member; join view and accept table (signed
out, signed in, mismatch, existing account, expired, revoked, used, creator disabled, creator demoted, workspace
suspended); concurrent accepts; audit visibility for member, observer (no `ip`) and admin non-member; hook calls
and hook failures; no token in logs or audit.
**Check:** `go test -race ./internal/hub/...`, `make lint`, `make trace PREFIX=S0-WS-,S0-MEM-,S0-INV-,S0-USR-,S0-AUD-,S0-MAT-`.

## WP-12 Settings, system, self metrics, heartbeat, sessions GC

**Creates:** `internal/hub/settings` (routes 13–14, 40, 41), `internal/hub/heartbeat`, job `sessions_gc`.
**IDs:** S0-SET-1…4, S0-OBS-1…3, S0-HB-1, S0-HB-2, S0-JOB-6, S0-ARCH-11 (`[review]`: setup code and metrics
token comparisons).
**Tests first:** settings validation table (ranges, crit < warn on the merged result, cron); URL change needs
confirm; env-locked URL → 409; reschedule after a cron change; metrics 404/401/200, output parses as Prometheus
text, no label outside the fixed sets; system output with masked secrets; heartbeat sends only while healthy,
log rate, no cookies; sessions GC boundaries.
**Proven in:** S0-HB-3 (WP-15).
**Check:** `go test -race ./internal/hub/...`, `make lint`.

## WP-13 Self-backup, restore, CLI

**Creates:** `internal/hub/selfbackup` (create, keep, schedule, list routes 38–39, `OnRestore`, `Restore`),
`internal/hub/cli` (every command in 05-operations.md § CLI), `FuzzRestoreArchive`.
**IDs:** S0-BAK-1…10, S0-KEY-11, S0-HLT-4, S0-CLI-2, S0-CLI-3.
**Tests first:** archive layout and manifest; consistency while writes continue; keep count; one at a time;
disk-low refusal; restore validation table (extra entry, path entry, symlink entry, oversize, bad manifest,
SHA mismatch, missing kid, newer schema, failed quick_check, lock held); security transition (sessions deleted,
invites revoked, hooks run in order with report lines, counters + 10 000, audit); `pre-restore` file; download
name validation and overwrite refusal; `key reencrypt` leaves only the active kid; no route serves archives.
**Proven in:** S0-CLI-1, S0-CLI-4 (WP-15).
**Check:** `go test -race ./internal/hub/...`, `make lint`, `make fuzz FUZZTIME=10s PKG=./internal/hub/selfbackup`.

## WP-14 SPA handler, agent binaries, agent stub

**Creates:** `internal/hub/webui`, `internal/hub/agentdist` (tag `agents` and its absence), `make agents`,
`cmd/agent` version output, `tools/size` (tag `size`) and `make size`, `FuzzSPAPath`.
**IDs:** S0-WEB-1…7, S0-DIST-5, S0-CI-4.
**Tests first:** with `fstest.MapFS`: fallback rules, cache headers, ETag/304, br/gz negotiation with q-values,
CSP with inline script hashes, traversal table, missing `index.html` page; `/dl/agent` without the tag (404 +
message) and with the tag in the build job (checksum, headers, HEAD, unknown arch, 5th concurrent → 503).
**Check:** `go test -race ./internal/hub/webui/... ./internal/hub/agentdist/...`, `make build-all size`, `go test -tags agents ./internal/hub/agentdist/...`.

## WP-15 Acceptance, canary, fuzz wiring, memtest

**Creates:** `test/acceptance` (harness + S0-A1…A13, A15…A17), the `failmigration` test tag, socket sampling
helper, `tools/memtest` (tag `memtest`; profiles `idle`, `signin`, `download`), `make itest`, `make fuzz`,
`make memtest`, CI jobs `itest`, `memtest`, nightly `fuzz`.
**IDs:** S0-A1…A13, S0-A15, S0-A16, S0-RUN-3…7, S0-DB-8, S0-DB-13, S0-HB-3, S0-MIG-6, S0-CLI-1, S0-CLI-4, S0-KEY-12,
S0-RED-7, S0-1, S0-2 (RSS part), S0-5, S0-6.
**Tests first:** the scenarios as written in 06-verification.md; each must fail against a deliberately broken
build where that is cheap (e.g. the canary test against a build that logs the request body; report which).
**Check:** `make itest memtest`, `make fuzz FUZZTIME=5s`, `make trace`.

## WP-16 Deployment, proxy test, docs

**Creates (as revised 2026-11-25):** `deploy/Dockerfile`, `compose.yaml`, the Makefile targets for a running hub,
`test/proxy` (S0-A14, the root `compose.yaml` run, the Caddy fixtures), CI job `proxytest`, `docs/install.md`,
README (install, config table, extension points), `CHANGELOG.md`.
**IDs:** S0-DEP-1…5, S0-CI-1, S0-A14.
**Then, by hand, recorded in the evidence file:** `[manual]` S0-DEP-6 install on the Pi, S0-KEY-13 rotation
drill; `[pi]` S0-PERF-1, S0-3, S0-7, S0-AUTH-21, S0-AUTH-22 on the reference Pi 5.
Pi runs that need the owner's hardware or `sudo` are handed to the owner as exact commands.
**Check:** `make proxytest`, `make verify`.
**Done when:** the stage Definition of Done in 06-verification.md holds.
