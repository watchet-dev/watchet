# Architecture

Watchet is self-hosted, low-memory monitoring for one developer's sites and servers and those of a few clients:
uptime checks, SSL expiry, server metrics history, Sentry-compatible error tracking, database backups and
notifications. This file holds what applies everywhere: goal, glossary, the shape of the hub, canonical values,
conventions, extension points and the owner's long-lived decisions. The requirements of each area are in the
[implementation specs](spec/impl/README.md); the screens are in [docs/design/app.md](design/app.md).

## Goal

One small self-hosted binary that tells a solo developer, quickly and
reliably, when one of their sites or servers is broken, about to break
(cert, disk, backup), or throwing errors, without running a heavyweight
stack (Prometheus + Grafana + Sentry + Uptime Kuma + a backup cron zoo).

**Success criteria**
- One hub binary + one agent binary per server; install to first alert in ≤ 10 min.
- Hub idle RSS ≤ 60 MB, agent ≤ 20 MB.
- A real outage produces a notification within ≤ 3 min with default settings.
- Every opened incident has a matching "resolved" notification.

## Who it is for

A single developer / indie operator with 1–20 websites and 1–10 servers
(VPS, home server, Raspberry Pi). Comfortable with SSH and systemd/Docker.
Today they either have no monitoring and learn about outages from customers,
or run 3–5 separate tools with separate UIs, alerting and upgrade burden.

The operator may also monitor a few clients' projects on the same hub (O-11). Each client is a **workspace**; the
client's people sign in as its owner (everything), developers (what the owner's permissions allow, dumps
included) or observers (read-only).
The operator is the hub admin and does not see inside a client's workspace without joining it, which is logged.

## Non-goals

- Log collection, search or shipping.
- APM, distributed tracing, performance transactions, profiling, session replay.
- SaaS features: self-signup, billing, plans, SSO; roles beyond hub admin / owner / developer / observer.
- Protection against someone with root on the hub server (app roles protect against stolen accounts only).
- Browser/synthetic (headless, multi-step) checks.
- A general-purpose metrics TSDB (no PromQL, no arbitrary custom metrics).
- Agent-less server metrics (SNMP, SSH polling).
- File/directory backups, remote backup repositories and restore-into-database from the UI (the hub stores client-encrypted
  DB dumps and shows restore commands; an off-site copy is later).

## Glossary

| Term | Definition |
|---|---|
| **Hub** | The single Go binary `watchet` (own HTTP API on SQLite + embedded SPA) that stores data, runs checks, alerts and serves the UI. |
| **Workspace** | One client's (or the operator's own) space (`workspaces`): every monitored object belongs to exactly one. Slug immutable. |
| **Hub admin** | A user with `is_admin`: manages users, workspaces, hub settings; not a workspace member unless added (audited). |
| **Owner / Developer / Observer** | Workspace roles (`workspace_members`): the owner can do everything; a developer acts within the permission keys the owner grants (restore access to dumps included); an observer only reads. |
| **Audit log** | Append-only record of who did what (`audit_log`), per workspace and hub level. |
| **Machine URL** | Origin used by agents, Sentry SDKs, the installer and restic (`WATCHET_MACHINE_URL`, default = public URL). |
| **Site** | A monitored HTTP(S) endpoint (URL) with its check settings. |
| **Check** | One execution of a probe against a site (HTTP, keyword, TLS, domain) producing a result: up/down, status code, latency, error. |
| **Server** | A monitored host, represented in the hub (`servers`, identity from Stage 1); metrics come from its agent (Stage 3). |
| **Agent** | Small Go binary `watchet-agent` on a server; connects outbound to the hub over WebSocket with a per-agent token; reports metrics, dumps databases listed in its local `databases.yaml` into the hub's restic repository. |
| **Incident** | A row in the generic `incidents` table (Stage 1) for a period during which a monitored object is failed (site down, SSL expiring, server offline, threshold breached, backup failed), or an already-resolved row for a point alert (new error issue, dump downloaded). Identified by `source_type` (`site`, `ssl` (also used for domain expiry), `hub`, `workspace`, `server`, `error_project`, `backup_job`) + `source_id` + `kind`; carries the `workspace` of its source (none for `hub`); opens with an alert, closes with a resolve. |
| **Agent command** | A hub→agent request (`command` message, e.g. `agent.info`, `backup.run`) tracked in `agent_commands` until its `command_result`. |
| **Notification channel** | A destination for alerts: Telegram, through the hub's own bot or the user's bot; Slack or Mattermost, Discord, Google Chat, Pushover, webhook, ntfy, email (through the hub's SMTP settings). |
| **Platform** | Stage 1: everything features share: alert engine, delivery, maintenance, egress guard, network check, quotas, dashboard frame, agent link. Feature stages register with it and never change it. |
| **Egress guard** | The dialer every workspace-initiated outbound connection goes through; refuses private and local addresses unless the workspace allows them. |
| **Network check** | The hub's own internet probe; while it fails, site and server failures do not alert. |
| **Project** | An error-tracking target (`error_projects`) identified by a Sentry DSN. |
| **Event** | A single error/exception report received from a Sentry SDK (`error_events`). Not to be confused with alert-engine events. |
| **Issue** | Events with the same fingerprint within one project (`error_issues`). Status: `unresolved`, `resolved`, `ignored`. |
| **Backup source** | A database set up on a server by `sudo watchet-agent backup setup` (auto-discovery + read-only `watchet_backup` user), stored in `/etc/watchet-agent/databases.yaml` (`backup_sources`): PostgreSQL, MySQL/MariaDB or SQLite, on the host or in Docker. |
| **Backup job** | Schedule + retention for one backup source (`backup_jobs`), set in the UI. |
| **Backup run** | One dump of a source (`backup_runs`), with status, duration and size. |
| **Backup snapshot** | A stored dump: a restic snapshot in the server's encrypted repository on the hub (`backup_snapshots`), restored on the developer's machine with the client's repository password and a read token from the UI. |
| **Repository password** | The restic password of a server's repository. Generated on that server, kept by the client, never sent to the hub (O-19); without it nobody, the hub owner included, can read the dumps. |
| **Rollup** | An aggregated time bucket (1-min, 1-h) derived from raw samples or check results (e.g. `metrics_1m`, `site_checks_1h`). |

## Shape of the hub

```
                 Browser (SPA: Svelte 5, embedded in the hub)
                         │  HTTPS: REST (cookie session), polling   Scripts: REST, assistants: MCP (API token)
                         ▼
 ┌───────────────────────── hub (single Go binary) ─────────────────────────┐
 │ HTTP router (net/http ServeMux) + auth/sessions + access + audit         │
 │  ├─ /                         static SPA (go:embed)                      │
 │  ├─ /api/watchet/w/{ws}/...   workspace routes (policy per route)        │
 │  ├─ /api/watchet/...          account, admin, hub, health                │
 │  ├─ /api/{project}/envelope/  Sentry ingest ──► ingest pipeline          │
 │  ├─ /api/watchet/restic/...   backup repositories (restic REST)          │
 │  └─ /api/watchet/agent/ws     agent gateway (WebSocket)                  │
 │                                                                          │
 │ scheduler ─► checker pool ─► state machine ─► alert engine ─► notifier   │
 │ agent gateway ─► metrics / backup results ──────────┘         (Telegram) │
 │ ingest pipeline ── new issue / regression ──────────┘                    │
 │                                                                          │
 │ storage writer (batched) ─► SQLite (WAL) ◄─ hourly rollup / retention job│
 └──────────────────────────────────────────────────────────────────────────┘
                         ▲  outbound WSS, per-agent token
                         │
      agent (Go, per server): collector (/proc, /sys, Docker optional),
      metrics buffer, DB dump runner (restic → hub), command handler
```

Data-flow rule: producers (checker, gateway, ingest) emit events into
in-process channels; only the storage writer touches time-series tables,
and only the alert engine calls the notifier. Components talk through Go
interfaces, not through the DB.

## Canonical values

These win over any other file on conflict.

| Item | Value |
|---|---|
| Stack | Hub: Go standard library HTTP + small libraries (no PocketBase, O-4), SQLite (WAL, `modernc.org/sqlite`), goose migrations, CGO-free single binary embedding the SPA. SPA: Svelte 5 + TS, SvelteKit adapter-static, shadcn-svelte, uPlot. Agent: Go (reads `/proc` and `/sys` itself) + restic |
| Binaries | Hub `watchet`, agent `watchet-agent` (linux amd64/arm64/armv7), CGO-free; agents and their install script are published with each GitHub release, never served by the hub (O-2) |
| Hosting | One host with the data dir on a local disk; public and machine URLs on a domain from the first install, so moving the hub changes only DNS (O-16) |
| Access | Workspaces; hub admin / workspace owner / developer with permission keys / observer; admin not implicitly a member, joins only through an audited, mandatory notice; invite-only accounts, invites bound to an email (bearer links, 7 d); password confirmation bound to action and target; audit log; optional TOTP two-factor sign-in, which a workspace owner can require (O-11, O-12, O-20) |
| Network | UI public over HTTPS with sign-in; cookie sessions with CSRF protection; optional separate machine URL (O-9); sign-in throttling never locks an account (O-18) |
| Outbound | Workspace-initiated connections (checks, channel sends) go through the egress guard, without proxies: loopback, link-local, metadata, multicast and broadcast addresses always refused; private, CGNAT, reserved and documentation ranges and the hub's own addresses refused unless an admin allows them for that workspace (O-18). Lookups shared by every workspace (domain registration, Stage 12) always use the restricted policy |
| Hub network | Network check every 30 s against 3 public targets; while the hub is offline, site and server failures do not alert and delivery pauses; `hub_health` after 2 min |
| Quotas | Per workspace: 20 sites, 20 standalone SSL targets, 10 servers, 10 channels, 5 error projects, 20 GB of backups incl. trash (admin-adjustable); manual actions 10/min per user; backups refused below the hub's free-space reserve |
| Recovery | Hub self-backups (`VACUUM INTO` + manifest) on the hub disk; dumps on the hub disk, in S3 (a hub bucket, a workspace's own bucket) or on a workspace's own SFTP server; key file kept separately by the operator; self-backups to external storage **(later)** (O-10, O-16) |
| Dump safety | Repository password held only by the client (O-19); no deletion through the hub; deleted servers/workspaces archive their repos; final removal only by CLI on the hub server; retention runs on the agent within a floor from the hub's server config; deletes accepted only during hub-started maintenance, into a 30-day trash; outside it they are refused and alert; a hub bucket needs versioning and uses Object Lock when it has it; clients may bring their own bucket or SFTP server (O-13, O-14) |
| UI refresh | Polling every 15 s while the tab is visible; SSE later (O-15) |
| Licenses | Hub, SPA and design system AGPL-3.0-only; agent and the packages it is built from MIT (O-1) |
| Memory targets | Hub idle RSS ≤ 60 MB, agent ≤ 20 MB |
| Agent link | Outbound WebSocket `wss://<machine host>/api/watchet/agent/ws`, per-agent token obtained with a one-time enrollment code |
| Metrics | Sampled every 10 s, sent in batches every 30 s; server offline after 90 s without live data |
| Metrics retention | raw 24 h, 1-min 7 d, 1-h 365 d (configurable) |
| Uptime checks | Default interval 60 s, timeout 10 s, alert after 2 consecutive failures; raw results 7 d, hourly rollups 1 y |
| SSL | Warn at 14 d, critical at 3 d |
| Errors | Retention 30 d, last 50 events per issue, flood guard > 100 events/h per issue |
| Backups | Database dumps only. Sources set up on the server by `watchet-agent backup setup` (read-only `watchet_backup` DB user, local hosts only); schedule fired by the hub; dumps stored in a per-server restic repo in hub storage, encrypted with the client's password; the agent runs backups, retention and checks; the hub endpoint never lets an object be overwritten or a key or a recent snapshot be deleted, accepts deletes only during maintenance it starts, into a 30-day trash, and holds a cleanup of more than half a repository for a developer's allowance; restore with restic on the developer's machine; missed = slot not satisfied within max(0.5× interval, 2 h) after it |
| Incidents | One generic `incidents` table keyed by `source_type:source_id:detail_id:kind`; deliveries go through the `notifications_log` outbox |
| Secrets | AES-256-GCM envelope `v1` with key id, encrypted with `WATCHET_ENCRYPTION_KEY` (32 random bytes, 64 hex chars; O-5); old keys kept in a keyring for reads; unset → key file generated in the data dir with a warning; wrong key → the hub refuses to start. The key protects only the hub's own secrets (channel tokens, header values); restic repository passwords never reach the hub (O-19) |

## Conventions

| Area | Convention |
|---|---|
| Tables | `snake_case`, plural: `sites`, `ssl_targets`, `incidents`, `notifications_log`, `servers`, `agent_commands`, `backup_jobs`; plain SQLite time-series tables likewise (`site_checks`, `site_checks_1h`, `metrics_1m`) |
| Fields | `snake_case`; timestamps are integers in UTC: `date` fields in unix milliseconds; in tables written as SQL an `INTEGER` time column is unix seconds unless its name ends in `_ms` (e.g. `site_checks.ts_ms`, `audit_log.ts_ms`); durations carry their unit (`latency_ms`, `down_s`) (O-6) |
| Workspace scope | Every top-level object of Stages 1–5 has a required, immutable `workspace` relation (hub-level alerting rows excepted); children inherit it via their parent; workspace routes live under `/api/watchet/w/{ws}/`, the router resolves membership before the handler, store queries always filter by the workspace; every user write is audited |
| Stable identifiers | Never reused or renamed once issued: workspace slugs, Sentry `int_id`s, agent/server ids, alert-link URLs (`/w/<slug>/...`), env names, route paths (O-6) |
| SQL and dependencies | SQL only in `internal/hub/db` and module `store.go` files (PostgreSQL-ready discipline, O-4); every third-party module listed with its reason in `docs/deps.md` |
| HTTP routes | Under `/api/watchet/` (e.g. `/api/watchet/health`); workspace content under `/api/watchet/w/{ws}/`, hub-level monitoring under `/api/watchet/hub/`; plain handlers, each registered with an access policy (no generic CRUD); writes go through `db.Write` with the access check and audit row inside the transaction; workspace routes marked `httpx.Open` also take [API tokens](api.md) and are in the generated [reference](api-reference.md) (Stage 26) |
| Agent transport | Single WebSocket at `/api/watchet/agent/ws`, `Authorization: Bearer <agent token>`; JSON messages with a `type` field; feature stages add message types, config sections, reports and commands through the Stage 1 registries |
| Sentry ingest | Sentry-compatible paths `/api/{project}/envelope/` and `/api/{project}/store/` (fixed by the SDK protocol) |
| Environment variables | Prefix `WATCHET_` (e.g. `WATCHET_DATA_DIR`, `WATCHET_ENCRYPTION_KEY`, `WATCHET_PUBLIC_URL`, `WATCHET_HUB_URL`, `WATCHET_AGENT_TOKEN`); flag wins over env over default |
| UI strings | English source strings; Russian (`ru`) translation shipped from the start; no hard-coded text outside the i18n catalog |
| Go code | Packages under `internal/`; components behind interfaces; `context.Context` first argument; time through `internal/clock`; no CGO |
| Errors and logs | Structured logs (`slog`), no secrets in logs; tokens and passwords stored hashed or encrypted |
| Time-series writes | Only through the Stage 0 batcher |
| Outbound connections | Workspace-initiated ones only through the Stage 1 egress guard |
| Alerts | Every opened incident gets a matching resolve; point alerts (`Engine.Notify`) are single messages; notifications go only through the alert engine |
| Tests | Each stage ships unit tests for its logic, its acceptance scenarios end to end, and its rows in the access matrix |

## Data and code rules

- **Field notation** used by the specs. A table written as `(col TYPE, …)` is plain SQL. Field lists use these
  types: `text` → TEXT; `url` → TEXT validated as an absolute http(s) URL; `number` → INTEGER (REAL where noted);
  `bool` → INTEGER 0/1; `select a|b` → TEXT with a CHECK constraint; `date` → INTEGER unix milliseconds, UTC;
  `json` → TEXT holding JSON that only Go reads and writes (never queried in SQL); `relation→t` → TEXT column
  `<field>_id` (`workspace` → `workspace_id`; `user` is reserved in PostgreSQL) with a foreign key to `t.id`,
  `ON DELETE RESTRICT` unless the field says cascade or set null. A many-to-many link is a join table with foreign
  keys on both sides, never a JSON list of ids. Every table has `id` TEXT PRIMARY KEY (ULID) unless its SQL says
  otherwise; `created` and `updated` are `date` columns set by the store. An open set of values that later areas
  extend (incident source types, alert kinds) is `text` validated in Go against what the modules register, so a
  new value never needs a migration. No table is served by generic code: every read and write goes through its
  module's routes.
- **Tables of feature areas**: a top-level object carries a required `workspace` relation, immutable after
  create; child rows reach it through their parent. Secret fields go through `internal/hub/secrets` and are
  returned masked (`••••last4`). Each route's request type contains exactly the fields the API may write, so
  hub-written fields cannot be set from outside. A change with side effects (delete a server, rotate a key, purge
  data) has its own route.
- **Settings**: one hub-level row. A feature adds typed columns by migration with a namespace prefix (for example
  `netcheck_targets`, `errors_body_max_kb`); no JSON catch-all, and Stage 0 fields are never renamed. There are no
  `default_channels` or `quiet_hours`: routing lives in alert rules. Retention lives in settings, not in env
  variables; the backup retention floor is the deliberate exception (O-13).
- **PostgreSQL-ready discipline** (no second engine yet): SQL only in store files, integer timestamps, no JSON SQL
  functions, cross-row invariants enforced inside one write transaction and tested, SQLite-specific code inside
  `internal/hub/db`. A port gets real PostgreSQL in CI running the same store contract and concurrency tests,
  plus import, upgrade and restore tests.
- **Libraries**: a third-party library is used when it saves substantial work or handles security, and is widely
  used and maintained; everything else is written in the repository. Each module and its reason are listed in
  [docs/deps.md](deps.md).
- **Suspended and deleted workspaces**: suspending stops checks, schedules and alerts; agents are refused (close
  4003; they keep spooling); ingest answers 403; data is kept. Delete is soft: status `deleted`, purged 7 days
  later by the maintenance task unless an admin restores it; until then it behaves as suspended and is hidden
  from members. A purge never deletes dumps: their repositories are archived (O-13), and client-owned storage is
  only disconnected (O-14).

## Stages

The hub was built in stages. Requirement IDs carry the stage number (`S2-SCH-1`), so the stages stay the map
of the implementation specs.

| Stage | Delivers | Spec |
|---|---|---|
| 0 Foundation | Repo, build, hub skeleton (HTTP API, SQLite writer with batcher, router with access policies, jobs, clock, rate limiter), auth and sessions, workspaces, roles, invites, audit log, settings, SPA shell, health, self-backup | [stage-0](spec/impl/stage-0/00-brief.md) |
| 1 Platform, Block A | Alert engine, incidents, rules, channels, delivery outbox, Telegram, maintenance, egress guard, network check, quotas, dashboard frame | [stage-1](spec/impl/stage-1/00-brief.md) |
| 1 Platform, Block B | Agent protocol, agent skeleton, enrollment, gateway, command framework, install script, server identity | [stage-1b](spec/impl/stage-1b/00-brief.md) |
| 2 Sites | Uptime and SSL checks, state machine, scheduler, rollups | [stage-2](spec/impl/stage-2/00-brief.md) |
| 3 Servers | Agent metrics module, ingest, rollups, offline and threshold alerts, Docker state | [stage-3](spec/impl/stage-3/00-brief.md) |
| 4 Errors | Sentry-compatible ingest, normalization, scrubbing, grouping, issues, error alerts | [stage-4](spec/impl/stage-4/00-brief.md) |
| 5 Backups | Database dumps (PostgreSQL, MySQL/MariaDB, SQLite; host or Docker) into a client-encrypted restic repository in hub storage, schedule, retention, trash, restore commands, failed and missed alerts | [stage-5](spec/impl/stage-5/00-brief.md) |
| 6 Workspace access | Workspace owner, per-member permission keys, invite kinds, ownership transfer, owner notices | [stage-6](spec/impl/stage-6/00-brief.md) |
| 7 Agent updates | Remote Linux agent updates from published releases | [stage-7](spec/impl/stage-7/00-updates.md) |
| 8 Releases | Tagged releases: agents and their install script as GitHub release assets, the hub image on ghcr; the hub no longer serves agents | [stage-8](spec/impl/stage-8/00-releases.md) |
| 9 Telegram hub bot | One Telegram bot per hub: chats connect through a one-time link, per-channel language and time zone, shorter alert texts | [stage-9](spec/impl/stage-9/00-telegram-bot.md) |

Each area was built as a thin end-to-end slice (owner, 2026-11-23): Telegram only; host metrics and live Docker
state; Laravel/PHP and browser JS SDKs; client-encrypted database dumps with restore commands.
Items marked **(later)** are planned, not built.

## Extension points

Every table, route, message type and screen is owned by exactly one area. How to use the registries:
[docs/dev](dev/README.md). Features extend the hub only through
these registries, never by quietly editing a platform package; a feature that needs a platform change gets it
in the platform spec first, then in code.

- Foundation (Stage 0): the module registry, nav, settings and health registries, `db.Write` / `db.WriteLow` / `db.WriteGrowth`,
  `Tx.AfterCommit`, the batcher, the clock, the rate limiter, workspace lifecycle hooks, `selfbackup.OnRestore`
  and the overview content slot.
- Platform (Stage 1): `alerting.RegisterKind` / `RegisterSource`, `maintenance`, `egress`, `netcheck`, `quota`,
  `dashboard.Register`, the gateway message, config and report registries, `AuthenticateHTTP` / `Revoke`, the
  command `Dispatcher`, the agent module registry, `servers.RegisterFields` and server purge hooks.

## Web UI

- Svelte 5 (runes) and TypeScript, SvelteKit with `adapter-static` and no SSR, shadcn-svelte on bits-ui,
  Tailwind, uPlot for charts. The build is embedded in the hub binary; no external fonts, CDNs or date
  libraries, and icons are imported one by one.
- `web/src/lib/api/http.ts` is the only way to the hub: same origin, the session cookie, one error shape.
  `poll.svelte.ts` reloads live data every 15 s while the tab is visible (SSE **(later)**, O-15) and feeds the
  connection dot.
- Strings live in `web/src/lib/i18n/en/<area>.ts` with the Russian translation in `ru/<area>.ts`; `t(key, vars)`,
  plurals through `Intl.PluralRules`, dates and numbers through `Intl`. Dark theme only
  ([DESIGN.md](../DESIGN.md)).
- Routes: `(public)/login`, `(public)/invite` (the token in the URL fragment), and the guarded `(app)` group with
  workspace pages under `w/[slug]/`, `admin/` and `account`.

## Owner decisions (O-n)

Long-lived decisions, referenced across the specs by their number. `R-n` tags in the specs mark revisions of
the original stage specs; their record is in the git history.

- O-1 Licenses (owner, 2026-12-10): the hub, the SPA and the design system under AGPL-3.0-only; the agent
  and the packages it is built from under MIT, checked by `S0-ARCH-12`.
- O-2 Agent binaries and their install script come only from the GitHub release of their version; the hub
  neither embeds nor serves them, so a compromised hub cannot hand a server an agent of its own (owner,
  2026-12-15; until then the hub embedded and served them).
- O-3 One SQLite file `<dir>/watchet.db` on a local disk; stores per module; history split out only on measured need.
- O-4 No PocketBase and no copy of its design: plain handlers per module on the Go standard library + small,
  widely used libraries; SQLite only for now; PostgreSQL is
  a planned port when a deployment requires it or measurements show SQLite is the bottleneck, prepared by the
  PostgreSQL-ready discipline.
- O-5 Secrets: envelope `v1` with key id, keyring for old keys, 32-byte key, fail closed.
- O-6 Stable external identifiers: Sentry project `int_id` never reused; workspace slugs immutable; SDK and agent
  URLs built from `machine_url`; time is stored as integers (`date` fields in unix ms, other integer time
  columns in unix seconds unless the name ends in `_ms`).
- O-7 Hub and agents upgrade independently: protocol window `[current-1, current]`, tested both ways (Stage 1 Block B).
- O-8 One writer connection with `synchronous=FULL`; producers batch; nothing is acknowledged before commit.
- O-9 Public UI with sign-in, invite-only accounts, cookie sessions with CSRF protection and per-session
  revocation; no admin dashboard; optional separate machine URL.
- O-10 Hub self-backups (`VACUUM INTO` + manifest) stay on the hub disk for now; external storage comes
  later (O-16).
- O-11 Workspaces; roles hub admin / developer / observer, joined by a workspace owner and per-member permission
  keys in Stage 6; admin not implicitly a member.
- O-12 Audit log; password confirmation for dangerous actions; soft delete 7 d; hub backups downloaded
  only via CLI; optional TOTP two-factor sign-in (Stage 18).
- O-13 Dumps cannot be deleted through the hub: no delete route; deleted servers and workspaces
  archive their repositories; final removal only by CLI on the hub server; automatic retention never goes below
  a floor set in the server config; lowering retention takes effect after 7 days with a notification; a hub S3
  bucket with Object Lock locks every object for the trash period and extends live ones weekly (Stage 14).
- O-14 Dump storage targets: hub storage by default (the local disk, or a hub S3 bucket from server config); a
  workspace may connect its own S3 bucket (Stage 14) or SFTP server (Stage 19): developer proposes, admin approves, both confirm, effective after 24 h,
  cancellable; deleting the workspace only disconnects it, nothing in it is deleted. Only the hub holds storage
  credentials; agents never do. Design discussions treat external storage as the normal case and the local disk
  as temporary.
- O-15 The UI refreshes by polling (15 s, visible tab only); SSE later, with authorization checks per event and
  stream closing on revocation.
- O-16 Moving the hub: public and machine URLs use a domain from the first install, so moving the hub to another
  host changes only DNS. Dumps can be in S3 (Stage 14) or on SFTP servers (Stage 19); S3 for self-backups is **(later)**.
- O-17 Everything shared by features is built in Stage 1 Platform (alerting, delivery, maintenance, egress,
  network check, quotas, dashboard frame, agent link) before any feature; feature stages only register with it.
- O-18 Security defaults for a shared hub: workspace outbound connections refuse private and local addresses
  unless an admin allows it per workspace; per-workspace quotas and action rate limits; sign-in throttling never
  locks an account; members join only through invites bound to their email; the backup DB user is never reachable
  from other hosts.
- O-19 Backup encryption keys belong to the client (owner, 2026-11-24): the restic repository password is generated on
  the client's server and never reaches the hub; the hub only stores encrypted data, retention and prune run on the
  agent, deletions are accepted only during maintenance the hub starts and go to a 30-day trash on the hub, snapshot
  deletions inside the retention floor are refused, a cleanup of more than half a repository waits for a developer's
  allowance, and restore runs restic on the client's machine with a temporary read token. A compromise of the hub, its
  admin or its key file reveals no dump contents; a client can read their own repository without the hub. Supersedes the
  derived repo passwords of the first O-18 draft and the hub-side retention of R-3.
- O-20 Follow-up decisions (owner, 2026-11-24): a compromised server may read its own old dumps
  (accepted, documented in Stage 5); TOTP, once built, is optional for every account, hub admins included (owner,
  2026-12-21, replacing "mandatory for hub admins"), and a workspace owner can require it from members;
  invite links stay bearer links (one-time, 7 d, revocable, audited); workspace developers may opt in to
  collecting personal data in error events, defaults stay private and exception values stay out of alert texts;
  recovery point and time objectives are set **(later)**.
- Unchanged and not "forever": SvelteKit + shadcn-svelte + Tailwind, TLS at the reverse proxy.
