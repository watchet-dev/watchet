# Alerting engine

How the hub records problems and delivers notifications, for code that raises alerts or adds a channel type.
What users see and configure is in the [alerting guide](../alerting.md); the binding rules are in
[the platform spec](../spec/impl/stage-1/01-design.md).

## Sources, kinds, incidents

A **source type** is a kind of object that can have problems: `site`, `server`, `job`, or the platform's own
`hub`, `workspace` and `channel`. A feature registers its source type once, with a `SourceResolver` that answers three
questions about one object: which channels it routes to, until when it is muted, and whether it exists in a
workspace. A resolver may also implement `CoveredSource` (the objects a maintenance window must cover to hold its
alerts; without it only a window of the whole workspace does), `Rechecker` (look at the object again before an alert
held by a window goes out) and `Digester` (word the single notices a window held as one message).

A **kind** is one problem a source can have, such as `site_down`. It has a default severity (`info`, `warning`,
`critical`), may be a **point** (a single event with no recovery, like "admin joined"), may be on by default, and
may be **mandatory** (it can never be disabled and is recorded even when nothing would receive it).

An **incident** is one open problem: "site X is down". The hub keeps at most one open incident per
`source_type:source_id:detail_id:kind`. Another report of the same problem bumps its count; a higher severity
sends an `escalated` message; a resolve closes it and sends `resolved` with the duration.

The platform registers `hub_health` (critical, about the hub itself, opened when a health component fails),
`workspace_admin_joined` (a mandatory point raised when a hub admin adds themselves to a workspace or changes
their own role there), `channel_failing` and `hub_channel_failing` (a channel gave up on a message; told by one other
channel that works) and `alert_flood` (below).

Two limits keep an object from filling the database (`internal/hub/alerting/flood.go`). A condition that opened 20
times in an hour opens its last incident again, with the message held for the next minute job. After 200 incidents of
one kind about one object in an hour the next ones are not recorded: `Open` and `Notify` return nil, and the workspace
gets one `alert_flood` point.

## Engine calls and the transaction rule

Feature code calls the engine through `alerting.Opener`:

| Call | Effect |
|---|---|
| `Open(ctx, tx, event)` | open, open again or bump an incident, queue `opened` or `escalated` |
| `Resolve(ctx, tx, event)` | close the incident, queue `resolved` |
| `ResolveAll(ctx, tx, sourceType, sourceID, reason)` | close every open incident of a deleted object |
| `Notify(ctx, tx, event)` | record a point incident and queue `point` |

Every call runs inside the caller's write transaction, next to the row that caused it. The engine never starts a
transaction and never touches the network. If the caller's transaction rolls back, the incident and its queued
messages disappear with it. The sender is woken only after the commit.

## Rules and routing

Each workspace has one global rule per kind (seeded, enabled per the kind's default) and any number of
per-target overrides for one object. The override wins over the global rule. A rule can carry its own channel
list; otherwise the object's resolver channels are used, and then the workspace's default channels. A mandatory
kind goes to the default channels in every case. A muted
object queues nothing until the mute ends. A maintenance window that covers the object holds its messages the same
way (`internal/hub/alerting/window.go`), single notices included; a mandatory kind passes both. A rule with
`repeat_s` sends a `reminder` while the incident stays open. Hub routes (`/api/watchet/hub/...`) manage the hub's own channels, rules and incidents; the source `hub`
has a single target, `hub`.

## Delivery

`notifications_log` is an outbox. Each queued message is one row per channel, written in the same transaction as
the incident. The sender:

- sends rows in order per incident and channel, several channels in parallel: two for one workspace, eight for all
  of them, and four of their own for hub channels, so receivers that hang delay only their own workspace;
- retries a failed attempt after 10 s, 60 s and 300 s, then marks it `failed` and the channel's last status;
- keeps at most 20 sends per channel per minute, 10 of them about one object, and folds the rest into one `summary` message (the window is in
  memory and starts empty after a restart);
- pauses while the network check says the hub is offline, without counting attempts;
- delivers at least once: a crash during a send repeats that message once after restart, with the same
  delivery id. A result the database refuses is kept in memory and written later; its message is not sent again;
- when an incident resolves while its `opened` message is still pending, skips the stale rows and sends only the
  recovery ("Was down 12:03–12:41 (38 min)").

`hub_health` keeps one incident per failing component of the hub and one per background job that does not get its work done
(`jobs.Runner.Late`: failing for 5 minutes and 3 runs, or not ending). When the database itself fails or its writer hangs,
the alert goes straight to the hub channels without a log row, at most once an hour after one of them accepted it;
email channels then send it without a reservation against the daily limits. Restoring a self-backup marks pending rows `skipped`.

Retention: resolved incidents and finished deliveries older than their retention settings are pruned hourly in
chunks. Rows of an open incident are kept until it resolves. A point incident that reached no channel (its
`delivered_ms` is empty) stays at least 30 days, so the dashboard can show it as a notice.

## Adding a notifier

1. Implement `notify.Notifier`: `Kind()` returns the channel type, `Send(ctx, config, message)` delivers one
   message. A notifier that posts to a URL the user typed takes its client from `notify.HTTPClient(ctx, clients)`:
   the workspace's egress policy for a workspace channel, private targets allowed for a hub channel, no
   redirects. `notify.Unreachable` and `notify.Answer` turn the result of `client.Do` into the errors below. Never use
   `http.DefaultClient`.
2. Never return an error that carries a secret; strip request URLs and tokens.
3. Return an error with a `RetryAfter() time.Duration` method when the service asks you to slow down, one with
   `Permanent() bool` returning true when a retry cannot help (Telegram's 403: the bot was blocked), and a
   `*notify.Skip` when the message must not go out at all (an email over a daily limit): the delivery is marked
   skipped with its code, without retries.
4. Register it on the sender before freeze, add the type to the channel type check, and its config parsing,
   merging and masked view to `notify/api/channels.go`. A new type also widens the `type` check of
   `notification_channels`, which takes a migration that rebuilds the table.
5. A notifier that needs the ID of the message it sent implements `notify.RefSender`; the sender keeps the
   returned ref in `notifications_log.ref` (Telegram keeps the `message_id` there for its buttons). One whose
   message must not be folded into the rate limit's summary implements `notify.RateExempt` (Pushover's recovery
   that cancels the emergency repeats).

The notifiers are Telegram, webhook, ntfy, email, Slack (also Mattermost), Discord and Google Chat (one package,
`notify/chat`) and Pushover. Telegram's API address comes from
`WATCHET_TELEGRAM_API_URL`. Email goes through the hub's dialer to the SMTP server in the settings, and reserves
its recipients in `email_sends` in one write transaction before it connects, so concurrent sends never pass the
workspace's or the hub's limit for the last 24 hours together; a failed attempt gives its reservation back. One
object gets at most half of the workspace's limit (plus the recoveries of incidents already announced), a tenth of the workspace's is kept for objects without an email in
that time, and a tenth of the hub's is reserved for hub channels.

## The hub's Telegram bot

The binding rules are in [the Telegram bot spec](../spec/impl/stage-9/00-telegram-bot.md). A chat linked through
the hub's bot is an ordinary `telegram` channel whose config marks it `hub_bot`; it sends with the token stored at
the time of each send. The hub checks a new token with `getMe`, stores it encrypted and uses it without a restart.
It receives the bot's messages by long polling (`getUpdates`), so a second receiver on the same token (another hub,
a webhook) is a conflict, shown in Admin → Settings and System but not as a health component.

Alerts of an open incident sent through the hub's bot carry inline buttons whose callback data name the delivery:
`a:<delivery>` acknowledges, `m1:`, `m8:` and `m24:` mute. The bot asks `getUpdates` for `callback_query` too. A
press counts only when the delivery was sent, its stored `message_id` and the channel's chat match the callback,
and the channel is on and still uses the current bot. It then calls the alerting engine (`AckFromChat`, `MuteFromChat`),
which mutes through the source's `alerting.Muter` and writes the audit entry with the actor `telegram`. Press IDs
are kept in `telegram_presses` for a day, so a redelivered press changes nothing. After a press the bot answers
the callback and appends the result line to the message (`editMessageText`, keeping its entities), or only edits
the keyboard when the message is too long or not accessible.

The channel form shows a `t.me` link with a one-time code. Pressing Start sends `/start <code>`; the hub creates
the channel with that chat and the bot answers there. The code is single-use, valid for 15 minutes and stored only
as its hash; a repeated or redelivered Start keeps the one channel. Messages use the channel's language and
time zone; rows queued before an upgrade keep their old text.

## Egress guard

Workspace code reaches the network only through `egress.Workspace`. That client refuses loopback, link-local
(including cloud metadata), private, CGNAT (Tailscale), reserved and documentation ranges and the hub's own
addresses, checks every resolved address at connect time (so DNS rebinding and redirects cannot get around it),
and ignores proxy variables. An IPv6 address that carries an IPv4 address (mapped, translated `::ffff:0:0:0/96`,
NAT64 `64:ff9b::/96` and `64:ff9b:1::/48`, 6to4, Teredo, IPv4-compatible) is judged by that IPv4 address too. A
workspace with `allow_private_targets` may reach private, reserved and hub addresses, never loopback, metadata,
multicast or a broadcast address, including the broadcast address of each of the hub's subnets.

TCP and ping checks resolve their host once with `egress.ResolveWorkspace`, which refuses the target when any
address is refused, then connect or send only to those addresses: TCP through `egress.DialWorkspaceAddr`, ping
through `egress.DialPing`, an unprivileged ICMP datagram socket that is checked again right before `connect`.

DNS checks (`internal/hub/sites/probe/dns.go`) send their own queries, built and read with `dnsmessage`. A server the
user named is a target like a TCP one: `egress.ResolveWorkspace`, then `egress.DialWorkspace`. The hub's name servers
(`egress.Resolvers`, from `/etc/resolv.conf`) are the hub's configuration and are reached through the hub dialer, so
what they alone know is kept from a workspace without private targets: internal names are refused, also as the target
of an alias in an answer, and private addresses in an answer are hidden.
