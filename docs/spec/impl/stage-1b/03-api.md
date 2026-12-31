# Stage 1 Block B — HTTP API

Every Stage 0 convention applies ([`../stage-0/03-api.md`](../stage-0/03-api.md#conventions)): error body, paging,
`Decode` with writable fields only, one `db.Write` per write handler with `Require` and `Audit` inside, workspace
resolution, confirm tokens, request ids. `Member` and `Developer` are workspace roles only (a hub admin who is not
a member gets 403 `not_member`, as in Block A).

## Route catalog

Numbering continues Block A. `{ws}` = workspace slug.

| # | Route | Policy | Confirm [target] | RL | Audit | Success |
|---|---|---|---|---|---|---|
| 78 | `GET /api/watchet/w/{ws}/servers` | Member | — | — | — | 200 page of `Server` |
| 79 | `POST /api/watchet/w/{ws}/servers` | Developer | — | — | `server.create` | 201 `Enrollment` with `server` |
| 80 | `GET /api/watchet/w/{ws}/servers/{id}` | Member | — | — | — | 200 `Server` |
| 81 | `PATCH /api/watchet/w/{ws}/servers/{id}` | Developer | — | — | `server.update` | 200 `Server` |
| 82 | `POST /api/watchet/w/{ws}/servers/{id}/rotate-token` | Developer | `server.rotate_token` [id] | — | `server.rotate_token` | 200 `Enrollment` |
| 83 | `DELETE /api/watchet/w/{ws}/servers/{id}` | Developer | `server.delete` [id] | — | `server.delete` | 204 |
| 84 | `GET /api/watchet/w/{ws}/servers/{id}/commands` | Member | — | — | — | 200 page of `Command` |
| 85 | `POST /api/watchet/w/{ws}/servers/{id}/commands` | Developer | — | `servers.command` | `server.command` | 200 `Command` |
| 86 | `POST /api/watchet/agent/enroll` | Public, machine host | — | `agent_enroll` | `server.enroll` | 200 `{server_id, token, hub_url}` (`agent.env` lines with `Accept: text/plain`) |
| 87 | `GET /api/watchet/agent/ws` | `Machine("agent")`, machine host, `Upgrade()` | — | — | — | 101 |

Settings route 14 gains the writable fields `agent_min_version` (S1-SRV-11) and `retention_commands_d` (1–3650);
both appear in `Settings` and in the `settings.update` audit `fields`. The limits routes 75–76 (Block A) gain the
column `servers` through `quota.Register("servers", 10)`.

## Types

```
Server     {id, name, tags:[…], muted_until_ms, connected, connected_ms, last_seen_ms, agent_version, outdated,
            update_available, update_cmd,
            host_info:{hostname, os, platform, kernel, arch, cpu_model, cores, mem_total, tz}, capabilities:[…],
            token_prefix, token_shared, enrolled, enroll_pending, enroll_expires_ms, created, updated, <registered fields>}
Enrollment {server?: Server, enroll_code, install_cmd, enroll_expires_ms}
Command    {id, name, args, state, timeout_s, redeliver, until_ms, result, error, created, sent_ms, acked_ms,
            last_progress_ms, finished_ms}
```

`enrolled` = a token exists; `enroll_pending` = an unexpired code exists. `token_prefix` is shown to members
(it identifies, it does not authenticate). `token_shared` = two running agents use the token (S1-GW-15).

## Route details

- **S1-API-11** List: `q` matches `name` or `host_info.hostname` case-insensitively (substring, ≤ 80 bytes);
  ordered by `name`, `id`; Stage 0 paging.
- **S1-API-12** Create: writable `name` (required), `tags`; validation as S1-SRV-9; quota → 409
  `quota_exceeded`.
- **S1-API-13** Commands list: newest first by `created`, `id`; filter `state`, unknown value → 400
  `bad_request`; filter `name`, an exact command name (the update status reads `name=agent.update&limit=1`),
  longer than 64 bytes → 400 `bad_request`. `result` returned as stored (redacted text only).
- **S1-API-14** Command run (debug): body `{name, args}`; only `agent.info` is accepted, any other name →
  `validation` `not_allowed`. `Call` with timeout 30 s and no redelivery; agent offline → 503 `agent_offline`
  (`{"message":"agent offline"}`); no final state within 30 s → 504 `agent_timeout` with the command id in
  `details`; otherwise 200 with the `Command`. Rate limit `servers.command`: 10 per minute per user, burst 10 →
  429 with `Retry-After`.
- **S1-API-15** Enroll: body over 4 KiB → 413; unknown fields → 400 `bad_request`; behaviour S1-SRV-3. The
  response carries `Cache-Control: no-store`. A request on the UI host when the machine host differs → 421 (Stage
  0 host rules). An optional `hub_url` of another origin → 409 `{code: "hub_url_mismatch", message, hub_url,
  request_id}` with the machine URL, the code unspent; `Accept: text/plain` → `agent.env` lines (S1-SRV-3).
- **S1-API-16** Every id in a path that belongs to another workspace → 404 `not_found`, identical to an unknown
  id; the command run and commands list check the server's workspace before any agent I/O.
- **S1-API-17** Rotate and create responses carry `Cache-Control: no-store`; the code appears in no other
  response, in no log line and in no audit meta.

## Access actions

Registered through `access.RegisterAction`.

| Action | Scope | Allowed | Confirm |
|---|---|---|---|
| `server.list` | workspace | member | — |
| `server.manage`, `server.command` | workspace | developer | — |
| `server.rotate_token`, `server.delete` | workspace | developer | yes |

## Audit catalog additions

| Action | Scope | Target | `meta` keys |
|---|---|---|---|
| `server.create`, `server.delete` | ws | server | `name` |
| `server.update` | ws | server | `fields` (names only) |
| `server.rotate_token` | ws | server | `token_gen` (the new value) |
| `server.enroll` (actor `agent:<server_id>`) | ws | server | `hostname`, `token_gen` |
| `server.command` | ws | server | `name`, `command_id` |

- **S1-API-18** Every row above is written on success of its route and never on failure; none contains a token,
  code or hash (canary test).

## Access matrix additions

Added to `internal/hub/access/matrix_test.go` with the Stage 0 actors and rules (`S0-MAT-*` keep holding,
including the suspended and deleted variants). `mach` here is an agent token of a server in W.

| # | Route | anon | other | obs | dev | adm | mach |
|---|---|---|---|---|---|---|---|
| 78, 80, 84 | workspace reads | 401 | 404 | 200 | 200 | 403 | 401 |
| 79, 81–83, 85 | workspace writes | 401 | 404 | 403 | 2xx | 403 | 401 |
| 86 | enroll (bad code) | 403 | 403 | 403 | 403 | 403 | 403 |
| 87 | agent WebSocket (plain GET without upgrade headers) | 401 | 401 | 401 | 401 | 401 | 4xx¹ |

¹ Authentication passed, the upgrade check refused the request: any 4xx except 401 and 403, as the WebSocket
library answers it. A real upgrade by `mach` → 101 (S1-GW-3).

- **S1-MAT-3** Every row above holds for every route it covers.
- **S1-MAT-4** Isolation: a server of W2 under W's routes → 404; an agent of W whose command result carries the id
  of a W2 server's command → `error{bad_message}` and nothing changes; a token of W's server never authenticates
  a request that names W2 (AuthenticateHTTP returns the token's own peer only).
