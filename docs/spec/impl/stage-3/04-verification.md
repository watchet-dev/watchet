# Stage 3 — Verification

Test levels, harness rules and the evidence format are Stage 0's
([`../stage-0/06-verification.md`](../stage-0/06-verification.md#test-levels)). This file lists what Stage 3
adds.

## Harness additions

- **Fixture trees.** `internal/agent/metrics/testdata/{pi5,amd64}/` hold captured `/proc` and `/sys` files (stat,
  loadavg, meminfo, net/dev, diskstats, uptime, self/mountinfo, block/*/slaves, a cgroup tree with two containers)
  as two consecutive readings, so every delta has a known expected value. Captures contain no host names or
  addresses beyond loopback (reviewer item 6).
- **Fake statfs and Docker.** The `statfs` interface has a table fake (per mount: values, error, hang); the Docker
  client runs against a fake unix-socket server (`S3-DOC-5`).
- **Test agent.** The `agenttest` build of the agent (`make build-agenttest-agent`, Block B) gains
  `WATCHET_TEST_METRICS_ROOT=<dir>` (the `fs.FS` root), `WATCHET_TEST_STATFS=<json file>` (the table fake, re-read
  at every disk tick so a test can change values) and `WATCHET_TEST_DOCKER_SOCKET=<path>`. The release agent has
  none of them (the Block B architecture test on the tag guard covers the new file).
- **Link cut.** The in-process agent link harness of Block B gains cut and restore, for `S3-A2`.
- **Fake agents.** `hostmetricstest.FakeAgent` speaks the protocol from Go (enroll, hello, `metrics` live and replay
  messages from a generator with chosen intervals, mounts and containers, resend of unacked samples after a
  reconnect), records each acked message with its newest `ts` and its ack latency (from the frame write to the
  receipt of the `ack` frame), and serves `S3-A6`, the memtest profiles and the load profile; it reuses Block B's
  `gatewaytest` client.
- **L3 hub.** The L3 hub for Stage 3 is the `alerttest` build of Stage 1; Stage 3 adds no hub build tag.
- **Real collectors.** Build tag `hostproc`, `make test-hostproc`: `S3-COL-9`'s real-host test, run in CI on amd64
  Linux and by the owner on the Pi (`S3-MAN-1`).
- `tools/memtest` profiles `agent-metrics` (`S3-1`, `S3-2`), `servers` (`S3-7`) and `combined` (`S3-8`).

## Unit and in-process tests (L1, L2)

Each `S3-*` requirement in 01–03 has at least one test named by its ID. The tests the original stage spec asked for map
to these IDs as follows; the reviewer checks the mapping (checklist item 3).

| Behavior | IDs |
|---|---|
| CPU/net delta maths | `S3-COL-1`, `S3-COL-4`, `S3-COL-5` |
| mount/NIC filters | `S3-COL-4`, `S3-COL-7` |
| ring buffer overflow order, replay chunking | `S3-AGM-3`, `S3-AGM-4`, `S3-AGM-6`, `S3-AGM-7` |
| Docker client against a fake unix-socket server | `S3-DOC-1`…`5` |
| sample validation | `S3-ING-1`, `S3-ING-2`, `S3-ING-4` |
| sample spacing, hub mount filter and mount cap | `S3-ING-8`, `S3-ING-9`, `S3-ING-10` |
| 1-min flush and 1-h rollup on fixtures (avg/max, late and replayed samples through dirty minutes) | `S3-ROL-1`…`6` |
| retention chunking | `S3-MNT-2`…`4` |
| `res=auto` tier choice; gap nulls | `S3-API-4`…`7`, `S3-API-10` |
| replay is idempotent; state published in commit order | `S3-ING-6`, `S3-ING-7`, `S3-ST-2` |
| threshold evaluator (duration, hysteresis, per mount, overrides) | `S3-THR-1`…`7`, `S3-ENG-1` |
| offline timer incl. restart grace and netcheck hold, freshness by receipt time (a sample stamped 5 min ahead does not extend liveness) | `S3-ST-1`…`7` |
| crash after a raw ack and before the minute flush → the minute is rebuilt on start | `S3-ROL-3`, `S3-ROL-6`, `S3-A6` |
| a replay backlog never delays live samples | `S3-ING-3`, `S3-A8` |
| temperatures: sensors, tiers, alerts, series | `S3-COL-10`, `S3-COL-11`, `S3-MSG-5`, `S3-ING-12`, `S3-ROL-7`, `S3-LAT-3`, `S3-THR-8`, `S3-ALR-4`, `S3-API-11`, `S3-DB-7` |
| access matrix | `S3-MAT-1` |
| samples of a suspended workspace are ignored | `S3-GW-3`, `S3-A7` |

## Acceptance scenarios

L3 unless marked: the real hub binary (`alerttest` build, fake Bot API from Stage 1) and the
`agenttest` agent on loopback, real clock, `netcheck_targets` set to a local listener the test controls. Each
scenario uses a workspace with a Telegram channel; agents run with `sample_interval_s` 5, `send_interval_s` 10 and
`disk_interval_s` 10 unless it says otherwise.

- **S3-A1** Connect. A developer creates server "pi-home" (route 79), the test runs `watchet-agent enroll` with the
  code and starts `watchet-agent run` on a fixture root → within 60 s route 110 shows `status` `online` and
  non-null `cpu`, `mem.pct` and a disk `/`; the agent listened on no port: none of the socket inodes in its `/proc/<pid>/fd/*`
  (`socket:[N]`) has state `0A` (LISTEN) in `/proc/<pid>/net/tcp` or `tcp6` (those files list the whole network
  namespace, the hub's own listener included, so the check filters by the agent's inodes). The same test asserts `S3-3`.
- **S3-A2** Offline and replay (L2: in-process hub on the fake clock with `WithFakeNet` online, the agent
  `metrics` module on a fixture root over the in-process link, fake Bot API). `send_interval_s` 30 (deadline 90
  s). After the start grace and the netcheck hold of `S3-ST-3` have passed on the fake clock, the link is cut →
  after 90 s + one checker tick the server is `offline`, one `server_offline` incident is open and the fake API
  received one `opened` message. The link is restored after 3 minutes → the incident resolves with one `resolved`
  message; once the agent's backlog is empty, route 111 with `res=raw` over the cut span returns one point per
  sample tick, each once; after the clock passes the span's eligibility and the loop has drained its dirty rows,
  the `metrics_1m` rows of those minutes equal a recomputation from raw.
- **S3-A3** Disk (L2, fake clock: the in-process agent runs the real metrics module on a scripted statfs; owner
  2026-12-16). Default rules; the statfs fake reports `/` at 91 % → one `disk` incident for `/` opens and
  notifies within two disk ticks; at 87 % nothing changes (hysteresis); at 84 % for two disk samples it resolves.
- **S3-A4** Hub restart and network loss (L2, fake clock, `WithFakeNet`). Ten fake agents are online. (a) The hub
  stops for 5 minutes and starts again; agents reconnect within 60 s → no `server_offline`, every server `online`.
  (b) `SetOnline(false)` for 5 minutes while agents keep sending through the in-process link but the test drops
  their frames → no `server_offline` while offline and for 2 minutes after `SetOnline(true)`; agents resume → no
  incident at all.
- **S3-A5** Containers (L2, fake clock, the in-process agent on the fake Docker socket; owner 2026-12-16). `docker_enabled` on; the test sets the `container_down` rule's
  `duration_s` to 10 through the Block A rule routes, so the scenario needs no 2-minute waits. Container `web`
  running, then `exited` → one `container_down` for `web` after 10 s with reason `exited`; running for two samples → resolved. Container
  `job` running, then removed with `docker_alert_removed` off → no incident and its row is gone; with it on → one
  incident with reason `removed`. The socket starts refusing → after 10 s one incident per tracked running
  container with reason `docker unavailable`.
- **S3-A6** Crash (L2: hub service on a database file in a temp dir, fake clock). Two `FakeAgent`s send live
  messages every 10 s with samples every 5 s until both have acks for samples in minute M; the test then abandons
  the service without `Stop` before M is eligible (the database is closed as a killed process leaves it) and
  starts a new service on the same file → once the clock passes M's eligibility, M's `metrics_1m` row of both
  servers appears within one loop tick and equals a recomputation from raw; every sample of an acked message has
  its raw row; the fake agents resend their unacked samples and no duplicate appears.
- **S3-A7** Lifecycle (L2). Token rotation → `pending`, open `server_offline` resolved with `token rotated`.
  Workspace suspended → the agent's session closes with `4003`, nothing more is stored; reactivated → no
  `server_offline` for 11 minutes although the agent waits 10 minutes before it reconnects (`S1-AGT-6`), then
  `online` without an alert. Server delete → route 110 returns 404 at once, no row of it is left in any metric table
  after the delete commits, the cache holds nothing for it. Workspace purge → the
  same for every server of the workspace.
- **S3-A8** Replay does not delay live (L2). An agent comes back with a backlog of 4320 samples (6 h at 5 s); while
  it replays, the live messages of all ten fake agents are acked within `FlushEvery` + 2 s at p99 and within 12 s
  at most; the backlog is fully stored within 10 minutes.

## NFR proof

- **S3-1** Agent idle RSS ≤ 20 MB with Docker on and 20 containers (fake socket with 20 running containers and their
  cgroup files on a fixture root), after 10 minutes at 10 s: `tools/memtest` profile `agent-metrics` on the reference
  Pi 5 `[pi]`.
- **S3-2** In the same run, agent CPU ≤ 0.5 % of one core on average over the 10 minutes (utime + stime from
  `/proc/<pid>/stat`) `[pi]`.
- **S3-3** Agent start → first sample committed and acked ≤ 20 s on loopback (`welcome` ≤ 3 s, the first live
  message after the session's first sample tick, ≤ 10 s at the default interval, one `FlushEvery` of 5 s, the
  commit; minute eligibility plays no part): the `S3-A1` test also
  carries this ID and measures from the agent process start to the agent's info log line `first metrics ack`
  (`S3-AGM-5`).
- **S3-4** A 24 h chart (route 111, `res=auto`, all fields) for one server of a seeded database with 10 servers at
  full retention answers in ≤ 200 ms at p95 over 20 calls on the reference Pi 5 `[pi]`; the seeding tool is part of
  WP-10.
- **S3-5** Buffer of 1 h by default; replay is idempotent: the `S3-ING-6`, `S3-AGM-3` and `S3-A2` tests also carry
  this ID.
- **S3-6** The agent reads only `/proc`, `/sys`, the reported mounts and the Docker socket when enabled: the
  `S3-ARCH-1` scan carries this ID, and the reviewer checks the `fs.FS` paths (checklist item 4).
- **S3-7** Ten fake agents (2 mounts, 20 containers each, 10 s / 30 s) for 10 minutes add ≤ 10 MB to hub RSS over
  the same hub without agents, and that idle hub stays ≤ 60 MB: `tools/memtest` profile `servers` on the reference
  Pi 5 `[pi]`. The storage part is `S3-DB-5`.
- **S3-8** Combined Pi load profile (sites and metrics; Stage 5 adds backup uploads): `tools/memtest`
  profile `combined` on the reference Pi 5 with the hub's production container limits (`compose.yaml`: 200 MB, read-only
  root) and the SSD data dir `[pi]`. The hub is the build with tags `egresstest,alerttest` started with
  `WATCHET_TEST_EGRESS_LOOPBACK=1`; site and SSL targets are `httptest` servers of the profile on loopback (plain
  and TLS with the test CA), in workspaces with `allow_private_targets` on; Telegram goes to the fake Bot API. It
  records every gate below with its value; a missed gate is reported with its cause and options, not optimized on
  the spot. The default phase is the evidence for `S3-8`; the maximum phase runs only on the owner's command
  (`tools/memtest -profile combined -phase max`), with the same gates, and its results are added to the evidence
  file when it was run.

  | Phase | Load |
  |---|---|
  | default, 60 min | 1 workspace: 20 sites at 60 s, 20 standalone SSL targets at 12 h, 10 fake agents at 10 s / 30 s with 2 mounts and 20 containers |
  | maximum, 60 min | 3 workspaces at quota: 60 sites at 30 s, standalone SSL targets at the workspace quota (interval fixed at 12 h), created at the end of the warm-up so every first check runs in the measured window, 30 fake agents at 5 s / 10 s with 4 mounts and 50 containers; at minutes 15, 25, 35, 45 one agent (a different one each time, named in the run log) disconnects for 10 minutes and comes back with its 10-minute backlog plus a generated 1 h backlog; a hub restart (SIGTERM, then start) at minute 30 |

  Each phase starts at minute :50 of a wall-clock hour, so its 10-minute warm-up ends at :00 and the hourly
  maintenance run at :05 falls inside the measured window. Measurements are sampled every 10 s from
  `/api/watchet/self/metrics` and the data dir; per-minute values are deltas of the cumulative counters, taken per
  hub process (a counter lower than its previous sample marks the restart, and the new process counts from 0)
  and summed across the restart, so a reset cannot hide live `busy` answers.

  | Gate (from the end of the phase's warm-up to its end) | Default | Maximum |
  |---|---|---|
  | hub RSS (`process_resident_memory_bytes`, max sample) | ≤ 60 MB | ≤ 120 MB |
  | writer: mean write time per minute (Δ`db_write_seconds_sum` ÷ Δ`db_write_seconds_count`), max over minutes | ≤ 50 ms | ≤ 100 ms |
  | writer queue (`db_write_queue`, max sample) | ≤ 50 | ≤ 200 |
  | live `metrics` ack latency measured by the fake agents (frame write to `ack` receipt), p99 over the window | ≤ 7 s | ≤ 7 s |
  | check drift p99 (`watchet_check_drift_seconds`, max sample; immediate first runs are not samples, `S2-SCH-5`) | ≤ 1 s | ≤ 2 s |
  | `busy` answers to live messages (Δ`watchet_metrics_busy_total{queue="live"}`) | 0 | 0 |
  | `-wal` file size, max sample | ≤ 64 MiB | ≤ 64 MiB |
  | free space of the data dir (`disk_free_bytes`), min sample, and the data dir growth over the phase | recorded | recorded |
  | the :05 run of the `metrics` task (`S3-MNT-6`): `watchet_metrics_task_seconds` of the run whose `watchet_metrics_task_started_ms` falls in the window, with `watchet_metrics_task_result` `ok` | ≤ 30 s | ≤ 60 s |
  | false incidents: any incident opened in the phase except `server_offline` of the agent disconnected at that time | 0 | 0 |

  Allowed failures: samples taken from the SIGTERM to 60 s after the restarted hub answers `/api/watchet/health`
  are left out of the writer, latency and drift gates (and of no other gate); the restart grace of `S3-ST-3`
  covers the false-incident gate.

## Evidence file

`docs/evidence/stage-3.md`, created in WP-01 with the Stage 2 template (Pi measurements, manual checks, questions
and deviations).

- **S3-REL-1** Release acceptance: `make acceptance-stage3` (the L3 scenarios `S3-A1` and `S3-WIRE-1` against
  the arm64 builds) passes on the reference Pi 5; command, commit, duration and result in the
  evidence file `[pi]`. CI runs the same tests in `itest` on amd64 for every change.
- **S3-MAN-1** On the reference Pi, the upgraded agent (install command rerun with `--docker`, `docker_enabled` on
  through route 81): route 110 lists the same file systems as `df -x tmpfs -x devtmpfs -x overlay` minus
  `/boot/firmware`, the running containers of `docker ps`, and CPU, memory and load within 5 % of `top` taken at
  the same time; `make test-hostproc` passes on the Pi `[manual]`.
- **S3-MAN-2** With a real Telegram group: stop one running container with `docker stop` → one
  `container_down` message after about 2 minutes; start it → one `resolved` message; `docker compose down` of
  another project → no message `[manual]`.

## Reviewer checklist

Stage 0's checklist items 1, 2, 4, 5, 6, 7, 11 apply as written. In addition:

1. Migration 0008 is byte-for-byte the DDL in 02-database.md (whitespace aside) and the golden schema matches.
2. No network I/O inside a write transaction; engine calls happen only in the ingest write function, the offline
   checker's transaction and the token hook (`S3-ST-4`, in the rotation transaction); the minute job, the
   maintenance task and the purge hooks make none (read the code paths).
3. Every row of the table above maps to a named test.
4. The agent's `fs.FS` reads name only `proc/…` and `sys/…` paths, `statfs` is called only on mount points from
   `mountinfo`, and the Docker socket is dialled only when the config enables Docker.
5. Replayed samples reach no code path that changes the latest live cache, status, streaks or containers
   (read `S3-ING-5`'s live-only branch); the latest cache and streaks change only in the live batch's `tx.AfterCommit` (`S3-ING-6`).
6. Fixture captures in `testdata/` hold no host name, user name or address beyond loopback.
7. The earlier-stage additions (`S3-GW-*`, `S3-SRV-*`, `S3-AMD-*`, `S3-ENG-1`) change no existing behaviour: the
   Stage 1 tests pass unchanged.
8. The matrix test table equals the matrix in 03-api.md.
9. [docs/servers.md](../../../servers.md) matches the built behavior, and the Block A / Block B specs carry this stage's
   additions.

## Definition of Done

1. Every work package is committed with its report; nothing "partial" without an owner decision in the evidence
   file.
2. `make verify` is green with trace enforcing every untagged `S3-` ID (`S3-` joins `VERIFY_REQUIRED`), and
   `make test-hostproc` is part of CI.
3. Hand-over by the implementer: every `[pi]` and `[manual]` ID (`S3-1`, `S3-2`, `S3-4`, `S3-7`, `S3-8`,
   `S3-MNT-6`, `S3-REL-1`, `S3-MAN-1`, `S3-MAN-2`) is evidenced or listed as a pending owner run in the final
   report. Release acceptance needs all of them evidenced (`make verify RELEASE=1`).
4. The reviewer checklist is "yes" or each "no" has an owner decision.
5. `docs/servers.md` describes the agent's metrics and Docker module (what it reads, the `--docker` warning,
   `WATCHET_AGENT_BUFFER`), the config fields, status and offline rules, thresholds and their defaults, container
   rules and `docker_alert_removed`, tiers and retention; `docs/agent.md` links it; README links
   it; `CHANGELOG.md` has an Unreleased entry; the trace link check passes.
