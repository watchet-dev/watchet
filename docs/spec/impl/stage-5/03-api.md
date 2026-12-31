# Stage 5: HTTP API

Every Stage 0 convention applies ([`../stage-0/03-api.md`](../stage-0/03-api.md#conventions)) to the session and
hub routes: error body, paging, `Decode` with writable fields only, one `db.Write` per write handler with `Require`,
`RequireConfirm` and `Audit` inside, workspace resolution, request ids. `Member` and `Developer` are workspace roles
only (a hub admin who is not a member gets 403 `not_member`, as in Stages 1–4). The machine routes follow 01-design.md
"Storage endpoint".

## Route catalog

Numbering continues Stage 4.

### Session routes

`{ws}` = workspace slug; every path below starts with `/api/watchet/w/{ws}/`.

| # | Route | Policy | Confirm [target] | RL | Audit | Success |
|---|---|---|---|---|---|---|
| 131 | `GET backups/sources` | Member | — | — | — | 200 page of `Source` |
| 132 | `GET backups/jobs` | Member | — | — | — | 200 page of `Job` |
| 133 | `GET backups/jobs/{id}` | Member | — | — | — | 200 `Job` |
| 134 | `PATCH backups/jobs/{id}` | Developer | — | — | `backup_job.update` | 200 `Job` |
| 135 | `POST backups/jobs/{id}/cancel-pending` | Developer | — | — | `backup_job.cancel_pending` | 200 `Job` |
| 136 | `GET backups/jobs/{id}/runs` | Member | — | — | — | 200 page of `Run` |
| 137 | `GET backups/jobs/{id}/snapshots` | Member | — | — | — | 200 page of `Snapshot` |
| 138 | `POST backups/jobs/{id}/run` | Developer | — | `backups.run_now` | `backup_job.run` | 202 `{run_id}` |
| 139 | `GET backups/repos` | Member | — | — | — | 200 page of `Repo` |
| 140 | `POST backups/repos/{id}/maintain` | Developer | — | `backups.maintain` | `backup_repo.maintain` | 202 `{command_id}` |
| 141 | `POST backups/repos/{id}/allow-large-cleanup` | Developer | `backup.allow_large_cleanup` [id] | — | `backup_repo.allow_large_cleanup` | 200 `Repo` |
| 142 | `POST backups/repos/{id}/read-token` | Developer | `backup.read_access` [id] | `backups.read_token` | `backup_repo.read_token` | 201 `ReadToken` |
| 143 | `GET backups/repos/{id}/snapshots` | Member | — | — | — | 200 page of `Snapshot` |
| 144 | `GET backups/storage` | Member | — | — | — | 200 `Storage` |
| 155 | `GET backups/runs` | Member | — | — | — | 200 `{job_id: Run[]}` |
| 156 | `POST backups/repos/{id}/resolve-alerts` | Developer | `backup.resolve_alerts` [id] | — | `backup_repo.resolve_alerts` | 200 `Repo` |

### Hub and machine routes

| # | Route | Policy | Options | Success |
|---|---|---|---|---|
| 145 | `GET /api/watchet/hub/backups/storage` | Admin | — | 200 `HubStorage` |
| 146 | `GET /api/watchet/agent/self` | `Machine("agent")` | `MachineHost` | 200 `AgentSelf` |
| 147 | `POST /api/watchet/restic/{server}/{$}` | `Machine("restic")` | storage options | 200 (create, `S5-RST-2`) |
| 148 | `GET /api/watchet/restic/{server}/config` (and `HEAD`) | `Machine("restic")` | storage options | 200 (`S5-RST-3`) |
| 149 | `POST /api/watchet/restic/{server}/config` | `Machine("restic")` | storage options | 200 (`S5-RST-3`) |
| 150 | `GET /api/watchet/restic/{server}/{type}/{$}` | `Machine("restic")` | storage options | 200 list (`S5-RST-4`) |
| 151 | `GET /api/watchet/restic/{server}/{type}/{name}` (and `HEAD`) | `Machine("restic")` | storage options | 200 or 206 (`S5-RST-6`) |
| 152 | `POST /api/watchet/restic/{server}/{type}/{name}` | `Machine("restic")` | storage options | 200 (`S5-RST-5`) |
| 153 | `DELETE /api/watchet/restic/{server}/{type}/{name}` and `DELETE /api/watchet/restic/{server}/config` | `Machine("restic")` | storage options | 200 for accepted deletes; `config` is 403 (`S5-RST-7`) |

Storage options: `MachineHost`, `BodyLimit(128 MiB)`, `RawBody`, `LongRead(15 min)`, `LongWrite(15 min)`,
`Deadline(15 min)`. Routes 145–153 write no audit rows. Routes 146–153 never read a cookie (`S0-HTTP-18`); route
145 is an ordinary admin session route.

## Types

```
Source     {id, server_id, server_name, name, type, docker, database, present, error, tool_version, job_id, updated}
Job        {id, server_id, server_name, time_zone, label, source:{id, name, type, docker, database, present, error},
            enabled, schedule, next_run_ms, retention:{last, daily, weekly, monthly},
            retention_pending:{last, daily, weekly, monthly}|null, retention_effective_ms, timeout_s, last_status,
            last_run_ms, last_success_ms, last_size_bytes, missed_since_ms, snapshot_count, active_run_id}
Run        {id, job_id, trigger, slot_ms, status, created_ms, started_ms, finished_ms, duration_ms, snapshot_id,
            dump_bytes, added_bytes, error, log_tail}
Snapshot   {repo_id, snapshot_id, short_id, source_name, job_id, file_name, time_ms, received_ms, size_bytes, present}
Repo       {id, server_id, server_name, server_live, restic_version, initialized_ms, password_confirmed_ms,
            used_bytes, trash_bytes, unknown_snapshots, last_maintenance_ms, last_maintenance_ok,
            last_maintenance_error, last_maintenance_log, last_check_ms, last_check_ok, maintenance_active,
            maintenance_alerts_open, window:{open_ms, close_ms, held, allowed}|null,
            large_cleanup_allowed, archived_ms, archived_reason, repo_url}
Storage    {used_bytes, trash_bytes, limit_bytes, repos:[{repo_id, server_name, archived, used_bytes, trash_bytes}]}
HubStorage {used_bytes, trash_bytes, free_bytes, total_bytes, reserve_bytes}
ReadToken  {username, token, expires_ms, as_of_ms, repo_url}
AgentSelf  {server_id, repo_url}
```

Optional times are `null` when unset. `time_zone` is always `UTC`: schedules are UTC (`S5-SCH-1`).
`next_run_ms` is the next slot after now of an enabled job, else `null`. `active_run_id` is the job's `queued` or
`running` run, else `null`. `maintenance_active` is true while the repository's maintenance command is not final;
`last_maintenance_error`, `last_maintenance_log` and `maintenance_alerts_open` follow `S5-MAI-6`. `window` is
`null` unless a window is open (`S5-POL-2`). `repo_url` is `<machine URL>/api/watchet/restic/<server id>/`, `null`
while the machine URL is not set. `Repo` lists archived repositories of the workspace too (`server_live` false). No
type carries a token hash, a password, a path on disk or a command's arguments.

## Validation

Job PATCH writable fields: `enabled`, `schedule`, `retention`, `timeout_s`, `label`. Any other key → 400
`bad_request`.

- **S5-VAL-1** `enabled` a JSON boolean; `timeout_s` 60–21600; `schedule` 9–100 bytes, five cron fields that
  `jobs.Cron` accepts in UTC, with no two consecutive slots in the next 30 days less than 1 h apart and a slot
  within 366 days (`S5-SCH-1`); `retention` an object with exactly the keys `last`, `daily`, `weekly`, `monthly`, integers 0–1000,
  at least one above 0 (`S5-RET-1`).
- **S5-VAL-3** (owner, 2026-12-09) `label` is the owner's name for the job: a JSON string, trimmed, at most 80
  characters; an empty string (after trimming) clears it to `null`; `null` is rejected. A changed label is audited
  like the other fields. Job alerts and the UI name the job by its label when it has one, else by the source name.
- **S5-VAL-2** List queries: `server` (a server id of the workspace; another → 404), jobs `status` `all`
  (default), `enabled`, `disabled`, `failed`, `missed` (a missed slot, or an enabled job whose source is no longer in
  the agent's report); unknown values → 400 `bad_request`. Stage 0 paging.

## Route details

- **S5-API-1** Reads: sources, jobs and runs of live servers of the workspace; repositories and their snapshots
  also when archived (route 143), not after a workspace purge. An id of another workspace or unknown → 404 with
  identical bodies. Order: sources and jobs by server name, source name, id; runs by `created_ms` descending, id;
  snapshots by `time_ms` descending, `snapshot_id`; repositories by server name, id.
- **S5-API-2** Job PATCH in one transaction: `enabled` false → true sets `enabled_ms`, `schedule_from_ms`,
  `missed_checked_ms` (`S5-SCH-6`); true → false resolves the job's incidents (`S5-ALR-4`); a changed `schedule`
  sets `schedule_from_ms` and `missed_checked_ms`; `retention` follows `S5-RET-2`; a source not `present` can be
  edited but not enabled (409 `invalid_state`). Audit meta: the changed field names and `{from, to}` for each.
- **S5-API-3** Run now: body `{}` or `{"request_id": "<1–64 of [A-Za-z0-9_-]>"}` (another key or value → 400);
  `S5-SCH-3`; a repeated `request_id` answers 202 with the same `run_id` and writes no audit row; audit meta
  `run_id`.
- **S5-API-4** Run maintenance now: the same optional body; `S5-MAI-3`; a repeated `request_id` answers 202 with
  the same `command_id`; audit meta `command_id`.
- **S5-API-5** Allow large cleanup: archived repository → 409 `invalid_state`; already allowed → 200, nothing
  written; else `large_cleanup_allowed` = 1, audit, and `Engine.Notify` `backup_large_cleanup_allowed` ("<user>
  allowed one cleanup of more than half of the backups of <server>"), all in one transaction. The allowance is taken
  by the next window that opens (`S5-POL-2`).
- **S5-API-6** Read token: body `{}` or `{"as_of_ms": <int>}`; `as_of_ms` must be ≤ now and ≥ now −
  `WATCHET_BACKUP_TRASH_DAYS` days (older views would miss expired trash), else 400 `bad_request`. The machine URL
  not set → 409 `invalid_state`. In one transaction: the token row (`S5-TOK-1`, `user_id` = the caller, 1 h,
  `as_of_ms`), audit meta `{repo_id, server_name, expires_ms, as_of_ms}`, and `Engine.Notify` `backup_read_access`
  ("<user> can read the backups of <server> until <time UTC>, and up to <24 h from now, UTC> while the access is in use", plus " as they were at <time UTC>" for a
  point-in-time token). Response 201 with `username` `read-<token id>`, the token, `expires_ms`, `as_of_ms` (or
  `null`), `repo_url`. Works for archived repositories of the live workspace. The view: `S5-TOK-5`.
- **S5-API-7** Storage: `limit_bytes` = `limit_backup_gb` GiB; the sums of `S5-BUD-1` without reservations, from
  the in-memory counters, in counted bytes (`S5-BUD-6`).
- **S5-API-8** Hub storage: the hub-wide used and trash bytes, `free_bytes` and `total_bytes` of the data
  filesystem (`statfs` at request time) and `reserve_bytes` (`S5-BUD-2`).
- **S5-API-9** Agent self (route 146): `{server_id, repo_url}` of the calling agent; `repo_url` `null` while the
  machine URL is not set. Used by `backup setup` (`S5-SET-1`).
- **S5-API-11** Recent runs of many jobs (route 155, added 2026-12-12 so the backups overview sends one request
  instead of one per job): `job_ids` (comma-separated, 1–50 job ids of this workspace) and `limit` 1–50, default 14;
  each job maps to its newest `limit` runs in the order of route 136, `[]` for a job without runs. An empty id, more
  than 50 ids, another parameter or a repeated one → 400 `bad_request`; another workspace's or an unknown job → 404.
- **S5-API-12** Resolve maintenance alerts (route 156, owner 2026-12-16: an offline or retired server never runs the
  maintenance that would close them): in one transaction, each open `backup_maintenance_failed` and
  `backup_check_failed` of the repository is resolved with reason "Alert closed by hand by <user>", and one audit row
  names the resolved kinds; none open → 200, nothing written. Works for archived repositories of the live workspace;
  another workspace's or an unknown repository → 404. The response is the `Repo`.

## Rate limits

Own `ratelimit.Limiter` in `backups/api`, per user id, 10 per minute, burst 10, for `backups.run_now`,
`backups.maintain` and `backups.read_token` → 429 `rate_limited` with `Retry-After`.

## Access actions

Registered through `access.RegisterAction`.

| Action | Scope | Allowed | Confirm |
|---|---|---|---|
| `backups.list` | workspace | member | — |
| `backups.manage` | workspace | developer | — |
| `backup.allow_large_cleanup`, `backup.read_access`, `backup.resolve_alerts` | workspace | developer | yes |

## Audit catalog additions

| Action | Target | `meta` keys |
|---|---|---|
| `backup_job.update` | backup job | `fields` (names), `{from, to}` per field |
| `backup_job.cancel_pending` | backup job | `retention_pending` |
| `backup_job.run` | backup job | `run_id` |
| `backup_job.retention_applied` | backup job | `{from, to}` (actor `system`) |
| `backup_repo.maintain` | backup repository | `command_id` |
| `backup_repo.allow_large_cleanup` | backup repository | `server_name` |
| `backup_repo.resolve_alerts` | backup repository | `server_name`, `kinds` |
| `backup_repo.read_token` | backup repository | `repo_id`, `server_name`, `expires_ms`, `as_of_ms` (actor the user, or `cli`) |
| `backup_repo.list` | backup repositories | `count` (actor `cli`) |
| `backup_repo.trash_list` | backup repository | `server_id`, `days` (actor `cli`) |
| `backup_repo.purge`, `backup_repo.trash_restore` | backup repository | `server_name`, `bytes` or counts (actor `cli`) |

- **S5-API-10** Every row above is written on success of its route or command and never on failure; no meta holds
  a token, a password, a path on disk or a run's error text.

## Access matrix additions

Added to `internal/hub/access/matrix_test.go` with the Stage 0 actors and rules (`S0-MAT-*` keep holding, including
the suspended and deleted variants).

| # | Route | anon | other | obs | dev | adm | mach |
|---|---|---|---|---|---|---|---|
| 131–133, 136, 137, 139, 143, 144, 155 | workspace reads | 401 | 404 | 200 | 200 | 403 | 401 |
| 134, 135, 138, 140 | workspace writes | 401 | 404 | 403 | 2xx | 403 | 401 |
| 141, 142 | confirmed writes | 401 | 404 | 403 | 403 without a confirm token, 2xx with it | 403 | 401 |
| 145 | hub storage | 401 | 403 | 403 | 403 | 200 | 401 |
| 146 | agent self | 401 | 401 | 401 | 401 | 401 | 200 |
| 147–153 | storage | 401 | 401 | 401 | 401 | 401 | 403 |

- **S5-MAT-1** Every row above holds for every route it covers; rows 146–153 also hold with a session cookie of
  each actor (the cookie is never read). For 147–153 the session actors send no basic credentials (401) and `mach`
  is the basic credential of another server's agent (403, `S5-AUTH-2`); the endpoint's own cases are tested by
  `S5-POL-*` and `S5-TOK-*`.
