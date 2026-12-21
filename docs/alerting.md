# Alerting

When something breaks (a site goes down, a certificate nears expiry, a server goes offline, a backup fails, a new
error appears), the hub opens an **incident** and sends a notification. When the problem is gone it resolves the
incident and sends a second message with how long it lasted. Telegram is the only channel type today.

Channels and alert rules are managed on the workspace's **Notifications** page by members with the permission
"Manage channels and alert rules". Everyone in the workspace can see incidents. How the engine works inside is
in [docs/dev/alerting.md](dev/alerting.md).

## Connect Telegram

A Telegram channel sends through the hub's own bot or through a bot of yours. Until a workspace has a channel,
incidents are recorded but sent nowhere.

### Through the bot of this hub

Once a hub admin has set up the hub's bot (below), nobody needs a bot or a chat ID of their own:

1. Open **Notifications → Channels**, press **Add channel** and pick **Telegram: bot of this hub**.
2. Choose **Private chat** or **Group**, the **Language** and **Time zone** of the messages, and press
   **Create link**.
3. Open the link in Telegram and press **Start**; for a group, choose the group and add the bot. The form updates
   by itself once the chat is connected, and the bot answers in the chat. The link works once, for 15 minutes.
4. Press **Send test**.

**Setting up the hub's bot** (hub admins): in Telegram, open [@BotFather](https://t.me/BotFather), send `/newbot`
and follow its questions. Paste the token it replies with into **Admin → Settings → Telegram bot**. The hub checks
it, stores it encrypted and starts at once. The hub talks to Telegram by polling, so it needs no public address.

Telegram hands a bot's messages to one receiver only, so **each hub needs a bot of its own**. If another hub or a
webhook uses the same token, Admin → Settings and Admin → System show "Conflict". After you replace the token with
another bot, connect the chats again.

### Through your own bot

1. Create a bot with [@BotFather](https://t.me/BotFather) as above. Do not reuse the token of a hub's bot.
2. Find the chat ID of where alerts go:
   - **a group**: add the bot to the group and send a message in it that mentions the bot. Open
     `https://api.telegram.org/bot<token>/getUpdates` in a browser and take `chat.id` from the reply, a negative
     number;
   - **a channel**: add the bot as an administrator that can post. A public channel can be given as `@name`;
   - **a private chat with you**: send `/start` to the bot, then read `chat.id` from `getUpdates` as above.
3. Open **Notifications → Channels**, press **Add channel**, pick **Telegram: your own bot (token and chat ID)**
   and fill in **Bot token**, **Chat ID**, **Language** and **Time zone**.
4. Press **Send test**. "Test message sent" means the chat received it; otherwise you see why Telegram refused.

The token is stored encrypted and never shown again; to change it, enter a new one.

### Every channel

Turn on **Default channel** for the channels that should get every alert whose rule names no channels. A message
is short and uses the channel's language and time zone, which default to those of the person who adds it:

```
🔴 example.com is down
Workspace: Client A
Reason: HTTP 502
Since 14:05 (5 min)
Open in Watchet
```

When the bot is blocked or removed from the chat, deliveries fail at once and the channel shows as failed until a
delivery succeeds again, for example after the bot is unblocked or added back. Nothing is deleted.

## Incidents

The **Incidents** page lists open incidents by default; filter by state, source (sites, certificates, servers,
error projects, backup jobs, backup storage, workspace), object and kind. An incident's page shows the reason,
the facts the check recorded and the notifications sent for it. A developer can **acknowledge** an open incident
so the team sees someone is on it; acknowledging does not stop reminders.

The hub keeps one open incident per problem: a repeat of the same problem adds to its count, and a worse
severity sends an "escalated" message. New error issues and a few events such as an admin joining the workspace
are single notices with nothing to resolve.

## Rules

**Notifications → Rules** has one workspace rule per alert, such as "Site down" or "CPU high". A rule sets:

- **Threshold** and **For, minutes**, for alerts that have them: CPU above 90% for 5 minutes, for example;
- **Remind every**: repeat the message while the incident stays open, from 5 minutes to 7 days, or never;
- **Channels**: where it goes; none selected means the default channels;
- **Enabled**: rules marked "Required" cannot be turned off.

**Add override** changes a rule for one site, server or backup job; the rest keep the workspace rule. Server
thresholds can also be changed on the server's **Thresholds** tab. The defaults of each area are in its guide:
[sites](sites.md), [servers](servers.md), [errors](errors.md), [backups](backups.md).

## Mute

The **Mute** menu on a site, server or error project silences it for 1 hour, 8 hours, 24 hours, 7 days or a year.
Incidents are still recorded, but nothing is sent until the mute ends or you choose **Unmute**. A site and a
standalone certificate host can also be muted until a set time from their edit form. To mute or unmute several
sites, certificate hosts, servers or heartbeats at once, select them in their list (see
[Groups and bulk actions](sites.md#groups-and-bulk-actions)).

## Delivery

**Notifications → History** lists every message: when, to which channel, what for and whether it arrived.

- A failed send is retried after 10 seconds, 1 minute and 5 minutes, then marked failed.
- A channel gets at most 20 messages a minute; the rest are folded into one "More alerts" message.
- While the hub itself has no internet access, sending pauses and resumes once it is back.
- Nothing is lost: after a crash the hub resends what was in flight, so a message can arrive twice.
- A problem that resolves before its first message went out sends only the recovery: "Was down 12:03–12:41
  (38 min)".

## Alerts about the hub

**Admin → Hub alerts** has its own channels and rules for the hub's health and the backup storage; its
channels connect the same two ways. Workspace channels never get these, and hub channels never get workspace
alerts. Only hub admins see this page.

The hub checks its own internet access every 30 seconds by connecting to the **Network check targets** in
**Admin → Settings** (by default `1.1.1.1:443`, `8.8.8.8:443` and `9.9.9.9:443`). While none of them answers,
failed site and server checks open no incidents and nothing is sent. After 2 minutes offline the hub opens a
health incident. **Admin → System** shows the current state.

## Private targets

Site checks and channel sends cannot reach private networks: loopback, LAN, Tailscale, cloud metadata and the
hub's own addresses are refused, also through DNS tricks and redirects. To monitor a LAN service or a site on the
hub's own server, a hub admin turns on **Allow private targets** for that workspace in
**Admin → Workspaces → Limits and access** and confirms with a password. Loopback, cloud metadata and broadcast
addresses stay blocked even then.
