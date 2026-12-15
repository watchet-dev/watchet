# Stage 1 Platform, Block B — implementation brief

You are implementing the backend of Block B of Stage 1 of watchet: the agent link. That is the shared protocol
package, the hub's server identity with enrollment and token rotation, the WebSocket gateway, the command
framework, the agent binary skeleton (connection, commands, spool, modules), the install script and the
maintenance task for commands. No module measures anything yet: the platform command `agent.info` and a
test-only agent module prove the contracts. This brief is your entry point. Read it fully before writing anything.

Block A (alerting and background) is built and merged; this block builds on it and changes none of its
contracts.

## Reading order

1. [`../../../architecture.md`](../../../architecture.md): goal, glossary, canonical values, conventions,
   extension points and owner decisions (O-n).
2. The user guide [`../../../agent.md`](../../../agent.md) for what the feature does for its users.
3. The Stage 0 implementation spec you build on: [`../stage-0/00-brief.md`](../stage-0/00-brief.md) "Ground rules",
   [`../stage-0/01-architecture.md`](../stage-0/01-architecture.md) "Architecture rules",
   [`../stage-0/03-api.md`](../stage-0/03-api.md) "Conventions", "Error codes", "Access action table",
   [`../stage-0/04-security.md`](../stage-0/04-security.md) "Token formats", "Redaction",
   [`../stage-0/05-operations.md`](../stage-0/05-operations.md) "Agent binaries",
   [`../stage-0/06-verification.md`](../stage-0/06-verification.md) "Test levels", "`apptest` harness".
4. Block A, for the packages you register with: [`../stage-1/01-design.md`](../stage-1/01-design.md) "Alert
   engine" (registries, `ResolveAll`), "Maintenance", "Quotas".
5. This directory, in order:
   - [01-design.md](01-design.md): protocol, gateway, command framework, servers and enrollment, agent, install
     script, wiring;
   - [02-database.md](02-database.md): migration 0006 with full DDL, store rules;
   - [03-api.md](03-api.md): routes, access actions, audit catalog, access matrix;
   - [04-verification.md](04-verification.md): harness additions, acceptance scenarios, NFR proof, evidence,
     reviewer checklist, Definition of Done;
   - [05-work-packages.md](05-work-packages.md): the ordered work packages you execute.

## Scope

**In:** `internal/proto`; `internal/hub/servers` (identity, enrollment, rotation, delete, purge hooks, field
registry, source type `server`, quota `servers`); `internal/hub/gateway` (WebSocket endpoint, sessions,
registries, `Peer`, `AuthenticateHTTP`/`Revoke`, `Dispatcher`, `agent_commands`, maintenance task `agent`);
`cmd/agent` and `internal/agent/{config,conn,cmd,spool,module,enroll}`; the `install-agent.sh` template and
its route; migration 0006; routes 78–88; acceptance tests, memtest profiles, docs.

**Out:** the SPA (every "UI" section, Playwright e2e); metrics, Docker state, backups (Stages 3 and 5); agent
self-update (`agent.update` stays a reserved name); signed agent releases (deferred, see
"Owner decisions"); the compatibility run against a previous release (no release has a predecessor yet: the
harness is built, the run starts with the first release that has one).

## Owner decisions for this block

| Date | Decision |
|---|---|
| 2026-11-30 | The first live agent runs on the reference Pi that hosts the hub. |
| 2026-12-03 | **Signed releases deferred.** No release signing in Block B. The installer keeps the SHA-256 check and prints that it proves transfer integrity only. Signed releases come later. |
| 2026-12-03 | **Plain transport rule.** The agent and the installer accept `ws://` / `http://` without any flag only when the hub URL's host passes the rule the hub already uses for its own plain-http URLs (`plainHTTPHost` in `internal/hub/app/config.go`: `localhost`, a loopback, private or Tailscale `100.64.0.0/10` address, or a `*.ts.net` name). Any other host needs `wss://` / `https://`. There is no `--insecure` flag. |

## Ground rules

All Stage 0 ground rules apply unchanged ([`../stage-0/00-brief.md`](../stage-0/00-brief.md#ground-rules)), with
`S1-` IDs and `docs/evidence/stage-1.md` in place of the Stage 0 ones. In short: numbered requirements with tests
named by ID, tests first, no unlisted dependencies, never weaken a check, no secrets in logs or errors, time
through `internal/clock` (hub and agent), SQL only in store files, routes only through `httpx.Router`, stay in
scope, one commit per work package, spec files are read-only for you.

Additions for this block:

1. **One new dependency: `github.com/coder/websocket`**, the newest release that is at least two weeks old, used
   only in `internal/hub/gateway` and `internal/agent/conn` (a `depguard` rule enforces both places). Add its line
   to `docs/deps.md`. The allowed list for this block is in [01-design.md](01-design.md#dependencies); any other
   module is a stop condition.
2. **The agent imports nothing under `internal/hub/`** (Stage 0 `depguard` rule and `S0-ARCH-10`). Code both
   sides need lives in `internal/proto` (wire types, the plain transport rule) or `internal/redact`.
3. **Agent data is written only in the transaction that acks it.** No handler acks before its commit (O-8), and
   no handler trusts a server id from a message body: identity comes from the `Peer`.
4. **No network I/O while holding a write transaction**, as in Block A. Sends to an agent start after commit.
5. **Registries freeze at start**: gateway `OnMessage`, `OnReport`, `RegisterConfig`, `OnConnect`, `Dispatcher`
   `OnResult`/`OnProgress`, `servers.RegisterFields`, `servers.RegisterPurge`, the agent's command and module
   registries. A registration after `Freeze()` (hub) or after `run` started (agent) returns an error.

## Stop conditions

As in Stage 0: a contradiction, an untestable requirement, a missing dependency/env/table/route, an NFR missed
after reasonable effort, or a security requirement that looks wrong stops that item. Write it under "Questions and
deviations" in `docs/evidence/stage-1.md` with a proposal and continue with the next independent item.

## Changes from the original stage spec

The original product spec of this stage (`docs/spec/stage-1-platform.md`) is in the git history. These
changes were made to it together with this spec; they are listed so a reviewer comparing with older copies
knows they are deliberate.

| # | Change | Why |
|---|---|---|
| 1 | Agent token `wta_<43>`, enrollment code `wte_<43>` (32 random bytes each), replacing `wt_agt_…` and "128 random bits" | Stage 0 token formats and redaction recognise only `lk<letter>_` + 43 chars (`S0-TOK-1`, `S0-RED-1`) |
| 2 | Plain `ws://`/`http://` by the hub's plain-http host rule, no `--insecure` flag; `--ca-file` stays | owner, 2026-12-03 (a hub inside a tailnet runs on plain http) |
| 3 | Signed agent releases deferred | owner, 2026-12-03 |
| 4 | Times stored as `*_ms` Unix milliseconds; `servers.tags` is a JSON array of at most 10 tags | Stage 0 convention; a bound for every column |
| 5 | The install script is served by `agentdist` at `GET /install-agent.sh` on the machine host; without the `agents` build tag it answers 404 like `/dl/agent/*` (Stage 8 moved the script into each GitHub release) | the script embeds the checksums only that build has |
| 6 | Server delete purge hooks run inside the delete transaction and do SQLite work only; long work (Stage 5 archiving) is queued, not done inline | one transaction per route; no network I/O inside it |
| 7 | `agent_commands.args` and `result` capped at 64 KiB each; `error` at 500 bytes | a bound for every column; the frame budget is 512 KB |
| 8 | Workspace purge (Block A `S1-MNT-4`) removes the workspace's servers through `servers.RegisterPurge` hooks and a maintenance purge hook `servers` | a deleted workspace must not keep agent tokens alive |
| 9 | The hub answers an `agent.info` call from route 85 synchronously with a 30 s cap; the route returns 504 `agent_timeout` when the agent does not finish in time | a debug route must not hold a request forever |
| 10 | `Revoke(serverID, reason)` instead of `Revoke(serverID)`; `OnReport` handlers also get the report's envelope id | the close code (4003/4005) is known to the caller after the row is gone; report handlers must be idempotent by id |
| 11 | The enroll route is `Public` on the machine host with its own rate limiter, not `Machine(enroll)` | the code in the body is the only credential; no header authenticator exists for it |
| 12 | `servers` gains `session_id`, `connected_ms`, `enrolled_ms`; Stage 0 `access.Principal` gains `Agent` | a replaced session must not mark its successor offline; machine routes need the peer |

## Work packages

Execute in order. Details in [05-work-packages.md](05-work-packages.md).

| WP | Delivers |
|---|---|
| 01 | Trace and Makefile setup, migration 0006, stores, golden schema, `internal/proto` |
| 02 | `servers`: create, enroll, rotate, delete, field and purge registries, source type, quota, restore hook |
| 03 | `gateway`: endpoint, handshake, sessions, limits, registries, `Peer` re-check, `Revoke`, config push |
| 04 | Command framework on the hub: `Dispatcher`, `agent_commands`, timers, redelivery, maintenance task `agent` |
| 05 | Agent skeleton: CLI, config, `conn`, module registry, `enroll` |
| 06 | Agent `cmd` (dedupe, journal, `Recovery`), `spool`, `agent.info`, reports |
| 07 | `install-agent.sh`, its route, `uninstall`, container test |
| 08 | Routes 78–88, audit, access matrix |
| 09 | Acceptance suite, memtest profiles, size gate, docs, evidence, Definition of Done |

## Report format

After each work package, in English:

```
WP-NN <title> — done | partial | blocked
IDs covered: S1-…, S1-… (tests seen failing first: yes/no per test file)
Checks: <command> → <last lines of output>
Not done / not verified: …
Deviations and questions: … (also in docs/evidence/stage-1.md)
Commit: <hash> <subject>
```

At the end of Block B: the output of `make verify`, the `[pi]` and `[manual]` items with their state, and every
`//nolint` / `#nosec` you added with its reason.

## Product rules

- A server belongs to its workspace for life; moving it means deleting it and enrolling it again.
- Rerunning the install command re-enrolls the server and keeps everything else.
- After a server or workspace write commits, the route calls `PushConfig`.
- Collection intervals and similar settings come only from the hub's config; a module may add its own env or
  flags.
- Over `ws://` the agent refuses config sections marked as carrying secrets (none today: the repository password
  never leaves the server, O-19).
