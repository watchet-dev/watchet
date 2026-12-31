# Stage 3 — Work packages

Execute in order. Each package: write the listed tests first and see them fail, implement, run its check, make
one commit, report (format in [00-brief.md](00-brief.md#report-format)). After each package append the IDs it
finished to `IMPLEMENTED` in the `Makefile` one by one (not prefixes: several areas span packages), so `make trace`
enforces them from then on.

---

## WP-01 Setup, migration, stores

**Creates:** `docs/evidence/stage-3.md`; `Makefile` targets `test-hostproc` (tag `hostproc`, joined to CI),
`test-storage` (tag `storagetest`) and `acceptance-stage3`; `internal/hub/db/migrations/0008_metrics.sql`; golden
schema; upgrade fixture from a Stage 2 DB; the schema-version bump in the existing migration tests;
`internal/hub/hostmetrics/store.go` with the store functions for every new table and column.
**IDs:** S3-DB-0…5.
**Tests first:** upgrade fixture; one test per constraint; cross-workspace store reads; storage fixture sizes (`make test-storage`, result in the evidence file);
the architecture test for table writers.
**Check:** `go test -race ./internal/hub/db/... ./internal/hub/hostmetrics/...`, `make lint`, `make trace`.

## WP-02 Earlier-stage additions

**Creates:** gateway `OnMessageAsync` with the outstanding limit and answers sent from `done`, exported `Session.Verify`
(and their `gatewaytest` fakes); servers `RegisterTokenHook`, field error pass-through and `FieldSet.Derived`; agent
`Sender.Request`, `WaitOnline`, `HubError`, `ErrOffline`; `alerting.EffectiveRules`; the matching text in the Block A /
Block B specs. **IDs:** S3-GW-1…3, S3-SRV-1…3, S3-AMD-1, S3-AMD-2, S3-ENG-1. **Tests first:** an async handler that
completes after 8 s while pings continue (the session stays up); `done(nil)` → ack, `ErrBusy` and `ErrDiskLow` → busy,
`ErrRevoked` → nothing, `done` before `h` returns, twice → one answer; the ninth outstanding message → busy; `Verify`
with a rotated token, a suspended workspace and a deleted row (each closes as specified, a rollback closes nothing);
token hook called in the rotation transaction and its error rolls back; two field errors in one PATCH; `Derived` values
in every `Server` response; `Request` ack, error answer, link drop, not ready, oversized; `WaitOnline` sequence numbers
across reconnects; `EffectiveRules` override, global, disabled override, missing row, unknown kind; every existing Stage
1 test unchanged and green. **Check:** `go test -race ./internal/hub/gateway/... ./internal/agent/...
./internal/hub/alerting/... ./internal/hub/servers/...`, `make lint`, `make trace`.

## WP-03 Agent collectors

**Creates:** `internal/agent/metrics` readers for CPU, load, memory, swap, network, disk I/O, uptime, mounts and
`statfs` with its worker limit; fixture trees for Pi 5 and amd64; the `hostproc` test; the `S3-ARCH-1` scan.
**IDs:** S3-COL-1…9, S3-ARCH-1.
**Tests first:** expected values from the two fixture readings; counter going backwards; MemAvailable missing; NIC
filter with globs; diskstats with `dm-0` over `sda2` and `zram0`; mountinfo with bind mounts, systemd sandbox
duplicates, `\040` in a path, a 129-byte mount point, `/boot/firmware` excluded by default, 70 mounts
(`disks_partial`); statfs error and hang (partial, at most one call in flight per mount, the 3 s tick budget); a
failing collector gives `null` and one warn per hour.
**Check:** `go test -race ./internal/agent/...`, `make test-hostproc`, `make lint`, `make trace`.

## WP-04 Docker client and cgroups

**Creates:** `internal/agent/docker` (socket client, error mapping, cgroup v2 reader, container limit and order).
**IDs:** S3-DOC-1…5.
**Tests first:** the fake socket cases of `S3-DOC-5`; systemd and cgroupfs driver paths; no cgroup dir → nulls;
`memory.max` `max`; 60 containers → 50 in the order of `S3-DOC-4` and `truncated`; a name of 300 bytes cut on a UTF-8
boundary; an unknown state left out.
**Check:** `go test -race ./internal/agent/docker/...`, `make trace`.

## WP-05 Agent metrics module

**Creates:** module `metrics`: config apply and persistence, sampler, ring, live and replay sender; the
`agenttest` env hooks of 04-verification.md; registration in the release agent.
**IDs:** S3-AGM-1…8.
**Tests first (fake clock, fake `Sender`):** tick alignment and skip after suspend; disk ticks; Docker kept only with
the newest sample; ring capacity, drop oldest, capacity change; session tags and backlog on reconnect; the first
live message after the session's first sample tick; a busy retry spanning later ticks resends the identical
payload; live retry rules for each answer; replay one chunk in flight, alongside live;
chunk limits by count and bytes; `bad_message` drops; config file used at start before any `welcome`; invalid
config keeps the previous one.
**Check:** `go test -race ./internal/agent/...`, `make lint`, `make trace`.

## WP-06 Hub ingest

**Creates:** the async `metrics` handler, validation, the two batchers and the write function (verify, raw insert
with admission window, dedupe, disk minute merge, dirty marking, liveness and status to `online`), the
state publication of `S3-ING-6`, the latest cache, the field set and config section, `App.HostMetrics` and the
module (wiring tested in WP-10).
**IDs:** S3-ING-1…4, S3-ING-7, S3-MSG-1…4, S3-ROL-4, S3-LAT-1, S3-LAT-2, S3-ST-1, S3-ST-2, S3-CFG-1,
S3-CFG-2, S3-VAL-1.
**Tests first:** each validation rule → the odd value left out or `bad_message`, as `S3-ING-1` says; out-of-order `ts`; the admission floor
with `retention_raw_h` 2 and a resend after prune; a raised `retention_raw_h` after a prune keeps the floor at
`raw_pruned_before`; busy on a full queue; disk guard low (status still updated); the per-server limits of
`S3-ING-8`…`10` (added after WP-06, owner 2026-12-16); a rotated or suspended item
writes nothing and gets no answer; the same message three times (`S3-ING-7`), also with the disk guard low; the
install cases of `S3-ING-6` (its ID is gated in WP-08, once the delete and rotation removals exist); replayed
samples never reach the cache; disk merge order independence; config PATCH validation and push; the agent module
against this handler over the in-process link (the `S3-MSG-*` answers).
**Check:** `go test -race ./internal/hub/... ./internal/agent/...`, `make trace`.

## WP-07 Rollups, maintenance, purge, health

**Creates:** the minute loop with its watermark, start rule and dirty processing, the `metrics` maintenance task
(hour rollups, prune), the server purge hook, the `metrics_rollup` health component.
**IDs:** S3-ROL-1…3, S3-ROL-5, S3-ROL-6, S3-MNT-1…5, S3-HLT-1, S3-DB-6.
**Tests first:** fixture rollups (`S3-ROL-6` list); the `S3-ROL-3` cases (empty database, future-dated raw row,
late sample after its range, idle hour); `EXPLAIN QUERY PLAN` uses the primary key with a `ts` range; a late
sample for a rolled minute and a rolled hour; catch-up after 3 hours and after more than `retention_raw_h` of
downtime; `Rollup` refuses an hour with minutes or dirty rows pending; prune boundaries (raw never at or after
`minute_done` or a dirty minute; `raw_pruned_before` recorded in the first chunk; minute rows kept for the hour of
`raw_pruned_before` and of the oldest dirty minute); server delete removes every metric row in its transaction;
workspace purge leaves no row; health fails after 10 minutes of lag with an online server; restore mid-run (`S3-DB-6`).
**Check:** `go test -race ./internal/hub/hostmetrics/...`, `make trace`.

## WP-08 Status machine

**Creates:** the offline checker with start grace and netcheck hold, the token hook, the reactivation grace, the
`server_offline` kind.
**IDs:** S3-ST-3…7, S3-ING-6, S3-ALR-2, S3-ALR-3.
**Tests first (fake clock):** deadline with `send_interval_s` 30 and 120; a sample stamped 5 minutes ahead does
not extend liveness; start grace; netcheck offline and the 2-minute hold; rotation then re-enrollment before a
checker tick; the `S3-ING-6` removal cases (rotation then an ingest of the re-enrolled server; an incident open at
rotation resolves later, `S3-THR-3`); reactivation grace of 11 minutes; disabled rule still records; the `S3-ST-6` property test.
**Check:** `go test -race ./internal/hub/hostmetrics/...`, `make trace`.

## WP-09 Thresholds and containers

**Creates:** the threshold evaluator with streaks, rule reads through `EffectiveRules`, disk per mount, container
tracking once per message, the remaining alert kinds; the full write function of `S3-ING-5`.
**IDs:** S3-THR-1…7, S3-CTR-1…6, S3-ALR-1, S3-ING-5.
**Tests first:** duration reached exactly; a gap over twice the interval restarts the run; missing values;
hysteresis with interrupted recovery; a 3 % threshold (resolve level 0); load × cores; per-server override,
disabled override, changed threshold resets the run; mount gone only on a complete disk sample; clock stepped
back; restart keeps open incidents resolvable; a five-sample message with Docker data on the last sample only;
container states, removal with the setting off and on, truncated list, Docker unavailable, Docker switched off,
100-row cap; exact reason strings.
**Check:** `go test -race ./internal/hub/hostmetrics/...`, `make trace`.

## WP-10 Read routes, dashboard, self metrics, wiring

**Creates:** `internal/hub/hostmetrics/api` routes 108–112, the `offline_after_s` derived field, the dashboard key,
the self metrics, the access matrix rows, the shutdown order test; the database seeding tool for `S3-4`.
**IDs:** S3-API-1…10, S3-CFG-3, S3-DSH-1, S3-OBS-1, S3-MAT-1, S3-WIRE-1, S3-WIRE-2, S3-4 (`[pi]`, owner run).
**Tests first:** tier choice at 6 h and 7 days and by retention; the 1m tier ends at `minute_done`; bucket size
for a 30-day raw request; gap nulls at the edges; unknown field → 400; disk axis with staggered sparse mounts and
more than 64 mounts; another workspace's server → 404; a deleted server → 404; latest
after a hub start (`sample` null, status present); live for an empty workspace; sparklines over a minute boundary;
dashboard ordering and counts; SIGTERM with a queued live item (committed); bucket count
from aligned bounds for a span of exactly 1000 steps starting off the grid; the dependency architecture test.
**Check:** `go test -race ./internal/hub/...`, `make trace`.

## WP-11 Acceptance, profiles, docs

**Creates:** `test/acceptance/servers_test.go` (S3-A1, A3, A5) behind `make acceptance-stage3`, L2 scenario
tests (S3-A2, A4, A6, A7, A8), `FakeAgent`, `tools/memtest` profiles `agent-metrics`, `servers` and
`combined` (default phase, and the maximum phase behind a flag), `docs/servers.md`, the `docs/agent.md` and README links, CHANGELOG entry, evidence rows.
**IDs:** S3-A1…8, S3-3, S3-5, S3-6, S3-1, S3-2, S3-7, S3-8, S3-MNT-6, S3-REL-1 (`[pi]`, owner), S3-MAN-1, S3-MAN-2
(`[manual]`, owner).
**Check:** `make verify`; once every Stage 3 ID passes, add `S3-` to `VERIFY_REQUIRED` and run it again.
**Done when:** the Definition of Done in [04-verification.md](04-verification.md#definition-of-done) holds except
the owner's `[pi]`/`[manual]` rows, which are listed in the final report as pending.
