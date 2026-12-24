# Stage 10. Heartbeat monitors

Passive monitors for cron jobs, queues and backup scripts. A job calls the monitor's ping URL on each run; a run
that does not report in time, or reports a failure, opens an incident, and the next successful ping resolves it.
A heartbeat is its own object in its own nav section, with the incidents, uptime, mute and alert rules of the
other monitored objects. The user guide is [heartbeats.md](../../../heartbeats.md).

## Monitor

- **S10-HB-1** A heartbeat has a name (1–80 characters, `httpx.NameError`), a schedule and a grace (`grace_s`, 60 to
  2 678 400 seconds). The schedule is either a period (`schedule_kind` `period`, `period_s` 60 to 2 678 400) or a
  five-field cron expression (`schedule_kind` `cron`, parsed by `jobs.Cron`) with an IANA time zone
  (`httpx.TimeZoneError`) that has an occurrence within the next 366 days. A create without them gets a period of
  one day and a grace of one hour; the fields of the other schedule kind are refused.
- **S10-HB-2** Each heartbeat has a ping token of 160 random bits, written as 32 characters `[a-z2-7]`. The hub
  stores its SHA-256 for lookup and the token itself sealed with the keyring (field `heartbeats.token`) to show
  the ping URL; the token never appears in a log or an audit row.
- **S10-HB-3** "Regenerate URL" (password confirmation, action `heartbeat.regenerate`, audited) replaces the
  token in one transaction: a ping with the old token is refused from that commit on.
- **S10-HB-4** The ping URL is `<machine URL>/ping/<token>` (the origin agents and error ingest use). Only
  callers holding `heartbeats.manage` see it; other members get `null`.

## Ping endpoint

- **S10-PING-1** `GET`, `HEAD` and `POST` on `/ping/<token>` report a success, on `/ping/<token>/start` the start
  of a run, on `/ping/<token>/fail` a failure. They need no session and answer on any configured host. An
  accepted ping answers `200` with the body `OK`.
- **S10-PING-2** An unknown or malformed token, a deleted heartbeat and a heartbeat of a workspace that is not
  active get the same `404 not_found` after the same lookup by token hash, with no write; the answer names no
  workspace or heartbeat.
- **S10-PING-3** Before the lookup, every ping takes a token from a per-client-IP bucket (600 a minute, burst
  120) and from a per-token-hash bucket (60 a minute, burst 20), so an unknown token is limited exactly like a
  known one. An empty bucket answers `429 rate_limited` with `Retry-After`. Both limiters, `heartbeats.ping_ip` and
  `heartbeats.ping_token`, join the fixed limiter list of `watchet_ratelimit_rejected_total`.
- **S10-PING-4** A body over 64 KiB is refused with `413`. The first 500 bytes of the body of a success or a
  failure, made valid UTF-8 without control characters other than newline and tab, are kept with the ping; a
  start's body is ignored.
- **S10-PING-5** A redelivered ping changes nothing and answers `200`: with `?rid=<id>` (1–64 characters
  `[A-Za-z0-9._-]`; any other value answers `400`), a ping whose kind and `rid` the heartbeat already holds in
  its ping log; without `rid`, a ping of the same kind as the heartbeat's latest ping when that one came less
  than 15 seconds earlier and also had no `rid`. Neither doubles a run, a status change or an incident.
- **S10-PING-6** The hub records each accepted ping (time, kind, `rid`, client IP, run duration, body excerpt).
  A success or failure that follows a start closes that run: its duration is the time since the start.

## States and deadlines

- **S10-ST-1** A heartbeat is `new` until its first success or failure, then `up` or `down`, or `paused`.
  A success makes it `up`; a failure makes it `down` at once. A `new` heartbeat has no schedule deadline.
- **S10-ST-2** An `up` heartbeat expects its next success at the first schedule point after its anchor: anchor
  plus the period, or the next cron occurrence after the anchor in the time zone. The anchor is the last success,
  and moves to the current time on resume, on a change of the schedule or the grace, and when the workspace
  becomes active again. When the expected time plus the grace passes without a success, the heartbeat goes
  `down` (missed).
- **S10-ST-3** A start opens a run in any state but `paused`; a `new` or `up` heartbeat whose run has not
  finished within the grace after its start goes `down` (run did not finish).
- **S10-ST-4** After the hub starts, no heartbeat goes `down` for a missed deadline before its grace, but at most
  one hour, has passed since the start, even when its deadline fell while the hub was stopped. A longer wait would
  let a hub that restarts every day never report a heartbeat with a grace of a day.
- **S10-ST-5** Pausing resolves the heartbeat's open incidents and sets `paused`; a paused heartbeat records
  pings but changes no state and has no deadline. Resuming sets `up` when the heartbeat has had a ping before,
  `new` otherwise.
- **S10-ST-6** Heartbeats of a workspace that is not active have no deadlines.
- **S10-ST-7** Every status change is logged with its time, the newest 10 000 of each heartbeat (whoever has the ping
  URL can change the status with every ping). Uptime over a window is the time `up` divided by
  the time `up` or `down` in it (`null` when there is none); `new` and `paused` time does not count,
  nor does time `down` inside a maintenance window (S20-UP-2).
- **S10-ST-8** A cron expression with a fixed hour (its hour field does not start with `*`) has no occurrence in
  the second pass of an hour that a clock change repeats, because a cron daemon does not run the job again in it.
  An expression for every hour has occurrences in both passes.
- **S10-ST-9** A success of a run that began at most 60 seconds before a cron occurrence, with no occurrence in the
  60 seconds before the beginning, counts as that occurrence's: the anchor is the occurrence, not the success. The
  run begins at its start ping, or at the success when it sent none. The clock of the job's host may run ahead of
  the hub's.

## Alerts

- **S10-AL-1** The hub registers the source type `heartbeat` and the kind `heartbeat_down` (critical, on by
  default). Going `down` opens it with the reason "missed: no ping by YYYY-MM-DD HH:MM UTC" (the due time), "run did not finish" or
  "failure reported" (plus `: ` and the body excerpt when there is one); the next success resolves it. A
  failure while already `down` updates the open incident and never opens a second one. Notifications word the
  title and these reasons in the recipient's language (English or Russian), with the due time in their time zone.
- **S10-AL-2** Mute is `muted_until_ms` on the heartbeat (at most 365 days ahead): its incidents are recorded
  but not sent, as for sites. Deleting a heartbeat resolves its incidents.

## Workspace API (`/api/watchet/w/{ws}`)

- **S10-API-1** Members read `GET /heartbeats` (pages sorted by name, `limit` up to 100) and
  `GET /heartbeats/{id}`; `GET /heartbeats/{id}/pings` returns the ping log newest first in pages.
- **S10-API-2** `POST /heartbeats`, `PATCH /heartbeats/{id}`, `DELETE /heartbeats/{id}`,
  `POST /heartbeats/{id}/pause`, `/resume` and `/regenerate` need `heartbeats.manage`, are audited
  (`heartbeat.create`, `.update`, `.delete`, `.pause`, `.resume`, `.regenerate`) and answer `404` for a
  heartbeat of another workspace.
- **S10-API-3** A create beyond the workspace quota `heartbeats` (default 20, editable in Admin → Workspaces)
  answers `409 quota_exceeded`.
- **S10-API-4** The dashboard summary carries `heartbeats` with the count per status; the nav badge counts
  `down` heartbeats.

## Permission

- **S10-PERM-1** `heartbeats.manage` is a permission key placed after `sites.manage`. The migration grants it to
  every developer and open developer invite that holds `sites.manage`; the owner holds it like every key.

## Retention

- **S10-RET-1** Pings older than `retention_checks_d` days and status changes older than `retention_checks_1h_d`
  days are pruned by the hourly maintenance; a purged workspace loses its heartbeats with their pings and status
  log.
- **S10-RET-2** The ping log of a heartbeat holds at most 10 000 pings: a new ping past that replaces the oldest one.
  While the hub's free disk space is low the limit is 100 (a longer log keeps its length), so pings stop taking new
  space but still change the heartbeat's state.

## Interface

- **S10-UI-1** The Heartbeats section lists heartbeats (status, name, schedule, last ping, 30-day uptime) and
  opens a detail page with the ping URL and its copy button, the start and fail variants, regenerate,
  uptime for 24 hours, 7 and 30 days, incidents, the ping log and the actions edit, pause or resume, mute and
  delete. The form sets a period or a cron expression with a time zone and shows the next occurrences.
  English and Russian. `[manual]`
- **S10-A1** On a running hub, curl pings against a heartbeat with a one-minute period and grace: success, start
  and success with a duration, fail opens an incident, the next success resolves it, a missed run opens one
  after the grace, and a regenerated URL refuses the old token. `[manual]`
