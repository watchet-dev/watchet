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
| S26-UI-1 | Make a token with one right and no deletions, look at its secret, close the dialog, read the list, revoke it; change the password with a token in the list. English and Russian, desktop and phone. | Pass: the secret is shown once in full, with a button that copies it and an example command; neither Esc nor a click outside closes the dialog. The list then says what the token can change, its end and its last use, never the secret, and the token reads and changes only what was ticked. The password form names the number of tokens that go on working, and they did after the change. An expired token is marked and refused. With two-factor sign-in the dialog asks for a code and refuses a wrong and a used one. In Russian on a phone the dialogs fit and nothing scrolls sideways. | 2026-12-31 | b2e6f480 |
| S26-UI-2 | As the owner of a workspace open its settings with a token of a member in it and revoke that token; open the settings as that member. | Pass: the owner sees whose each token is, its rights, end and last use, and no secret; a revoked token is refused at once. The member finds neither the tab nor the tokens by its address. The audit log names the token next to the person. English and Russian. | 2026-12-31 | b2e6f480 |
