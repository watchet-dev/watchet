# Stage 1 Block A — Design

Package APIs, behaviour rules and wiring. Field names refer to the DDL in [02-database.md](02-database.md); route
contracts are in [03-api.md](03-api.md).

**Later additions (2026-12-05).** Stage 3 adds the read `Engine.EffectiveRules` (`S3-ENG-1`) without changing
anything below; see [../stage-3/01-design.md](../stage-3/01-design.md#alerting-internalhubalerting).

## Wiring

- **S1-WIRE-1** `app.App` gains `Egress *egress.Service`, `Netcheck *netcheck.Service`, `Alerting
  *alerting.Engine`, `Notify *notify.Sender`, `Maintenance *maintenance.Service`, `Quota *quota.Service`,
  `Dashboard *dashboard.Registry`, built in that order before modules register, and frozen together with the
  Stage 0 registries. Each package is also a `Module` in `app.Modules()` that registers its routes and starts and
  stops its background work; stop order is the reverse of start, and the sender stops before the DB closes.
- **S1-WIRE-2** Packages depend only downward: `egress`, `quota` and `alerting` on Stage 0 only; `netcheck` on
  `egress`; `notify` on `alerting`, `egress`, `netcheck`; `maintenance` and `dashboard` on `alerting` and
  `quota`. An architecture test in `internal/archtest` enforces it, and that `alerting` imports no `net/http`.

## Alert engine (`internal/hub/alerting`)

```go
package alerting

type Severity string // "info" | "warning" | "critical"

type Event struct {
    WorkspaceID string   // owning workspace; empty only for SourceType "hub" (O-11)
    SourceType  string   // registered source type
    SourceID    string   // parent row id (site, server, project, job)
    DetailID    string   // optional sub-object (mount, container, issue); part of the dedupe key only
    SourceName  string
    Kind        string   // registered kind, = alert_rules.kind
    Severity    Severity
    Reason      string   // short, ≤ 500 chars
    Value       float64  // observed value, optional
    URL         string   // SPA path, "/w/<slug>/sites/<id>"; the engine rejects a workspace event without "/w/<slug>/"
    At          time.Time
}

// Every method runs inside the caller's write transaction (db.Write, db.WriteLow or a batcher flush), so a
// feature's own state change and the incident + outbox rows commit together or not at all. The engine never
// opens a transaction of its own and does no network I/O; it wakes the sender with tx.AfterCommit.
type Engine interface {
    Open(ctx context.Context, tx *db.Tx, e Event) error    // open or update the incident for the key
    Resolve(ctx context.Context, tx *db.Tx, e Event) error // no-op when nothing is open
    ResolveAll(ctx context.Context, tx *db.Tx, sourceType, sourceID, reason string) error // pause/delete; all details and kinds
    Notify(ctx context.Context, tx *db.Tx, e Event) error  // point alert (R-17): one resolved incident row + one "point" message
}

type KindSpec struct {
    Name       string   // snake_case, e.g. "site_down"
    SourceType string
    Severity   Severity // default severity
    Point      bool     // emitted only with Notify
    DefaultOn  bool     // seeded global rule enabled
    Threshold  float64  // seeded rule threshold, 0 = none
    DurationS  int      // seeded rule duration
    HubLevel   bool     // rule lives at hub level, not in workspaces
    Mandatory  bool     // security notice: its rule cannot be disabled, mutes do not apply, see Routing
}

// Each source type registers how to find routing and mute state for its sources.
type SourceResolver interface {
    Channels(ctx context.Context, sourceID string) ([]string, error) // nil = routing from rules only
    MutedUntil(ctx context.Context, sourceID string) (time.Time, error)
    Exists(ctx context.Context, q db.Querier, workspaceID, sourceID string) (bool, error) // per-target rule check
}

func (e *engine) RegisterKind(k KindSpec)
func (e *engine) RegisterSource(sourceType string, r SourceResolver)
```

The types `Severity`, `Event`, `KindSpec`, `SourceResolver` and the method set are exactly the block above. `Engine` is
a struct; feature code depends on the `alerting.Opener` interface (`Open`, `Resolve`, `ResolveAll`, `Notify`) so tests
can fake it.

### Registries and seeding

- **S1-ENG-1** `RegisterKind` validates: `Name` and `SourceType` match `^[a-z][a-z0-9_]{1,63}$`; the source type
  is registered; `Severity` is one of the three; `HubLevel` only with source `hub`; `Mandatory` only with
  `Point`. A duplicate name or an invalid spec returns an error; after `Freeze` → error.
- **S1-ENG-2** `RegisterSource(sourceType, resolver)`: duplicate → error; `resolver` may be nil (no routing or
  mute data). The platform registers source `hub` (nil resolver) with kind `hub_health` (critical, `DefaultOn`,
  `HubLevel`) and source `workspace` (nil resolver) with kind `workspace_admin_joined` (info, `Point`,
  `DefaultOn`, `Mandatory`).
- **S1-ENG-3** Seeding on `Start` and in a `workspaces.OnCreate` hook (same transaction as the create): for
  every registered non-hub-level kind and every workspace not `deleted`, insert the global rule (`target_id` '',
  `name` = kind, `threshold`, `duration_s` from the spec, `repeat_s` 0, `enabled` = `DefaultOn`) when no row
  exists for `(workspace, kind, target_type, '')`; for hub-level kinds the same with `workspace_id` NULL. Existing
  rows are never updated, so a rule the user disabled stays disabled. Seeding twice inserts nothing.

### Calls

All four calls take `(ctx, tx, …)`, use `tx.Now()` for time, and write only through the transaction.

- **S1-ENG-4** Validation, before anything is written, returns `alerting.ErrInvalidEvent` (wrapped with the
  reason) when: the kind is not registered or belongs to another source type; `Severity` is not valid; a
  non-`hub` event has an empty `WorkspaceID` or a `hub` event a non-empty one; `URL` does not start with
  `/w/<slug>/` of the event's workspace (or `/admin/` for `hub`); `Open`/`Resolve` on a `Point` kind or `Notify`
  on a non-point kind. `Reason` and `SourceName` are cut to 500 and 200 bytes on a UTF-8 boundary, never
  rejected for length.
- **S1-ENG-5** Workspace gate: `Open` and `Notify` for a workspace whose status is not `active` are dropped: the call
  returns nil and writes nothing. Exception (Stage 6): a `Mandatory` kind is still recorded in a suspended workspace. (Stage 0 suspend keeps reads; nothing new is recorded.) `Resolve` and
  `ResolveAll` there still close the incident but stay silent: pending messages of the incident are skipped and no
  recovery is queued (2026-12-04: an admin pausing or deleting a source in a suspended workspace must not leave its
  incident open).
- **S1-ENG-6** `Open` with no open incident for the dedupe key `source_type:source_id:detail_id:kind` inserts one:
  `state` open, `started_ms` = `last_seen_ms` = now, `cause` = `last_reason` = reason, `event_count` 1, `rule_id`
  = matched rule (S1-ENG-10), `severity` = the event's, then queues `opened` (S1-ENG-12).
- **S1-ENG-7** `Open` on an open key updates `event_count + 1`, `last_seen_ms`, `last_reason`, `value`. When the
  event's severity ranks higher (info < warning < critical) it raises `severity` and queues `escalated`; a lower
  or equal severity changes nothing else and queues nothing.
- **S1-ENG-8** `Resolve` on an open key sets `state` resolved, `resolved_ms`, `last_reason` and queues the
  recovery (S1-ENG-14); no open incident → nil, nothing written. `ResolveAll(sourceType, sourceID, reason)` does
  this for every open incident of that source, any detail and kind.
- **S1-ENG-9** `Notify` inserts one incident with `point` 1, `state` resolved, `started_ms` = `resolved_ms` = now,
  and queues `point`. Two `Notify` calls are two rows; a point never deduplicates.
- **S1-ENG-10** Rule match: the rule with the exact `(workspace, kind, target_type = source_type, target_id =
  source_id)`, even when disabled; else the workspace's global rule for the kind (hub-level rule for `hub`); none
  (a race with seeding) → the incident is recorded with `rule_id` NULL and routed as by a global rule with no
  channels.
- **S1-ENG-11** Routing, evaluated when a message is queued: matched rule disabled and kind not `Mandatory` → no
  message. Else channels = the rule's `alert_rule_channels`; none → the source resolver's `Channels(sourceID)`
  when non-empty; none → every channel of the incident's workspace (hub channels for `hub`) with `is_default` 1.
  Of these, only `enabled` channels of the same workspace (or hub) are kept; an id of another workspace is
  dropped, never used. When a rule or a source names channels and all of them are disabled, the message goes to the
  `is_default` channels: turning off the rule is the way to silence it. A `Mandatory` kind goes to the default
  channels too, whatever channels the rule or the source names, and with an empty result to every enabled channel
  of the workspace.
- **S1-ENG-12** Mute: the resolver's `MutedUntil(sourceID)` later than now and the kind not `Mandatory` → no
  message now. Messages skipped by a disabled rule, a missing channel or a mute are not stored and never replayed,
  with one exception: an `opened` or `escalated` message that only the mute stopped is held on the open incident
  (`held`). An incident whose `opened` is held keeps it when its severity rises. `alerting_remind` (S1-ENG-15)
  looks at the held incidents first, every minute: while the mute lasts (extended ones included) or the workspace
  is not active, the message stays held; once the mute is over, whether it ran out or was lifted, `held` is
  cleared and the message goes through S1-ENG-11 with the incident's current severity and reason, so a rule
  disabled or a channel removed meanwhile drops it for good. An incident that resolves first clears `held` and
  stays silent. A mute never holds points; a maintenance window holds them too (S20-ALR-1, S20-ALR-5). A message that is not stopped is one
  `notifications_log` row per routed channel, `state` pending, `next_attempt_ms` now, rendered `title` and `body`
  (S1-OUT-2), and `last_notified_ms` = now on the incident. After commit (`tx.AfterCommit`) the engine wakes the
  sender.
- **S1-ENG-13** A `Mandatory` point is recorded even with no enabled channel in its workspace, and until one of its
  messages is sent it is a dashboard notice (S1-DSH-3) for 30 days; the Stage 0 audit entry exists already. `alert_rules` PATCH of
  `enabled=false` on a mandatory kind → 409 (03-api.md).
- **S1-ENG-14** Recovery: for each channel that has `opened`, `escalated` or `reminder` rows of the incident
  (whatever the current routing):
  - one of them is `sent`, or `skipped` as `collapsed` (its title went out in a summary, S1-OUT-6) → queue
    `resolved` with the duration;
  - one of them is still `pending` → set the pending rows `skipped` with error `superseded` and queue one
    `resolved` row whose body is the combined message ("was down 12:03–12:41, 38 min, recovered", times in the
    hub's display zone, UTC when unset);
  - otherwise (all failed or skipped for another reason) → queue nothing for that channel: it never heard of the
    incident.

  A `resolved` row still `pending` when the same dedupe key gets a new `opened`, `escalated` or `reminder` for that
  channel becomes `skipped` with error `superseded`, whichever incident it belongs to: a delayed "works again" never
  follows a newer "does not work". When the channel then refuses every attempt of the newer message, it hears of
  neither end.
- **S1-ENG-15** Reminders: job `alerting_remind`, every minute, in one `db.WriteLow` per incident (`S0-JOB-7`): for each open incident whose
  matched rule has `repeat_s > 0` and `last_notified_ms + repeat_s·1000 ≤ now`, queue `reminder` through the same
  routing and mute rules and set `last_notified_ms`. A channel that still has a pending row of the incident (the
  hub is offline, a send waits for its retry) gets no reminder on top of it. The same run first sends the messages
  a mute held back (S1-ENG-12). A low disk (`S0-DB-18`) stops neither.
- **S1-ENG-16** Restart: the engine keeps no state in memory between calls; every call reads the open incident
  by key inside the transaction, so a restart needs no reload step. The partial unique index
  `incidents_open` turns a concurrent duplicate insert into a constraint error, which `Open` retries once as an
  update.

- **S1-ENG-19** One condition (dedupe key) that opened 20 times within the last hour opens no new incident: its last one
  opens again (`state` open, `resolved_ms` NULL, `event_count + 1`, the ack cleared) with its `opened` message held
  (`held`). The next `alerting_remind` run sends it when the incident is still open; an incident that resolves first
  stays silent, so a condition that flips for hours leaves at most 20 incidents an hour and one message a minute. The
  incident keeps its start, so its duration then counts the working minutes between the openings too.
- **S1-ENG-20** One object leaves at most 200 incidents of one kind within an hour. Further ones are not recorded, and the
  workspace gets the point `alert_flood` (source `workspace`, warning, `DefaultOn`), once an hour for each object, unless
  the object is muted, its rule is off or a maintenance window covers it. A condition that opens first over the limit
  is not announced later either. Other kinds of the object, `Mandatory` kinds, hub events and the single notices a
  window holds (`S20-ALR-5` counts them) are not cut off.

### hub_health

- **S1-ENG-17** Job `alerting_hub_health`, every minute: reads the Stage 0 health snapshot; every component that is not
  OK → `Open` of `hub:hub:<component>:hub_health` (reason = the component's detail, ≤ 500 bytes, URL `/admin/system`),
  every open `hub_health` incident whose component is OK again → `Resolve`. The database counts as the component
  `database`. So a second failure is announced while the first one lasts (owner, 2026-12-31). An open incident without
  a component, as versions up to 0.4 kept it, closes at the first run: without a message while a component fails, with
  the usual recovery otherwise. Runs in its own `db.Write`, for at most 20 s of real time.
- **S1-ENG-21** The same job opens an incident `hub:hub:job:<name>:hub_health` for every late job (`S0-JOB-8`), with its last
  error as the reason, and resolves it once a run of that job succeeds, or ends in any way when the job has `OwnAlert`. Failures count only from the last moment the
  snapshot said that the database fails or the write of this job failed: most jobs fail with the database, which has an
  incident of its own. A late job changes neither `/api/watchet/health` nor the external heartbeat (owner, 2026-12-31).
- **S1-ENG-18** When that write fails with a DB error (not a cancelled context), or does not end within its 20 s while the
  snapshot says that the database fails, the job sends directly: it reads
  the enabled hub channels through the read pool, renders `hub_health` opened with the failure, and calls each
  notifier once, with no log row and without waiting for a send slot (S1-OUT-1); at most once per
  60 minutes, counted from the moment a channel accepted the message; until then every run tries again. An email
  channel sends this message without a reservation (S15-LIM-1) when the database takes none within 3 s. A write given up
  that still commits opens its incidents, and their messages follow the direct one. A read failure
  is logged and nothing else happens.

## Delivery (`internal/hub/notify`)

```go
type Message struct {
    Event    string // "opened" | "resolved" | "reminder" | "test" | "point"
    Severity alerting.Severity
    Title    string // "shop.example.com is DOWN"
    Body     string // reason, started, duration on resolve
    URL      string // public URL + incident url
    Fields   map[string]string
    At       time.Time
}
type Notifier interface {
    Kind() string // "telegram" | "ntfy" | "webhook" | "email"
    Send(ctx context.Context, cfg json.RawMessage, m Message) error
}
```

`Message` and `Notifier` are the types above. `notify.Register(Notifier)` before freeze; Block A
registers only Telegram.

- **S1-OUT-1** Sender loop: woken by the engine, by a 1 s ticker and on start. It loads due rows (`pending`,
  `next_attempt_ms ≤ now`) ordered by `created`, `id`, reports (Stage 21) after everything else, at most 100 per pass, and skips a row while an earlier row
  of the same `(incident_id, channel_id)` is still `pending`. Rows of one channel are sent one at a time; channels
  run in parallel: at most 2 at once for one workspace and 8 for all workspaces, and 4 for the hub's channels, which
  have slots of their own, so receivers that never answer hold up only their own workspace.
- **S1-OUT-2** The engine renders at insert time: `title` (≤ 200 bytes) and `body` (the `Message` as JSON,
  ≤ 4096 bytes, `Body` field cut to fit); `URL` = public URL + incident `url`. The sender decodes the stored body
  and never re-renders, so an edit of the source name or rule later does not change a queued message.
- **S1-OUT-3** One attempt: decrypt the channel's current `config`, call `Notifier.Send` with a 15 s timeout, then
  one `db.Write`: success → `state` sent, `sent_ms`, `attempts + 1`, channel `last_status` ok, `last_sent_ms`;
  failure → `attempts + 1`, `error` (redacted, ≤ 500 bytes), `next_attempt_ms` = now + 10 s, 60 s, 300 s after
  attempts 1, 2, 3; the 4th failure → `state` failed, channel `last_status` failed and `last_error`. A row whose
  state changed meanwhile (`skipped` by a resolve) keeps its new state: updates are conditional on `state =
  'pending'`.
- **S1-OUT-4** At least once: the row is marked only after `Send` returns, so a crash between the external call
  and the commit sends that row again after restart with the same row id (`delivery_id`); a crash before the call
  sends it once. Pending rows are resumed on start without any special recovery step. When the result of an attempt
  cannot be written (a full disk, a busy writer), the sender keeps it in memory and tries only the write again, after
  1 s and then twice as long each time up to 60 s; the row is not sent meanwhile, and `sent_ms` is the time of the
  send.
- **S1-OUT-5** Channel deleted, disabled, or its config undecryptable when a row comes due → the row is `skipped`
  with error `channel_unavailable`; no attempt is counted.
- **S1-OUT-6** Rate limit per channel: 20 sends per rolling 60 s. A due row over the limit is not sent: while more
  than 20 rows of a channel are due, the rows beyond the first 20 of the window are set `skipped` with error
  `collapsed`, and one `summary` row (no incident) is queued for the start of the next window: "N more alerts:
  <title>, <title>, … (+M)" with up to 10 titles. At most one pending `summary` per channel; new collapsed rows
  update its body. Messages about one object (the incident's source) take at most 10 of the 20: the rows beyond them
  are collapsed the same way, so an object that keeps opening and resolving leaves room for alerts about others.
  A report (Stage 21) over the limit is not collapsed: all due reports of the channel move to the time it may send again.
- **S1-OUT-7** While `netcheck.Online()` is false the sender attempts nothing for workspace and hub channels, and
  no attempt is counted; due rows wait. On the change back to online it runs a pass at once.
- **S1-OUT-11** While the hub's name servers are silent (`S2-RUN-10`) an attempt that fails without an answer of the receiver
  does not count: the row stays `pending` and is tried again after 1 min. A channel given by an address keeps working, so
  the sender does not stop. An answer with an error counts as always.
- **S1-OUT-8** Test send (`POST channels/{id}/test`): inserts a `test` row (no incident), sends synchronously in
  the request after the commit through the same `Notifier`, records the result like S1-OUT-3 but with no retry,
  and returns `{ok, error?}`. Rate limit S1-QTA-4 applies.
- **S1-OUT-9** Errors stored or returned never contain a channel secret: the sender masks every decrypted config
  value (and its URL-escaped forms) in that call's error text only, never in the hub-wide Stage 0 redaction
  registry (a member chooses these values, and the registry masks every log, audit row and response), and the
  Telegram notifier never returns a `url.Error` (whose text includes the request URL with the bot token) — it
  unwraps it to the operation and cause.

- **S1-OUT-10** A message that a channel gave up on (S1-OUT-3, not a test) opens `channel_failing` (source `channel`,
  critical, `DefaultOn`; for a hub channel `hub_channel_failing`, source `hub`) in the transaction of the result. It goes
  to one channel only: the first of its usual route (S1-ENG-11) that works, else any other enabled one that works; a
  channel works when it is not the failing one and its `last_status` is not `failed`. The next delivered message (a
  test included) resolves it; so do deleting the channel, turning it off and changing its settings.

### Telegram

- **S1-TG-1** Config `{"bot_token","chat_id"}`: `bot_token` matches `^[0-9]{1,20}:[A-Za-z0-9_-]{30,64}$`;
  `chat_id` is a signed 64-bit integer or `@` + 5–32 of `[A-Za-z0-9_]`. Other keys → `validation`.
- **S1-TG-2** Request: `POST {api}/bot{token}/sendMessage`, JSON `{"chat_id","text","parse_mode":"MarkdownV2",
  "disable_web_page_preview":true}`, `{api}` = env `WATCHET_TELEGRAM_API_URL` (default `https://api.telegram.org`;
  must be an absolute `https` URL, or `http` with a loopback host; else the hub refuses to start). The HTTP client
  is the hub egress client (S1-EGR-6).
- **S1-TG-3** Text: line 1 `<icon> *<title>*`, then the body lines, then `[Open](<url>)`; icons: opened/escalated
  🔴 critical, 🟠 warning, 🔵 info; resolved ✅; reminder 🔁; point ℹ️; test 🧪; summary 📋. Every user-provided
  string is escaped for MarkdownV2 (`_*[]()~`>#+-=|{}.!` and `\`), the URL inside `()` escapes `)` and `\`. Text
  over 4096 UTF-16 units is cut and ends with `…`. Golden files cover every event.
- **S1-TG-4** Response: 2xx with `"ok":true` → success. Otherwise the error is `telegram: <status> <description>`
  (description from the JSON, ≤ 200 bytes, redacted); a 429 with `parameters.retry_after` sets the next attempt to
  at least that many seconds.

## Maintenance (`internal/hub/maintenance`)

```go
type Task struct {
    Name   string
    Rollup func(ctx context.Context, tx *db.Tx, hourStart time.Time) error // optional; same write as the watermark
    Prune  func(ctx context.Context, now time.Time, watermark time.Time) error // optional; chunks of 5000 rows
}
func Register(t Task)
func RegisterPurge(name string, f func(ctx context.Context, workspaceID string) error)
```

`Task`, `Register` and `RegisterPurge` are the API above; `Rollup` runs in the write transaction that also
advances the watermark.

- **S1-MNT-1** Job `maintenance_hourly` on Stage 0 `jobs`, cron `5 * * * *` UTC, timeout 50 min. For each task in
  registration order: `Rollup` for every closed hour after its watermark (none stored → only the previous hour),
  advancing `maintenance_state.watermark_ms` after each hour in the same write; then every `Prune`; then
  purges (S1-MNT-4); then `PRAGMA incremental_vacuum(2000)`, repeated until no free page is left while the disk is low (`S0-DB-18`). A failing task is logged and the rest still run;
  the run counts as successful only when every step succeeded.
- **S1-MNT-2** Prune deletes in chunks of at most 5000 rows, each chunk its own `db.WriteLow`, and never deletes a
  row with a time at or after the task's watermark. Platform task `platform`: resolved `incidents` with
  `resolved_ms` older than `retention_incidents_d` (open ones never), `notifications_log` rows not `pending` with
  `created` older than `retention_notifications_d`, `audit_log` rows older than `retention_audit_d`, `invites`
  (S1-MNT-7).
- **S1-MNT-3** Job `maintenance_daily` at 04:15 UTC: `PRAGMA optimize`; job `maintenance_weekly` Sunday 04:30 UTC: `PRAGMA quick_check` through the read
  pool, its result kept for the `db_integrity` health component.
- **S1-MNT-4** Purge: every workspace with `status` deleted, `purge_at ≤ now` and `purged_ms` NULL: each
  registered purge hook in registration order, then the platform rows of that workspace (`notifications_log`,
  `incidents`, `alert_rules`, `notification_channels`, `workspace_members`, `invites`) in chunks, then
  `purged_ms` = now and an audit entry `workspace.purged` (actor `system`). `audit_log` rows of the workspace are
  kept and age out by retention. A hook that fails stops that workspace's purge until the next run; the purge is
  idempotent.
- **S1-MNT-5** Health components: `maintenance` fails when no successful hourly run happened in the last 2 h (the
  first 2 h after start count as OK); `db_integrity` fails after a `quick_check` other than `ok`, until the next
  one passes.
- **S1-MNT-6** Restore hook (`selfbackup.OnRestore`): sets every `pending` `notifications_log` row of the
  restored DB to `skipped` with error `restored` and prints the count to the report writer.
- **S1-MNT-7** An invite is deleted 30 days after it was accepted or expired, a revoked one 30 days after it would have
  expired: it holds the email address of someone who may never have joined. An open invite stays. The audit log keeps
  who invited whom for its own retention.
- **S1-MNT-8** Every table of the schema has a named owner package, and the purge of a workspace empties every table
  that holds something of it: its own rows by the owner's hook or as platform rows, their children by cascade. What
  stays is named with its reason, such as the workspace's own row, its audit entries until they age out, and its
  archived backup repositories (S5-REPO-3). Test: one row of the workspace in every table, then the purge.

## Outbound HTTP guard (`internal/hub/egress`)

```go
type Policy struct{ AllowPrivate bool }
func (s *Service) Hub() *http.Client                                   // hub policy: nothing refused
func (s *Service) Workspace(ctx context.Context, workspaceID string) (*http.Client, error)
func (s *Service) Dialer(p Policy) *net.Dialer
func (s *Service) Invalidate(workspaceID string)                        // after allow_private_targets changes
```

- **S1-EGR-1** The workspace dialer's `Control` hook checks the IP of every connection attempt after resolution,
  so redirects and DNS rebinding are covered. IPv4-mapped IPv6 is unmapped first.
- **S1-EGR-2** Always refused: loopback (`127.0.0.0/8`, `::1`), link-local `169.254.0.0/16` and `fe80::/10`,
  the cloud metadata addresses outside link-local (`fd00:ec2::254` AWS, `fd20:ce::254` Google,
  `100.100.100.200` Alibaba, `fd00:c1::a9fe:a9fe` Oracle, `fd00:a9fe:a9fe::1` Akamai, `fd00:42::42` Scaleway,
  and Azure's WireServer `168.63.129.16`),
  unspecified, multicast, broadcast `255.255.255.255`, and `0.0.0.0/8`.
- **S1-EGR-3** Refused unless `AllowPrivate`: `10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`, `fc00::/7`,
  `100.64.0.0/10`, and the hub's own addresses: every local interface address and the resolved addresses of the
  public and machine URL hosts, refreshed every 5 min by job `egress_addresses` and on settings change.
  Stage 11 adds the reserved and documentation ranges and the hub's subnet broadcasts (S11-EGR-1, S11-EGR-2).
- **S1-EGR-4** A refused connection fails with the exported sentinel `egress.ErrNotAllowed`, text `egress: address
  not allowed`, reachable with `errors.Is` through the `*url.Error` that `net/http` wraps it in; the dialer's own
  error names no address or host, and callers that surface an error never pass the `*url.Error` text on. An
  address refused only because the hub's own addresses are unknown fails with `egress.ErrAddressesUnknown`
  instead (S1-EGR-8).
- **S1-EGR-5** Clients have `Proxy: nil` (environment proxies ignored), dial timeout 5 s, TLS handshake 5 s, at most
  10 redirects; each policy has its own `Transport`. `Invalidate` drops the workspace's cached client and calls
  `CloseIdleConnections` on its old transport, so no pooled connection outlives a policy change.
- **S1-EGR-6** `Hub()` uses the same transport settings with no address check. Used by netcheck, the Telegram
  notifier, the Stage 0 heartbeat when it is next touched, and nothing user-addressable.
- **S1-EGR-7** Tests inject the resolver and the interface lister through an unexported constructor option; the
  production constructor takes neither.
- **S1-EGR-10** Health component `egress_addresses` fails after 10 failed refreshes in a row (about two minutes) while
  the set is unknown (`S1-EGR-8`), so the hub alerts and the outside dead-man's switch is not pinged.
- **S1-EGR-8** A failed refresh (an interface list that cannot be read, a hub name that does not resolve) keeps
  what it could not read from the last good set while the public and machine URLs are the same; what it could read
  is updated. When the URLs changed, or there never was a good set, the set is unknown and every address that
  `AllowPrivate` false would otherwise allow is refused with `egress.ErrAddressesUnknown`, text `egress: hub
  addresses unknown`. An address refused by any other rule still fails with `ErrNotAllowed`. After a failure the
  job runs again in 2, 4, 8 and then every 16 seconds until a refresh works. A check refused this way is not
  counted (S2-RUN-7); a channel send is retried like any transport failure.
- **S1-EGR-9** Every client reads at most 64 KiB of response headers, over HTTP/1 and HTTP/2 alike: Go parses them
  before the caller sees the answer, and at its default of 10 MB two hostile answers exceed the hub's memory
  limit. Over the limit a workspace client fails with `egress.ErrHeadersTooLarge`.

## Network status (`internal/hub/netcheck`)

API: `Online() bool`, `Confirm(ctx) bool`, `OnlineFor() time.Duration`, `Status() Status`.

- **S1-NET-1** Every 30 s (fake clock in tests): a TCP connect with 3 s timeout to each target of
  `settings.netcheck_targets`, in parallel, through the hub dialer. Online = at least one connected. No targets →
  always online. `Confirm` runs one probe at once and updates the state.
- **S1-NET-2** Starting state is online. Offline → online sets the `OnlineFor` origin and fires the registered
  change callbacks (the sender, S1-OUT-7).
- **S1-NET-3** Health component `network` fails while offline for more than 2 min, so `hub_health` (S1-ENG-17)
  opens about 3 min after the loss at the latest and resolves on recovery.
- **S1-NET-4** `netcheck_targets` validation (settings PATCH): comma-separated, 0–5 entries, each `host:port` with
  a port 1–65535 and a host that is an IP or a DNS name; otherwise `validation` on that field. A change takes effect
  at the next probe.
- **S1-NET-5** A PATCH that changes `netcheck_targets` needs confirm `settings.netcheck` [`global`], with an
  authenticator code when two-factor sign-in is on as in `S18-CNF-1`: targets that never answer silence every
  alert. The confirmation also covers a `public_url` or `machine_url` changed, or a limit lowered (`S0-SET-5`), by the
  same request; `settings.urls`
  does not cover the targets. A request that repeats the stored value needs none. The audit entry holds
  `netcheck_targets{from,to}`.

## Quotas (`internal/hub/quota`)

- **S1-QTA-1** `quota.Register(column string, def int)` before freeze; `Check(ctx, tx, workspaceID, column,
  current int64) error` reads the workspace's `limit_<column>` inside the transaction and returns an
  `httpx` 409 `quota_exceeded` ("limit of 10 channels reached") when `current ≥ limit`. An unregistered column
  panics (programming error). `Count(column, counter)` registers, once per registered column and before freeze,
  the counter whose result the column's create path passes as `current`; `Usage` runs every counter (S1-DSH-5).
- **S1-QTA-2** Block A registers `channels` (`limit_channels`, default 10). Hub-level channels have a fixed limit
  of 50.
- **S1-QTA-3** Limits routes (03-api.md) change `allow_private_targets` and registered `limit_*` columns; a limit is
  0–1000; lowering a limit below the current count is allowed and only blocks new creates.
- **S1-QTA-4** Action rate limits through the Stage 0 rate limiter, per user and action: `channels.test` 10 per
  minute, burst 10 → 429 `rate_limited` with `Retry-After`. Later stages add `check-now`, `sites.test`,
  `jobs.run` to the same table.

## Dashboard (`internal/hub/dashboard`)

- **S1-DSH-1** `Register(key, f)` before freeze; a key that is empty, not `^[a-z][a-z0-9_]{0,31}$`, already
  registered, or one of `problems`, `recent`, `notices`, `workspace`, `usage` → error.
- **S1-DSH-2** Summary: `problems` = open incidents of the workspace, ordered critical, warning, info, then
  `started_ms` descending, at most 50; `recent` = last 20 `notifications_log` rows; each registered key's value,
  or `null` when its function fails (the error is logged, the response still 200) or exceeds 2 s.
- **S1-DSH-3** `notices`: mandatory point incidents of the last 30 days in this workspace that no channel has
  delivered yet, `[{incident_id, kind, at, reason}]`: there was no channel to go to, or every send failed, was
  skipped or still waits. The first `sent` row of an incident sets its `delivered_ms`.
- **S1-DSH-4** `workspace`: `{allow_private_targets, limits: {<column>: n}}` for the registered quota columns.
- **S1-DSH-5** `usage`: `{<column>: n}`, what the workspace holds of every registered quota column, counted by the
  `quota.Count(column, counter)` that the column's create path also passes to `Check`: channels of the workspace,
  servers, sites, SSL targets that are not auto-created, error projects that are not deleted, and for `backup_gb`
  the used, trash and reserved bytes of the workspace's unpurged repositories (bytes, while the limit is in GiB).
  `usage` is a reserved key.
