# Stage 4 Errors: implementation brief

You are implementing the backend of Stage 4 of watchet: Sentry-compatible error tracking. That is the public ingest
routes (envelope, store, security) with their key auth, admission, decompression and rate limits; the streaming
envelope parser; normalization, PII scrubbing and grouping; the issue lifecycle with regressions, storage budgets,
the flood guard and the trim to 50 events; the `error_new_issue` and `error_regression` alerts with the digest
guard; retention, project delete and workspace purge; the session routes for projects, issues and events; the
dashboard key and self metrics. This brief is your entry point. Read
it fully before writing anything.

Stages 0, 1 (Blocks A and B), 2 and 3 are built and merged. This stage builds on them and changes none of their
contracts except the additions listed under "Changes to earlier stages".

## Reading order

1. [`../../../architecture.md`](../../../architecture.md): goal, glossary, canonical values, conventions,
   extension points and owner decisions (O-n).
2. The user guide [`../../../errors.md`](../../../errors.md) for what the feature does for its users, and the "Later"
   section at the end of this brief for what is planned but not built.
3. The Stage 0 implementation spec you build on: [`../stage-0/00-brief.md`](../stage-0/00-brief.md) "Ground rules",
   [`../stage-0/01-architecture.md`](../stage-0/01-architecture.md) "Architecture rules", "Shared package APIs",
   [`../stage-0/02-database.md`](../stage-0/02-database.md) "Migrations",
   [`../stage-0/03-api.md`](../stage-0/03-api.md) "Router and policies", "Conventions", "Error codes", "Access
   action table", [`../stage-0/04-security.md`](../stage-0/04-security.md) "Keys and the secrets envelope",
   "Redaction", [`../stage-0/05-operations.md`](../stage-0/05-operations.md) "Self metrics and system",
   [`../stage-0/06-verification.md`](../stage-0/06-verification.md) "Test levels", "`apptest` harness".
4. Stage 1 Block A: [`../stage-1/01-design.md`](../stage-1/01-design.md) "Alert engine", "Maintenance", "Quotas",
   "Dashboard".
5. Stages 2 and 3, for patterns this stage repeats (alert sources, maintenance task, purge, self metrics, combined
   load profile): [`../stage-2/01-design.md`](../stage-2/01-design.md) "Alert kinds and sources", "Maintenance,
   purge and lifecycle", "Health and metrics"; [`../stage-3/04-verification.md`](../stage-3/04-verification.md)
   "NFR proof".
6. This directory, in order:
   - [01-design.md](01-design.md): packages, earlier-stage additions, ingest, envelope parser, normalization,
     scrubbing, grouping, issue lifecycle, storage, alerts, maintenance, wiring;
   - [02-database.md](02-database.md): migration 0009 with full DDL, store rules;
   - [03-api.md](03-api.md): ingest routes, session routes, types, validation, access matrix;
   - [04-verification.md](04-verification.md): fixtures and harness additions, acceptance scenarios, NFR proof,
     evidence, reviewer checklist, Definition of Done;
   - [05-work-packages.md](05-work-packages.md): the ordered work packages you execute.

## Scope

**In:** `internal/hub/errtrack` (ingest admission and auth, decoding, envelope parser, normalizer, scrubber,
grouping, issue transaction, storage rules, alert emission, maintenance task, purge, dashboard key, self metrics,
test event), `internal/hub/errtrack/api` (session routes); the router additions `S4-HTTP-*`; migration 0009; the
fixture capture tool `tools/sentrycapture`, the SDK test apps in `test/sdk/` and the captured fixtures in
`internal/hub/errtrack/testdata/sentry/`; acceptance tests, the `errors` memtest profile and the ingest load in the
combined profile; docs.

**Out:** the SPA (every "UI" section, Playwright e2e, snippets as UI); the `error_spike` alert and its job; session
crash counting; envelope-header `dsn` auth (SDK tunnels); Brotli; source maps and artifact bundles, debug files,
symbolication, minidumps; transactions and performance, the sessions UI, replays, profiles, user feedback, cron
check-ins; issue merge, assignment, comments and a query language; regrouping on an algorithm change; Relay outcome
reporting; CSP `/security/` processing (accepted and dropped); several keys per project at once (rotation is immediate);
Node, Python and Go SDK fixtures; per-workspace ingest budgets.

## Owner decisions for this stage

| Date | Decision |
|---|---|
| 2026-11-23 | Thin slice (R-29): Laravel/PHP and browser JS are the supported SDKs; others use the same protocol and are untested **(later)**. |
| 2026-12-06 | Backend only, like Stages 0–3; the SPA is a separate track. |
| 2026-12-06 | Public ingest budgets are settled with the limits the original stage spec already had (per-project rate, global rate, one request in flight per project, per-project and hub-wide storage, issue cap, fallback group) plus bounded side tables and one abuse test (`S4-A5`); per-workspace ingest budgets are not built. |
| 2026-12-06 | No Brotli: `gzip`, `deflate` and identity only, `br` → 415. Brotli support is in the backlog (`docs/todo.md`). |
| 2026-12-06 | `error_spike` (with its 5-minute job) and session crash counting move to **(later)**. |
| 2026-12-06 | Live SDK checks: CI replays captured fixtures; the live run of a small Laravel app and a browser page is a `[manual]` owner check. The test apps are written for this stage (`test/sdk/`). |
| 2026-12-06 | The hub that receives events from production sites is reachable over HTTPS (a reverse proxy in front of it); nothing in this stage changes the hub's network setup. |
| 2026-12-06 | Canonical values stay: retention 30 d, the newest 50 events per issue, flood guard above 100 events per hour per issue. All limits are provisional and may be tuned after real use. |
| 2026-12-21 | Session crash counting is not planned: crash-free rates matter for mobile and desktop apps, not for the sites Watchet serves. `session` and `sessions` items stay dropped. |
| 2026-12-23 | Project activity: the hourly counts and the time of the last event are kept per project (`S4-DB-7`), so deleting an issue or the end of retention changes neither. In the "By project" list each sparkline has its own scale with the number of events next to it, and moves under the name on a phone (`S4-API-17`). |
| 2026-12-25 | Grouping tells framework errors apart and survives frontend builds and page addresses (`S4-GRP-5`…`8`). Existing issues of these kinds regroup once; there is no compatibility with the old fingerprints. |
| 2026-12-25 | A project at its issue limit deletes its oldest resolved issue, or else its oldest ignored one, to make room for a new error (`S4-ISS-9`). Open issues are never deleted. |
| 2026-12-31 | At a full storage budget a project's oldest stored events are deleted to make room for new ones; issues and their counts stay (`S4-STO-2`). |
| 2026-12-31 | Still no Brotli package: the Python snippet turns gzip on, and a refused encoding is counted as a dropped event of the project (`S4-STO-5`). |

## Ground rules

All Stage 0 ground rules apply unchanged ([`../stage-0/00-brief.md`](../stage-0/00-brief.md#ground-rules)), with
`S4-` IDs and `docs/evidence/stage-4.md` in place of the Stage 0 ones. In short: numbered requirements with tests
named by ID, tests first, no unlisted dependencies (Stage 4 needs none beyond the current `go.mod`), never weaken a
check, no secrets in logs or errors, time through `internal/clock`, SQL only in store files, routes only through
`httpx.Router`, stay in scope, one commit per work package, spec files are read-only for you.

Additions for this stage:

1. **Event content is untrusted and private.** No log line, error message, metric label or audit row carries any
   part of an event payload (values, messages, URLs, headers, user data); logs name only the project id, the item
   type and the reason. The canary test (`S4-A4`) checks it.
2. **Nothing is buffered beyond the limits.** Request bodies are read as streams through size-limited readers; an
   item is decoded only after its size is known to be within the limit (`S4-ENV-*`).
3. **One write transaction per envelope**, at low priority (`db.WriteGrowth`). Parsing, normalization, scrubbing and
   grouping happen before it; no network I/O inside it.
4. **Registries freeze at start**: the errors module registers its machine authenticator, source, kinds, quota
   column, maintenance task, purge hook, jobs, dashboard key, actions, rate limits and metrics in `Register`; the
   secrets field goes through `app.RegisterSecrets`, which serve, restore and the key CLI share (`S4-WIRE-1`).

## Stop conditions

As in Stage 0: a contradiction, an untestable requirement, a missing dependency/env/table/route, an NFR missed
after reasonable effort, or a security requirement that looks wrong stops that item. Write it under "Questions and
deviations" in `docs/evidence/stage-4.md` with a proposal and continue with the next independent item. A missed
numeric limit is reported with its measured value and cause, never optimized without the owner's word (all limits
are provisional, owner rule 2026-12-05).

## Changes to earlier stages

Applied to the Stage 0 implementation spec ([`../stage-0/03-api.md`](../stage-0/03-api.md#conventions)) in the
same commit as this spec. Each is an addition; no existing route changes behaviour.

| # | Change | Why |
|---|---|---|
| E1 | Route option `httpx.RawBody()`: the route accepts any `Content-Type`; `S0-HTTP-4` does not apply to it (`S4-HTTP-1`) | SDKs send `application/x-sentry-envelope`, `text/plain` (browser fetch without a preflight) or `application/csp-report` |
| E2 | Route option `httpx.CORS()`, allowed only with a `Machine` policy: the router answers `OPTIONS` on that path with 204 and sets fixed CORS headers on every response of the route, router errors included; `S0-HTTP-9` holds for every other route (`S4-HTTP-2`) | browser SDKs post cross-origin and must read error statuses; session routes can never get CORS |
| E3 | Quota column `error_projects` (`limit_error_projects`, default 5) through `quota.Register` | Stage 1 quota registry, no code change |

## Changes from the original stage spec

The original product spec of this stage (`docs/spec/stage-4-errors.md`) is in the git history. These
changes were made to it together with this spec; they are listed so a reviewer comparing with older copies
knows they are deliberate.

| # | Change | Why |
|---|---|---|
| 1 | Backend only; §4.11 UI and the UI tasks wait for the SPA track | owner, 2026-12-06 |
| 2 | No Brotli: `br` → 415 | owner, 2026-12-06; neither supported SDK sends it |
| 3 | `error_spike`, its 5-minute job, `alert_spike`, `spike_threshold`, `spike_factor`, `last_spike_alert_at`, session crash counting and `crash_count` are **(later)**; `session` and `sessions` items are dropped like other unsupported types | owner, 2026-12-06 |
| 4 | Auth by the envelope header `dsn` is **(later)**; auth is the `X-Sentry-Auth` / `Authorization: Sentry` header or `?sentry_key=` | it is used by SDK tunnels, which are not supported; it also forces reading the body before auth |
| 5 | Error responses use the Stage 0 JSON error body, not `{"detail":…}`; no `X-Sentry-Rate-Limits` header | SDKs read only the status and `Retry-After`; a 429 with `Retry-After` pauses every category |
| 6 | CORS: `Access-Control-Allow-Origin: *` on every ingest response; `allowed_origins` is checked by the auth step, and a request whose `Origin` is outside a non-empty list → 403 | ingest uses no cookies; one fixed header set keeps CORS in the router |
| 7 | Hub-wide ingest limits are constants, not `errors_*` settings columns | fewer moving parts; they change with a release while they are provisional |
| 8 | Project flag `muted` (ingest refused) is `paused`; `muted_until` is `muted_until_ms` (alerts only), as for sites | one meaning per word across features |
| 9 | Per-project toggles `alert_new_issue` and `alert_regression` are alert rule overrides (`target_type` `error_project`), like Stage 3's per-server thresholds; projects keep `min_alert_level` and `alert_envs` | the alert engine already has per-target rules |
| 10 | No per-issue 30-minute throttle: a new-issue alert fires once per issue, and a regression needs a resolve first. The digest guard counts new-issue and regression alerts per project in a fixed 10-minute window: 20 messages, then one summary, then silence until the window ends | the throttle could never trigger; the digest bounds a bad deploy |
| 11 | The event id ledger keeps rows 24 h, not 7 d | bounds the table by the rate limits (`S4-DB-5`); SDKs resend within minutes |
| 12 | `max_open_issues` is `max_issues` and counts issues of every status | resolved issues come back on any event, so they cost the same |
| 13 | Project delete is soft: ingest and routes refuse the project at once; the hourly task deletes its rows in chunks and then the row | a project may hold 50 000 event rows, too many for one route transaction on a Pi |
| 14 | No `slug` on error projects; no `release` filter on the issue list (an issue keeps only its first and last release); the usage route is part of `GET` project | not needed by the backend; fewer routes |
| 15 | User hashes use a random per-project key stored with the secrets envelope, not a key derived from the encryption key | a key rotation would otherwise change every hash and double the user counts |
| 16 | Retention uses the hub's receipt time | the hub clock is monotonic enough; SDK timestamps are clamped but still client data |
| 17 | Writer queue full or disk low → 429 with `Retry-After`, never 5xx | `S4-1` asks for no 5xx under load; SDKs back off on 429 |
| 18 | Integration tests replay captured fixtures; live SDK runs are `[manual]` (`S4-MAN-1`, `S4-MAN-2`) | owner, 2026-12-06; CI needs no PHP, Node or browser |
| 19 | The package is `internal/hub/errtrack`; the 70 % coverage gate (`tools/coverage.sh`) applies to it | a package named `errors` shadows the standard library package in every file that needs both |
| 20 | `S4-7`: the combined Pi load profile gains the ingest load | the profile lists ingest; Stage 3 left it to this stage |

## Work packages

Execute in order. Details in [05-work-packages.md](05-work-packages.md).

| WP | Delivers |
|---|---|
| 01 | Evidence file, Makefile targets, migration 0009, stores, golden schema, upgrade fixture |
| 02 | Router additions; fixture capture tool, SDK test apps, captured fixtures |
| 03 | Ingest routes: auth, admission, decoding, limits, rate limits, responses |
| 04 | Envelope parser and the store and security adapters |
| 05 | Normalizer and scrubber |
| 06 | Grouping |
| 07 | Issue transaction: dedupe, lifecycle, aggregates, budgets, flood guard, trim |
| 08 | Alerts: source, kinds, filters, digest guard |
| 09 | Retention, project delete, workspace purge |
| 10 | Session routes, test event, dashboard key, self metrics, wiring |
| 11 | Acceptance suite, memtest profiles, docs, evidence, Definition of Done |

## Report format

After each work package, in English:

```
WP-NN <title>: done | partial | blocked
IDs covered: S4-…, S4-… (tests seen failing first: yes/no per test file)
Checks: <command> → <last lines of output>
Not done / not verified: …
Deviations and questions: … (also in docs/evidence/stage-4.md)
Commit: <hash> <subject>
```

At the end of the stage: the output of `make verify`, the `[pi]` and `[manual]` items with their state, and every
`//nolint` / `#nosec` you added with its reason.

## Later

- `error_spike` (off by default): the last-hour count of an issue ≥ max(`spike_threshold` 50, `spike_factor` 10 ×
  the average hourly count of the previous 24 h). It is a state: opened when a 5-minute job detects a spike,
  resolved when the last-hour count falls below the threshold; at most one alert per issue per 6 h; Value = the
  last-hour count. Project fields `alert_spike`, `spike_threshold`, `spike_factor`; issue field
  `last_spike_alert_at`.
- Authentication by the envelope header `dsn` (SDK tunnels).
- Python, Go and Node snippets and SDK fixtures (`@sentry/node` 8.x, `sentry-sdk` 2.x, `sentry-go`).
- zstd for stored events.
- An ingest queue: v1 has none; a bounded 256-event queue only if profiling shows the writer blocking.
