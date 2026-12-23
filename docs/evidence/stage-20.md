# Maintenance windows

## Decisions

| IDs | Decision |
| --- | --- |
| S20-API-2 | Windows have their own permission key, `maintenance.manage`: a window silences objects of several types at once (owner, 2026-12-23). |
| S20-ALR-1, S20-ALR-2 | A window holds back what a mute of the same objects holds back, certificates, thresholds and backups included; mandatory notices always go out (owner, 2026-12-23). |
| S20-ALR-3 | The recovery of an incident announced before the window is sent at once, as with a mute: it also stops Pushover's repeats (owner, 2026-12-23). |
| S20-ALR-4 | Sites are checked again at the end of a window before their held alert goes out. Without it, "End now" right after a deploy would announce a site that is already back (owner, 2026-12-23). |
| S20-ALR-5 | New errors are announced once per error, so dropping them would hide what a deploy broke: a window sends one message per project after it (owner, 2026-12-23). |
| S20-RUN-4 | Past windows cannot be changed or added, so a report a client already has stays true (owner, 2026-12-23). |
| S20-UP-1 | Only downtime inside a window leaves the uptime figures, not the whole window. |
| S20-WIN-2 | A monthly window on a day the month does not have runs on its last day. |

## Manual checks

| ID | Steps | Result | Date | Commit |
| --- | --- | --- | --- | --- |
| S20-UI-1 | On the Maintenance page plan a one-off window over the whole workspace and a weekly one over a group and a server, submitting first without a name, a weekday and an object; edit the weekly one; start one now over one site for 15 minutes and end it; delete the weekly one; the same page and form in Russian and at 390 px. | Passed (agent run in a browser). Each missing field got its error under it; the rows showed the schedule in words, the next start, the length and the objects; the started window was under Running now and moved to Past with its objects when ended; a changed form asked before closing; no raw text keys in Russian; no sideways page scroll at 390 px. The page without `maintenance.manage` was not opened in a browser; the routes refuse the changes in the S20-API-2 test. | 2026-12-23 | a6e9d7b |
| S20-UI-2 | Open a site covered by a running window, then one that is not; open a site with a day down only inside a window, a day down inside and outside, and a day down outside only (hours written into the test database); hover each. A site that fails inside a window, after it, and recovers inside the next one, with a webhook channel. | Passed (agent run in a browser). The covered site showed "Maintenance until" and the time, the other none, and it was gone after the window. The first day was blue with 100% and "Down for 2h during maintenance", the second red with its maintenance line, the third red without one. The webhook got nothing inside the window, one alert 78 seconds after "End now", and the recovery at once inside the next window. A server and a heartbeat covered by a running window showed the same badge. | 2026-12-23 | a6e9d7b |
