# Stage 9. Telegram hub bot and readable alerts

A hub can have its own Telegram bot. Whoever may manage channels connects it to a private chat or a group by
opening a `t.me` link and pressing Start: no bot of their own, no chat ID. Alert messages become short and
readable, in the language and time zone of their channel. Telegram gives a bot's updates to one consumer only, so
every hub needs a bot of its own.

This changes Stage 1 in five places: the link label of S1-TG-3 (`Open in Watchet`, translated), the retries of
S1-OUT-3 (none after a 403, S9-CH-4), the English texts of S1-OUT-6 and S1-OUT-8 (S9-MSG-4), and the combined
message of S1-ENG-14 and S1-A3, which is now the ordinary recovery of S9-MSG-2 in the channel's time zone.
The manual Telegram channel of S1-TG-1 (own token and chat ID) stays as it is.

## Data (migration `0013_telegram_bot.sql`)

- `settings.telegram_bot_token`: the token as a secrets envelope (`''` without a bot), a registered encrypted
  field, so key status, re-encryption and backup manifests include it; `settings.telegram_bot_username`.
- `notification_channels.lang` (`en`, `ru`; default `en`) and `notification_channels.tz` (default `UTC`).
- `telegram_links`: one row per issued link: the SHA-256 of its code, scope (a workspace, or `NULL` for the hub),
  author, the channel settings chosen in the form, the chat it was used from, the channel it created, a failure
  code and its expiry.

The channel type stays `telegram`: a hub bot channel is told apart by its config. Changing the type `CHECK` would
need a rebuild of `notification_channels`, whose `DROP` cascades into `alert_rule_channels`.

## Hub bot (`internal/hub/notify/hubbot`)

- **S9-BOT-1** `PUT /api/watchet/hub/telegram-bot {token}` (admin) checks the format of S1-TG-1 and calls
  `getMe`. A token Telegram refuses (401, 404) gives 400 `validation` with `fields.token.code` `rejected`; a
  malformed one `invalid`; Telegram unreachable or a 5xx gives 502 `telegram_unreachable`. On success the hub
  stores the sealed token and the bot's username, writes audit `telegram_bot.update` (`username`), and uses the
  new bot from then on without a restart. `DELETE` clears both, writes `telegram_bot.delete` and stops
  receiving. `GET` returns `{username, token, state, error, checked_ms}` with the token masked (S1-API-1); no
  response, log line or audit row holds the full token.
- **S9-BOT-2** `GET /api/watchet/telegram-bot` (any signed-in user) returns `{username}`, `''` without a bot.
- **S9-BOT-3** While a token is set the hub long-polls `getUpdates` (timeout 50 s, `allowed_updates`
  `["message"]`) and confirms each update with the next offset. `state` is `starting` until the first answer,
  `ok` after a successful poll, `conflict` on a 409 (another hub or a webhook takes the updates), `unauthorized`
  on a 401 or 404 and `unreachable` on any other failure, with `error` holding Telegram's description. It waits
  30 s after a conflict, 5 min after `unauthorized` and 1 s doubling up to 60 s otherwise, and logs one warning
  when the state turns to a failing one. Without a token the state is `off` and nothing is requested. A batch
  too large to read is fetched again one update at a time; an update that cannot be decoded is confirmed and
  ignored; an update the hub fails to handle five times in a row (waiting 1 s doubling between tries) is skipped
  with a warning, so it cannot hold back the ones after it. Each poll has a deadline of 65 s.
- **S9-BOT-4** On start the hub reads the stored token, refreshes the username with `getMe` (an unreachable
  Telegram keeps the stored one) and starts polling.
- **S9-BOT-5** `PUT` and `DELETE` need a confirm token, `telegram_bot.update` and `telegram_bot.delete` [`global`],
  with an authenticator code when two-factor sign-in is on as in `S18-CNF-1`: without the bot every chat connected
  through it goes silent. `PUT` checks the token before it calls Telegram, and the write burns it.

## Linking

- **S9-LNK-1** `POST /api/watchet/w/{ws}/telegram-links` (alerts.manage, as `channel.manage`) and
  `POST /api/watchet/hub/telegram-links` (admin) take `{name, lang, tz, enabled, is_default, group}`, all optional:
  `lang` and `tz` default to the caller's account, `name` to the chat's title, the flags to true. The answer is
  201 `{id, url, bot, group, expires_ms, state, error, channel_id}` with `state` `waiting`; `url` is
  `https://t.me/<bot>?start=<code>`, or `?startgroup=<code>` for a group. The code is 32 characters of
  `[A-Za-z0-9_-]` from a CSPRNG, stored only as its SHA-256 and valid for 15 minutes. Without a bot the answer is
  409 `telegram_bot_off`; the workspace channel quota is checked as in S1-QTA-1; a user may create 10 links a
  minute (429 `rate_limited`).
- **S9-LNK-2** `GET …/telegram-links/{id}` (same access) returns the link of its own scope, without `url`;
  another scope's link or an unknown id gives 404. `state` is `connected` once a channel exists, `failed` with
  `error` `channel_limit` or `forbidden` (S9-LNK-5), `expired` after `expires_ms`, else `waiting`.
- **S9-LNK-3** A message `/start <code>` or `/start@<bot> <code>` in a private chat or a group with a valid code
  creates, in one transaction, a `telegram` channel of the link's scope with config
  `{"hub_bot":true,"bot_id","chat_id","chat_title"}`, the link's name (else the group's title, else the sender's
  name; at most 80 characters), language, time zone and flags; records the chat and the channel on the link; and
  writes audit `channel.create` with the link's author as actor. The bot then replies in the chat, in the link's
  language, naming the workspace or the hub.
- **S9-LNK-4** The same code from the same chat again (a redelivered update, Start pressed twice) creates
  nothing, keeps the channel and its id, and repeats the reply. From another chat the bot replies that the link
  was used; an expired code gets an "expired" reply, an unknown one a "not valid" reply in the sender's Telegram
  language. `/start` without a code in a private chat gets a short help reply; other messages are ignored.
- **S9-LNK-5** At use the link's author must still be an active account allowed to add the channel (a hub admin
  for a hub link; a member with alerts.manage of an active workspace) and the workspace under its channel quota.
  Otherwise no channel is created, the link fails with `forbidden` or `channel_limit`, and the bot replies with
  the reason.
- **S9-LNK-6** A group upgraded to a supergroup (`migrate_to_chat_id`) moves every hub bot channel and every used
  link of the old chat to the new chat ID, so Start pressed again in the supergroup repeats the reply. A Telegram
  channel whose config cannot be opened is not moved (its chat is sealed in that config, so the hub cannot tell
  which chat it was): the migration marks it `failed` with "telegram: the channel settings cannot be read, connect
  this chat again" and logs a warning with its ID.

## Channels

- **S9-CH-1** Every channel has `lang` (`en`, `ru`) and `tz` (a time zone name, validated as the account's).
  Create takes both and defaults them to the creator's account; PATCH changes them (a bad value gives
  `validation`; the audit `fields` list names them). Existing channels get `en` and `UTC`.
- **S9-CH-2** A hub bot channel is returned with `config {hub_bot, chat_id, chat_title}` (`chat_id` masked for
  observers, S1-API-1). Its config cannot be changed (`validation`); name, language, time zone and flags can. A
  create with a hub bot config is refused (`validation`).
- **S9-CH-3** A send through a hub bot channel uses the token stored at that moment. Without one the attempt
  fails with `telegram: the hub bot is not set up`; when the stored token belongs to another bot than the one the
  chat was connected with, with `telegram: the hub bot changed, reconnect this chat`.
- **S9-CH-4** A 403 from Telegram (the bot was blocked or removed from the group) fails the delivery at once,
  without retries, and marks the channel failed; nothing is deleted. This holds for both Telegram variants.

## Messages (`internal/hub/alerttext`)

- **S9-MSG-1** The engine renders each queued message in the language and time zone of its channel, still at
  insert time (S1-OUT-2), and stores the language in the message body (`lang`). A message stored before keeps its
  text and its `Open` link.
- **S9-MSG-2** A message is `<icon> *<title>*`, a `Workspace: <name>` line on workspace channels, the lines of its
  event, and a link `Open in Watchet`:
  - opened, escalated and reminder: the kind's problem phrase as title (`example.com is down`), `Reason:
    <reason>`, `Since HH:MM (<duration>)` with the duration from one minute on and the date before the time when
    the start is not on the message's day; escalated adds `Severity raised to <severity>`, a reminder `Still
    open`;
  - resolved: the kind's recovery phrase (`example.com is up again`) and `Was down HH:MM–HH:MM (<duration>)` for
    `site_down`, `server_offline` and `container_down`, `Lasted …` for the other kinds; a resolve that is no
    recovery (deleted, paused, checks or rules turned off, server deleted, token rotated, a container removed, a disk
    no longer mounted) has the title `<name>: alert closed`, for a container or a disk
    `<container or mount> on <name>: alert closed`, the translated reason and `Was open …`;
  - point: the kind's notice phrase and the reason as a line;
  - a kind without phrases: `<name>: <kind>`, resolved `<name>: resolved`.

  Times are in the channel's time zone, 24-hour; durations read `5 min`, `2 h 10 min`, `3 d 4 h`.
- **S9-MSG-3** The fixed reason texts of sites, certificates, servers, containers, backups and workspace notices
  are translated, and so are the details of the hub's health components; an HTTP status reads `HTTP 502`. A recovery reason that only repeats the title (`recovered`,
  `back online`, `latency normal`, `backup succeeded`) is left out. Any other text (an error message, a restic error) is shown as it
  came.
- **S9-MSG-4** The test notification (`Test notification`) says that Watchet can send alerts here and
  shows the workspace, the language, and the time zone with the current time there. The summary of collapsed
  alerts (`N more alerts: …`) and the direct `hub_health` message are in the channel's language too.
- **S9-MSG-5** Every text has a Russian form with Russian plurals: `🔴 *example.com не отвечает*`,
  `Причина: HTTP 502`, `С 14:05 (5 мин)`, `Открыть в Watchet`.

## Screens

- **S9-UI-1** Add channel offers "Telegram: bot of this hub (@username)" next to "Telegram: your own bot (token
  and chat ID)"; without a hub bot the first is disabled with an explanation (admins get a link to Admin →
  Settings). The hub bot form takes the name, private chat or group, language, time zone and flags, then shows
  "Open @username in Telegram" and the link to copy, waits, and opens the connected channel (with Send test), or
  says the link expired or failed and offers a new one. Admin → Hub alerts works the same way. `[manual]`
- **S9-UI-2** The channel form and list show the language and time zone; a hub bot channel shows its chat and
  "bot of this hub", and its form edits only the name, language, time zone and flags. `[manual]`
- **S9-UI-3** Admin → Settings has a Telegram bot section with the state, the bot, the masked token, Save and
  Remove; Admin → System shows the bot's state, with a conflict or a refused token as a problem. `[manual]`
- **S9-UI-4** Known delivery errors (a 403, a refused token, chat not found, rate limits, Telegram unreachable, the
  hub bot not set up or changed, a channel whose settings cannot be read, the skip codes) show translated in the
  channel list, the test result and the history. Any other answer of Telegram or a mail server keeps its own words
  behind a translated start. `[manual]`

## Acceptance

- **S9-A1** On the dev hub with a real bot: save the token; connect a private chat and a group from a workspace and
  from Admin; receive the test, an opened and a resolved alert in English and Russian; block the bot and see the
  channel failed; a second hub with the same token shows the conflict. `[manual]`
