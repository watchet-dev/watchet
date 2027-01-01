# Stage 3 — Design

Package APIs, behaviour rules and wiring. Field names refer to the DDL in [02-database.md](02-database.md); route
contracts and server fields are in [03-api.md](03-api.md). The brief says what and why; this file says exactly how.

## Packages and wiring

| Package | Owns | May import |
|---|---|---|
| `internal/agent/metrics` | collectors, sampler, ring, live and replay sender, module `metrics`, persisted config | standard library, `internal/clock`, `internal/proto`, `internal/redact`, `internal/agent/module`, `internal/agent/docker` |
| `internal/agent/docker` | Docker socket client, cgroup v2 reader | standard library, `internal/clock` |
| `internal/hub/hostmetrics` | ingest, stores, minute job, rollups, latest cache, status machine, offline checker, threshold evaluator, container tracking, alert kinds, field set, config section, maintenance task, purge, dashboard key, health, self metrics | Stage 0 packages, `alerting`, `gateway`, `servers`, `maintenance`, `netcheck`, `dashboard`, `workspaces` |
| `internal/hub/hostmetrics/api` | routes 108–112 | Stage 0 packages, `hostmetrics` |

- **S3-WIRE-1** `app.App` gains `HostMetrics *hostmetrics.Service`, built after `Sites` and before the modules
  register. `app.Modules()` gains a `hostMetricsModule` after `sitesModule` whose `Register` calls
  `HostMetrics.Register` (kinds, field set, config section, message handler, token hook, purge hooks, maintenance
  task, workspace status hook, dashboard key, health component, metrics) and the routes, which use Block B's
  existing action `server.list` (no new action). `Start` runs the start-up step of `S3-ROL-3`, starts both
  batchers, the minute loop and the offline checker. Modules stop in reverse order, so this module stops before
  the gateway: it stops the checker and the minute loop, then stops both batchers with the remaining time; their
  flush commits and the acks go out through sessions that are still open. A `metrics` message arriving after the
  batchers stopped gets `internal` (the agent resends it). An ack of the final flush can be lost when the gateway
  closes right after; the agent then resends and the hub drops the duplicates (`S3-ING-7`). Test: SIGTERM with one
  live item queued → its samples are committed.
- **S3-WIRE-2** Dependency direction is enforced by an architecture test: the agent packages import only what the
  table allows (nothing under `internal/hub/`, `S0-ARCH-10`); `hostmetrics` does not import `hostmetrics/api` or
  `sites`; nothing outside `hostmetrics` writes its tables (`S3-DB-4`).
- **S3-ARCH-1** In non-test files of `internal/agent/metrics` and `internal/agent/docker`, files are read only
  through an `fs.FS` given at construction (production: `os.DirFS("/")`); `os.Open`, `os.ReadFile`, `os.ReadDir`,
  `os.Stat` and `exec.Command` do not appear (source scan). The only other system access is `statfs` through an
  interface (`S3-COL-8`) and the Docker socket dial (`S3-DOC-1`). This is how `S3-6` is proven.

## Additions to earlier stages

### Gateway (`internal/hub/gateway`)

```go
type Session interface {
    Peer() Peer
    Write(ctx context.Context, fn func(tx *db.Tx) error) error
    // Verify runs the S1-GW-8 identity check (token generation, workspace status) inside the caller's transaction.
    Verify(ctx context.Context, tx *db.Tx) error
}

func (g *Gateway) OnMessageAsync(msgType string,
    h func(ctx context.Context, s Session, m proto.Envelope, done func(error)) error) error
```

- **S3-GW-1** `OnMessageAsync` registers a feature message type like `OnMessage` (same name rules, before freeze,
  one registration per type across both calls). The read loop calls `h` inline; `h` must not write to the DB or
  block. `h` returning an error → an `error{re}` answer (`bad_message` for errors wrapping
  `gateway.ErrBadMessage`, the existing unexported `errBadMessage` now exported, else `internal`) and `done` is never called. `h` returning nil → exactly one later
  `done(err)`: nil → `ack{re}`; an error wrapping `db.ErrBusy` or `db.ErrDiskLow` → `error{code:"busy", re}`; `ErrRevoked` → nothing is
  sent; any other → `error{code:"internal", re}` and a warn log. `done` may run on any goroutine, before or after
  `h` returns; only its first call counts (an atomic flag), and a call after the session closed only releases the
  outstanding slot.
- **S3-GW-2** At most 8 async messages per session are outstanding (`h` returned nil, `done` not yet called); a
  ninth gets `error{code:"busy", re}` without calling `h`. `done` sends its answer from its own goroutine through
  the session's existing send (its 5 s write timeout and close rule apply), so a completion never blocks the
  batcher and never runs on the read loop. Test: an async handler that completes after 8 s while pings continue
  (the session stays up); nine other agents' items in the same batch get their acks.
- **S3-GW-3** `Session.Verify(ctx, tx)` is the existing identity check of `S1-GW-8` (`servers.token_gen` and the
  workspace status, read in `tx`), exported. A missing row → close `4005`; a `token_gen` other than the peer's or
  a workspace not `active` → close `4003`; each returns `ErrRevoked`, writes nothing, and registers the close
  through `tx.AfterCommit`. A rolled-back transaction closes nothing; the batcher's retry repeats the check. Items
  of a replaced or closed session of the same server and token are real data and are written. Tests: an item
  queued before a rotation and one queued before a suspend, both flushed after → neither writes anything.

### Servers (`internal/hub/servers`)

- **S3-SRV-1** `RegisterTokenHook(func(ctx context.Context, tx *db.Tx, serverID string) error)` before freeze; the
  rotate route (`S1-SRV-4`) calls every hook in its transaction after the token columns change; a hook error rolls
  the rotation back (500).
- **S3-SRV-2** A `FieldSet.Validate` error of the `httpx` validation type (field details) reaches the PATCH
  response unchanged, merged with the other fields' errors; any other error keeps today's generic `badFields()`
  answer. Test with the Block B test field set and a PATCH with two invalid fields.
- **S3-SRV-3** `FieldSet.Derived func(row map[string]any) map[string]any`, optional, is applied after the columns
  are read into every `Server` response (`S3-CFG-3`).

### Agent modules (`internal/agent/module`, `internal/agent/conn`)

```go
type Sender interface {
    Live(typ string, data any) error
    Durable(typ string, data any) error
    Request(ctx context.Context, typ string, data any) error
    WaitOnline(ctx context.Context) (seq uint64, err error)
}
type HubError struct{ Code string } // error answer of the hub to a Request
var ErrOffline = errors.New("hub link offline")
```

- **S3-AMD-1** `Request` sends one envelope with a new id on the current ready session (after `welcome` and after
  the spool was sent, `S1-AGT-7`); none ready → `ErrOffline` at once and nothing is sent. Then it waits: `ack{re}` → nil; `error{re}` → `*HubError` with its code; the link drops
  or is replaced before an answer → `ErrOffline`; the context ends → its error. An envelope over `MaxMessage` → `proto.ErrTooLarge` and nothing is sent. Several requests may be in flight.
- **S3-AMD-2** `WaitOnline` returns when a session is ready, with that session's sequence number (1 for the first
  session of the process, +1 per `welcome`); it returns at once when one is ready.

### Alerting (`internal/hub/alerting`)

```go
type RuleView struct {
    ID        string  // "" when no row exists yet (seeding race)
    Threshold float64
    DurationS int
    Enabled   bool
    Override  bool    // the per-target row, not the global one
}
func (e *Engine) EffectiveRules(ctx context.Context, q db.Querier, workspaceID, sourceType, sourceID string,
    kinds []string) (map[string]RuleView, error)
```

- **S3-ENG-1** For each kind: the rule `(workspace, kind, target_type = sourceType, target_id = sourceID)` when it
  exists (enabled or not), else the workspace's global rule, else the kind's spec values with `Enabled` =
  `DefaultOn` and `ID` "". A kind that is not registered for `sourceType` → error. One indexed query for all kinds.
  It reads through `q` (the caller's transaction or the read pool) and writes nothing.
  `alerting.OpenDetails(ctx, q, workspaceID, sourceType, sourceID)` returns the open incidents of one source as
  (kind, detail ID) pairs over the existing indexed incident query, read-only, for the state rebuild of
  `S3-ING-6` and `S3-THR-3`; `hostmetrics` never reads `incidents` directly.

## Protocol: message `metrics`

```json
{"v":1,"type":"metrics","id":"…","data":{"replay":false,"samples":[{
 "ts":1763884800,"cpu":12.4,"load":[0.21,0.30,0.25],
 "mem":{"used":812000000,"total":4000000000,"cached":900000000},
 "swap":{"used":0,"total":1000000000},"net":{"rx":1200.5,"tx":800},
 "diskio":{"read":0,"write":40960},"uptime_s":360000,
 "disks":[{"mount":"/","used":12000000000,"total":30000000000,"avail":16400000000,"inodes_pct":8.1}],
 "disks_partial":false,
 "docker":{"state":"ok","error":"","truncated":false},
 "containers":[{"name":"web","image":"nginx:1.27","state":"running","cpu":2.1,
   "mem_used":120000000,"mem_limit":512000000}]}]}}
```

- **S3-MSG-1** Type `metrics`, agent → hub, registered with `OnMessageAsync`. `replay` is required. `samples` holds
  1–100 samples with strictly increasing `ts`; the encoded envelope is at most 256 KiB (the agent keeps to it,
  `S3-AGM-7`). Two limits on purpose: the agent keeps the whole envelope at 256 KiB, the hub refuses a raw
  `data` member above 256 KiB (`S3-ING-1`; the handler sees only `data`), and the gateway's 512 KiB frame cap
  bounds the rest. `data` is part of the envelope, so a message within the agent's limit always passes.
- **S3-MSG-2** A sample has `ts` (an integer, Unix seconds, agent clock) and the groups `cpu`, `load`, `mem`,
  `swap`, `net`, `diskio`, `uptime_s`; a group whose collector failed is `null` or absent. Units: percent of all
  host CPU 0–100, bytes, bytes per second (net, disk I/O), seconds. Byte counts (`mem.*`, `swap.*`, disk
  `used`/`avail`/`total`, container memory) and `uptime_s` are JSON integers; rates, `cpu`, `load` and
  `inodes_pct` may be fractional.
- **S3-MSG-3** `disks` and `disks_partial` are present only on samples taken at a disk tick (`S3-AGM-2`);
  `disks_partial` is true when a mount was left out because its `statfs` failed or timed out or the 64-mount cap
  was reached. `docker` and `containers` are present only on the newest sample of a live message, and only when
  the config enables Docker; `containers` only when `docker.state` is `ok`. Replayed samples carry neither.
- **S3-MSG-5** `temps` lists the temperature sensors of a sample: `[{"name":"CPU","kind":"cpu","c":56.75}]` with
  `kind` `cpu`, `disk` or `other` and `c` in °C, `null` when the sensor is there but gave no usable reading. It is on
  every sample of an agent that can list the sensors, `[]` on a server without any. Sensors of kind `disk` are listed
  only at a disk tick (`S3-AGM-2`). An older agent sends no `temps`, and an older hub ignores it.
- **S3-MSG-4** Answers: `ack` after the commit; `busy` → the agent retries later; `bad_message` → the agent drops
  those samples (`S3-AGM-5`, `S3-AGM-6`); `internal` → the agent retries.

## Agent collectors (`internal/agent/metrics`)

All readers take the `fs.FS` of `S3-ARCH-1`; tests run them on fixture trees captured from a Raspberry Pi 5
(arm64) and an amd64 Debian host, committed under `testdata/`.

- **S3-COL-1** CPU from the aggregate `cpu` line of `/proc/stat`: `total` = user + nice + system + idle + iowait +
  irq + softirq + steal; `busy` = total − idle − iowait; `cpu` = 100 × Δbusy ÷ Δtotal between two readings,
  clamped to 0–100; Δtotal 0 or a counter that went backwards → `null`.
- **S3-COL-2** `load` = the first three fields of `/proc/loadavg`.
- **S3-COL-3** Memory from `/proc/meminfo` (kB × 1024): `total` = MemTotal; `used` = MemTotal − MemAvailable
  (without MemAvailable: MemTotal − MemFree − Buffers − Cached); `cached` = Buffers + Cached; swap `total` =
  SwapTotal, `used` = SwapTotal − SwapFree.
- **S3-COL-4** Network from `/proc/net/dev`: per interface not matching `nic_exclude` (`path.Match` on the name),
  received and sent bytes; `rx`/`tx` = Σ Δbytes ÷ Δt over interfaces present in both readings, with Δt from the
  monotonic clock. Of these only network cards count, the names with `/sys/class/net/<name>/device`: the bytes of a bond,
  VLAN, bridge or tunnel pass a card as well (owner, 2026-12-31). Without any such name (containers, some virtual
  servers) all count. An interface whose counter went backwards contributes 0 for that interval.
- **S3-COL-5** Disk I/O from `/proc/diskstats`: sectors read (field 6) and written (field 10) × 512, summed over
  whole disks: names present in `/sys/block`, not `loop*`, `ram*`, `zram*` or `zd*` (ZFS volumes), whose `/sys/block/<name>/slaves` is
  missing or empty (so `dm-*` and `md*` built on other disks are not counted twice). Rates as in `S3-COL-4`.
- **S3-COL-6** `uptime_s` = the first field of `/proc/uptime`, rounded down.
- **S3-COL-7** Mounts from `/proc/self/mountinfo` (octal escapes decoded): skip the file system types `proc`,
  `sysfs`, `tmpfs`, `devtmpfs`, `devpts`, `overlay`, `squashfs`, `cgroup`, `cgroup2`, `autofs`, `mqueue`,
  `debugfs`, `tracefs`, `securityfs`, `pstore`, `bpf`, `configfs`, `fusectl`, `hugetlbfs`, `binfmt_misc`, `nsfs`,
  `ramfs`, `rpc_pipefs`, `efivarfs`, `fuse.lxcfs`, `fuse.snapfuse`, `nfsd`, `selinuxfs`, `devfs`, and the read-only
  images `iso9660`, `udf` and `erofs`, which are always full; skip mount
  points over 128 bytes and those matching `mounts_exclude`: a pattern matches when `path.Match(pattern,
  mountpoint)` is true, or the pattern ends in `/*` and the mount point starts with the pattern minus its `*`.
  Then keep one mount per device (`major:minor`): the one with the shortest mount point, ties by the first line.
  Sorted by mount point, the file systems `fuse` and `fuse.*` after all others (a user mounts them without any rights),
  at most 64; more → the first 64, `disks_partial` true, a warn log once per hour. A line that cannot be read is left out
  with the same flag and log; an empty mount source is not such a line.
- **S3-COL-8** Per kept mount, `statfs` through an interface: `total` = blocks × fragment size; `used` = (blocks −
  free) × fragment size; `avail` = available blocks, at most the free ones, × fragment size; `inodes_pct` = 100 ×
  (files − free files) ÷ files, `null` when files is 0 or below the free ones (CephFS answers −1 free files). A run of
  bytes outside UTF-8 in a mount point is sent as `?`, and of mounts with one name then only the first is sent. A tick
  runs at most 4 calls at a time and waits at most 3 s for them. A mount
  whose call fails or is still running at the end of the tick is left out of that sample (`disks_partial` true).
  A mount without any blocks is left out without `disks_partial`: the kernel answers so for a FUSE mount of another user.
  So is one the agent has no permission for, such as a mount in a folder of another user, which is logged at warn.
  A mount whose `total` is above 2^50 bytes, the most the hub stores (`S3-ING-1`), is left out too, without
  `disks_partial`, and logged at warn once until it is unmounted.
  A mount with a call still in flight gets no new call until that call returns, so a hung network share holds at
  most one blocked goroutine and never blocks sampling. Calls left over from earlier ticks do not count against the 4.
  Tests: 10 hung mounts across three disk ticks → at most 10 blocked calls in total, the other groups sampled on time; 4
  hung mounts beside `/` and `/var` → both are in every sample from the second tick on.
- **S3-COL-9** A collector that fails yields `null` for its group and logs at warn at most once per hour per
  collector; the sample is still taken. A test against the real host (`hostproc` build tag, `make
  test-hostproc`, run in CI on amd64 Linux) checks sane values: cpu 0–100 after two readings, memory total > 0,
  at least one mount, uptime > 0.

- **S3-COL-10** Temperatures from `/sys/class/hwmon/hwmon*` (owner, 2026-12-23: one line per device, no GPU; the fans are S25-FAN-1):
  a chip with at least one `temp*_input` file gives a reading in thousandths of a degree. By the chip's `name`:
  - `coretemp`, `k10temp`, `k8temp`, `zenpower`, `via_cputemp`, `soc_thermal` and names starting with `cpu`,
    `bigcore` or `littlecore` are kind `cpu`, all together the one sensor `CPU` with the hottest reading. On a chip
    with a `Tdie` label the `Tctl` reading is skipped: it carries a fixed offset on some Ryzen models.
  - `nvme` and `drivetemp` are kind `disk`, one sensor per disk with the reading of `temp1_input`, named after the
    NVMe controller (`nvme0`) or the block device (`sda`), taken from the chip's link and its `device/` directory,
    never from `hwmonN`, whose number changes between boots.
  - `amdgpu`, `radeon`, `nouveau`, `i915`, `xe` and names starting with `gpu` are skipped.
  - every other chip is kind `other`, named after the chip; chips of one name are one sensor with the hottest reading.

  A reading outside −40 to 125 °C is an unconnected input and not used. A sensor none of whose readings can be used is
  listed with `c` `null`. Characters that do not print are dropped from a name, a name is cut to 64 bytes on a UTF-8
  boundary, and a chip left without one is skipped. Sorted by kind (`cpu`, `disk`, `other`), then name, at most 64; a
  name is listed once, for the first kind that has it. No `/sys/class/hwmon` → an empty list; a directory that cannot
  be listed → no `temps`.
- **S3-COL-11** Each chip is read on its own goroutine, started before the disks of `S3-COL-8`; a sample waits for the
  chips at most 2 s from its start. A chip that has not answered by then is `null` in that sample and gets no new read
  until the running one returns, so a failing disk never blocks sampling. Test: a hung chip across three ticks → one
  blocked read, the other sensors and groups on time.

## Docker (`internal/agent/docker`)

- **S3-DOC-1** Client: HTTP over the unix socket `/var/run/docker.sock` (the path is a constructor argument for
  tests), `GET /containers/json?all=1` without an API version prefix, `Host: docker`, 4 s timeout, response read
  through a 4 MiB limit. (Owner, 2026-12-16: 2 s timed out on a busy server; 4 s stays under the 5 s minimum sample
  interval, so a hung Docker delays no sample.) From each entry: `Id`, `Names[0]` without its leading `/`, `Image`,
  `State`.
- **S3-DOC-2** Failures set `docker.state` `unavailable` with a fixed `error`: missing socket → `docker: socket not
  found`; permission denied → `docker: permission denied`; timeout → `docker: timeout`; non-200, oversized or
  invalid JSON → `docker: bad response`. Raw error text never leaves the agent.
- **S3-DOC-3** Per running container, cgroup v2 files under `/sys/fs/cgroup/system.slice/docker-<id>.scope/`, else
  `/sys/fs/cgroup/docker/<id>/`: `cpu` = 100 × Δ`usage_usec` (from `cpu.stat`) ÷ (Δt in µs × online cores), clamped
  0–100, `null` on the first reading; `mem_used` = `memory.current` − `inactive_file` (from `memory.stat`, floor 0);
  `mem_limit` = `memory.max`, 0 for `max`. Neither directory → `cpu`, `mem_used`, `mem_limit` are `null`.
- **S3-DOC-4** At most 50 containers per sample: first the ones that stopped or started since the agent began to watch,
  at most the 10 newest changes, for as long as they exist; then the running ones, then the rest, each group by name; more →
  `truncated` true. So a container that stops on a server with more than 50 is still listed. Test: 52 running, one stops
  → it is in every later sample with its new state. A stopped container that was not in the last list counts as a change,
  also at the start of the agent: one that did not come back up after an update or a reboot. With a cut list `docker.gone`
  names the containers removed last, at most 50 and until the name exists again; an older hub ignores it. `ran` is true
  on a container the agent saw running, so that one the hub hears of only when it stops counts as `seen_running`.
  Names are cut to 128 bytes and images to 256 bytes on a UTF-8 boundary. States other than `created`, `running`,
  `paused`, `restarting`, `removing`, `exited`, `dead` are left out with a debug log.
- **S3-DOC-5** Tested against a fake unix-socket server (scripted responses, delays, wrong status, 5 MiB body,
  socket mode 0600 for the permission case) and a fixture cgroup tree.

## Agent `metrics` module (`internal/agent/metrics`)

- **S3-AGM-1** Module `metrics` is registered in the release agent; its config section is `metrics` (03-api.md
  `S3-CFG-2`). `ApplyConfig` validates the ranges of `S3-CFG-1`; an invalid section → error, the previous config
  stays (`S1-AGT-7`). The applied config is written to `<data>/metrics.json` (temp + fsync + rename); at start the
  module uses that file, else the defaults, so sampling starts before the first `welcome`. A `send_interval_s`
  below `sample_interval_s`, or a `disk_interval_s` below it, is used as `sample_interval_s`.
- **S3-AGM-2** Sampler: one priming reading at start, the first sample 1 s later, then one at each wall-clock
  second divisible by `sample_interval_s`; `ts` is that second. A tick more than one interval late (suspend, a
  wall-clock step forward) is skipped, never caught up. When the wall clock steps back so that the next sample
  or send tick is more than one interval ahead, both restart from the new clock: queued samples stamped at or
  after the next tick are dropped (a message must stay in ascending `ts`), disks are collected again at that
  tick, and one warning is logged. Disks are collected on the first sample and then on the first tick at or after each
  multiple of `disk_interval_s`; Docker on every tick when enabled, and its result is kept only with the newest
  sample (one observation in memory). A config change takes effect at the next tick.
- **S3-AGM-3** Ring: every sample not yet acked, without `docker` and `containers`. Capacity = ⌈buffer ÷
  `sample_interval_s`⌉ samples, at most 4320; buffer = `WATCHET_AGENT_BUFFER` (a Go duration 10m–6h, default 1h;
  invalid → config error, exit 2, `S1-AGT-1`). Full → the oldest sample is dropped, counted, and logged at warn at
  most once per hour. A capacity change keeps the newest samples.
- **S3-AGM-4** Live and backlog: each sample is tagged with the session number current when it was taken (0
  while offline). When `WaitOnline` returns a new number, every unacked sample with an older tag becomes backlog,
  including those of a live message still in flight. The first live message of the session goes out right after
  the session's first sample tick, with that sample and the newest Docker observation; then `S3-AGM-5` applies.
- **S3-AGM-5** Live: at each wall-clock second divisible by `send_interval_s`, when no live message is in flight,
  one `Request` with `replay:false` and the session's samples not yet acked (oldest first, at most 100; older
  ones over the limit become backlog), the newest carrying the newest Docker observation. The encoded payload of a
  live message is kept unchanged until it is answered, so a retry resends exactly the same samples and Docker
  data. Answers: ack → removed from the ring; `busy` → the same payload again after 5 s; `internal` or no answer
  within 30 s → the same payload again at the next send tick (new samples wait for the following message);
  `bad_message` → dropped, warn log; `ErrOffline` → the samples become backlog and the payload is discarded. The
  first ack of each session is logged at info level as `first metrics ack` with the session number.
- **S3-AGM-6** Replay: after the session's first live ack, the backlog is sent oldest first in chunks with
  `replay:true`, one chunk in flight at a time, alongside live messages. Ack → removed; `busy`, `internal` or no
  answer within 30 s → the same chunk again after 10 s; `bad_message` → dropped, warn log; `ErrOffline` → replay
  stops until the next session.
- **S3-AGM-7** Chunks hold at most 100 samples and at most 256 KiB encoded; a single sample that alone exceeds
  256 KiB is dropped with a warn log.
- **S3-AGM-8** On SIGTERM sampling stops and the ring is not persisted (an on-disk spool is out of scope). Sample values
  are logged at debug level only.

## Hub ingest (`hostmetrics`)

- **S3-ING-1** Validation in the async handler, before anything is queued. `bad_message` for the whole message, with
  nothing queued, only when its samples cannot be told apart: `data` over 256 KiB or not JSON; `replay` missing or not a
  boolean; 0 or more than 100 samples, or one that is not an object; `ts` missing, not an integer, not positive, or not
  above the previous sample's `ts`. Anything else that the hub cannot read costs only itself (owner, 2026-12-31, replacing
  the refusal of the whole message: agents and hub are updated independently, and one unknown word of a newer agent
  made its server look offline):
  - a group (`cpu`, `load`, `mem`, `swap`, `net`, `diskio`, `uptime_s`) of the wrong JSON type, with a number that is not
    finite, negative or above 2^53, a byte count or `uptime_s` that is not an integer (`S3-MSG-2`), `cpu` above 100,
    `used` above `total`, or a `load` of other than three numbers → `null`;
  - a disk that cannot be decoded, whose mount is empty, over 128 bytes, not starting with `/` or repeated, or with `used`
    + `avail` above `total` × 1.01, and disks past the first 64 → left out, and the sample counts as partial
    (`S3-MSG-3`); `inodes_pct` outside 0–100 → `null`; `disks_partial` without `disks` or not a boolean → ignored;
  - `docker` with a `state` other than `ok` or `unavailable` → ignored; an `error` that is not one of the four texts of
    `S3-DOC-2` → `docker: bad response`; `docker` or `containers` on a replayed sample or on any but the newest one, and
    `containers` without `docker.state` `ok` → ignored;
  - a container that cannot be decoded, whose name is empty, over 128 bytes or repeated, or with a state outside the seven of
    `S3-DOC-4`, and containers past the first 50 → left out, and no stored container counts as removed by this
    list (`S3-CTR-2`), nor by an `ok` answer without a readable list; an image over 256 bytes → empty; container values out
    of range → `null`.

  Unknown fields are
  ignored. A disk with `used`, `avail` or `total` above 2^50 (1 PiB; keeps the hourly disk sums of `S3-ROL-4`
  within SQLite's 64-bit integers at one sample per second), up to the 64 bits an agent can send, is left out of
  its sample and the rest of the message is accepted: network and FUSE mounts report such sizes. It does not count
  as a partial sample. A refused message, and each part left out, is logged at warn once per hour per server.
- **S3-ING-2** Admission window: a sample is skipped (counted as `skipped`) when its `ts` is after hub now + 5 min
  or before the floor F = max(m(now − min(24 h, `retention_raw_h`)) + 60 s, `metrics_state.raw_pruned_before`),
  where m(x) = x − (x mod 60) is the minute start at or before x and now is `tx.Now()` in Unix seconds, computed
  inside the write transaction. Prune deletes raw rows only before m(now − `retention_raw_h`) and first records
  that cutoff in `raw_pruned_before` (`S3-MNT-2`), which never decreases. A stored cutoff later than now, from a clock that
  ran ahead, does not count. So every admitted sample's dedupe key
  and its minute's other raw rows are still stored, also after `retention_raw_h` was raised. The rest of the
  message is ingested and acked.
- **S3-ING-3** Batchers (Stage 0 `db.Batcher`, items = messages): `metrics_live` (normal priority, `FlushEvery`
  5 s, `MaxRows` 20, `QueueCap` 100) and `metrics_replay` (`Growth`, `FlushEvery` 5 s, `MaxRows` 5, `QueueCap` 20).
  The item holds the session, the peer, the samples, the replay flag and `received_ms` (hub clock in the handler).
  A batch writes at most about 5000 rows (per sample one, plus its disks and sensors) unless a single message has more,
  so one server cannot hold the writer from everyone else.
  `Add` → `ErrBusy` → `done(ErrBusy)` (`busy`); `ErrClosed` → `done` with an internal error. While the Stage 0
  disk guard reports low space (`S0-DB-18`), replayed items fail with `ErrDiskLow` → `busy`, and live items store
  no sample (counted as `skipped`) but still run `S3-ST-2`, the live values, thresholds and containers with the
  admitted samples newer than the last evaluated one, so status and alerts stay correct while the hub protects its
  disk (owner, 2026-12-31).
- **S3-ING-4** Per-server limits on top of the per-message limits of `S3-ING-1`: sample spacing (`S3-ING-8`),
  the hub's own mount filter (`S3-ING-9`) and the mount cap (`S3-ING-10`) (owner, 2026-12-16, replacing the
  2026-12-05 decision of no per-server caps: one compromised server could backfill 24 h at one sample per second
  with 64 new mounts each and grow the disk tables without bound).
- **S3-ING-5** The write function applies items in queue order, each with an outcome slot: (1) `Verify`
  (`S3-GW-3`); a revoked item writes nothing and its outcome is `revoked`; (2) read the server row and
  `metrics_state` (`minute_done`, `raw_pruned_before`); (3) insert every admitted sample into `metrics_raw` with `ON CONFLICT DO NOTHING`,
  noting which were inserted; (4) for inserted samples, the disk 1-minute merge (`S3-ROL-4`) and
  dirty minutes (`S3-ROL-3`); (5) live items only: `S3-ST-2`, then `S3-THR-*` over the inserted samples and
  `S3-CTR-*` once for the message's Docker observation when its newest sample was inserted (with a low disk: evaluated
  for the first time, `S3-ING-3`). The batcher's
  `done(err)` maps to the gateway `done`: an error → that error; outcome `revoked` → `ErrRevoked`; else nil (ack).
- **S3-ING-6** In-memory state (latest cache, threshold and container streaks) is owned by the service and
  changed only by the `metrics_live` batcher. Inside a transaction, all items of one server share one working copy,
  taken from the state at the server's first item. The batch transaction installs its working copies in a
  `tx.AfterCommit` callback, which runs on the batcher's worker goroutine before its next flush; a rolled-back
  transaction installs nothing (an `Open` that was rolled back never leaves `open` set). The server delete purge
  hook (`S3-MNT-3`) and the token hook (`S3-ST-4`) remove the server's entry through `tx.AfterCommit`; a server
  without an entry is rebuilt from its open incidents at its next evaluation (`S3-THR-3`, `S3-CTR-5`), so for a
  moment after a rotation the old live values may still show. Read routes read the state under a read lock.
  Tests: two items of one server in one batch; a rolled-back batch retried row by row installs only the committed
  rows' state; a rotation followed by an ingest of the re-enrolled server.
- **S3-ING-7** Idempotency: a sample whose `(server_id, ts)` exists is a duplicate (the first stored values win)
  and changes nothing but the counters. Cache, streaks and containers change only through newly inserted live
  samples (with a low disk, `S3-ING-3`, through live samples newer than the last evaluated one); liveness follows `S3-ST-2` (a resent live message proves the agent is connected, so it counts). Test:
  the same live message three times, the third after the server went offline in between → rows, `metrics_1m`,
  disk rows, threshold and container incidents unchanged after the first, and the server is `online` again; the
  same with the disk guard low; a message whose samples are all outside the window stores nothing.
- **S3-ING-8** Sample spacing: an admitted sample is skipped (counted as `skipped`) when another stored sample of
  the server has a different `ts` less than `sample_interval_s` − 1 s away, before or after it. A sample on the
  interval grid (`ts` a multiple of `sample_interval_s`) is never skipped this way: the agent samples on the grid,
  and only its first sample after a start is off it (`S3-AGM-2`), so at most two samples land in one interval. The current
  `sample_interval_s` applies, so after it is raised, samples the agent took at the old interval are thinned. A
  sample with the same `ts` stays a duplicate (`S3-ING-7`). Test: a live message at one sample per second, its
  resend, and replayed samples between and after the stored ones.
- **S3-ING-9** The hub applies `mounts_exclude` with the agent's matching (`S3-COL-7`) to every inserted sample:
  an excluded mount is not merged into `disk_metrics_1m`, not evaluated (`S3-THR-*`) and not in the latest cache.
  Test: exact and `/*` patterns.
- **S3-ING-10** Mount cap: a server has at most 64 tracked mounts, the distinct mounts of its `disk_metrics_1m`
  rows. A mount of an inserted sample that is not tracked while 64 are is skipped like an excluded one, and a
  `warn` log names the server at most once per hour. Tracked mounts are cached in memory per server and re-read
  from the database when the cache is full and was last read at least 1 h ago, so a mount gone for longer than
  `retention_1m_d` frees its place once prune removes its last minute row. Test: 64 mounts, a 65th skipped, then
  accepted after one mount's minute rows are gone and an hour has passed.
- **S3-ING-11** Wrong clock: when every sample of a live message is outside the admission window (`S3-ING-2`), the
  latest cache keeps the difference between the newest `ts` and the receipt time in seconds as `clock_skew_s`
  (positive: the server is ahead); the next live message with a sample inside the window clears it. While the server
  is `online`, routes 108 and 110 return it, and the server list and page name it. Test: ahead, behind, a replayed
  message that changes nothing, and a corrected clock.

- **S3-ING-12** `temps` (`S3-MSG-5`) is read like the groups of `S3-ING-1`: one that is not an array is left out; so is a
  sensor whose name is empty, over 64 bytes, not printable or repeated, and every one past the first 64; a value outside
  −100 to 200 is `null`; a kind outside the three is `other`. A server has at most 64 tracked sensors, the distinct names of its `temp_metrics_1m` rows, with the
  cache, the warning and the reload of `S3-ING-10`.

## Tiers and rollups (`hostmetrics`)

Fields: `cpu`, `load1`, `load5`, `load15`, `mem_used`, `mem_total`, `mem_cached`, `swap_used`, `swap_total`,
`net_rx`, `net_tx`, `disk_read`, `disk_write`, `uptime_s`. Every rollup reads per server by primary-key range
(`server_id = ? AND ts >= ? AND ts < ?`; every table's key starts with `(server_id, ts)`); a test asserts that
`EXPLAIN QUERY PLAN` shows a `SEARCH` on the primary key with both `server_id=?` and a `ts` range for each rollup,
prune and read-route statement against a full-retention fixture.

- **S3-ROL-1** Minute row `(server, M)` from the raw rows with `ts` in [M, M + 60): each field the average of its
  non-null values (`null` when all are null), integer fields rounded; `cpu_max` = max `cpu`; `mem_used_max` = max
  `mem_used`; `mem_total`, `swap_total`, `uptime_s` = their max; `n` = the number of raw rows. Written with `INSERT
  OR REPLACE`; no raw rows → no row.
- **S3-ROL-2** Hour row `(server, H)` from the minute rows in [H, H + 3600): each field the `n`-weighted average
  over rows where it is not null; `cpu_max`, `mem_used_max` = max of the maxima; totals and `uptime_s` = max; `n` =
  Σ `n`. Disk hour rows from disk minute rows: `used_sum`, `avail_sum`, `n` summed, `total_max`, `pct_max`,
  `inodes_pct_max` = max.
- **S3-ROL-3** Minute job: `metrics_state.minute_done` is the start of the newest processed minute. A minute M is
  eligible when it ended at least 75 s ago (M + 135 s ≤ now; covers the default 30 s send interval plus a flush);
  E is the newest eligible minute. A loop every 15 s (module `Start`, fake clock in tests) works through ranges
  after `minute_done`, never past E, each in one `db.WriteLow` covering all servers: it writes `S3-ROL-1` for every
  server with raw rows in the range (by primary-key range per server) and sets `minute_done` to the range's last
  minute. A range is at most 60 minutes and is shortened to whole minutes so it reads at most 20 000 raw rows,
  but always holds at least one minute (a single minute over 20 000 rows is processed whole).
  When the next minutes hold no raw row of any server, the same transaction moves `minute_done` to the minute
  before the oldest raw minute after it, capped at E. Ingest marks a sample whose minute is at or before
  `minute_done` (read in the ingest transaction) with a `rollup_dirty` row; with the single writer, a sample is
  either committed before the range's transaction (and aggregated by it) or after it (and marked dirty).
  Dirty rows are drained in the same loop, up to 500 per transaction: recompute the minute; when its hour is at or
  before the `metrics` maintenance watermark, recompute that hour's metric and disk rows for the server; delete the
  dirty row. At start, `minute_done` 0 is set to min(the minute before the oldest raw minute, E), or E when there
  is no raw row (a future-dated raw row cannot push it past E); an old value is kept, so downtime longer than raw
  retention loses nothing still stored. Tests: an empty database and a future-dated oldest raw row at start; a
  late sample after its range committed is recomputed; an idle hour leaves `minute_done` at E, so `S3-ROL-5` at
  :05 and `S3-HLT-1` see no lag.
- **S3-ROL-4** Disk minute rows are merged at ingest for inserted samples with `INSERT … ON CONFLICT DO UPDATE`:
  `used_sum` + used, `avail_sum` + avail, `n` + 1, `total_max`, `pct_max`, `inodes_pct_max` = max (null-aware),
  where the sample's `pct` = 100 × used ÷ (used + avail), 0 when both are 0. Read values: `used` = `used_sum` ÷ `n`,
  `pct` = 100 × `used_sum` ÷ (`used_sum` + `avail_sum`). The merge is order-independent: a test applies the same
  samples in two orders and with a duplicate and compares rows.
- **S3-ROL-5** Maintenance task `metrics` (`S1-MNT-1`): `Rollup(ctx, tx, H)` writes the hour rows of every server
  (`S3-ROL-2`) with `INSERT OR REPLACE`. When `minute_done` < H + 3540 or a `rollup_dirty` row lies in [H, H +
  3600), it returns the error `minutes pending`, so the watermark stays and the hour is retried at the next run.
- **S3-ROL-6** Every rollup is idempotent: running it again on the same input gives identical rows. Fixture tests
  cover avg/max/`n`, null fields, a late sample for a rolled minute and for a rolled hour, a replayed hour, both
  orderings of `retention_raw_h` and `retention_1m_d`, downtime longer than raw retention, and a crash after a raw
  commit and before the minute job (the restarted loop writes the minute).

- **S3-ROL-7** Temperature minute rows are merged at ingest like `S3-ROL-4` for each sensor with a value: `temp_sum` +
  the value in thousandths of a degree, `temp_max` = max, `n` + 1, so the merge is exact and order-independent. The hour
  rows sum and take the max of the minute rows and are written, recomputed for dirty minutes, pruned and purged with
  the disk rows (`S3-ROL-3`, `S3-ROL-5`, `S3-MNT-2`, `S3-MNT-3`). There is no raw tier.

## Latest cache (`hostmetrics`)

- **S3-LAT-1** Per server, in memory: the newest inserted (with a low disk: evaluated) live sample, the disks of the
  newest live sample that had them and whether that list was partial, the newest Docker observation with container
  values, and `received_ms`. Published by `S3-ING-6`;
  removed by a server delete or token rotation tombstone. Empty after a hub start until the next live message.
- **S3-LAT-2** Derived values: `mem_pct` = 100 × used ÷ total; `disk_max_pct` = the highest `pct` of the cached
  disks; each `null` when its input is missing.

- **S3-LAT-3** The newest `temps`: a live sample taken at a disk tick (it has `disks` or a disk sensor) replaces the
  whole list, any other one replaces the sensors of kinds `cpu` and `other` and keeps the disks. `cpu_temp` = the value
  of the `cpu` sensor; `disk_temp_max` = the highest value of the `disk` sensors; each `null` when there is none.

## Status (`hostmetrics`)

States `pending` (no live sample since enrollment or token rotation), `online`, `offline`. The deadline of a server
is `max(90 s, 3 × max(send_interval_s, sample_interval_s))`: the agent sends no more often than it samples.

- **S3-ST-1** `servers.status`, `status_since_ms`, `last_sample_ms` (hub receipt time of the newest verified live
  message) and `grace_until_ms` are written only by this package.
- **S3-ST-2** Liveness, in the ingest transaction of every verified live item, with or without an insert (the
  disk guard case of `S3-ING-3`): `last_sample_ms` = max(stored, `received_ms`), where a stored value later than now, from
  a clock that ran ahead, does not count; `pending` or `offline` →
  `online`, `status_since_ms` = now, and `Resolve(server_offline)` with reason `back online`. Freshness is the
  hub's receipt time, so the agent's clock plays no part. Replayed items never run this rule.
- **S3-ST-3** Offline checker, every 10 s: skipped during the first 90 s after the module started, and while
  `netcheck.Online()` is false or `OnlineFor()` < 2 min. Candidates (read pool): servers `online` in an `active`
  workspace, `last_sample_ms` older than now − deadline, and `grace_until_ms` NULL or past. One `db.Write` per tick
  re-reads each candidate and, when still stale and still `online`, sets `offline`, `status_since_ms` = now and
  calls `Open(server_offline, critical)` with reason `no data for <N> s` and value N. When more than 40 s of wall time
  passed since the last tick, or less than none, the hub stood still (a suspended host, a paused container) or its clock
  was set: the 90 s start again, and no server turns offline before its own deadline has passed since then. A
  `last_sample_ms` later than now, from before the clock was set back, becomes now. Test: a pause of 10 minutes and a step back of 10 minutes open nothing; a server silent
  after either turns offline at its normal deadline.
- **S3-ST-4** Token hook (`S3-SRV-1`), in the rotation transaction: `status` `pending`, `status_since_ms` = now,
  `last_sample_ms` NULL, `Resolve(server_offline)` with reason `token rotated`, and a `tx.AfterCommit` that
  removes the server's live state (`S3-ING-6`). Test: rotation followed by re-enrollment and a first live sample before any checker
  tick → `pending` then `online`, no stale cache values.
- **S3-ST-5** Workspace status hook: a change to `active` sets `grace_until_ms` = now + 11 min for every server of
  the workspace, in the hook's transaction.
- **S3-ST-6** Invariant after every transaction, while the workspace is `active`: `status` `offline` ⇔ an open
  `server_offline` incident for the server. A property test drives random sequences (live sample, duplicate,
  silence, hub restart, netcheck loss and return, rotation, suspend and resume, replayed sample) on the fake clock
  and checks it, and that a replayed sample never changes `status` or `last_sample_ms`.
- **S3-ST-7** A disabled `server_offline` rule changes no state transition: the engine records the incident and
  sends nothing (`S1-ENG-11`), as for `site_down`.

## Thresholds (`hostmetrics`)

Values per inserted live sample: `cpu`; `mem` = 100 × `mem.used` ÷ `mem.total`; `swap` = 100 × `swap.used` ÷
`swap.total` (not evaluated when the total is 0); `load` = `load1` compared with threshold × cores (`host_info.cores`,
1 when 0); `disk` = `pct` per mount on samples with disks. `%` kinds are `cpu`, `mem`, `swap`, `disk`.

- **S3-THR-1** Rules come from `EffectiveRules` (`S3-ENG-1`) in the ingest transaction for kinds `cpu`, `mem`,
  `swap`, `load`, `disk`. A rule whose threshold is outside (0, 100] for a `%` kind or not above 0 for `load` is
  not evaluated and logged at warn once per hour per rule.
- **S3-THR-2** Streak per (server, kind, detail): `since_ts`, `last_ts`, `below`, `open`, and the threshold and
  duration it was built with. The resolve level is max(0, threshold − 5) for `%` kinds and the threshold for
  `load`. A value above the threshold: when there is no run, or `ts − last_ts` exceeds twice the interval
  (`sample_interval_s`; for `disk` `disk_interval_s`), `since_ts` = `ts`; `last_ts` = `ts`; when not `open` and
  `ts − since_ts ≥ duration_s` → `Open(kind)` once, `open` = true. Any present value above the resolve level sets
  `below` = 0; a value not above the threshold ends the run; when `open` and the value is at or below the resolve
  level, `below + 1`, and at 2 → `Resolve(kind)` with reason `back to normal`, `open` = false, `below` = 0. A
  missing value changes nothing.
- **S3-THR-3** The first evaluation of a server that has no in-memory state (after a hub start, a token rotation or
  any other removal of its entry) reads its open incidents of these kinds once and sets `open` for them, so they can
  resolve. Test: rotation while a `cpu` incident is open, then normal values → the incident resolves.
- **S3-THR-4** A disabled rule: the kind is not evaluated, its open incidents for the server resolve with reason
  `rule disabled` at the next live sample, and its streaks are cleared. A changed threshold or duration resets the
  run and `below` of that kind's streaks (keeping `open`), so the new values apply from the next sample.
- **S3-THR-5** `disk` per mount (`DetailID` = mount, ≤ 128 bytes): a mount missing from a disk sample whose
  `disks_partial` is false → its open incident resolves with reason `mount gone` and its streak is dropped; on a
  partial sample a missing mount changes nothing. Test: a `statfs` timeout keeps the incident; a later complete
  sample without the mount resolves it.
- **S3-THR-6** Samples are evaluated in `ts` order; a sample whose `ts` is not after the server's last evaluated
  `ts` is not evaluated (agent clock stepped back). When that `ts` is past the admission window (`S3-ING-2`), the clocks of
  the hub and the agent ran ahead together and were set back: the state in memory starts anew, as after a restart.
- **S3-THR-7** Reasons (exact, numbers with one decimal, durations as `N min` or `N s` below a minute): `CPU 93.1%
  for 5 min (threshold 90%)`, `memory 91.0% for 5 min (threshold 90%)`, `swap 52.0% for 10 min (threshold 50%)`,
  `load 8.2 for 5 min (threshold 8.0 = 2.0 × 4 cores)`, `/ at 91.2% (threshold 90%)`; `Value` = the observed
  value.

- **S3-THR-8** Kind `cpu_temp` compares the `cpu` sensor and `disk_temp` each `disk` sensor (`DetailID` = the sensor
  name) with the rule's threshold in °C by the streaks of `S3-THR-2`, resolve level threshold − 5, interval
  `sample_interval_s` for `cpu_temp` and the disk interval for `disk_temp`. A threshold not above 0 is not evaluated
  (`S3-THR-1`). Sensors of kind `other` are never evaluated. A `null` value changes nothing. A sensor missing from
  `temps` (for a disk: from a sample that also has `disks`) → its open incident resolves with reason `sensor gone` and
  its streak is dropped. Reason: `CPU at 84.2 °C for 5 min (threshold 80 °C)`.
- **S3-THR-9** A group a server no longer sends (an agent rolled back to a version without temperatures, a mount list
  that always fails): once its samples have come without `disks` for more than max(10 min, 3 × the disk interval), the open
  `disk` incidents resolve with reason `disk data gone` and their streaks are dropped; the same for `cpu_temp` without
  `temps` and `disk_temp` without disk sensors, with reason `sensor gone`. The time is taken from the samples. It starts again
  at the first one without in-memory state, after a pause of more than max(90 s, 3 sample intervals) and after a change of the
  disk interval: that sample may lie between two disk ticks. The latest cache drops the disks and `temps` after the same time.

## Containers (`hostmetrics`)

Tracked in `server_containers`, once per live message whose newest sample was inserted, or evaluated with a low disk,
and carries `docker` (`S3-ING-5`), on servers with `docker_enabled`. Times are the item's `received_ms`; the down
delay is the `container_down` rule's `duration_s` (default 120).

- **S3-CTR-1** `docker.state` `ok`: each listed container is upserted (written only when `image`, `state`,
  `seen_running` or `down_since_ms` changes). `running` → `seen_running` 1, `down_since_ms` NULL, running streak
  + 1; an open incident resolves after 2 consecutive running observations with reason `running`. `exited`, `dead`,
  `restarting`, `created`, `removing` with `seen_running` 1 → `down_since_ms` set when NULL, streak 0;
  `received_ms − down_since_ms ≥ duration` and no open incident → `Open(container_down, warning)`, `DetailID` =
  name, reason = the state. `paused` changes nothing.
- **S3-CTR-2** A stored container missing from an untruncated list: with `docker_alert_removed` off, its open
  incident resolves with reason `removed` and the row is deleted; with it on and `seen_running` 1, `state`
  `missing`, `down_since_ms` set when NULL, and after the delay `Open` with reason `removed`; with it on and
  `seen_running` 0, the row is deleted. A deleted row of a container that ran is remembered (`S3-CTR-7`). A truncated
  list, or one with a container left out (`S3-ING-1`), changes no missing row, except those named in `docker.gone`, but
  one with `down_since_ms` set keeps counting toward its delay, unless its `state` is `running`: it was down only because
  Docker did not answer (`S3-CTR-3`), so it is cleared and its incident resolves with reason `running`.
- **S3-CTR-3** `docker.state` `unavailable`: a row with `down_since_ms` set keeps counting toward its delay; a row
  with `seen_running` 1 and no `down_since_ms` is left as it is until Docker has been unavailable for the delay,
  timed in memory from the first unavailable observation of the run (an `ok` one ends the run; a hub restart starts
  it again); then it gets `down_since_ms` = that first observation and `Open` with reason `docker unavailable`. No
  row is deleted. (Owner, 2026-12-16: one slow Docker answer showed every container of a server as down.)
- **S3-CTR-4** A live item of a server whose `docker_enabled` is 0 that still has rows (Docker was switched off):
  every open container incident resolves with reason `docker monitoring off` and the rows are deleted. A live
  message without `docker` from a server with `docker_enabled` 1 (the agent has not applied the config yet)
  changes nothing. Test: a message of five samples where only the last carries Docker data tracks containers
  once and erases nothing.
- **S3-CTR-5** For a server without in-memory state (as `S3-THR-3`), open flags come from the open incidents. A disabled
  `container_down` rule: nothing opens, open ones resolve with reason `rule disabled`, rows are still tracked.
- **S3-CTR-6** At most 100 rows per server: a new container beyond that is not tracked, with a warn log once per
  hour.
- **S3-CTR-7** A container that went (`S3-CTR-2`) and last ran within 24 h leaves a hidden row with `gone_ms` = when it
  last ran; hidden rows are in no list and no count, at most the 100 newest per server. A container that comes back
  under that name within 24 h of `gone_ms` starts with `seen_running` 1, so one that never starts after an update opens
  `container_down` after the delay (owner, 2026-12-31).

## Alert kinds (`hostmetrics`)

- **S3-ALR-1** Registered for source type `server` (Block B registered it): `server_offline` (critical, `DefaultOn`),
  `cpu` (warning, on, 90, 300 s), `mem` (warning, on, 90, 300 s), `swap` (warning, off, 50, 600 s), `disk`
  (warning, on, 90, 0 s), `load` (warning, on, 2.0, 300 s), `container_down` (warning, on, duration 120 s). None
  is `Point`, `HubLevel` or `Mandatory`. Seeding (`S1-ENG-3`) adds their global rules to existing workspaces at
  the first start after the upgrade.
- **S3-ALR-4** `cpu_temp` (warning, on, 80, 300 s) and `disk_temp` (warning, on, 70, 300 s) for source type `server`
  (owner, 2026-12-23). `S3-ALR-1` holds for them, seeding included.
- **S3-ALR-2** Every event: `SourceType` `server`, `SourceID` the server id, `DetailID` the mount or container name
  (both ≤ 128 bytes by validation) or "", `WorkspaceID`, `SourceName` the server name, `URL`
  `/w/<slug>/servers/<id>`; slug and name read in the transaction.
- **S3-ALR-3** Server delete resolves everything through Block B (`ResolveAll`, `S1-SRV-5`); this package adds no
  engine call there.

## Maintenance, purge and lifecycle

- **S3-MNT-1** `maintenance.Register(Task{Name: "metrics", Rollup, Prune})` with `Rollup` of `S3-ROL-5`.
- **S3-MNT-2** `Prune`, with R = the minute start at or before now − `retention_raw_h`: `metrics_raw` before C =
  min(R, `minute_done`, the oldest `rollup_dirty` minute), where C is computed inside the first chunk's
  transaction, which also sets `raw_pruned_before` = max(stored, C); every chunk of the run deletes only before C.
  Admission keeps `ts` at or after `raw_pruned_before` (`S3-ING-2`), so no dirty minute below C can appear
  between chunks; `metrics_1m` and `disk_metrics_1m` before min(now − `retention_1m_d`,
  the hour start at or before `raw_pruned_before`, the hour start of the oldest `rollup_dirty` minute, the task
  watermark), so a late admitted sample and every pending dirty minute always find every minute row of their
  hour; `metrics_1h` and `disk_metrics_1h` before now − `retention_1h_d`. Per server by
  primary-key range, chunks of at most 5000 rows, each its own `db.WriteLow` (`S1-MNT-2`), also while the disk guard
  is low (`S0-DB-18`).
- **S3-MNT-3** Server delete: purge hook `servers.RegisterPurge("metrics", …)` deletes, inside the delete
  transaction, the server's rows of every metric table and of `rollup_dirty` (by primary-key range; about 65 000
  rows for a server with 2 mounts at full retention, and 540 000 more with the history of 50 containers, S25-CH-3)
  and removes its live state through `tx.AfterCommit`.
  `server_containers` goes by cascade.
- **S3-MNT-4** Workspace purge needs no hook of its own: Block B's purge deletes the workspace's servers one
  transaction each, which runs `S3-MNT-3` for every server. Test: purge a workspace with two servers → no metric
  row of either is left.
- **S3-MNT-5** The upgrade from Stage 2 needs no backfill: existing servers start `pending` and become `online`
  with their first live sample from an upgraded agent; agents without the module ignore the `metrics` config key.
- **S3-MNT-6** The hourly `metrics` task (rollup and prune) of the maximum profile of `S3-8` finishes within 60 s on
  the reference Pi 5 `[pi]`.

## Health and metrics

- **S3-HLT-1** Health component `metrics_rollup`: fails when `minute_done` is older than now − 10 min while at least
  one server is `online`; the minute loop's last error is its detail.
- **S3-OBS-1** Through the Stage 2 metrics hook: `watchet_metrics_samples_total{result="stored"|"duplicate"|
  "skipped"}`, `watchet_metrics_busy_total{queue="live"|"replay"}`, `watchet_metrics_rollup_lag_seconds` (now −
  `minute_done` − 60), `watchet_servers{status="pending"|"online"|"offline"}`, and for the last maintenance run of the
  `metrics` task `watchet_metrics_task_started_ms`, `watchet_metrics_task_seconds` and
  `watchet_metrics_task_result{result="ok"|"deferred"|"failed"}` (1 for the last run's result): a run starts at its
  first `Rollup` call (or `Prune` when no hour was due) and ends at the return of `Prune`, or at a `Rollup` error
  when the runner then skips `Prune` (`deferred` for `minutes pending`, else `failed`). Label values are fixed sets (`S0-OBS-2`).

## Dashboard

- **S3-DSH-1** Key `servers`: `{total, online, offline, pending, cards:[{id, name, status, cpu, mem_pct,
  disk_max_pct}]}`, cards ordered offline, online, pending, then name, at most 100; live values from the latest
  cache, `null` when empty.
