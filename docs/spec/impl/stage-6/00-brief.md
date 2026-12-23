# Stage 6 Workspace access: implementation spec

Owner decisions 2026-12-10 (D-1…D-15 below). This stage changes the Stage 0 access model (O-11): roles,
invites and admin membership powers, and nothing else. The screens are in
[docs/design/app.md](../../../design/app.md#screens).

## Goal

1. A developer's rights in a workspace can be narrowed per member with permission flags.
2. Every workspace has one **owner** whom nobody, a hub admin included, can remove or demote.
3. A hub admin can invite someone to create **their own** workspace; accepting creates the account (if needed),
   the workspace and the owner membership in one step.
4. A hub admin cannot enter a workspace or add people to it unnoticed.

## Decisions

| # | Decision |
|---|---|
| D-1 | Permissions are flags per membership, not named custom roles. |
| D-2 | Members are split in three flags: remove members; change roles and permissions; create and revoke invites. |
| D-3 | Observers stay read-only and get no flags. |
| D-4 | Backup restore is a separate flag, off by default in new invites. |
| D-5 | A hub admin who is not a member cannot create or revoke invites, change or remove members. To act inside a workspace they join through "Add me" (mandatory `workspace_admin_joined` notice). |
| D-6 | Workspace role `owner`, one per workspace: all permissions always, nobody can remove or demote them. The owner hands ownership to another member. A hub admin can still suspend or delete the whole workspace. |
| D-7 | Invite kind "new workspace": email-bound, issued by a hub admin; the invitee names the workspace on accept. Limits are the hub defaults. |
| D-8 | The admin's direct "Create workspace" stays; the admin becomes its owner with no notice. |
| D-9 | Existing workspaces: the earliest developer becomes the owner. |
| D-10 | A hub admin may disable the owner's account (compromised account); the owner's workspaces get a mandatory notice. |
| D-11 | A hub admin may transfer ownership only to an existing member who is not a hub admin; mandatory notice. |
| D-12 | Emergency "ownership invite" by a hub admin only when the workspace has no member besides the owner; mandatory notice on create and on accept. |
| D-13 | The hub admin invite is removed. Hub admins come only from `watchet user create-admin` (`make prod-admin`) and from granting admin to an existing user (`user.admin`). No invite ever sets `is_admin`. |
| D-14 | Acceptance criteria live in this spec. |
| D-15 | The owner may hand ownership to any member, an observer included. |

## Hub admin and owner never mix

- The workspace role is `owner` in the DB, API and code, "Owner" in the UI. "Admin" means the hub only.
- Hub admin = `users.is_admin`; owner = `workspace_members.role = 'owner'` of one workspace.
- Inside a workspace a hub admin who is a member acts with their membership only (role and flags). Hub-level
  actions (suspend, delete, restore, limits, rename, ownership transfer) stay admin rights.

## Roles

| Role | Can |
|---|---|
| Owner | every permission, always; transfers ownership; cannot be removed or demoted |
| Developer | the permissions granted to that membership; incident ack always |
| Observer | read-only, no permissions |

## Permission keys

| Key | Gates |
|---|---|
| `members.remove` | removing members |
| `members.manage` | changing a member's role and permissions |
| `invites.manage` | listing, creating and revoking workspace invites |
| `servers.manage` | creating, editing and deleting servers, rotating agent tokens |
| `servers.commands` | sending commands to agents |
| `sites.manage` | sites and SSL targets: create, edit, delete, pause, resume, check now, test |
| `heartbeats.manage` | heartbeat monitors: create, edit, delete, pause, resume, mute, see and regenerate the ping URL |
| `groups.manage` | groups: create, rename, delete (moving items into a group needs the item type's key) |
| `maintenance.manage` | maintenance windows: create, edit, delete, start now, end now |
| `status.manage` | status pages, messages on incidents, report schedules: create, edit, delete, send now |
| `errors.projects` | error projects: create, edit, delete, rotate key, test event |
| `errors.triage` | issue status changes, bulk actions, delete |
| `alerts.manage` | channels and alert rules, server thresholds |
| `backups.manage` | backup jobs, runs, repository maintenance, large cleanup approval |
| `backups.restore` | backup read tokens |

- The membership stores the **granted** keys. A key added by a later feature reaches existing members only through
  that feature's migration, so nothing is granted silently.
- No escalation: an actor grants or keeps only keys they hold. Nobody edits their own membership, and nobody
  touches the owner's membership except through the transfer.
- New invite defaults: every key the inviter holds except `backups.restore`.
- `/me` memberships carry the effective keys, so the UI hides what a member cannot do; the server enforces anyway.

## Invite kinds

| Kind | Workspace | Issued by | Accept |
|---|---|---|---|
| `workspace` | set | a member with `invites.manage` | developer or observer with the invite's keys |
| `new_workspace` | none until accepted | hub admin | the invitee names the workspace (slug derived, editable); account, workspace and owner membership in one step |
| `ownership` | set | hub admin, only when the owner is the only member, never to a hub admin | the invitee becomes owner; the previous owner stays a developer with every key |

All kinds are email-bound, single-use, valid 7 days and rate-limited as in Stage 0.

## Ownership transfer

- Owner → any member, with password confirm. The previous owner becomes a developer with every key.
- Hub admin → a member who is not a hub admin, with confirm and the mandatory notice `workspace_owner_changed`.

## Notifications

Mandatory point kind `workspace_owner_changed` (cannot be disabled or muted): admin transfer, ownership invite
created, ownership invite accepted, the owner's account disabled by an admin or with the CLI. Mandatory notices are recorded in a
suspended workspace too, since an admin can change its owner there; a deleted workspace records nothing.

## Out of scope

Named custom roles or templates; restricting what observers see; a member leaving on their own; per-workspace
limits in the new-workspace invite.

## Database (migration 0012)

- **S6-MIG-1** `0012_workspace_access.sql` rebuilds `workspace_members` and `invites`. Every existing developer
  gets every key; per workspace the earliest developer (by `created`, then user id) becomes owner (D-9); existing
  developer invites get every key except `backups.restore`; open hub admin invites are revoked and audited
  (`invite.revoke`, reason `hub_admin_invite_removed`); accepted ones stay as history with kind
  `hub_admin_legacy`, which no code accepts.
- **S6-OWN-1** `workspace_members.role` is `owner`, `developer` or `observer`; a partial unique index allows one
  owner per workspace; `permissions` is a JSON array and stays `[]` for every role but developer.

## Permissions

- **S6-PERM-1** A member update or invite with an unknown key is 400 `validation` on `permissions`.
- **S6-PERM-2** Each key's routes (the Permission keys table) return 403 `forbidden` to a developer without the key
  and work with it; observers get 403 on all of them; a non-member gets 403 `not_member`. Incident ack stays with
  every developer.
- **S6-PERM-3** `/me` memberships carry the effective keys: every key for the owner, the granted ones for a
  developer, none for an observer.
- **S6-PERM-4** Granting or removing a key the actor does not hold (demoting to observer removes them all) is 403
  `permission_escalation`; editing one's own membership is 403; any change to the owner's membership is 403
  `owner_protected`. Removing a member is not a change of keys: `members.remove` alone allows removing a member
  who holds keys the remover lacks (owner, 2026-12-20).
- **S6-PERM-5** An invite with `permissions` creates the membership with exactly those keys; without them it
  carries the inviter's keys minus `backups.restore`.

## Owner

- **S6-OWN-2** Nobody, a hub admin member included, removes the owner or changes the owner's role or keys.
- **S6-OWN-3** `POST /w/{ws}/owner {user_id}` (owner only, confirm `owner.transfer`) makes any member, an observer
  included, the owner; the previous owner becomes a developer with every key; audited as `member.owner_transfer`.
- **S6-OWN-4** A workspace created by a hub admin has that admin as its owner, with no notice (D-8).

## Invites

- **S6-INV-1** The hub admin invite routes (`/api/watchet/invites`) are gone.
- **S6-INV-2** Accepting a workspace invite re-checks that its creator is still a member holding
  `invites.manage` and every key the invite grants; otherwise 410.
- **S6-INV-3** A `new_workspace` invite (`POST /workspace-invites`, hub admin, confirm) is accepted signed out or
  signed in with `workspace_name` and `workspace_slug`; one transaction creates the account if needed, the
  workspace through the same path as the admin's create (hooks included) and the owner membership. The SPA then
  opens the created workspace: the membership the accept added, since the hub picks the slug when the form left
  it empty.
- **S6-INV-4** A taken slug on accept is 409 `slug_taken` with the field error `workspace_slug: taken`;
  nothing is created and the invite stays open.
- **S6-INV-5** Repeating an accept that already succeeded, by the same signed-in user, returns 200 with the same
  result and creates nothing more; anyone else gets 410.
- **S6-INV-6** Accepting an invite of any kind never sets `is_admin`. A `new_workspace` or `ownership` invite
  whose issuer is no longer a hub admin is 410.

## Hub admin

- **S6-ADM-1** A hub admin who is not a member gets 403 `not_member` on invite list, create and revoke and on
  member update and remove of that workspace.
- **S6-ADM-2** After "Add me" the `workspace_admin_joined` notice exists and the admin acts with that membership
  only: an observer admin cannot manage members; a developer admin cannot touch the owner.
- **S6-ADM-3** `POST /workspaces/{id}/owner {user_id}` (hub admin, confirm `workspace.owner`) transfers ownership
  to a member who is not a hub admin (else 403 `target_admin`) and raises `workspace_owner_changed`; audited as
  `workspace.owner_transfer`.
- **S6-ADM-4** `POST /workspaces/{id}/ownership-invite {email}` (hub admin, confirm) is 409
  `workspace_has_members` when anyone besides the owner is a member, 403 `target_admin` for a hub admin's email,
  409 `already_owner` for the owner's email; creating and accepting it each raise `workspace_owner_changed`.
- **S6-ADM-5** Disabling a user, through the API or with CLI `user disable`, raises `workspace_owner_changed` in
  every workspace they own, in the same transaction; the CLI's notice is queued like the API's and sent by the
  hub's sender on its next poll (on start when the hub is stopped). Disabling a user who is already disabled changes
  nothing: no audit row, no notice, no session revoke; the API answers 200 with the user, the CLI prints `User
  already disabled`.

## Frontend

The SPA follows the Workspace access parts of [docs/design/app.md](../../../design/app.md#screens). Its pure logic
(permission groups and defaults, slug derivation) has vitest unit tests in `web/` (`make webcheck`).
