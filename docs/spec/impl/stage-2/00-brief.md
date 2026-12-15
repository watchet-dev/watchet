# Stage 2 Sites — implementation brief

You are implementing the backend of Stage 2 of watchet: site uptime checks and SSL certificate checks. That is
the sites module with its store, HTTP and TLS probes, the per-site state machine, the scheduler, the batched result
writer, hourly rollups and retention, the alert kinds and source resolvers for sites and SSL targets, the dashboard
keys, the routes, and the small egress additions the probes need. Together with Stage 0 and Stage 1 Block A it is
release v0.1. This brief is your entry point. Read it fully before writing anything.

Stage 0 and Stage 1 (Blocks A and B) are built and merged; this stage builds on them and changes none of their
contracts except the additions listed under "Changes to earlier stages".

## Reading order

1. [`../../../architecture.md`](../../../architecture.md): goal, glossary, canonical values, conventions,
   extension points and owner decisions (O-n).
2. The user guide [`../../../sites.md`](../../../sites.md) for what the feature does for its users, and the "Later"
   section at the end of this brief for what is planned but not built.
3. The Stage 0 implementation spec you build on: [`../stage-0/00-brief.md`](../stage-0/00-brief.md) "Ground rules",
   [`../stage-0/01-architecture.md`](../stage-0/01-architecture.md) "Architecture rules", "Shared package APIs",
   [`../stage-0/02-database.md`](../stage-0/02-database.md) "Migrations", the batcher rules (`S0-DB-15`…`S0-DB-17`),
   [`../stage-0/03-api.md`](../stage-0/03-api.md) "Conventions", "Error codes", "Access action table",
   [`../stage-0/04-security.md`](../stage-0/04-security.md) "Redaction", field encryption,
   [`../stage-0/05-operations.md`](../stage-0/05-operations.md) "Self metrics and system",
   [`../stage-0/06-verification.md`](../stage-0/06-verification.md) "Test levels", "`apptest` harness".
4. Stage 1 Block A, for the packages you register with: [`../stage-1/01-design.md`](../stage-1/01-design.md)
   "Alert engine", "Maintenance", "Outbound HTTP guard", "Network status", "Quotas", "Dashboard";
   [`../stage-1/04-verification.md`](../stage-1/04-verification.md) "Harness additions".
5. This directory, in order:
   - [01-design.md](01-design.md): packages, egress additions, probes, state machine, scheduler, writer, rollups,
     SSL evaluation, alerts, maintenance, wiring;
   - [02-database.md](02-database.md): migration 0007 with full DDL, store rules;
   - [03-api.md](03-api.md): routes, validation, access actions, audit catalog, access matrix;
   - [04-verification.md](04-verification.md): harness additions, acceptance scenarios, NFR proof, evidence,
     reviewer checklist, Definition of Done;
   - [05-work-packages.md](05-work-packages.md): the ordered work packages you execute.

## Scope

**In:** `internal/hub/sites` (store, service, state machine, writer, rollups, uptime maths, alert kinds and
resolvers, quotas, purge, dashboard keys, health component, metrics), `internal/hub/sites/probe` (HTTP and TLS
probes), `internal/hub/sites/schedule` (scheduler), `internal/hub/sites/api` (routes 89–107); the egress additions
`S2-EGR-*`; the self-metrics extension `S2-OBS-1`; migration 0007; acceptance tests, a memtest profile, docs.

**Out:** the SPA (every "UI" section, Playwright e2e, setup wizard step, nav badges, dashboard checklist); domain
expiry over RDAP and the `check_domain` / `domain_*` columns; per-target SSL threshold overrides; multi-location
checks; flapping detection; tag filtering; status pages; bulk actions.

## Owner decisions for this stage

| Date | Decision |
|---|---|
| 2026-11-23 | Thin slice (R-29): v0.1 ships Telegram only; RDAP domain expiry is **(later)**. |
| 2026-12-04 | The frontend is built after the design system is ready; Stage 2 is specified and built backend-only, like Stages 0 and 1. |

## Ground rules

All Stage 0 ground rules apply unchanged ([`../stage-0/00-brief.md`](../stage-0/00-brief.md#ground-rules)), with
`S2-` IDs and `docs/evidence/stage-2.md` in place of the Stage 0 ones. In short: numbered requirements with tests
named by ID, tests first, no unlisted dependencies (Stage 2 needs none beyond the current `go.mod`), never weaken a
check, no secrets in logs or errors, time through `internal/clock`, SQL only in store files, routes only through
`httpx.Router`, stay in scope, one commit per work package, spec files are read-only for you.

Additions for this stage:

1. **Every outbound connection of a check goes through egress** with the site's workspace policy (`S2-EGR-*`).
   No `http.Client{`, `http.Transport{`, `net.Dial`, `tls.Dial` or `net.Dialer{` outside `internal/hub/egress`
   except in `_test.go` files (the Stage 1 reviewer check, now an architecture test `S2-ARCH-1`).
2. **No network I/O while holding a write transaction.** Probes run on scheduler workers; their results enter
   the database only through the result writer (a Stage 0 batcher), and the engine calls run inside that batch
   transaction.
3. **A result changes state only inside the transaction that stores it.** The state machine reads `site_state`
   in the write transaction, never from a cache, so a restart restores exactly what was committed.
4. **Registries freeze at start** as in Stage 1: the sites module registers its kinds, sources, quotas, maintenance
   task, purge hook, dashboard keys, health component, metrics and workspace hooks in `Register`.

## Stop conditions

As in Stage 0: a contradiction, an untestable requirement, a missing dependency/env/table/route, an NFR missed
after reasonable effort, or a security requirement that looks wrong stops that item. Write it under "Questions and
deviations" in `docs/evidence/stage-2.md` with a proposal and continue with the next independent item.

## Changes from the original stage spec

The original product spec of this stage (`docs/spec/stage-2-sites.md`) is in the git history. These
changes were made to it together with this spec; they are listed so a reviewer comparing with older copies
knows they are deliberate.

| # | Change | Why |
|---|---|---|
| 1 | The hub-written display fields (`status`, `status_since`, `last_check_at`, `last_latency_ms`, `last_status_code`, `last_error`) live in `site_state`, written with every result; `sites` holds configuration only, and the API joins the two | one source of truth, no "every 10th check" copy that lags the list |
| 2 | `config_rev` lives on `sites` (bumped by every PATCH) and each result carries the rev it ran with | the edit and the rev bump are one write |
| 3 | `check_domain`, `domain_expires_at`, `domain_error` and the `domain_expiry` kind are not in migration 0007; RDAP adds them | thin slice: no column without a writer |
| 4 | Per-target SSL threshold overrides through `alert_rules.threshold` are **(later)**; v0.1 thresholds are `settings.ssl_warn_d` / `ssl_crit_d` only | the engine has no rule-threshold read API, and one source of truth for v0.1 |
| 5 | `notified_level` is not stored: one message per level comes from the engine's dedupe (`S1-ENG-6`, `S1-ENG-7`) | the engine already guarantees it |
| 6 | Times are `*_ms` Unix milliseconds (`muted_until_ms`, `status_since_ms`, …); `site_checks_1h.ts` stays the hour start in Unix seconds | Stage 0 convention |
| 7 | `paused` is changed only by the pause and resume routes, never by PATCH | pause has its own transition and engine call |
| 8 | A confirm retry follows any counted failed *scheduled* check that leaves the site not `down` (also from `degraded`), never a retry or a check-now | the original stage spec named only `up`/`unknown`; `degraded` needs the same protection against blips |
| 9 | Latency history has its own route `GET sites/{id}/latency?range=` (1h, 24h raw; 7d in 10-minute buckets; 30d, 90d hourly) with down periods; `uptime` returns percentages and daily bars only | one response shape per question, bounded point counts |
| 10 | Days in `uptime` are UTC days | the hub has no display time zone yet |
| 11 | `tls_skip_verify` and `check_ssl` cannot both be on; `check_ssl` defaults to true for https only | a site that skips verification would raise `ssl_invalid` forever |
| 12 | Egress gains `Allows`, `Probe` clients and `DialWorkspace` (`S2-EGR-1`…`3`) and a build-tagged test seam (`S2-EGR-4`); the Stage 1 egress design names them | the probes need a non-following redirect client, an insecure variant and a raw TLS dial under the same policy |
| 13 | Self metrics gain a registration hook (`S2-OBS-1`) for `watchet_check_*` metrics | Stage 0 metrics are a fixed list |
| 14 | Check starts are spaced at least 25 ms apart (`S2-SCH-4`), which is how "20 checks never start in the same 100 ms" is met | a random spread alone cannot guarantee it |
| 15 | A new certificate serial resolves the old certificate's incidents first; `ssl_expiry` is judged only on a verified certificate | the engine dedupes per open incident, not per serial; an unverified certificate proves nothing about renewal |
| 16 | Uptime coverage counts every counted check (scheduled, retry, check-now), each with the interval it ran with (`site_checks.interval_s`) | more evidence of being up; an interval edit must not rewrite history |
| 17 | Check-now returns within the site timeout + 5 s; the list shows 24 h uptime only | the commit wait; a 30-day figure per row per poll is too much work for the Pi |

## Work packages

Execute in order. Details in [05-work-packages.md](05-work-packages.md).

| WP | Delivers |
|---|---|
| 01 | Trace and Makefile setup, migration 0007, stores, golden schema, upgrade fixture |
| 02 | Egress additions and the test seam; metrics hook |
| 03 | HTTP probe: requests, redirects, keyword matcher, error normalization |
| 04 | TLS probe and SSL evaluator with fixture certificates |
| 05 | State machine, result writer, status log, alert kinds and resolvers |
| 06 | Scheduler, confirm retry, netcheck confirm, health component, drift metrics, wiring |
| 07 | Site and SSL write routes: validation, header encryption, SSL target linking, quotas, audit |
| 08 | Read routes, check-now, test draft, uptime maths, sparklines, latency, dashboard keys |
| 09 | Maintenance task (rollup, prune), purge hook, workspace status hooks |
| 10 | Acceptance suite, memtest profile, docs, evidence, Definition of Done |

## Report format

After each work package, in English:

```
WP-NN <title> — done | partial | blocked
IDs covered: S2-…, S2-… (tests seen failing first: yes/no per test file)
Checks: <command> → <last lines of output>
Not done / not verified: …
Deviations and questions: … (also in docs/evidence/stage-2.md)
Commit: <hash> <subject>
```

At the end of the stage: the output of `make verify`, the `[pi]` and `[manual]` items with their state, and every
`//nolint` / `#nosec` you added with its reason.

## Later

- RDAP domain expiry: `sites.check_domain` and `ssl_targets.check_domain` (bool), `domain_expires_at` and
  `domain_error` on the target (not in the v0.1 migration); kind `domain_expiry` (source `ssl`, warning that
  escalates to critical, seeded off). Bootstrap from IANA (cached 7 d), the `expiration` event; warning at
  `domain_warn_d` (30), critical at `domain_crit_d` (7); resolved when the expiry is beyond `domain_warn_d`; an
  RDAP failure sets `domain_error` and raises no alert. Runs every 24 h, through egress with the workspace's
  policy.
- A per-target SSL threshold: an `alert_rules` row with `target_id` and `threshold` = warning days.
- Bulk actions on the sites list.
