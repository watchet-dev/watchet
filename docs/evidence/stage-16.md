# Chat and push channels, Telegram buttons

## Decisions

| IDs | Decision |
| --- | --- |
| S16-CH-2 | The whole webhook URL of a Slack, Discord or Google Chat channel is a secret: it is sealed, shown only as its host, and replaced by pasting a new one (owner, 2026-12-21). |
| S16-DC-1, S16-GC-1 | Discord and Google Chat take only their official addresses; Slack takes any `http` or `https` URL, so a Mattermost server works (owner, 2026-12-21). `ptb.discord.com` and `canary.discord.com` count as official: Discord's test clients copy webhook URLs with them. |
| S16-PO-1 | The emergency priority of Pushover is a per-channel option, off by default, with its own repeat interval and duration, defaults one minute and one hour, within Pushover's limits (owner, 2026-12-21). |
| S16-PO-2 | Only an opened or escalated critical alert goes out as an emergency; a reminder of it is high priority, so a reminder never starts a second emergency next to the first. |
| S16-PO-3 | Pushover asks clients not to repeat a request it refused with a 4xx answer, the monthly limit included, so such an answer fails at once. |
| S16-TG-1 | Buttons go on every message of an open incident (owner, 2026-12-21). Mute is offered for servers, sites, SSL targets and heartbeats only: hub incidents have no object to mute, and a backup's alerts follow the mute of its whole server, which is more than the incident's object. |
| S16-TG-3 | The incident and the audit keep the presser's Telegram name, as `Ivan Petrov (@ivan)`; Telegram users are not linked to Watchet accounts (owner, 2026-12-21). |
| S16-TG-4 | A mute never shortens a longer one (owner, 2026-12-21). |
| S16-TG-5 | A press after the incident resolved answers so and removes that message's buttons; the hub does not edit old messages on its own (owner, 2026-12-21). |

## Manual checks

| ID | Steps | Result | Date | Commit |
| --- | --- | --- | --- | --- |
| S16-UI-1 | Browser check: Add channel offers the new types in a workspace and in Admin → Hub alerts. | pending | | |
| S16-UI-2 | Browser check: create, edit and test a Slack, Discord, Google Chat and Pushover channel; the URL keeps its host; the Pushover emergency selects. | pending | | |
| S16-UI-3 | Browser check: an incident acknowledged from Telegram shows the name; the audit log shows Telegram. | pending | | |
| S16-A1 | On the dev hub with real Slack, Mattermost, Discord, Google Chat and Pushover and a Telegram group, after the merge (owner). | pending | | |
