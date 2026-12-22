# Stage 16. Chat and push channels, Telegram buttons

Four channel types join the ones of Stage 15 behind the same `Notifier` interface: Slack (Mattermost takes the same
format), Discord and Google Chat through incoming webhooks, and Pushover through its API. Each takes one HTTP request
in its own message format, built with the standard library. Alerts sent through the hub's own Telegram bot (Stage 9)
get **Acknowledge** and **Mute** buttons, so an alert can be handled from a phone.

Owner decisions (2026-12-21): the whole webhook URL of Slack, Discord and Google Chat is a secret; Discord and Google
Chat take only their official addresses, Slack any `http` or `https` URL, so a Mattermost server works; the
emergency priority of Pushover is a per-channel option with its own repeat interval and duration; a button pressed
after the incident resolved answers so and removes the buttons of that message, and the hub never edits old messages
on its own. Not planned: Microsoft Teams, Matrix, Gotify.

## Data (migration `0021_chat_channels.sql`)

- `notification_channels.type` also allows `slack`, `discord`, `googlechat` and `pushover`. SQLite cannot alter a
  CHECK, so the table is rebuilt as in S11-MIG-1, with every row, ID and reference kept.
- `notifications_log.ref`: the ID the service gave the sent message (a Telegram `message_id`), `''` otherwise.
- `incidents.acked_by`: the Telegram name of whoever acknowledged the incident with a button, `''` otherwise.
- `telegram_presses`: the IDs of the button presses handled in the last 24 hours, so a press Telegram delivers again
  changes nothing.

## Channels

- **S16-CH-1** `POST …/channels` and `PATCH …/channels/{id}` (workspace and hub, S15-CH-1) also take `slack`,
  `discord`, `googlechat` and `pushover`, checked by type as in S15-CH-1: an unknown field, a missing required one or
  a bad value gives 400 `validation` on `config` or `config.<field>`. A PATCH without `url` (or without `token` or
  `user` for Pushover) keeps the stored value.
- **S16-CH-2** The webhook URL of a Slack, Discord or Google Chat channel is sealed with the config and never shown:
  views carry its `host` only, masked for an observer. Pushover's `token` and `user` are masked in every view. No
  log line or audit row holds them, and error texts mask them (S15-CH-2).
- **S16-CH-3** Requests of a workspace channel go through the workspace's egress policy, those of a hub channel
  through the hub's policy with private targets allowed (S15-CH-3); a Slack URL may therefore name a Mattermost
  server on a private network only where private targets are allowed. Redirects are not followed.

## Slack and Mattermost (`internal/hub/notify/chat`)

- **S16-SL-1** Config `{url}`: an absolute `http` or `https` URL without user info or fragment, at most 2048 bytes;
  a query is allowed.
- **S16-SL-2** A send posts JSON with one attachment `{"fallback", "color", "title", "text", "footer", "ts"}`:
  `fallback` and `title` are the icon and the title, `text` the body and an `Open in Watchet` link in the channel's
  language when the incident URL is absolute, `color` red for critical, orange for warning, blue for info, green for
  a resolve and grey for a test or a summary, `footer` `Watchet` and `ts` the event time. `&`, `<` and `>` in the
  texts are escaped as Slack requires. Mattermost reads mentions and Markdown in an attachment, so a zero-width space
  follows every `@` and `]` of the title and the body: alert text never pings anyone (`@channel`) and never becomes a
  link with words of its own or an image.
- **S16-SL-3** A 2xx answer is sent; any other fails with `slack: HTTP <status>` and is retried as in S15-WH-4.

## Discord (`internal/hub/notify/chat`)

- **S16-DC-1** Config `{url}`: `https://discord.com`, `discordapp.com`, `ptb.discord.com` or `canary.discord.com`
  with the path `/api/webhooks/<id>/<token>` (an API version segment such as `/api/v10` allowed) and no query other
  than `thread_id`; anything else gives 400 `discord_url` on `config.url`.
- **S16-DC-2** A send posts JSON with one embed: `title` the icon and the title (at most 256 characters),
  `description` the body and an `Open in Watchet` link (at most 4096 characters), `color` as in S16-SL-2,
  `timestamp` the event time, and `allowed_mentions` empty, so an alert text never pings anyone. Markdown
  characters of the title and the body are escaped.
- **S16-DC-3** A 2xx answer is sent; any other fails with `discord: HTTP <status>` and is retried as in S15-WH-4,
  after a 429 no sooner than its `Retry-After`.

## Google Chat (`internal/hub/notify/chat`)

- **S16-GC-1** Config `{url}`: `https://chat.googleapis.com/v1/spaces/<space>/messages` with the `key` and `token`
  of the incoming webhook in the query; anything else gives 400 `googlechat_url` on `config.url`.
- **S16-GC-2** A send posts JSON `{"text"}`: the icon and the title in bold, the body, and an `Open in Watchet` link
  as `<url|label>`. A `<` in the title or the body is followed by a zero-width space, so alert text never becomes a
  mention (`<users/all>`) or a link.
- **S16-GC-3** A 2xx answer is sent; any other fails with `googlechat: HTTP <status>` and is retried as in
  S15-WH-4.

## Pushover (`internal/hub/notify/pushover`)

- **S16-PO-1** Config `{token, user, emergency, retry_s, expire_s}`: `token` the application's API token and `user`
  the user or group key, each 30 letters and digits; `emergency` off by default; `retry_s` at least 30 and
  `expire_s` at most 10800, `retry_s` not above `expire_s`, defaults 60 and 3600.
- **S16-PO-2** A send posts a form to `https://api.pushover.net/1/messages.json`: `token`, `user`, `title` (at most
  250 characters), `message` (the body, or the title when it is empty, at most 1024 characters), `url` and
  `url_title` (`Open in Watchet`) when the incident URL is absolute, `timestamp`, and `priority`: 2 for an opened
  or escalated critical alert when `emergency` is on, with `retry` and `expire` from the config; 1 for any other
  critical alert; 0 for warning, info, a test and a summary; -1 for a resolve.
- **S16-PO-3** A 2xx answer is sent. A 4xx answer, the monthly limit's 429 included, fails at once without retries
  with `pushover: HTTP <status>` and Pushover's first error text; a 5xx answer or a transport failure is retried as
  in S1-OUT-3.
- **S16-PO-4** An emergency message carries its incident's ID in `tags`. The recovery of a critical incident on a
  channel with `emergency` on first cancels those repeats (`POST
  https://api.pushover.net/1/receipts/cancel_by_tag/<incident>.json` with the token), then is sent. A 4xx answer to
  the cancel still sends the recovery; any other failure fails it, and its retry cancels again. Such a recovery is
  never folded into the rate limit's summary (S1-OUT-6): it is sent even when the channel is over the limit.

## Telegram buttons (`internal/hub/notify/telegram`, `internal/hub/notify/hubbot`)

- **S16-TG-1** A message of an open incident (opened, escalated, reminder) sent through the hub's own bot carries
  an **Acknowledge** button and, when the incident's object can be muted (a server, a site, an SSL target or a
  heartbeat), a row **🔕 1 h**, **🔕 8 h**, **🔕 24 h**, in the channel's language. A resolve, a point alert, a test,
  a summary and a channel with its own bot get no buttons. The hub keeps the sent message's ID with the delivery.
- **S16-TG-2** A press counts only when its chat is the channel's chat, its message is the one the hub sent for
  that delivery, and the channel is on and still uses the current bot; otherwise, a forwarded copy included, it answers
  "This button does not work here" and changes nothing.
- **S16-TG-3** **Acknowledge** acknowledges the incident as the incident page does and keeps the presser's Telegram
  name (`Ivan Petrov (@ivan)`) on the incident; it writes audit `incident.ack` with the actor `telegram` and the
  name. The message gets the line `✅ Acknowledged by Ivan Petrov (@ivan)` and loses its Acknowledge button. An
  incident already acknowledged answers "Already acknowledged" and loses the button the same way.
- **S16-TG-4** **Mute** mutes the incident's object for the hours pressed, from the press, as the object's own mute
  does; a mute that would end before the current one changes nothing and answers "Already muted until …". An
  automatic SSL target follows its sites: the press extends each linked site's mute. It writes audit
  `incident.mute` with the actor `telegram`, the name, the object and the end, and the message gets the line
  `🔕 Muted until 18:00 by Ivan Petrov (@ivan)` in the channel's time zone, in place of the line of an earlier mute.
- **S16-TG-5** A press after the incident resolved answers "Incident already resolved" and removes the buttons of
  that message. The hub does not edit messages when an incident resolves.
- **S16-TG-6** A press Telegram delivers again (the same press ID) changes nothing: no second audit entry, no
  longer mute.
- **S16-TG-7** `GET …/incidents` and `…/incidents/{id}` include `acked_by`; the audit log reports the actor kind
  `telegram`.

## Screens

- **S16-UI-1** Add channel offers Slack / Mattermost, Discord, Google Chat and Pushover next to the Stage 15 types,
  in the workspace and in Admin → Hub alerts. `[manual]`
- **S16-UI-2** The Slack, Discord and Google Chat forms take the webhook URL and, when editing, show its host and
  keep it unless a new one is pasted; the Pushover form takes the token and the user key, which it keeps the same
  way, and a switch **Emergency priority for critical alerts** that shows the selects **Repeat every** (30 s, 1, 2,
  5, 10 min) and **For at most** (15, 30 min, 1, 2, 3 h). The channel list shows each channel's target, and the
  history and the channel list the new types' errors. `[manual]`
- **S16-UI-3** An incident acknowledged from Telegram shows who did it; the audit log shows Telegram as the actor
  with the name. `[manual]`

## Acceptance

- **S16-A1** After the merge, on the dev hub: a real Slack, Mattermost, Discord and Google Chat webhook and a real
  Pushover application get a test, an opened and a resolved alert in English and Russian, a critical alert with
  emergency on repeats on the phone until acknowledged there, and Acknowledge and Mute work from a Telegram group
  connected through the hub's bot, a forwarded copy refused. `[manual]`

## Later

- Buttons in other services; linking Telegram users to Watchet accounts; Teams, Matrix, Gotify.
