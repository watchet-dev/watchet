# Stage 3 Servers — implementation brief

You are implementing the backend of Stage 3 of watchet: server metrics. That is the agent's `metrics` module with
its collectors over `/proc` and `/sys`, the Docker client over the local socket, the sample ring and the batch
sender; on the hub, the `metrics` message ingest, the raw / 1-minute / 1-hour tiers with rollups and retention, the
latest-sample cache, the server status machine, the threshold evaluator, container tracking, the alert kinds, the
read routes and the dashboard key. Together with Stages 0–2 it is release v0.2. This brief is your entry point.
Read it fully before writing anything.

Stages 0, 1 (Blocks A and B) and 2 are built and merged; this stage builds on them and changes none of their
contracts except the additions listed under "Changes to earlier stages".

## Reading order

1. [`../../../architecture.md`](../../../architecture.md): goal, glossary, canonical values, conventions,
   extension points and owner decisions (O-n).
2. The user guide [`../../../servers.md`](../../../servers.md) for what the feature does for its users, and the "Later"
   section at the end of this brief for what is planned but not built.
3. The Stage 0 implementation spec you build on: [`../stage-0/00-brief.md`](../stage-0/00-brief.md) "Ground rules",
   [`../stage-0/01-architecture.md`](../stage-0/01-architecture.md) "Architecture rules", "Shared package APIs",
   [`../stage-0/02-database.md`](../stage-0/02-database.md) "Migrations", the batcher rules (`S0-DB-14`…`S0-DB-17`),
   [`../stage-0/03-api.md`](../stage-0/03-api.md) "Conventions", "Error codes", "Access action table",
   [`../stage-0/05-operations.md`](../stage-0/05-operations.md) "Self metrics and system",
   [`../stage-0/06-verification.md`](../stage-0/06-verification.md) "Test levels", "`apptest` harness".
4. Stage 1 Block A: [`../stage-1/01-design.md`](../stage-1/01-design.md) "Alert engine", "Maintenance", "Network
   status", "Dashboard". Block B: [`../stage-1b/01-design.md`](../stage-1b/01-design.md) "Protocol", "Gateway",
   "Servers", "Agent"; [`../stage-1b/04-verification.md`](../stage-1b/04-verification.md) "Harness additions".
5. Stage 2, for patterns this stage repeats (result batcher, maintenance task, metrics hook):
   [`../stage-2/01-design.md`](../stage-2/01-design.md) "Result writer", "Maintenance, purge and lifecycle",
   "Health and metrics".
6. This directory, in order:
   - [01-design.md](01-design.md): packages, earlier-stage additions, agent collectors and sender, protocol,
     ingest, tiers and rollups, status, thresholds, containers, alerts, maintenance, wiring;
   - [02-database.md](02-database.md): migration 0008 with full DDL, store rules;
   - [03-api.md](03-api.md): server fields and config, routes, validation, access matrix;
   - [04-verification.md](04-verification.md): harness additions, acceptance scenarios, NFR proof including the
     combined load profile, evidence, reviewer checklist, Definition of Done;
   - [05-work-packages.md](05-work-packages.md): the ordered work packages you execute.

## Scope

**In:** `internal/agent/metrics` (collectors, sampler, ring, sender, module), `internal/agent/docker` (socket client,
cgroup reader); `internal/hub/hostmetrics` (ingest, stores, rollups, latest cache, status machine, threshold evaluator,
container tracking, alert kinds, server field set and config section, maintenance task, dashboard key, health
component, self metrics), `internal/hub/hostmetrics/api` (routes 108–112); the gateway, agent module and alerting
additions `S3-GW-*`, `S3-SRV-*`, `S3-AMD-*`, `S3-ENG-*`; migration 0008; acceptance tests, memtest profiles including the
combined load profile, docs.

**Out:** the SPA (every "UI" section, Playwright e2e, the Add server sheet, nav badges); per-container history
(`container_metrics_*`, the containers route, the drawer); per-container network rates; running the agent as a
Docker container (`docker run --pid=host`); an inode alert; agent-run uptime checks; custom metrics; an on-disk
sample spool; non-Linux agents.

## Owner decisions for this stage

| Date | Decision |
|---|---|
| 2026-11-23 | Thin slice (R-29): host metrics with history, disks, the live container list and `container_down`; per-container history is **(later)**. |
| 2026-12-05 | Backend only, like Stages 0–2; the SPA is a separate track built from the design system. |
| 2026-12-05 | `container_down` fires for a container that was seen running and is not running for 2 minutes; a removed container is forgotten without an alert. A per-server setting (`docker_alert_removed`, off by default) also alerts on removal. |
| 2026-12-05 | Release evidence comes from the reference Pi 5; the real collectors also run in CI on amd64 Linux. The run on an amd64 host comes later. |
| 2026-12-05 | The combined Pi load profile is settled here for sites and metrics together (`S3-8`); Stage 5 adds backup uploads to the same profile. |
| 2026-12-05 | Assumptions accepted without objection: collectors read `/proc` and `/sys` directly (no `gopsutil`); per-server thresholds stay `alert_rules` overrides; `mounts_exclude` defaults gain `/boot/*`; no inode alert; host install only; the Stage 1 agent on the Pi is upgraded by rerunning the install command (the token is kept). |

## Ground rules

All Stage 0 ground rules apply unchanged ([`../stage-0/00-brief.md`](../stage-0/00-brief.md#ground-rules)), with
`S3-` IDs and `docs/evidence/stage-3.md` in place of the Stage 0 ones. In short: numbered requirements with tests
named by ID, tests first, no unlisted dependencies (Stage 3 needs none beyond the current `go.mod`), never weaken a
check, no secrets in logs or errors, time through `internal/clock` (hub and agent), SQL only in store files, routes
only through `httpx.Router`, stay in scope, one commit per work package, spec files are read-only for you.

Additions for this stage:

1. **The agent reads only** `/proc`, `/sys`, the mount points it reports (`statfs`), and the Docker socket when the
   config enables Docker (`S3-6`). Every collector takes its filesystem root as a parameter so tests run on fixture
   trees; no collector shells out.
2. **Agent data is written only in the transaction that acks it** (Block B rule 3). Metrics go through a batcher,
   so the gateway's deferred ack (`S3-GW-1`) carries the ack after that commit; the batch transaction re-checks
   the peer and the session (`S3-GW-3`).
3. **Replayed samples go to storage only.** They never change the latest-sample cache, the status, the threshold
   state or container state.
4. **No network I/O while holding a write transaction**, as in Stages 1 and 2. Session closes and sends start
   after commit.
5. **Registries freeze at start**: the metrics module registers its kinds, field set, config section, message
   handler, purge hook, maintenance task, jobs, dashboard key, health component, metrics and workspace hook in
   `Register`; the agent registers module `metrics` before `run` starts.

## Stop conditions

As in Stage 0: a contradiction, an untestable requirement, a missing dependency/env/table/route, an NFR missed
after reasonable effort, or a security requirement that looks wrong stops that item. Write it under "Questions and
deviations" in `docs/evidence/stage-3.md` with a proposal and continue with the next independent item. A missed
numeric limit is reported with its measured value and cause, never optimized without the owner's word (all limits
are provisional, owner rule 2026-12-05).

## Changes to earlier stages

Applied to the Block A / Block B specs in the same commit as this spec. Each is an
addition; no existing behaviour changes.

| # | Change | Why |
|---|---|---|
| E1 | Gateway `OnMessageAsync` with a completion callback that sends the answer, and the existing identity check exported as `Session.Verify(ctx, tx)` (`S3-GW-1`…`3`) | the session read loop runs handlers inline; a handler that waits up to 5 s for a batcher flush would starve the pong reader and drop the link; a rotated token or suspended workspace must not write after the fact |
| E2 | Agent module `Sender` gains `Request` and `WaitOnline` (`S3-AMD-1`, `S3-AMD-2`) | the metrics module must know when its message was acked and when a new session is ready |
| E3 | Alerting `EffectiveRules` and `OpenDetails` reads (`S3-ENG-1`) | thresholds live in `alert_rules`, and the engine had no read API for a rule's threshold or for the open incidents of a source |
| E4 | Servers: `RegisterTokenHook` called in the rotation transaction (`S3-SRV-1`) | a rotation must reset status and live state at once, even when the agent re-enrolls before any checker tick |
| E5 | Servers: field validation errors keep their per-field details (`S3-SRV-2`) | the field hook replaced every validator error with a generic one |
| E6 | Servers: `FieldSet.Derived` (`S3-SRV-3`) | `offline_after_s` is computed from a column, and the field registry had only stored columns |

## Changes from the original stage spec

The original product spec of this stage (`docs/spec/stage-3-servers.md`) is in the git history. These
changes were made to it together with this spec; they are listed so a reviewer comparing with older copies
knows they are deliberate.

| # | Change | Why |
|---|---|---|
| 1 | Collectors read `/proc` and `/sys` directly; no `gopsutil` | one dependency less, a smaller agent for the 20 MB target; the agent is Linux-only already (systemd) |
| 2 | Status machine, thresholds, containers and kinds live in `internal/hub/hostmetrics`, not in `internal/hub/servers` | the Block B package stays unchanged; Stage 3 extends it through registries only |
| 3 | No in-memory 1-minute accumulator: a minute job aggregates `metrics_raw` behind a persisted minute watermark; samples for a closed minute add `rollup_dirty` | the same code path serves normal flushes, late samples and catch-up after a crash or downtime |
| 4 | `metrics_raw` has no `*_max` and no `n` | always NULL / 1 in raw |
| 5 | Disk tiers store `used_sum`, `avail_sum`, `n` and maxima instead of `used`/`total`; the percentage is the df formula (used ÷ (used + available)) over the sums; mount points are at most 128 bytes | exact and order-independent merges of late and replayed samples; the alert uses the percentage `df` shows; a mount fits the engine's `DetailID` limit |
| 6 | Per-container CPU and memory come from cgroup v2 files; per-container network rates are dropped; containers ride only on the newest sample of a live message and are never buffered or replayed | no per-container Docker stats calls; per-container history is **(later)** |
| 7 | `container_down` rules of the owner decision; Docker unreachable for 2 minutes counts as every tracked running container not running | Docker daemon down takes the containers with it |
| 8 | Capability `docker` is not sent in `hello`; the newest sample of each live message carries the Docker state | capabilities are module names in Block B; availability changes at run time |
| 9 | Live and replayed messages go to two batchers (`metrics_live` normal priority, `metrics_replay` low) | a replay backlog never delays live samples |
| 10 | Thresholds are evaluated by streaks per kind, not by a sample window; a disabled threshold rule is not evaluated and its open incidents resolve | bounded memory; the engine would otherwise record silent incidents forever |
| 11 | `GET servers` does not gain live values; `GET servers/live` (all servers) and `GET servers/sparklines` serve them; `latest` includes the stored container list | the list is a paged DB read; live values are in memory and polled separately |
| 12 | API times are Unix milliseconds (`from`, `to`, `ts_ms`); tables keep Unix seconds | Stage 0 API convention; compact time-series keys |
| 13 | `mounts_exclude` defaults to `["/boot","/boot/*","/snap/*"]`; mounts are deduplicated by device | `/boot/firmware` on Raspberry Pi OS; bind mounts (Docker, systemd sandboxing) repeat devices |
| 14 | A server whose token was rotated is `pending`; after a workspace is reactivated, offline is not judged for 11 minutes | a rotated server waits for its reinstall; an agent refused with `4003` waits 10 minutes before it retries (`S1-AGT-6`) |
| 15 | A `metrics` message holds at most 100 samples; the agent keeps the envelope at 256 KiB and the hub refuses a `data` member above 256 KiB | 64 mounts × 100 samples would pass the 512 KiB message cap |
| 16 | Acceptance on the Pi 5 plus amd64 collectors in CI; the amd64 host run comes later | owner, 2026-12-05 |
| 17 | NFR `S3-8`: the combined Pi load profile for sites and metrics | owner, 2026-12-05 |
| 18 | Batcher sizes count messages, not rows: live `FlushEvery` 5 s, 20 messages, queue 100; replay 5 s, 5 messages, queue 20 | the Stage 0 batcher counts items; 5 s keeps `S3-3` within 20 s with margin |
| 19 | Liveness counts every verified live message by its hub receipt time; samples older than min(24 h, `retention_raw_h`) or than the recorded prune boundary are not admitted; under the disk guard live samples are not stored but status is kept | a resent or replayed message stores nothing twice; dedupe keys must outlive the admission window |
| 20 | Storage bounds of `S3-DB-5` (80 MB for 24 h raw + 7 d of minute rows, 50 MB per year of hour rows, 10 servers) replace "≈ 28 MB + 13 MB/year" | the estimate left out key and page overhead; the owner kept the text key (2026-12-05): an integer key would save about 10–15 % and is not worth the complexity |

## Work packages

Execute in order. Details in [05-work-packages.md](05-work-packages.md).

| WP | Delivers |
|---|---|
| 01 | Trace and Makefile setup, migration 0008, stores, golden schema, upgrade fixture |
| 02 | Earlier-stage additions: gateway deferred ack and `Verify`; servers token hook, field errors, `Derived`; agent `Request`/`WaitOnline`; `EffectiveRules` |
| 03 | Agent collectors over fixture trees |
| 04 | Agent Docker client and cgroup reader |
| 05 | Agent `metrics` module: sampler, ring, live and replay sender, config |
| 06 | Hub ingest: validation, batchers, dedupe, disk tier merge, latest cache, field set and config section |
| 07 | Minute job, rollup_dirty, maintenance task (1-hour rollups, prune), purge, health |
| 08 | Status machine and offline checker |
| 09 | Threshold evaluator, container tracking, alert kinds |
| 10 | Read routes, dashboard key, self metrics |
| 11 | Acceptance suite, memtest profiles, combined load profile, docs, evidence, Definition of Done |

## Report format

After each work package, in English:

```
WP-NN <title> — done | partial | blocked
IDs covered: S3-…, S3-… (tests seen failing first: yes/no per test file)
Checks: <command> → <last lines of output>
Not done / not verified: …
Deviations and questions: … (also in docs/evidence/stage-3.md)
Commit: <hash> <subject>
```

At the end of the stage: the output of `make verify`, the `[pi]` and `[manual]` items with their state, and every
`//nolint` / `#nosec` you added with its reason.

## Later

- Per-container history: `container_metrics_1m` / `container_metrics_1h` `(server_id, ts, container, image, cpu,
  mem_used, mem_limit, net_rx, net_tx, state)`, PK `(server_id, container, ts)`, with the setting
  `retention_containers_1h_d` (30); the route `GET servers/:id/metrics/containers?from=&to=&res=`; a history
  drawer in the containers table.
- A Docker install of the agent: `docker run` with `/proc` and `/sys` read-only and `--pid=host`, documented as
  the secondary way.
- Not planned: an on-disk sample spool, custom metrics, PromQL. Checks run by the agent are on the
  [roadmap](../../../roadmap.md).
