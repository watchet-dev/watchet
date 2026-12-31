# Stage 3 — HTTP API

Every Stage 0 convention applies ([`../stage-0/03-api.md`](../stage-0/03-api.md#conventions)): error body, paging,
`Decode` with writable fields only, workspace resolution, request ids. `Member` is a workspace role only (a hub
admin who is not a member gets 403 `not_member`, as in Stages 1 and 2).

## Server fields and agent config

- **S3-CFG-1** `servers.RegisterFields(FieldSet{Name: "metrics", …})` (`S1-SRV-10`) with `Columns` `status`,
  `status_since_ms`, `last_sample_ms`, `docker_enabled`, `docker_alert_removed`, `docker_history` (S25-CH-1),
  `sample_interval_s`, `send_interval_s`, `disk_interval_s`, `mounts_exclude`, `nic_exclude`, and `Writable` the last
  eight. `Validate`: `docker_enabled`, `docker_alert_removed`, `docker_history` booleans; `sample_interval_s` 5–60; `send_interval_s`
  10–300; `disk_interval_s` 10–3600; `mounts_exclude` an array of at most 20 distinct patterns, each 1–128 bytes,
  starting with `/`, accepted by `path.Match` (no `ErrBadPattern`); `nic_exclude` at most 20 distinct patterns,
  each 1–32 bytes of `[A-Za-z0-9_.:*?-]`, accepted by `path.Match`; each array, encoded as it will be stored,
  within the column limit (2700 and 700 bytes). A failure is a Stage 0 `validation` error with that field's
  details, passed through by `S3-SRV-2`. Block B's PATCH (route 81) writes them with `server.update` audit
  `fields` and pushes the config after commit (`S1-SRV-9`). `grace_until_ms` is not a registered column and never
  leaves the hub. Test: escape-heavy patterns at the byte limit, and a PATCH with two invalid fields returning both.
- **S3-CFG-2** `gateway.RegisterConfig("metrics", f)`: `f` reads the server row and returns
  `{sample_interval_s, send_interval_s, disk_interval_s, docker: <docker_enabled>, mounts_exclude, nic_exclude}`;
  its encoded size is at most 4 KiB by the column limits.
- **S3-CFG-3** Every `Server` response (Block B routes 78–81) also carries `offline_after_s` = the deadline of
  `S3-ST-3` (`max(90, 3 × max(send_interval_s, sample_interval_s))`), added by the field set's `Derived` hook
  (`S3-SRV-3`).

## Route catalog

Numbering continues Stage 2. `{ws}` = workspace slug; every path below starts with `/api/watchet/w/{ws}/`.

| # | Route | Policy | Success |
|---|---|---|---|
| 108 | `GET servers/live` | Member | 200 `Live` |
| 109 | `GET servers/sparklines` | Member | 200 `Sparklines` |
| 110 | `GET servers/{id}/latest` | Member | 200 `Latest` |
| 111 | `GET servers/{id}/metrics` | Member | 200 `Series` |
| 112 | `GET servers/{id}/metrics/disks` | Member | 200 `DiskSeries` |

All five and the temperatures route of `S3-API-11` use the Block B action `server.list`; none is rate limited or
audited. Server incidents come from route 55 with `source_type=server&source_id=<id>`; per-server thresholds are Block
A rule routes 50–54 with `target_type` `server` (the SPA's thresholds tab).

## Types

```
Live        {servers: {<id>: LiveItem}}
LiveItem    {status, status_since_ms, last_sample_ms, offline_after_s, received_ms, clock_skew_s | null,
             cpu, mem_pct, disk_max_pct, load1, cores, uptime_s, cpu_temp, disk_temp_max,
             containers: {running, down} | null}
Sparklines  {<id>: {ts_ms:[…], cpu:[…]}}
Latest      {status, status_since_ms, last_sample_ms, offline_after_s, received_ms,
             clock_skew_s | null,
             sample: {ts_ms, cpu, load:[l1, l5, l15], mem:{used, total, cached, pct}, swap:{used, total, pct},
                      net:{rx, tx}, diskio:{read, write}, uptime_s} | null,
             disks: [{mount, used, total, avail, pct, inodes_pct}], disks_partial,
             temps: [{name, kind, c | null}],
             docker: {state, error, truncated} | null,
             containers: [{name, image, state, seen_running, down_since_ms, cpu, mem_used, mem_limit}]}
Series      {res, step_s, ts_ms:[…], series: {<field>: […]}}
DiskSeries  {res, step_s, ts_ms:[…], mounts: {<mount>: {used:[…], total:[…], pct:[…], pct_max:[…]}}}
TempSeries  {res, step_s, ts_ms:[…], sensors: {<name>: {kind, avg:[…], max:[…]}}}
```

Values come from the latest cache (`S3-LAT-*`) and the stored status columns; a value the cache does not have is
`null`. `containers` in `Latest` are the stored `server_containers` rows ordered running first, then by name, with
`cpu`, `mem_used`, `mem_limit` from the cache (`null` when the cache has no value for that name). `LiveItem.containers`
is `null` for a server without `docker_enabled`; `down` counts rows with `down_since_ms` set.

## Route details

- **S3-API-1** Live: every server of the workspace (at most the workspace's `limit_servers`, ≤ 1000), one read of the
  status columns plus the cache, ordered by nothing (a JSON object). An empty workspace → `{"servers":{}}`.
- **S3-API-2** Sparklines: `ids` (comma-separated, 1–100 server ids of this workspace; another workspace's or an
  unknown id → 404) and `minutes` 10–1440, default 60; per server the minute `cpu` averages from `metrics_1m` for
  the persisted minutes of the window (`S3-API-10`), oldest first; a server without rows maps to empty arrays.
- **S3-API-3** Latest: the server of this workspace (else 404); `sample` `null` when the cache is empty (after a hub
  start, before the first live message), while the status fields still come from the row.
- **S3-API-4** Metrics: `from`, `to` Unix ms (defaults `to` = now, `from` = `to` − 1 h; `from` ≥ `to` or a span over
  400 days → 400 `bad_request`); `res` `raw`, `1m`, `1h` or `auto` (default); `fields` a comma-separated subset of
  `cpu`, `cpu_max`, `load1`, `load5`, `load15`, `mem_used`, `mem_used_max`, `mem_total`, `mem_cached`,
  `swap_used`, `swap_total`, `net_rx`, `net_tx`, `disk_read`, `disk_write`, `uptime_s` (default all); an unknown
  value of any parameter → 400 `bad_request`. `auto` picks the finest tier whose retention covers `from` and whose
  span limit holds: raw when span ≤ 6 h and `from` ≥ now − `retention_raw_h`; else 1m when span ≤ 7 days and
  `from` ≥ now − `retention_1m_d`; else 1h. An explicit tier returns what it holds (older parts are empty). The
  tier step is the server's `sample_interval_s` for raw, 60 or 3600; `cpu_max` and `mem_used_max` are `null` in
  raw.
- **S3-API-10** Lag: every tier returns persisted rows only. The 1m tier ends at `minute_done` (normally 2–3
  minutes behind now), the 1h tier at the last hour the hourly `metrics` task rolled up (up to about 1 h 5 min
  behind); the live view of the last hour reads raw, which has no lag. `docs/servers.md` states this. Test: a
  range ending now with `res=1m` returns no row after `minute_done`.
- **S3-API-5** Downsampling: the range is half-open, [`from`, `to`). With a bucket size b, the aligned bounds are
  `from'` = ⌊`from` ÷ b⌋ × b and `to'` = ⌈`to` ÷ b⌉ × b, and the bucket count is (`to'` − `from'`) ÷ b. b is the tier
  step when that count is at most 1000; else b = step × k for the smallest integer k that brings the count of
  the aligned bounds to at most 1000. Each field the `n`-weighted average (raw rows weigh 1), maxima the max
  (in raw, `cpu_max` is the max of `cpu` and `mem_used_max` of `mem_used` once bucketed), done in SQL with `GROUP BY
  ts / bucket`. `step_s` in the response is the bucket. `res` names the tier read.
- **S3-API-6** Gaps: when two consecutive points are more than 2 × `step_s` apart, one point with `ts_ms` = the
  earlier point + `step_s` and `null` in every series is inserted between them, so a chart breaks its line. Points
  are ordered by `ts_ms`; at most 2000 per response.
- **S3-API-7** Disks: `from`, `to` as `S3-API-4`; `res` `1m`, `1h` or `auto` (the 1m/1h rule of `S3-API-4`;
  `raw` → 400 `bad_request`). The axis is regular: every bucket of
  `S3-API-5`'s size from the aligned `from` to `to` (at most 1000 points), shared by all mounts; a mount without a
  value in a bucket has `null` there, and no gap points are added. Mounts: the 64 with the newest row in the range,
  ties by name, chosen before any series is built, then sorted by name. Values per bucket from the sums
  (`S3-ROL-4`). Test: staggered sparse mounts give one axis of the expected length.
- **S3-API-11** Temperatures: `GET servers/{id}/metrics/temperatures`, policy Member, 200 `TempSeries` in °C, with the
  query, axis and errors of `S3-API-7` and the deadline of `S3-API-9`; at most the 64 sensors with the newest row in the
  range. A server without sensors → `sensors` `{}`. `Latest.temps` and the two `LiveItem` values come from `S3-LAT-3`.
- **S3-API-8** Every id in a path or query that belongs to another workspace → 404 `not_found`, identical to an
  unknown id.
- **S3-API-9** Route options: 111 and 112 take `httpx.Deadline(5 s)`; a read that runs out → 503 `busy`.

## Validation of config through PATCH

- **S3-VAL-1** Route 81 with any writable field of `S3-CFG-1` out of range → 400 `validation` with per-field details;
  nothing written, no config pushed. A valid PATCH changing `docker_enabled`, an interval or a filter pushes
  `config` to a connected agent, which applies it at its next tick (L2 test with the agent link harness).

## Access matrix additions

Added to `internal/hub/access/matrix_test.go` with the Stage 0 actors and rules (`S0-MAT-*` keep holding, including
the suspended and deleted variants).

| # | Route | anon | other | obs | dev | adm | mach |
|---|---|---|---|---|---|---|---|
| 108–112, temperatures | workspace reads | 401 | 404 | 200 | 200 | 403 | 401 |

- **S3-MAT-1** Every row above holds for every route it covers; route 81 with the new writable fields keeps the
  Block B row (observer 403, developer 200).
