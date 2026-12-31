# Stage 4: HTTP API

Every Stage 0 convention applies ([`../stage-0/03-api.md`](../stage-0/03-api.md#conventions)) to the session routes:
error body, paging, `Decode` with writable fields only, one `db.Write` per write handler with `Require` and `Audit`
inside, workspace resolution, request ids. `Member` and `Developer` are workspace roles only (a hub admin who is not
a member gets 403 `not_member`, as in Stages 1–3). The ingest routes follow 01-design.md "Ingest" and keep the Stage
0 error body.

## Route catalog

Numbering continues Stage 3.

### Ingest

| # | Route | Policy | Options | Success |
|---|---|---|---|---|
| 113 | `POST /api/{pid}/envelope/` | `Machine("sentry")` | `AnyHost`, `BodyLimit(1 MiB)`, `RawBody`, `CORS` | 200 `{"id"}` |
| 114 | `POST /api/{pid}/store/` | `Machine("sentry")` | as 113 | 200 `{"id"}` |
| 115 | `POST /api/{pid}/security/` | `Machine("sentry")` | as 113 | 200 `{"id"}` |

- **S4-API-1** Each ingest route answers the same with and without the trailing slash, and `OPTIONS` on either form
  (`S4-HTTP-2`). `{pid}` is `error_projects.int_id`; a path that is not a valid `{pid}` → 404 (`S4-ING-2`). No
  ingest route reads a cookie, writes an audit row or is listed under `/api/watchet/`.

### Session routes

`{ws}` = workspace slug; every path below starts with `/api/watchet/w/{ws}/`.

| # | Route | Policy | Confirm [target] | RL | Audit | Success |
|---|---|---|---|---|---|---|
| 116 | `GET errors/projects` | Member | — | — | — | 200 page of `ProjectDetail` |
| 117 | `POST errors/projects` | Developer | — | — | `error_project.create` | 201 `ProjectDetail` |
| 118 | `GET errors/projects/{id}` | Member | — | — | — | 200 `ProjectDetail` |
| 119 | `PATCH errors/projects/{id}` | Developer | — | — | `error_project.update` | 200 `ProjectDetail` |
| 120 | `DELETE errors/projects/{id}` | Developer | `errors.delete` [id] | — | `error_project.delete` | 204 |
| 121 | `POST errors/projects/{id}/rotate-key` | Developer | `errors.rotate_key` [id] | — | `error_project.rotate_key` | 200 `ProjectDetail` |
| 122 | `POST errors/projects/{id}/test-event` | Developer | — | `errors.test_event` | — | 200 `{event_id, issue_id}` |
| 123 | `GET errors/issues` | Member | — | — | — | 200 page of `Issue` |
| 124 | `GET errors/issues/{id}` | Member | — | — | — | 200 `Issue` |
| 125 | `PATCH errors/issues/{id}` | Developer | — | — | `error_issue.update` | 200 `Issue` |
| 126 | `DELETE errors/issues/{id}` | Developer | — | — | `error_issue.delete` | 204 |
| 127 | `POST errors/issues/bulk` | Developer | — | — | `error_issue.update` or `error_issue.delete` per issue | 200 `{updated}` |
| 128 | `GET errors/issues/{id}/events` | Member | — | — | — | 200 page of `EventItem` |
| 129 | `GET errors/issues/{id}/events/{eventId}` | Member | — | — | — | 200 `EventDetail` |
| 130 | `GET errors/issues/{id}/histogram` | Member | — | — | — | 200 `Histogram` |
| 157 | `GET errors/projects/histogram` | Member | — | — | — | 200 `{project_id: Histogram}` |

## Types

```
Project       {id, int_id, name, platform, dsn, public_key, allowed_origins:[…], rate_limit_per_min, retention_d,
               storage_budget_mb, max_issues, paused, muted_until_ms, scrub_enabled, ip_mode, keep_email, keep_extra,
               alert_include_message, min_alert_level, alert_envs:[…], stored_bytes,
               dropped:{rate, size, invalid, flood, budget}, last_event_ms, created, updated}
ProjectDetail Project + usage:{events, issues, unresolved, hub_full}
Issue         {id, project_id, title, culprit, level, platform, status, first_seen_ms, last_seen_ms, event_count,
               user_count, environments:[…], first_release, last_release, last_env, last_received_ms, resolved_ms,
               resolved_in_release, ignored_until_ms, ignore_until_count, regressed_ms, regression_count}
EventItem     {id, ts_ms, received_ms, level, release, environment, message}
EventDetail   {id, issue_id, ts_ms, received_ms, level, platform, logger, transaction, release, environment,
               server_name, dist, message, title, culprit,
               exceptions:[{type, value, module, mechanism:{type, handled}, frames:[{filename, abs_path, module,
                            function, lineno, colno, in_app, pre_context:[…], context_line, post_context:[…]}]}],
               user:{id, username, email, ip_address}, request:{url, method, headers:{…}}, tags:[[k, v]],
               contexts:{os:{name, version}, runtime:{name, version}, browser:{name, version},
                         device:{family, model}, app:{name, version}, trace_id},
               breadcrumbs:[{timestamp, type, category, level, message, data}], fingerprint:[…],
               sdk:{name, version}, extra}
Histogram     {step_s, ts_ms:[…], n:[…]}
```

Absent values are `null` (objects) or omitted from `EventDetail`; `EventDetail` is the stored normalized event
(`S4-NRM-*`) with `issue_id` added. `muted_until_ms`, `resolved_ms` and the other optional times are `null` when
unset.

- **S4-API-2** `dsn` = `{scheme}://{public_key}@{host[:port]}/{int_id}` from the machine URL as Block B's installer
  uses it (an origin without a path, `installer.ValidOrigin`); `null` while the machine URL is not set or
  not valid, and also when its host is an IPv6 literal, which the Sentry SDKs' DSN parsers reject (`@sentry/browser`
  accepts only `[\w.-]+` as the host); `docs/errors.md` says the machine URL needs a host name or an IPv4 address
  for error tracking. A test checks the DSN of a machine URL with a host name, an IPv4 address and port, and an IPv6
  literal (null) against a copy of the JS SDK's DSN pattern, and checks that the envelope URL an SDK derives from it (`{scheme}://{host[:port]}/api/{int_id}/envelope/`)
  reaches route 113 through the router on the machine host.

## Validation

Writable project fields (create and PATCH): `name`, `platform`, `allowed_origins`, `rate_limit_per_min`,
`retention_d`, `storage_budget_mb`, `max_issues`, `paused`, `muted_until_ms`, `scrub_enabled`, `ip_mode`,
`keep_email`, `keep_extra`, `alert_include_message`, `min_alert_level`, `alert_envs`. Any other key (`int_id`,
`public_key`, `stored_bytes`, `dropped`, …) → 400 `bad_request`.

- **S4-VAL-1** `name` by the Stage 0 name rule, required on create; `platform`, `ip_mode`, `min_alert_level` in
  their lists; `rate_limit_per_min` 1–600; `retention_d` 1–90; `storage_budget_mb` 10–1024; `max_issues`
  10–10000; booleans as JSON booleans; `muted_until_ms` `null` or an integer ≥ 0 (a past time means not muted).
- **S4-VAL-2** `allowed_origins`: at most 20 distinct entries, each `http` or `https` scheme with a host and an
  optional port, no user info, path (other than empty), query or fragment, at most 255 bytes; stored lower-cased
  with the default port removed, so `HTTPS://Example.com:443` and `https://example.com` are duplicates (400).
- **S4-VAL-3** `alert_envs`: at most 10 distinct strings of 1–64 bytes without control characters.
- **S4-VAL-4** Issue PATCH body `{status, in_next_release?, ignore_for_s?, ignore_count?}`: `status` required, one
  of `unresolved`, `resolved`, `ignored`. `resolved`: `in_next_release` true sets `resolved_in_release` to the
  issue's `last_release` (an issue without a release → 400 `validation` on `in_next_release`), false or absent
  sets it NULL; `resolved_ms` = now. `ignored`: `ignore_for_s` 60–2 592 000 sets `ignored_until_ms` = now + it;
  `ignore_count` 1–1 000 000 sets `ignore_until_count` = `event_count` + it; both may be given (the first reached
  ends the ignore); neither = until changed by hand. `unresolved` clears the resolve and ignore fields. A field
  that does not belong to the given status → 400 `validation`.
- **S4-VAL-5** Bulk body `{ids, action}`: `ids` 1–100 distinct issue ids, `action` `resolve`, `ignore` (no end),
  `unresolve` or `delete`. Any id not an issue of a live project of this workspace → 404 `not_found` and nothing
  changes.

## Route details

- **S4-API-3** Project list: live projects (no `deleted_ms`) of the workspace ordered by name, id; Stage 0 paging.
- **S4-API-4** Project create, in one transaction: quota `error_projects` against the count of live projects
  (`S1-QTA-1`, 409 `quota_exceeded`), `int_id` from `counters.Next("error_project_int_id")`, a new `public_key` (16
  random bytes, hex), a new sealed `user_hash_key` (`S4-DB-6`), the row, the audit entry. A rolled-back create may
  leave a gap in `int_id`; an `int_id` is never issued twice, including after a delete or a restore (Stage 0
  `AdvanceAfterRestore`).
- **S4-API-5** Project get: `ProjectDetail` with `usage.events` = the count of the project's stored events,
  `usage.issues` and `usage.unresolved` the counts of its issues, and `usage.hub_full` true while the events of all
  projects together are within 1 MiB of the hub's 1 GiB (`S4-STO-2`), without the total: it covers other workspaces.
- **S4-API-6** Project PATCH: validation as above; the audit entry lists the changed field names, and for
  `scrub_enabled`, `ip_mode`, `keep_email`, `keep_extra` and `alert_include_message` also `{from, to}` (audit
  catalog below). A change of `rate_limit_per_min` resets the project's bucket (`S4-ING-6`).
- **S4-API-7** Rotate key: a new `public_key` in one transaction; from its commit the old key gets 403 on every
  ingest route, and an envelope that passed the authenticator with the old key and has not yet begun its
  transaction writes nothing (`S4-ISS-1`).
- **S4-API-8** Issue list: query `project` (an id; optional, default all live projects of the workspace), `status`
  (`unresolved` default, `resolved`, `ignored`, `all`), `level`, `environment` (an issue whose `environments`
  contains it), `release` (`S24-REL-5`), `q` (1–100 bytes; case-insensitive for ASCII, a substring of `title` or `culprit`, with `%` and `_`
  matched literally); order `last_seen_ms` descending, then `id` descending; Stage 0 paging. Unknown parameter
  values → 400 `bad_request`; a project of another workspace → 404. Route option `httpx.Deadline(5 s)`, 503 `busy`
  when it runs out.
- **S4-API-9** Issue get, PATCH, delete and the event routes: an issue of another workspace, of a deleted project or
  unknown → 404, identical bodies.
- **S4-API-10** Events: the issue's stored events ordered `ts_ms` descending, then `id` descending; Stage 0
  paging. Event detail: looked up by `(project of the issue, eventId)`, and the row's `issue_id` must equal the
  path's issue, else 404; the same SDK event id in two projects never crosses.
- **S4-API-11** Histogram: `hours` 1–720, default 24; one bucket per hour from the hour containing now −
  (`hours` − 1) h up to the current hour, oldest first, `n` 0 where no row exists; `step_s` 3600; `ts_ms` the
  bucket starts.
- **S4-API-12** Bulk: one transaction; each issue changes as the PATCH with that status would (`ignore` with no
  end) and gets its own audit row; `updated` = the number of issues whose status changed. `delete` removes each issue
  as route 126 does, with its `error_issue.delete` row, and `updated` counts them; a repeated request finds none of
  them → 404. It is the way back after a flood of junk fingerprints filled `max_issues` (`S4-ISS-3`), so the SPA sends
  a larger selection in parts of 100.
- **S4-API-14** Project list items are `ProjectDetail`: each carries the `usage` route 118 returns for that project
  (added 2026-12-12 so the errors list sends one request instead of one per project).
- **S4-API-15** `last_event_ms` is the receipt time of the project's last counted event (`S4-ISS-8`), `null` when it
  never had one, or had no issue left when migration 0030 ran (`S4-DB-7`). It outlives the event, its issue and the
  retention.
- **S4-API-16** Histograms of many projects (route 157): `ids` (comma-separated, 1–50 project ids of this workspace;
  an empty id or more than 50 → 400 `bad_request`; another workspace's, a deleted or an unknown id → 404); each
  project maps to the `Histogram` of its last 24 hours, with the buckets of `S4-API-11`, from
  `error_project_counts_1h`.
- **S4-API-17** The "By project" list shows, per project, a sparkline of route 157 on its own scale from zero, the
  number of events in those 24 hours and the time of the last event. A project without a last event says "No events
  yet" instead; one without events in 24 hours shows a flat line, 0 and its last event. The list loads the sparklines
  of all its projects after each of its own polls, without a second timer, and stays usable when that request fails.
  Below 1024 px the activity moves under the name. `[manual]`

## Rate limits

Own `ratelimit.Limiter` in `errtrack/api`, per user id, 10 per minute, burst 10: `errors.test_event` → 429
`rate_limited` with `Retry-After`. Ingest buckets are in `errtrack` (`S4-ING-6`, `S4-ING-9`).

## Access actions

Registered through `access.RegisterAction`.

| Action | Scope | Allowed | Confirm |
|---|---|---|---|
| `errors.list` | workspace | member | — |
| `errors.manage` | workspace | developer | — |
| `errors.rotate_key`, `errors.delete` | workspace | developer | yes |

## Audit catalog additions

| Action | Target | `meta` keys |
|---|---|---|
| `error_project.create`, `error_project.delete`, `error_project.rotate_key` | error project | `name`, `int_id` |
| `error_project.update` | error project | `fields` (names), and `{from, to}` per privacy field changed |
| `error_issue.update` | error issue | `project_id`, `status{from, to}` |
| `error_issue.delete` | error issue | `project_id` |

- **S4-API-13** Every row above is written on success of its route and never on failure; no meta holds an issue
  title, a culprit, a key or any event content (checked by the canary test).

## Access matrix additions

Added to `internal/hub/access/matrix_test.go` with the Stage 0 actors and rules (`S0-MAT-*` keep holding,
including the suspended and deleted variants).

| # | Route | anon | other | obs | dev | adm | mach |
|---|---|---|---|---|---|---|---|
| 113–115 | ingest without a Sentry key | 401 | 401 | 401 | 401 | 401 | 401 |
| 116, 118, 123, 124, 128–130, 157 | workspace reads | 401 | 404 | 200 | 200 | 403 | 401 |
| 117, 119–122, 125–127 | workspace writes | 401 | 404 | 403 | 2xx | 403 | 401 |

- **S4-MAT-1** Every row above holds for every route it covers; the ingest row also holds with a session cookie
  of each actor (the cookie is never read, `S0-HTTP-18`) and with a valid agent token.
