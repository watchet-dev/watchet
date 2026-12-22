# Stage 1 Block A — HTTP API

Every Stage 0 convention applies ([`../stage-0/03-api.md`](../stage-0/03-api.md#conventions)): error body, paging,
`Decode` with writable fields only, one `db.Write` per write handler with `Require` and `Audit` inside, workspace
resolution, confirm tokens, request ids. Policies: `Member` and `Developer` are workspace roles only (a hub admin
who is not a member gets 403 `not_member`: alert contents are workspace data, O-11); `Admin` = hub admin.

## Route catalog

Numbering continues Stage 0. `{ws}` = workspace slug; `…/hub/…` routes act on hub-level rows (`workspace_id`
NULL).

| # | Route | Policy | Confirm [target] | RL | Audit | Success |
|---|---|---|---|---|---|---|
| 44 | `GET /api/watchet/w/{ws}/channels` | Member | — | — | — | 200 page of `Channel` |
| 45 | `POST /api/watchet/w/{ws}/channels` | Developer | — | — | `channel.create` | 201 `Channel` |
| 46 | `GET /api/watchet/w/{ws}/channels/{id}` | Member | — | — | — | 200 `Channel` |
| 47 | `PATCH /api/watchet/w/{ws}/channels/{id}` | Developer | — | — | `channel.update` | 200 `Channel` |
| 48 | `DELETE /api/watchet/w/{ws}/channels/{id}` | Developer | — | — | `channel.delete` | 204 |
| 49 | `POST /api/watchet/w/{ws}/channels/{id}/test` | Developer | — | `channels.test` | — | 200 `{ok, error?}` |
| 50 | `GET /api/watchet/w/{ws}/alert-rules` | Member | — | — | — | 200 page of `Rule` |
| 51 | `POST /api/watchet/w/{ws}/alert-rules` | Developer | — | — | `rule.create` | 201 `Rule` |
| 52 | `GET /api/watchet/w/{ws}/alert-rules/{id}` | Member | — | — | — | 200 `Rule` |
| 53 | `PATCH /api/watchet/w/{ws}/alert-rules/{id}` | Developer | — | — | `rule.update` | 200 `Rule` |
| 54 | `DELETE /api/watchet/w/{ws}/alert-rules/{id}` | Developer | — | — | `rule.delete` | 204 |
| 55 | `GET /api/watchet/w/{ws}/incidents` | Member | — | — | — | 200 page of `Incident` |
| 56 | `GET /api/watchet/w/{ws}/incidents/{id}` | Member | — | — | — | 200 `Incident` |
| 57 | `POST /api/watchet/w/{ws}/incidents/{id}/ack` | Developer | — | — | `incident.ack` | 200 `{id, acked:true}` |
| 58 | `GET /api/watchet/w/{ws}/notifications` | Member | — | — | — | 200 page of `Delivery` |
| 59 | `GET /api/watchet/w/{ws}/dashboard/summary` | Member | — | — | — | 200 `Summary` |
| 60–74 | routes 44–58 under `/api/watchet/hub/` instead of `/api/watchet/w/{ws}/` | Admin | as 44–58 | as 44–58 | as 44–58 | as 44–58 |
| 75 | `GET /api/watchet/workspaces/{id}/limits` | Admin | — | — | — | 200 `Limits` |
| 76 | `PATCH /api/watchet/workspaces/{id}/limits` | Admin | `workspace.limits` [id] | — | `workspace.limits` | 200 `Limits` |
| 77 | `GET /api/watchet/hub/netcheck` | Admin | — | — | — | 200 `NetStatus` |

Settings route 14 gains the writable fields `netcheck_targets` (S1-NET-4) and `retention_notifications_d`
(1–3650); both appear in `Settings` and in the `settings.update` audit `fields`. A change of
`netcheck_targets` needs a confirmation (S1-NET-5).

## Types

```
Channel  {id, name, type, enabled, is_default, config, last_status, last_error, last_sent_ms, created_by, created, updated}
         created_by = user id or null (S0-MEM-6)
         config (telegram) = {bot_token: masked, chat_id: string}
Rule     {id, name, kind, target_type, target_id, threshold, duration_s, repeat_s, enabled, global, mandatory,
          channel_ids:[…], created, updated}
Incident {id, source_type, source_id, detail_id, source_name, kind, rule_id, severity, state, point, cause,
          last_reason, url, value, started_ms, resolved_ms, last_seen_ms, event_count, acked}
Delivery {id, incident_id, channel_id, event, state, ok, error, attempts, next_attempt_ms, sent_ms, title,
          created}
Summary  {problems:[{incident_id, source_type, source_id, name, kind, severity, started_ms, reason, url}],
          recent:[Delivery], notices:[…], workspace:{allow_private_targets, limits:{channels}},
          usage:{channels}, <key>: …}
Limits   {workspace_id, allow_private_targets, limits:{channels}}
NetStatus {online, online_for_s, checked_ms, targets:[{target, ok, error}]}
```

## Route details

- **S1-API-1** Channel masking: `bot_token` is returned as `secrets.Mask` output (never more than the last 4
  characters); for an observer `chat_id` is masked the same way. No response, log line or audit meta ever holds a
  full token.
- **S1-API-2** Channel create: writable `name`, `type`, `enabled` (default true), `is_default` (default true),
  `config`. `type` other than `telegram` → `validation` `not_allowed`. Quota `channels` is checked in the
  transaction (S1-QTA-1). Config validated per type (S1-TG-1).
- **S1-API-3** Channel PATCH: writable `name`, `enabled`, `is_default`, `config`; `type` → 400 `bad_request`
  (unknown field). `config` keys present replace the stored ones; keys omitted keep the stored value, so a client
  never has to send the token back; a masked value sent back → `validation` `invalid`.
- **S1-API-4** Rule create = a per-target override: writable `name`, `kind`, `target_type`, `target_id` (required,
  non-empty), `threshold`, `duration_s`, `repeat_s`, `enabled`, `channel_ids`. The kind must be registered with
  that source type and not hub-level (hub routes: hub-level only); duplicate key → 409 `rule_exists`. `target_id`
  must exist in this workspace — checked by the source type's `SourceResolver` (a `Exists(ctx, q, wsID, id)
  (bool, error)` method added to the interface; nil resolver → any target refused) inside the transaction; absent
  or another workspace's → 404. Every channel id must be a channel of the same workspace, else 404.
- **S1-API-5** Rule PATCH: writable `name`, `threshold`, `duration_s`, `repeat_s`, `enabled`, `channel_ids`
  (replaces the set). `enabled=false` on a `Mandatory` kind → 409 `rule_mandatory`. DELETE of a global rule →
  409 `rule_global`. The rule dialog of the SPA, for a create too, shows the threshold by the kind (`cpu`, `mem`,
  `swap`, `disk`, `load`), whatever value is stored, and refuses an empty threshold or duration instead of sending 0,
  and a threshold the evaluator skips (0 or less, or over 100 for a percentage).
- **S1-API-6** Incident list filters `state`, `source_type`, `source_id`, `kind`; newest first by `started_ms`,
  `id`; unknown filter value → 400 `bad_request`. Ack is idempotent (a second ack → 200, no second audit row).
- **S1-API-7** Delivery list filters `incident`, `channel`, `event`, `ok` (`true|false`); newest first; `body` is
  not returned.
- **S1-API-8** Limits PATCH: writable `allow_private_targets`, `limits` (an object of registered columns only;
  unknown column → `validation`). After commit an `allow_private_targets` change calls `egress.Invalidate`.
- **S1-API-9** Every id in a path or body that belongs to another workspace, or a hub-level row on a workspace
  route (and the reverse), → 404 `not_found`, identical to an unknown id.

## Access actions

Registered through `access.RegisterAction`.

| Action | Scope | Allowed | Confirm |
|---|---|---|---|
| `channel.list`, `rule.list`, `incident.list`, `notification.list`, `dashboard.read` | workspace | member | — |
| `channel.manage`, `channel.test`, `rule.manage`, `incident.ack` | workspace | developer | — |
| `hub_alerts.read`, `hub_alerts.manage`, `netcheck.read`, `workspace.limits_read` | hub | admin | — |
| `workspace.limits` | hub | admin | yes |

## Audit catalog additions

| Action | Scope | Target | `meta` keys |
|---|---|---|---|
| `channel.create`, `channel.delete` | ws or hub | channel | `name`, `type` |
| `channel.update` | ws or hub | channel | `fields` (names only; `config` listed as `config`, never its values) |
| `rule.create`, `rule.delete` | ws or hub | rule | `kind`, `target_type`, `target_id` |
| `rule.update` | ws or hub | rule | `fields`, `enabled{from,to}` when it changed |
| `incident.ack` | ws or hub | incident | `kind` |
| `workspace.limits` | ws | workspace | `fields`, `allow_private_targets{from,to}`, `limits{<col>{from,to}}` |
| `workspace.purged` (system) | ws | workspace | `rows` |

- **S1-API-10** Every row above is written on success of its route (or the purge) and never on failure; the
  `channel.*` entries contain no config value (checked by the canary test).

## Access matrix additions

Added to `internal/hub/access/matrix_test.go` with the Stage 0 actors and rules (`S0-MAT-*` keep holding,
including the suspended and deleted variants).

| # | Route | anon | other | obs | dev | adm | mach |
|---|---|---|---|---|---|---|---|
| 44, 46, 50, 52, 55, 56, 58, 59 | workspace reads | 401 | 404 | 200 | 200 | 403 | 401 |
| 45, 47–49, 51, 53, 54, 57 | workspace writes | 401 | 404 | 403 | 2xx | 403 | 401 |
| 60–77 | hub-level alerting, limits, netcheck | 401 | 403 | 403 | 403 | 2xx | 401 |

- **S1-MAT-1** Every row above holds for every route it covers.
- **S1-MAT-2** Routing isolation: with channels in W and W2 and default routing, an incident of W queues rows only
  for W's channels, a hub incident only for hub channels; a rule of W given a channel id of W2 → 404.
