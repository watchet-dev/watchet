# Alerting

How the hub records problems and tells people about them. The binding rules are in
[the Stage 1 implementation spec](spec/impl/stage-1/01-design.md); this page is the working summary.

## Sources, kinds, incidents

A **source type** is a kind of object that can have problems: `site`, `server`, `job`, or the platform's own
`hub` and `workspace`. A feature registers its source type once, with a `SourceResolver` that answers three
questions about one object: which channels it routes to, until when it is muted, and whether it exists in a
workspace.

A **kind** is one problem a source can have, such as `site_down`. It has a default severity (`info`, `warning`,
`critical`), may be a **point** (a single event with no recovery, like "admin joined"), may be on by default, and
may be **mandatory** (it can never be disabled and is recorded even when nothing would receive it).

An **incident** is one open problem: "site X is down". The hub keeps at most one open incident per
`source_type:source_id:detail_id:kind`. Another report of the same problem bumps its count; a higher severity
sends an `escalated` message; a resolve closes it and sends `resolved` with the duration.

The platform registers `hub_health` (critical, about the hub itself, opened when a health component fails) and
`workspace_admin_joined` (a mandatory point raised when a hub admin adds themselves to a workspace or changes
their own role there).

## Engine calls and the transaction rule

Feature code calls the engine through `alerting.Opener`:

| Call | Effect |
|---|---|
| `Open(ctx, tx, event)` | open or bump an incident, queue `opened` or `escalated` |
| `Resolve(ctx, tx, event)` | close the incident, queue `resolved` |
| `ResolveAll(ctx, tx, sourceType, sourceID, reason)` | close every open incident of a deleted object |
| `Notify(ctx, tx, event)` | record a point incident and queue `point` |

Every call runs inside the caller's write transaction, next to the row that caused it. The engine never starts a
transaction and never touches the network. If the caller's transaction rolls back, the incident and its queued
messages disappear with it. The sender is woken only after the commit.

## Rules and routing

Each workspace has one **global rule** per kind (seeded, enabled per the kind's default) and any number of
**per-target overrides** for one object. The override wins over the global rule. A rule can carry its own
channel list; otherwise the object's resolver channels are used, and then the workspace's default channels. A
muted object queues nothing until the mute ends. A rule with `repeat_s` sends a `reminder` while the incident
stays open.

Hub routes (`/api/watchet/hub/...`) manage the hub's own channels, rules and incidents; the source `hub` has a
single target, `hub`.

## Delivery guarantees

`notifications_log` is an outbox. Each queued message is one row per channel, written in the same transaction as
the incident. The sender:

- sends rows in order per incident and channel, up to four channels in parallel; a slow channel does not hold
  back the others;
- retries a failed attempt after 10 s, 60 s and 300 s, then marks it `failed` and the channel's last status;
- keeps at most 20 sends per channel per minute and folds the rest into one `summary` message (the window is in
  memory and starts empty after a restart);
- pauses while the network check says the hub is offline, without counting attempts;
- delivers **at least once**: a crash during a send repeats that message once after restart, with the same
  delivery id; nothing is lost;
- when an incident resolves while its `opened` message is still pending, skips the stale rows and sends only the
  recovery ("Was down 12:03–12:41 (38 min)").

When the database itself fails, `hub_health` goes straight to the hub channels without a log row, at most once an
hour. Restoring a self-backup marks pending rows `skipped`, so old alerts are not sent after a restore.

Retention: resolved incidents and finished deliveries older than their retention settings are pruned hourly in
chunks. Rows of an open incident are kept until it resolves. A point incident that notified nobody stays at
least 30 days, so the dashboard can show it as a notice.

## Adding a notifier

1. Implement `notify.Notifier`: `Kind()` returns the channel type, `Send(ctx, config, message)` delivers one
   message. Use the hub client from `egress.Hub()`, never `http.DefaultClient`.
2. Never return an error that carries a secret; strip request URLs and tokens.
3. Return an error with a `RetryAfter() time.Duration` method when the service asks you to slow down, and one
   with `Permanent() bool` returning true when a retry cannot help (Telegram's 403: the bot was blocked).
4. Register it on the sender before freeze, add the type to the channel type check and its config validation.

Telegram is the only notifier today. Its API address comes from `WATCHET_TELEGRAM_API_URL` (default
`https://api.telegram.org`).

## Telegram channels

A Telegram channel sends through one of two bots:

- **The bot of this hub.** The hub admin sets its token in **Admin → Settings → Telegram bot**; the hub checks it
  with `getMe`, stores it encrypted, and uses a new token without a restart. Whoever may manage channels then
  picks "Telegram: bot of this hub", chooses a private chat or a group, and opens the `t.me` link the form shows.
  Pressing Start sends the bot `/start <code>`; the hub creates the channel with that chat and the bot answers in
  the chat. The code is single-use, valid for 15 minutes, and stored only as its hash. A repeated or redelivered
  Start keeps the one channel. Admin → Hub alerts connects hub channels the same way.
- **Your own bot.** A token from @BotFather and a chat ID, entered in the form, as before.

The hub receives the bot's messages by long polling (`getUpdates`), so it needs no public URL. Telegram gives a
bot's messages to one receiver only: **each hub needs a bot of its own.** A second hub, or a webhook, on the same
token shows as a conflict in Admin → Settings and Admin → System. A hub bot channel uses the token stored at the
time of each send; after the token is changed to another bot, its chats need to be connected again.

Every channel has a language (English or Russian) and a time zone, by default those of the account that created
or connected it. Alert messages, the test notification and the bot's replies use them. A message is short:

```
🔴 example.com is down
Workspace: Client A
Reason: HTTP 502
Since 14:05 (5 min)
Open in Watchet
```

When Telegram answers 403 (the bot was blocked or removed from the group), the delivery fails at once without
retries and the channel shows as failed until a delivery succeeds again, for example after the bot is unblocked or
added back; nothing is deleted. Connecting the chat again through a new link makes a new channel. Messages queued
before an upgrade keep their old text.

## Private targets

Workspace code reaches the network only through `egress.Workspace`. That client refuses loopback, link-local
(including cloud metadata), private, CGNAT (Tailscale) and the hub's own addresses, checks every resolved address
at connect time (so DNS rebinding and redirects cannot get around it), and ignores proxy variables. An IPv6 address
that carries an IPv4 address (NAT64 `64:ff9b::/96` and `64:ff9b:1::/48`, 6to4, Teredo, IPv4-compatible) is judged
by that IPv4 address too, so a NAT64 gateway cannot be used to reach a private IPv4 network. An admin can
set `allow_private_targets` for one workspace (**Admin → Workspaces → Private targets**, or
`PATCH /api/watchet/workspaces/{id}/limits`, with confirmation);
then private and hub addresses are allowed, loopback and metadata never.

## Network check

The hub probes `netcheck_targets` (settings, default `1.1.1.1:443,8.8.8.8:443,9.9.9.9:443`) every 30 s with a
TCP connect. It is online while any target answers. An empty list means always online. After 2 minutes offline
the `network` health component fails and `hub_health` opens; delivery resumes as soon as a probe succeeds.
`GET /api/watchet/hub/netcheck` shows the last result.
