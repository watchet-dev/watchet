# Public API with tokens

## Decisions

Owner, 2026-12-31:

- Tokens are personal and work in one workspace, with the permission keys that exist already instead of "read" and
  "write": a deploy script needs `maintenance.manage` and nothing else.
- The end is chosen at the creation, 90 days by default, none is allowed. A new password does not revoke tokens, or it
  would stop every deploy script; the account page shows them next to it instead.
- The workspace owner sees and revokes the tokens of the members. Nobody can read a secret again.
- Nearly every route of a workspace is open, not a short list. Closed is what asks for a password in the interface, and
  the changes of channels: a stolen token could lead the alerts away.
- Deleting is a switch of its own, because `sites.manage` covers muting a site as well as deleting it.
- The addresses are those of the interface and the API is a beta until version 1.0: new fields may come any time, a
  breaking change comes only with a minor release and a line in the changelog. An address with a version comes with 1.0.
- Five tokens per member and workspace.

## Manual checks

| ID | Steps | Result | Date | Commit |
| --- | --- | --- | --- | --- |
| S26-UI-1 | Make a token with one right and no deletions, look at its secret, close the dialog, read the list, revoke it; change the password with a token in the list. English and Russian, desktop and phone. | pending | | |
| S26-UI-2 | As the owner of a workspace open its settings with a token of a member in it and revoke that token; open the settings as that member. | pending | | |
