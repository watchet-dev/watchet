# Public status pages and SLA reports

## Decisions

| IDs | Decision |
| --- | --- |
| S21-PG-2 | One page per workspace, up to 10 when a hub admin raises the limit of a workspace (owner, 2026-12-23). |
| S21-PG-1 | A page has no password; search engines are asked not to list it until the page allows them (owner, 2026-12-23). |
| S21-PG-1 | The address is `/status/<code>/<slug>` with a required name, and a new name brings a new code (owner, 2026-12-24). It replaces `/status/<slug>`, unique in the hub, where whoever came first got a common name. |
| S21-BLK-1, S21-BLK-4 | A page can show sites, heartbeats, the load of servers, the history of backups and errors per day, each only when chosen; no kind is mandatory, but a page that is on shows at least one object (owner, 2026-12-23). |
| S21-INC-1, S21-INC-2 | Incidents show the object, the times and messages written by the team, never the technical reason (owner, 2026-12-23). |
| S21-INC-3 | A page may hide its incidents with their messages (owner, 2026-12-24). It is a switch of the page, off at first; the state and the uptime of its objects stay, so an outage still shows there. |
| S21-PUB-3 | Pages are served from memory and may be a minute old, so that visitors do not load the hub (owner, 2026-12-23). |
| S21-SCH-1 | A workspace has several scheduled reports, each with its own sites, period, hour, zone and channels (owner, 2026-12-23). |
| S21-SCH-3 | Telegram gets the table and the CSV too; each schedule chooses everything or a summary with a link (owner, 2026-12-23). |
| S21-SCH-5 | The Reports page sends the report it shows to chosen channels once, without a schedule (owner, 2026-12-24). |
| S21-API-1 | Pages, incident messages and schedules share one permission key, `status.manage`; every member sees the reports (owner, 2026-12-23). |
| S21-PUB-1 | A page that is off answers like one that never existed, so nobody learns that it is there. |
| S21-BLK-3 | The days of a site are UTC days, because its uptime is kept per UTC day; the other blocks use the page's zone. |

## Manual checks

| ID | Steps | Result | Date | Commit |
| --- | --- | --- | --- | --- |
| S21-UI-1 | In the Status pages section save the form of a new page without a title, an object and a server's values; take an address that is used and one that is too short; create a page with a random address, then delete it; reorder the objects of a page with a site, a heartbeat monitor, a server, a backup job and an error project, give one a public name, remove another; turn the page off and on; close the changed form. With the limit at 1 try a second page; as a hub admin set the limit to 11, then to 3. The same section and form in Russian and at 390 px. | Passed (agent run in a browser). Each wrong field got its error under it; the list showed the address, the state and the objects; the changed form asked before closing; at the limit the button was off with the reason; 11 was refused and 3 saved; no raw text keys in Russian; no sideways page scroll at 390 px. | 2026-12-23 | 74b6beda |
| S21-UI-2 | Open the page signed out on a desktop and at 390 px: 90 days of a site, a server's load, backups, errors, past incidents. Turn it off; remove an object; make a site fail, write a message to visitors and delete it; run a maintenance window with a public text. Open a page in Russian in an English browser. | Passed (agent run in a browser). No menu of the hub and no sideways scroll; hovering a day and the load chart showed the time and the value; the removed object was gone within a minute; the page that was off said "There is no such page"; the incident and the message showed without the technical reason, the window with its public text and without its name; the page was in Russian while the sign-in page stayed in English. The message for a page that cannot load was not triggered in the browser. | 2026-12-23 | 74b6beda |
| S21-UI-3 | In the Reports section switch the ready periods, enter own days, also a start after the end; compare the CSV with the table; add a schedule without a name and channels, then one to a webhook channel, first full, then as a summary, and send each now; open the link of the message; find the sending in the history of notifications. The same section in Russian and at 390 px. | Passed (agent run in a browser). The table and the CSV held the same sites and figures; the wrong period got its error; the webhook got `report` with the table and the file, then the summary; the link opened the same days; the history showed and filtered "Report". The report for chosen sites was not opened in the browser. | 2026-12-23 | 74b6beda |
| S21-UI-3 | On the Reports page press "Send now" without a channel, close the changed sheet, send all sites of the last month in full, then one chosen site of ten days as a summary in Russian; open the page with the days, the zone and the site of a link, and with an unknown zone; add, edit and delete a schedule. The sheet in Russian and at 390 px. | Passed (agent run in a browser). The sheet named the days and the number of sites; the missing channel got its error; the changed sheet asked before closing; two reports were queued with the right days, sites, language and link, and no schedule appeared; the page opened the days and the site of the link; an unknown zone fell back to the user's own; no raw text keys and no sideways page scroll. The delivery to the channel was not checked. | 2026-12-24 | 7ff3094e |
