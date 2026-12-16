# Stage 1 Platform, Block A — implementation brief

You are implementing the backend of Block A of Stage 1 of watchet: the alert engine, incidents, rules,
notification channels with a durable delivery outbox and Telegram, background maintenance with workspace purge,
the outbound HTTP guard, the hub's network check, per-workspace quotas and the dashboard summary. No feature
measures anything yet; a test-only alert source proves the contracts. This brief is your entry point. Read it
fully before writing anything.

Block B (agent link) is specified later in this directory; nothing here depends on it.

## Reading order

1. [`../../../architecture.md`](../../../architecture.md): goal, glossary, canonical values, conventions,
   extension points and owner decisions (O-n).
2. The user guide [`../../../alerting.md`](../../../alerting.md) for what the feature does for its users, and the
   "Later" section at the end of this brief for what is planned but not built.
3. The Stage 0 implementation spec you build on: [`../stage-0/00-brief.md`](../stage-0/00-brief.md) "Ground rules",
   [`../stage-0/01-architecture.md`](../stage-0/01-architecture.md) "Architecture rules",
   [`../stage-0/03-api.md`](../stage-0/03-api.md) "Conventions", "Error codes", "Access action table",
   [`../stage-0/06-verification.md`](../stage-0/06-verification.md) "Test levels", "`apptest` harness".
4. This directory, in order:
   - [01-design.md](01-design.md): packages and their APIs, the engine rules, delivery, Telegram, maintenance,
     egress, netcheck, quotas, dashboard, wiring;
   - [02-database.md](02-database.md): migration 0005 with full DDL, store rules;
   - [03-api.md](03-api.md): routes, access actions, audit catalog, access matrix;
   - [04-verification.md](04-verification.md): test harness additions, acceptance scenarios, NFR proof,
     evidence, reviewer checklist, Definition of Done;
   - [05-work-packages.md](05-work-packages.md): the ordered work packages you execute.

## Scope

**In:** packages `internal/hub/alerting`, `internal/hub/notify`, `internal/hub/maintenance`,
`internal/hub/egress`, `internal/hub/netcheck`, `internal/hub/quota`, `internal/hub/dashboard`; migration 0005;
their routes; the test-only alert source module; acceptance tests, a memtest profile, docs.

**Out:** the SPA (the screens of `docs/design/app.md`, Playwright e2e); Block B; channel types other than
Telegram (the `Notifier` interface and the `type` column accept them later); SSE; anything that measures sites,
servers, errors or backups.

## Ground rules

All Stage 0 ground rules apply unchanged ([`../stage-0/00-brief.md`](../stage-0/00-brief.md#ground-rules)),
with `S1-` IDs and `docs/evidence/stage-1.md` in place of the Stage 0 ones. In short: numbered requirements with
tests named by ID, tests first, no unlisted dependencies (Block A needs none beyond Stage 0's list), never weaken
a check, no secrets in logs or errors, time through `internal/clock`, SQL only in store files, routes only through
`httpx.Router`, stay in scope, one commit per work package, spec files are read-only for you.

Two additions:

1. **Every engine call runs in the caller's transaction.** No package in Block A opens its own write transaction
   inside a call that receives a `*db.Tx`, and none does network I/O while holding one. Network work starts from
   `tx.AfterCommit` or a job.
2. **Registries freeze at start.** `RegisterKind`, `RegisterSource`, `maintenance.Register`, `RegisterPurge`,
   `dashboard.Register`, `quota.Register` after `Freeze()` return an error, like the Stage 0 registries.

## Stop conditions

As in Stage 0: a contradiction, an untestable requirement, a missing dependency/env/table/route, an NFR missed
after reasonable effort, or a security requirement that looks wrong stops that item. Write it under "Questions" in
`docs/evidence/stage-1.md` with a proposal and continue with the next independent item.

## Changes from the original stage spec

The original product spec of this stage (`docs/spec/stage-1-platform.md`) is in the git history. These
changes were made to it together with this spec; they are listed so a reviewer comparing with older copies
knows they are deliberate.

| # | Change | Why |
|---|---|---|
| 1 | Telegram sends go through the **hub** egress policy, not the workspace's | the Bot API host is fixed by the hub, not chosen by the workspace, so it is no SSRF path; a fake Bot API on loopback becomes testable. Ntfy and webhook (user-chosen URLs) will use the workspace policy |
| 2 | `notifications_log.event` gains `escalated` (severity rose while open) and `summary` (rate-limit overflow) | both were described as "notify" without an event value |
| 3 | `notifications_log.ok` is not stored; the API derives `ok` from `state = 'sent'`; the row id is the `delivery_id` | one source of truth |
| 4 | `workspaces.purged_ms` marks a finished purge | the Stage 0 check `(status = 'deleted') = (purge_at IS NOT NULL)` keeps `purge_at`, so purge needs its own marker |
| 5 | Self-backup restore hook: pending notifications become `skipped` (`restored`) | restoring an old backup must not send stale alerts |
| 6 | Dashboard summary adds `notices` (mandatory notices without a channel) and `workspace` (`allow_private_targets`, `limits`) | members see the admin's limits without changing Stage 0 routes |
| 7 | Routes `GET /api/watchet/workspaces/{id}/limits` and `GET /api/watchet/hub/netcheck` | the admin needs to read what they set; the admin page shows the network state |
| 8 | Times are stored as Unix milliseconds in `*_ms` columns | Stage 0 convention |
| 9 | `SourceResolver` gains `Exists(ctx, q, workspaceID, sourceID) (bool, error)` | a per-target rule must name a target of its own workspace, and only the source type knows its table |
| 10 | `make verify` enforces trace for `VERIFY_REQUIRED` (`S0-` plus the prefixes in `IMPLEMENTED`); `S1-` joins it at the Block A Definition of Done | `main` stays green while the stage is built |

## Work packages

Execute in order. Details in [05-work-packages.md](05-work-packages.md).

| WP | Delivers |
|---|---|
| 01 | Trace and Makefile setup, migration 0005, stores, golden schema |
| 02 | `egress`: dialer guard, clients per policy, hub addresses |
| 03 | `netcheck`: probe loop, API, health component, route |
| 04 | `alerting`: registries, seeding, engine core |
| 05 | `notify`: outbox sender, Telegram, test send |
| 06 | `maintenance`: hourly run, prune, purge, PRAGMAs, restore hook; `hub_health` job |
| 07 | `quota`: limits, limits routes, action rate limits |
| 08 | Routes: channels, rules, incidents, notifications, hub-level variants; audit; access matrix |
| 09 | `dashboard`: registry and summary |
| 10 | Test alert source, acceptance suite, memtest profile, docs, evidence, Definition of Done |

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

At the end of Block A: the output of `make verify`, the `[pi]` and `[manual]` items with their state, and every
`//nolint` / `#nosec` you added with its reason.

## Product rules

- If the database is not writable, an incident cannot be stored: the engine sends to the hub channels directly
  (no log row) and the Stage 0 heartbeat stops.
- Observers get alerts through the workspace's channels (for example a Telegram group); personal channels are
  **(later)**.

## Later

- Channels ntfy, webhook and email behind the same `Notifier` interface; `notification_channels.type` already
  names them. Config: ntfy `{url, topic, token?, priority?}`; webhook `{url, method=POST, headers?, secret?}`;
  email `{to[]}` through hub SMTP settings.
- ntfy: POST to `url/topic`, `Priority` 5 critical / 3 warning / 2 resolved, `Tags`, `Click: URL`.
- Webhook JSON v1: `{"version":1,"event":"incident.opened|incident.resolved|incident.reminder|incident.point|test",
  "severity","title","body","url","source":{"type","id","name"},"incident":{"id","kind","started_at",
  "resolved_at","duration_s"},"delivery_id","sent_at"}`, body signed `X-Watchet-Signature: sha256=HMAC(secret,
  body)`; `delivery_id` (the outbox row's ULID) also goes in `X-Watchet-Delivery`, so receivers can dedupe. The
  schema is documented in `docs/` when built.
- Email: `net/smtp` with hub SMTP settings, plain text and HTML.
- SSE instead of polling (O-15).
- A client-owned storage endpoint with its probe goes through egress with the workspace's policy, like every
  other workspace connection. Domain lookups (Stage 12) serve every workspace and use the restricted policy.
- Not planned: quiet hours, digests, flapping detection.
