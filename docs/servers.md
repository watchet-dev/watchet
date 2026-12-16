# Server metrics

A workspace developer creates a server and runs its enrollment command on a Linux host. The agent sends CPU,
load, memory, swap, network, disk I/O, uptime, and filesystem usage over its WebSocket connection. It reads Linux
`/proc` and `/sys` and reads filesystem usage from the selected mount points. Upgrade an
existing agent by rerunning the installer. The existing credential is reused. See the [agent guide](agent.md).

## Configuration and status

A developer can PATCH `/api/watchet/w/{ws}/servers/{id}` to change collection. The hub pushes changes to a
connected agent, which applies them on the next tick.

| Field | Default | Meaning |
| --- | --- | --- |
| `sample_interval_s` | 10 | Host collection interval, 5–60 seconds |
| `send_interval_s` | 30 | Live upload interval, 10–300 seconds |
| `disk_interval_s` | 60 | Filesystem space and inode interval, 10–3600 seconds |
| `mounts_exclude` | `["/boot","/boot/*","/snap/*"]` | Up to 20 path patterns |
| `nic_exclude` | `["lo","veth*","docker*","br-*"]` | Up to 20 interface patterns |
| `docker_enabled` | `false` | Include live container observations |
| `docker_alert_removed` | `false` | Alert when a previously running container is removed |

For Docker, rerun the installer with `--docker` and enable `docker_enabled` on the server. The option adds the
agent to the Docker group, which has root-equivalent access. The agent lists containers via the local Docker
socket and reads container CPU and memory from cgroup v2.
Filesystem usage matches the percentage reported by `df`, using used bytes divided by used plus available
bytes. Filesystems are deduplicated by device. Exclusions apply before the collector reads usage.

The hub enforces its own limits per server. It skips a sample that arrives less than `sample_interval_s` minus
one second from another stored sample. It also drops mounts that match `mounts_exclude`. It keeps at most 64
distinct mounts: further new mounts are skipped with a warning in the hub log. A mount frees its place once
its per-minute history has been pruned.

A new or rotated server is `pending`, and an accepted live message makes it `online`. The hub normally marks it
`offline` after `offline_after_s`, the greater of 90 seconds and three send intervals. Startup and network
recovery delay offline checks for 90 seconds and two minutes respectively. Resuming a workspace gives its
servers an 11-minute grace period. `WATCHET_AGENT_BUFFER` is a Go duration from `10m` to `6h`, default `1h`.
The agent keeps at most 4320 unacknowledged host samples in memory, drops the oldest samples when full, and
replays the buffer after
reconnecting. Replay fills history. The latest view and incident evaluation use live observations.

## Read the data

All paths start with `/api/watchet/w/{ws}/servers` and require workspace membership. A server ID is scoped to
the workspace.

| GET path | Response |
| --- | --- |
| `/live` | Server status and latest summary for the workspace |
| `/sparklines?ids={ids}&minutes=60` | Minute CPU averages for up to 100 comma-separated server IDs |
| `/{id}/latest` | Status, latest sample, filesystems, Docker status, and tracked containers |
| `/{id}/metrics` | Host time series with `from`, `to`, `res`, and optional comma-separated `fields` |
| `/{id}/metrics/disks` | Per-mount filesystem usage with `from`, `to`, and `res` |

Use Unix milliseconds for range bounds. The default range is the last hour. Ranges are half-open and limited
to 400 days. `res=auto` selects raw data for up to six hours within raw retention, minute data for up to seven
days within minute retention, and hourly data otherwise. The disk route starts at minute resolution. The hub
groups large requests into at most 1000 aligned buckets. Host chart gaps have a null point between observations,
and disk charts use one regular grid across all returned mounts.

Raw data is available after the live write commits. Minute data ends at the persisted minute watermark, usually
two to three minutes behind real time. The hourly job runs at five minutes past the hour, so hourly data can lag
by about one hour and five minutes. The live view of the last hour uses raw data. The default retention is 24
hours raw, seven days for minute data, and 365 days for hourly data. The latest cache starts empty after a hub
restart.

## Alerts and monitoring

Built-in rules cover `server_offline`, `cpu`, `mem`, `swap`, `load`, `disk`, and `container_down`. Use the
workspace alert-rule routes with `target_type=server` for per-server overrides. List incidents with
`source_type=server&source_id={id}` on the workspace incidents route. See the [alerting guide](alerting.md).

| Rule | Enabled by default | Trigger |
| --- | --- | --- |
| `server_offline` | Yes | No live data by the server's offline deadline |
| `cpu`, `mem` | Yes | Above 90% for five minutes |
| `swap` | No | Above 50% for ten minutes |
| `load` | Yes | One-minute load above twice the core count for five minutes |
| `disk` | Yes | Any mount above 90% on a disk sample |
| `container_down` | With Docker enabled | A previously running container is down for two minutes |

Percentage rules recover after two observations at least five percentage points below the configured threshold.
Load recovers after two observations at or below its threshold.

`container_down` tracks containers seen running. The default delay is two minutes. Removed containers are
forgotten unless removal alerts are enabled. If Docker stops answering (the agent waits 4 seconds for the
container list), tracked containers keep their last state until Docker has been unavailable for the same delay;
then they count as down from the first missed answer. Two running observations resolve an open incident.

The hub's metrics endpoint reports stored, duplicate, and skipped samples, busy replies by queue, minute
rollup lag, servers by status, and the hourly metrics task's last duration and result. The
`metrics_rollup` health component fails when minute processing is more than ten minutes behind with an
online server. See the [Stage 3 verification commands](evidence/stage-3.md).
