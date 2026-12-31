# Alerting

When something breaks (a site goes down, a certificate nears expiry, a server goes offline, a backup fails, a new
error appears), the hub opens an **incident** and sends a notification. When the problem is gone it resolves the
incident and sends a second message with how long it lasted. Alerts go to Telegram, Slack, Mattermost, Discord,
Google Chat, Pushover, a webhook, ntfy or email.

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
it, stores it encrypted and starts at once. Saving or removing the bot asks for your own password, and for a code
with [two-factor sign-in](accounts.md#two-factor-sign-in) on. The hub talks to Telegram by polling, so it needs no
public address.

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

## Webhook

A webhook channel posts each alert as signed JSON to a URL of yours. Press **Add channel**, pick **Webhook** and
fill in the **URL**, the **Method** (`POST` or `PUT`) and any **Headers** your receiver needs, such as
`Authorization`. Header values are stored encrypted and never shown again. When you move the URL to another host,
enter the header values again: the stored ones go only to the host they were entered for.

After the first save the form shows the **signing secret** once, with a copy button: the receiver uses it to
check the `X-Watchet-Signature` header. **New secret** in the form replaces it; the old one stops working at once.
The body, the headers and how to check the signature are in [webhooks.md](webhooks.md).

## ntfy

[ntfy](https://ntfy.sh) pushes alerts to the ntfy app on a phone or a computer. Press **Add channel**, pick
**ntfy**, keep the **Server** `https://ntfy.sh` or enter your own ntfy server, and choose a **Topic**; subscribe
to the same topic in the app. On a public server anyone who knows a topic can read it, so pick a name that is hard
to guess, or use an **Access token** for a server or topic that needs one. The token is stored encrypted; when you
change the server, enter it again or remove it.

Critical alerts arrive with the highest priority, warnings and other notices with the default one, and recoveries
with a low one. When the hub has a public URL, tapping a notification opens the object in Watchet.

## Email

An email channel sends each alert to up to 10 addresses, as one email with a plain text and an HTML part. Press
**Add channel**, pick **Email** and enter the **Recipients**, separated by commas or new lines. The choice is
disabled until a hub admin has set up SMTP.

**Setting up SMTP** (hub admins): in **Admin → Settings → Email**, enter the **SMTP server**, the **Port**, the
**Encryption** (STARTTLS, usually on port 587, or TLS, usually on port 465), the **User name** and **Password** if
the server asks for them, and the **Sender address** the server lets you send from. The hub always checks the
server's certificate, and the password is stored encrypted; a new SMTP server needs the password entered again.
Saving and removing the settings ask for your own password, and for a code with
[two-factor sign-in](accounts.md#two-factor-sign-in) on; the hub's audit log shows the old and the new server.
Save, then use **Send test email**: it uses the saved settings and counts against no limit. **Remove settings** stops
all email until SMTP is set up again; email channels stay.

A mail server may refuse one of the channel's addresses, such as a mailbox that no longer exists. The others get the
alert, and **Notifications → History** and **Send test** say which address in the list was refused and why.

**Limits**: each recipient counts as one email. A workspace may send 100 emails in any 24 hours, a limit a hub
admin changes in **Admin → Workspaces → Limits and access** ("Emails a day"); the whole hub may send 300, set
next to the SMTP settings, where the hub's count of the last 24 hours is shown too. An alert over a limit is not
sent: **Notifications → History** shows it as skipped because of the workspace's or the hub's daily email limit.
Emails about one object (a site, a server, a heartbeat) stop at half of the workspace's limit, so one that keeps
failing and recovering cannot use up the emails of the rest; only the recovery of an outage you got an email about
still goes out. A tenth of the workspace's limit is kept for objects
without an email in the last 24 hours, so several noisy ones cannot either. A tenth of the hub's limit is kept for
[alerts about the hub](#alerts-about-the-hub).

## Slack and Mattermost

Create an incoming webhook: in Slack, an app with **Incoming Webhooks** turned on and a webhook added for the
channel; in Mattermost, **Integrations → Incoming Webhooks**. Then press **Add channel**, pick
**Slack / Mattermost** and paste the **Webhook URL**. Each alert arrives as one message with a colored bar: red for
critical, orange for a warning, blue for a notice, green for a recovery. Text inside an alert, such as an
error message with `@channel` or a Markdown link in it, never mentions anyone and never hides an address behind
other words.

## Discord

In the channel's settings, open **Integrations → Webhooks**, create a webhook and press **Copy Webhook URL**. Press
**Add channel**, pick **Discord** and paste it. The hub takes only Discord's own webhook addresses
(`https://discord.com/api/webhooks/…`); add `?thread_id=…` to post into a thread. Alerts never mention anyone.

## Google Chat

In the space, open **Apps & integrations → Webhooks**, add a webhook and copy its URL. Press **Add channel**, pick
**Google Chat** and paste it. The hub takes only Google Chat's own webhook addresses
(`https://chat.googleapis.com/v1/spaces/…`).

The webhook URL of Slack, Mattermost, Discord and Google Chat works as a password: anyone who has it can post to
the channel. The hub stores it encrypted and shows only its host afterwards; to change it, paste a new one.

## Pushover

[Pushover](https://pushover.net) pushes alerts to its app on phones and computers. Create an application on
pushover.net and take its **API token**; your **user key** is on the pushover.net dashboard (a group key sends to
everyone in a delivery group). Press **Add channel**, pick **Pushover** and enter both. They are stored encrypted
and shown masked; to change one, enter a new one.

Critical alerts arrive with high priority and recoveries with a low one. Turn on **Emergency priority for
critical alerts** to have an opened or escalated critical alert repeat on the phone until someone confirms it in
the Pushover app or the incident resolves: **Repeat every** sets how often (30 seconds to 10 minutes) and **For at
most** how long (15 minutes to 3 hours). Pushover counts each repeat against the application's monthly limit. When
the limit is reached or Pushover refuses a message, the delivery fails at once with Pushover's reason.

## Every channel

Turn on **Default channel** for the channels that should get every alert whose rule names no channels. A message
is short and uses the channel's language and time zone, which default to those of the person who adds it:

```
🔴 example.com is down
Workspace: Client A
Reason: HTTP 502
Since 14:05 (5 min)
Open in Watchet
```

When a Telegram bot is blocked or removed from the chat, deliveries fail at once and the channel shows as failed until a
delivery succeeds again, for example after the bot is unblocked or added back. Nothing is deleted. One of the other
channels, a default one first, gets the alert "Channel does not deliver" and hears when it works again; with no other
working channel the overview still names it.

## Incidents

The **Incidents** page lists open incidents by default; filter by state, source (sites, certificates, servers,
error projects, backup jobs, backup storage, channels, workspace), object and kind. An incident's page shows the reason,
the facts the check recorded and the notifications sent for it. A developer can **acknowledge** an open incident
so the team sees someone is on it; acknowledging does not stop reminders.

The hub keeps one open incident per problem: a repeat of the same problem adds to its count, and a worse
severity sends an "escalated" message. New error issues and a few events such as an admin joining the workspace
are single notices with nothing to resolve.

A problem that comes and goes more than 20 times an hour does not fill the list: its last incident opens again, and
you get a message when it stays open for about a minute. When one object causes more than 200 incidents of one kind
within an hour, the hub stops recording them and says so with "Too many alerts": look at the object itself then, a new
problem of this kind may be among those left out.

When the object of an incident disappears (a site is deleted, a container removed, a disk unmounted), the incident
closes with "alert closed" instead of a recovery.

A required notice, such as a hub admin joining the workspace, also shows on the workspace's overview for 30 days
until a channel has delivered it.

## Rules

**Notifications → Rules** has one workspace rule per alert, such as "Site down" or "CPU high". A rule sets:

- **Threshold** and **For, minutes**, for alerts that have them: CPU above 90% for 5 minutes, for example;
- **Remind every**: repeat the message while the incident stays open, from 5 minutes to 7 days, or never;
- **Channels**: where it goes; none selected means the default channels, and so does a rule whose selected channels are
  all turned off. Rules marked "Required" always go to the default channels too;
- **Enabled**: rules marked "Required" cannot be turned off.

**Add override** changes a rule for one site, server or backup job; the rest keep the workspace rule. Server
thresholds can also be changed on the server's **Thresholds** tab, the warning days of a certificate in its edit form,
which also checks it at once; days changed here count for alerts from the next check, within 12 hours, or after
**Recheck**. An error project turns on **Alert on spikes** in its **Settings**. All of these make an override: a copy of
the workspace rule, with its channels at that moment, that later changes of the workspace rule do not reach. The defaults
of each area are in its guide:
[sites](sites.md), [servers](servers.md), [errors](errors.md), [backups](backups.md).

## Mute

The **Mute** menu on a site, server or error project silences it for 1 hour, 8 hours, 24 hours, 7 days or a year.
Incidents are still recorded, but no alert is sent until the mute ends or you choose **Unmute**. A site and a
standalone certificate host can also be muted until a set time from their edit form. To mute or unmute several
sites, certificate hosts, servers or heartbeats at once, select them in their list (see
[Groups and bulk actions](sites.md#groups-and-bulk-actions)).

Within a minute after the mute ends, the hub sends the alert of every incident that began during it and is still
open, with the time it began ("Since 14:05 (3 h)"), and the alert of one whose severity rose meanwhile. An
incident that began and resolved during the mute sends nothing, and single notices such as a new error are not
sent later.

For planned work, a [maintenance window](maintenance.md) silences several objects or the whole workspace at a set
time, and downtime inside it does not count against uptime.

## Buttons in Telegram

A Telegram alert about an open incident carries the button **Acknowledge** and, for a site, a certificate host, a
server or a heartbeat, the buttons **1 h**, **8 h** and **24 h**, which mute the object from that moment. This
works in chats connected through the hub's own bot (above), not with a bot of your own. Anyone in the chat can
press:

- **Acknowledge** acknowledges the incident as its page does. The message gets the line
  `✅ Acknowledged by Ivan Petrov (@ivan)`, the incident shows the same name, and the audit log has an entry with
  Telegram as the actor.
- A mute button mutes the object as its **Mute** menu does; a longer mute already set stays. The message gets
  the line `🔕 Muted until 18:00 by Ivan Petrov (@ivan)` in the channel's time zone, which a later mute replaces. A
  certificate host that follows its sites mutes those sites instead.

Buttons work only on the message the hub sent to that chat, and only while the channel is turned on: otherwise, as in
a forwarded copy or another chat, they answer "This button does not work here". After the incident resolves, a press
answers "Incident already resolved" and removes the buttons from that message; the hub does not change old messages
by itself. Backup and hub incidents get only **Acknowledge**, and single notices such as a new error get no buttons.

## Delivery

**Notifications → History** lists every message: when, to which channel, what for and whether it arrived.

- A failed send is retried after 10 seconds, 1 minute and 5 minutes, then marked failed. An answer a retry
  cannot change fails at once: Telegram refusing the chat, a mail server rejecting the message (a 5xx answer), or
  Pushover refusing it (a 4xx answer).
- A channel gets at most 20 messages a minute, 10 of them about one object; the rest are folded into one "More
  alerts" message. A Pushover recovery that stops an emergency's repeats is always sent on its own.
- Every channel that was told about a problem, by its alert, a reminder or a "More alerts" message, also gets the
  recovery.
- While the hub itself has no internet access, sending pauses and resumes once it is back. Reminders do not pile up
  meanwhile: a channel gets no reminder while an earlier message of the same incident waits.
- Nothing is lost: after a crash the hub resends what was in flight, so a message can arrive twice.
- A problem that resolves before its first message went out sends only the recovery: "Was down 12:03–12:41
  (38 min)".

## Alerts about the hub

**Admin → Hub alerts** has its own channels and rules for the hub's health and the backup storage; its
channels are added the same way. Workspace channels never get these, and hub channels never get workspace
alerts. Only hub admins see this page.

A **background job** in such an alert is a part of the hub's own work, for example the start of scheduled backups. The
alert means that its runs fail one after another or that one never ends; the reason holds the last error. It closes when
the job works again. **Admin → System** lists the jobs with their last run.

The hub checks its own internet access every 30 seconds by connecting to the **Network check targets** in
**Admin → Settings** (by default `1.1.1.1:443`, `8.8.8.8:443` and `9.9.9.9:443`). While none of them answers,
failed site and server checks open no incidents and nothing is sent. After 2 minutes offline the hub opens a
health incident. **Admin → System** shows the current state. Because wrong targets silence every alert, changing
them asks for your password, and for a code with [two-factor sign-in](accounts.md#two-factor-sign-in) on.

## Private targets

Site checks and channel sends cannot reach private networks: loopback, LAN, Tailscale, cloud metadata and the
hub's own addresses are refused, also through DNS tricks and redirects. To monitor a LAN service or a site on the
hub's own server, a hub admin turns on **Allow private targets** for that workspace in
**Admin → Workspaces → Limits and access** and confirms with a password. Loopback, cloud metadata and broadcast
addresses stay blocked even then.

Channels of the hub (Admin → Hub alerts) are a hub admin's own: their webhooks, Mattermost and ntfy servers may be
in a LAN, Tailscale or Docker network without any setting, while loopback, link-local, cloud metadata and broadcast
addresses are refused. The Telegram API and the SMTP server are reached from the hub without these checks.
