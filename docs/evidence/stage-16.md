# Chat and push channels, Telegram buttons

## Decisions

| IDs | Decision |
| --- | --- |
| S16-CH-2 | The whole webhook URL of a Slack, Discord or Google Chat channel is a secret: it is sealed, shown only as its host, and replaced by pasting a new one (owner, 2026-12-21). |
| S16-DC-1, S16-GC-1 | Discord and Google Chat take only their official addresses; Slack takes any `http` or `https` URL, so a Mattermost server works (owner, 2026-12-21). `ptb.discord.com` and `canary.discord.com` count as official: Discord's test clients copy webhook URLs with them. |
| S16-PO-1 | The emergency priority of Pushover is a per-channel option, off by default, with its own repeat interval and duration, defaults one minute and one hour, within Pushover's limits (owner, 2026-12-21). |
| S16-PO-2 | Only an opened or escalated critical alert goes out as an emergency; a reminder of it is high priority, so a reminder never starts a second emergency next to the first. |
| S16-PO-3 | Pushover asks clients not to repeat a request it refused with a 4xx answer, the monthly limit included, so such an answer fails at once. |
| S16-PO-4 | The recovery of a critical incident cancels its emergency repeats, so a phone stops ringing once the incident resolves in Watchet (owner, 2026-12-21). The repeats are found by a tag with the incident's ID, so the hub keeps no Pushover receipts. Such a recovery skips the rate limit's summary so its cancel always runs; it is silent (priority -1) (review finding). |
| S16-TG-1 | Buttons go on every message of an open incident (owner, 2026-12-21). Mute is offered for servers, sites, SSL targets and heartbeats only: hub incidents have no object to mute, and a backup's alerts follow the mute of its whole server, which is more than the incident's object. |
| S16-TG-3 | The incident and the audit keep the presser's Telegram name, as `Ivan Petrov (@ivan)`; Telegram users are not linked to Watchet accounts (owner, 2026-12-21). |
| S16-TG-4 | A mute never shortens a longer one (owner, 2026-12-21). |
| S16-TG-5 | A press after the incident resolved answers so and removes that message's buttons; the hub does not edit old messages on its own (owner, 2026-12-21). |
| S16-GC-2 | Google Chat has no escape for `<`, which opens a mention such as `<users/all>` or a link, so a zero-width space follows each `<` of alert text: an exception message cannot ping a whole space. |
| S16-TG-4 | A mute the object refuses (an automatic SSL target without sites, a value out of range) answers "This button does not work here" and confirms the press, so later bot updates do not wait behind it. |

## Manual checks

| ID | Steps | Result | Date | Commit |
| --- | --- | --- | --- | --- |
| S16-UI-1 | Browser check: Add channel offers the new types in a workspace and in Admin → Hub alerts. | Pass, in English and Russian: the type step lists the hub bot, an own bot, Webhook, ntfy, Email, Slack / Mattermost, Discord, Google Chat and Pushover with icons and descriptions, in two columns on a wide window and one column at 400 px, the same in a workspace and in Admin → Hub alerts. The "Set up SMTP" link under the disabled Email choice first overlapped the next card; after the fix it sits under its card (`9092345`). | 2026-12-21 | `a37ae80`, `9092345` |
| S16-UI-2 | Browser check: create, edit and test a Slack, Discord, Google Chat and Pushover channel; the URL keeps its host; the Pushover emergency selects. | Pass: a hub Slack channel saved, listed its host and port only, and its test reached a local receiver as one attachment with the footer "Watchet"; its edit form kept the URL with "Leave empty to keep the current address on …". A workspace Slack channel to a private address failed its test with "The address is not allowed: the hub does not send to this network." Discord and Google Chat refused other hosts with "Paste the webhook URL Discord gives: …" and "Paste the webhook URL Google Chat gives: …" and listed `discord.com/…` and `chat.googleapis.com/…` (no test sends to the real services). Pushover refused a short token with "An application token is 30 letters and digits." (and its Russian form), showed Repeat every (30 s to 10 min, default 1 min) and For at most (15 min to 3 h, default 1 h) only with the emergency switch on, listed the masked user key, kept both keys on edit and saved a new interval. | 2026-12-21 | `a37ae80` |
| S16-UI-3 | Browser check: an incident acknowledged from Telegram shows the name; the audit log shows Telegram. | Pass, in English and Russian, after Acknowledge and Mute were pressed on an alert through a stand-in Telegram Bot API (the real Telegram run is S16-A1): the incident row shows "Acknowledged" with the title "Acknowledged by Ivan Petrov (@ivan) in Telegram", its page "Acknowledged by Ivan Petrov (@ivan) in Telegram" ("Принят в Telegram: Ivan Petrov (@ivan)"), and the workspace audit log lists `incident.ack` and `incident.mute` with the actor "Telegram: Ivan Petrov (@ivan)". The object's own entry of a mute press, which has no name, reads "Telegram" since `c999516` (not opened in the browser). | 2026-12-21 | `a37ae80` |
| S16-A1 | On the dev hub with real Slack, Mattermost, Discord, Google Chat and Pushover and a Telegram group, after the merge (owner). | pending | | |
