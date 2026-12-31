# Stage 17. Groups and bulk actions

Groups (folders) for the monitored objects of a workspace, for example one per client or project, so a long list
can be collapsed by group or narrowed to one group, and bulk actions on several selected items, from the roadmap.
The owner's decisions are in [the evidence file](../../../evidence/stage-17.md#decisions).

A group is a workspace object shared by all covered types: a group "Client X" holds that client's sites,
certificate hosts, servers and heartbeat monitors. Covered: sites (HTTP, TCP and ping checks), standalone SSL
targets, servers, heartbeat monitors. Error projects and backups are not grouped. An item belongs to at most one
group; groups do not nest. Tags stay as they are.

## Groups

- **S17-GRP-1** A group has a name: trimmed, 1 to 60 characters, no control characters, unique in its workspace
  ignoring case (Unicode case folding). A duplicate is refused with 409 `group_exists`, a name out of bounds with a
  `name` field error. A workspace holds at most 100 groups; the 101st is refused with 409 `group_limit`.
- **S17-GRP-2** `GET /w/{ws}/groups` lists every group of the workspace by name, with the number of sites,
  standalone SSL targets, servers and heartbeat monitors in each, for any member. `POST /w/{ws}/groups`,
  `PATCH /w/{ws}/groups/{id}` (rename) and `DELETE /w/{ws}/groups/{id}` need the permission key
  `groups.manage`, placed after `heartbeats.manage`: an observer or a developer without it gets 403 `forbidden`, even
  with the manage keys of the grouped types. No migration grants the key to existing members; the owner grants it.
  A group of another workspace is 404 `not_found`. Each change is audited (`group.create`, `group.rename`,
  `group.delete`) with the group's name.
- **S17-GRP-3** Deleting a group leaves its items in place without a group; nothing else about them changes. The purge
  of a deleted workspace deletes its groups (S1-MNT-4).

## Items

- **S17-ITM-1** Sites, standalone SSL targets, servers and heartbeat monitors return `group_id` (null: no group)
  in their list and detail answers and accept it on create and PATCH, with the type's manage permission. A group
  that is not in the workspace is refused with a `group_id` field error `not_found`; `group_id` on an automatic SSL
  target with `not_allowed`.
- **S17-ITM-2** An automatic SSL target returns as `group_id` the group of its linked sites when they all share one,
  and null when they differ or have none.

## Bulk actions

- **S17-BLK-1** `POST /w/{ws}/sites/bulk`, `/ssl/bulk`, `/servers/bulk` and `/heartbeats/bulk` take
  `{"action", "ids", "group_id", "muted_until_ms"}`: 1 to 100 distinct ids, else 400 `bad_request`. They answer
  200 with `{"results": [{"id", "ok", "error": {"code", "message"}}]}`, one result per id in the request's order,
  `error` only on a failed item.
- **S17-BLK-2** Actions: sites and heartbeat monitors `move`, `pause`, `resume`, `mute`, `unmute`, `delete`; SSL
  targets the same, where `pause` and `resume` switch the certificate check off and on; servers only `move`,
  `mute` and `unmute` (a server's backups hang on it, and servers have no pause). Another action is 400
  `bad_request`. `move` takes `group_id` (a group id, or null for no group) and `mute` takes `muted_until_ms` (a
  future time within 365 days); a missing or invalid one, or a group that is not in the workspace, is a field
  error and nothing is applied.
- **S17-BLK-3** Each item is applied in its own transaction with the effect, audit and side effects of the
  single-item action (pause, resume, delete, and PATCH of `muted_until_ms` or `enabled`); `move` changes only the
  group, audited as an update of `group_id`. An item that fails (gone, an automatic SSL target that cannot be
  muted or deleted, a linked target) has its error in its result and does not stop the others. Repeating a
  request changes nothing more: a pause, resume, mute or move already applied is applied again without a new
  audit entry, and a deleted item answers `not_found`.
- **S17-BLK-4** A bulk route needs the type's manage permission (`sites.manage` for sites and SSL targets,
  `servers.manage`, `heartbeats.manage`): without it the request is refused with 403 `forbidden` and nothing is
  applied. A bulk request on sites or SSL targets counts as one event against the type's write limit
  (S11-LIM-1).

## Data

- **S17-MIG-1** Migration 0018 adds the table `item_groups` and a nullable `group_id` on `sites`, `ssl_targets`,
  `servers` and `heartbeats` that is cleared when its group is deleted.

## Interface

- **S17-UI-1** The sites, SSL, servers and heartbeats lists show their items in a section per group (by name,
  "No group" last), each with its count, collapsible and remembered per browser, and a group filter (all, one
  group, no group) kept in the URL as `?group=`, together with the existing search and filters. A workspace
  without groups sees the lists as before. English and Russian. `[manual]`
- **S17-UI-2** A "Groups" dialog opened from the group filter creates, renames and deletes groups (deleting asks
  first, with the number of items left without a group), for members with `groups.manage`, as is "New group"
  in the bulk bar. The site, SSL target, server and heartbeat forms have a Group field. `[manual]`
- **S17-UI-3** With the type's manage permission each row has a checkbox, each section a box that selects
  its items on every page, and the list a box that selects the items of its expanded sections. A bar shows the
  number selected and the type's actions: move to a group (or a new one), pause and resume, mute for 1 hour,
  8 hours, 24 hours, 7 days or a year, unmute, delete (asks first, with the number). After an action it reports how many items changed and names the ones that failed with the
  reason. A member without the permission sees no checkboxes and no bar. `[manual]`
- **S17-UI-4** A list of 200 items in several groups stays readable: sections collapse, the bar stays in reach,
  and selection and actions answer without a visible delay. `[manual]`
