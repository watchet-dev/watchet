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
