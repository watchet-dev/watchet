# Groups and bulk actions

## Decisions

| IDs | Decision |
| --- | --- |
| S17-GRP-1 | Groups are their own workspace objects shared by sites, standalone SSL targets, servers and heartbeat monitors, not built on tags; an item belongs to at most one group and groups do not nest (owner, 2026-12-21). Error projects and backups are not grouped; tags stay as they are, with no tag filter. |
| S17-ITM-2 | An automatic SSL target has no group of its own: the SSL list shows it in the group its sites share, and it has no checkbox, since it is managed through its site (owner, 2026-12-21). |
| S17-BLK-2 | Bulk actions: move to a group, pause and resume, mute for the existing durations and unmute, delete. Servers get only move, mute and unmute: their backups hang on them, and servers have no pause (owner, 2026-12-21). |
| S17-UI-2 | A group is set on one item in its create and edit form, and on several from the list (owner, 2026-12-21). |

## Manual checks

| ID | Steps | Result | Date | Commit |
| --- | --- | --- | --- | --- |
| S17-UI-1 | On the sites, SSL, servers and heartbeats lists of a workspace with four groups (one named in Cyrillic): sections by name with counts and "No group" last, collapse a section and reload, filter by one group and by `?group=none`, combine the filter with the status filter; the same in Russian. | Passed (agent run in a browser, English and Russian, on a local hub with seeded data). Each section pages its rows 15 at a time like the lists before. A workspace without groups was not opened in the browser; the unit test of the sections covers its single plain section. | 2026-12-21 | bab5019 |
| S17-UI-2 | In the Groups dialog create, rename and delete groups, try a duplicate name in another case, delete an empty group and one with two items (the confirmation names the count, the items stay); set and change the group in the site, SSL host, server (add and settings) and heartbeat forms; the automatic certificate's form has no Group field. | Passed (agent run in a browser, English and Russian). The dialog's counts read "1 certificates" in English and "сертификатов: 1" in Russian; fixed with plural forms in 0e965c7 and checked again in both languages. | 2026-12-21 | bab5019, 0e965c7 |
| S17-UI-3 | Select rows, a section and the whole list; move to a group and to a new one, pause, resume, mute for 1 hour, unmute and delete on sites, SSL hosts (check off and on) and heartbeats; servers offer only move, mute and unmute; delete one selected site and one selected heartbeat over the API first, then run an action: the report names the missing item; an observer and a developer without the permission see no checkboxes, no bar and no Groups button. | Passed (agent run in a browser, English and Russian). At 1024 px the checkbox column narrowed the host column; the tables now widen by it (0e965c7) and the column keeps its width. | 2026-12-21 | bab5019, 0e965c7 |
| S17-UI-4 | 200 heartbeats in five sections: collapse sections, select all, mute and unmute all 200, scroll with the bar open. | Passed (agent run in a browser). Select all showed "200 selected" at once, the bar stayed at the bottom while scrolling, and mute or unmute of 200 items (two requests of 100) reported in about 2.5 s, the bar's buttons disabled meanwhile. | 2026-12-21 | bab5019 |
