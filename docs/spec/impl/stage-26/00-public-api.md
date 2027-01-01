# Stage 26. Public API with tokens

The routes of the interface, opened to scripts: a deploy script starts maintenance, a cron job reads which sites are
down. The owner's decisions are in [the evidence file](../../../evidence/stage-26.md#decisions). The user guide is
[api.md](../../../api.md); every open route is in the generated [api-reference.md](../../../api-reference.md).

An **API token** belongs to one member and one workspace. It reads what the member reads and changes what its
permission keys name, as long as the member holds them too.

## Tokens

- **S26-TOK-1** `POST /api/watchet/account/tokens` makes a token for a workspace of the signed-in user and returns its
  secret, `wtp_` and 43 characters, this once: the hub keeps only its SHA-256. It needs the confirmation `token.create`
  with the workspace as its target: the password, and a code when the account has two-factor sign-in.
- **S26-TOK-2** A token has a name (`httpx.NameError`) and any of ten permission keys: `servers.manage`, `sites.manage`,
  `heartbeats.manage`, `groups.manage`, `maintenance.manage`, `status.manage`, `errors.projects`, `errors.triage`,
  `alerts.manage`, `backups.manage`. Another key, or one the member does not hold, is refused with the `permissions`
  field error `not_allowed`. Without a key the token only reads.
- **S26-TOK-3** A member has at most 5 working tokens in a workspace; one more is refused with 409 `token_limit`. Expired
  tokens do not count.
- **S26-TOK-4** A token lives 30, 90 or 365 days or has no end; another number is refused with the `expires_days` field
  error `invalid`. An expired token signs nobody in and is deleted 30 days later.
- **S26-TOK-5** A token cannot be changed. `DELETE /api/watchet/account/tokens/{id}` revokes one's own token at once, a
  token of someone else is 404 `not_found`; `GET /api/watchet/account/tokens` lists one's own with their last use, which
  is written at most every 5 minutes.
- **S26-TOK-6** A new password and "Sign out everywhere" leave the tokens as they are.
- **S26-TOK-7** A member who leaves the workspace or is removed from it loses the tokens there for good, and a purged
  workspace has none. The tokens of a disabled account do not work while it is disabled.
- **S26-TOK-8** A hub restored from a self-backup has no tokens, as it has no sessions: one revoked after the backup would
  work again.

## Owner of the workspace

- **S26-OWN-1** `GET /w/{ws}/tokens` shows the workspace owner the tokens of all members: whose, their keys, end and last
  use, never the secret. `DELETE /w/{ws}/tokens/{id}` revokes any of them, except while the workspace is suspended: then
  only the member revokes the own token. Everyone else gets 403.

## Access

- **S26-ACC-1** A request with `Authorization: Bearer wtp_…` acts as the token's owner. A cookie sent with it counts for
  nothing. An unknown, revoked or expired token is 401 `unauthenticated`.
- **S26-ACC-2** A token opens the routes of the reference and no other: the rest answer 403 `token_not_allowed`. Closed
  are the routes that ask for a password, commands to servers, the storage of backups, members, invites and tokens,
  changes of notification channels, the account and everything of the hub admin.
- **S26-ACC-3** A token works in its own workspace; another one is 404 `not_found`, also when its owner is a member there.
  Every write checks the token, the account and the membership again in its transaction; checking a site or a certificate
  now changes no settings and is checked only when the request comes in.
- **S26-ACC-4** A route that needs a permission key needs it from the member and from the token. Acknowledging an
  incident, which the interface lets every developer do, needs `alerts.manage` from a token. An answer hides from a token
  without the key what it hides from such a member: the ping address of a heartbeat, the secrets of a site's request. The addresses of
  notification channels are masked from a token without `alerts.manage` as they are from an observer.
- **S26-ACC-5** Deleting is a switch of the token, off unless it was turned on: without it every `DELETE`, the bulk
  action `delete`, and a shorter retention or smaller storage limit of an error project or a backup job, which delete
  data later, answer 403 `token_delete`.
- **S26-ACC-6** The token of a hub admin carries no admin rights. A workspace that requires two-factor sign-in refuses the
  token of an account without it, as it refuses the account.
- **S26-ACC-7** A token makes 120 requests at once and two more every second, as the hub's other limits count; the rest are
  refused with 429 `rate_limited` and `Retry-After`.
  The limits of single routes apply as well.

## Audit

- **S26-AUD-1** An entry of an action made with a token names the token next to its owner, also after the token is gone.
  `token.create` and `token.revoke` are audited with the name, the keys, the switch and the end.

## Reference

- **S26-DOC-1** `docs/api-reference.md` lists every open route with its query parameters, the fields of its body and of
  its answer. A test writes it from the types the routes really decode and return, and fails when the file differs from
  the code, naming the fields that are gone.

## Data

- **S26-MIG-1** Migration 0056 adds the table `api_tokens` and the column `audit_log.token_name`, empty for older entries.

## Interface

- **S26-UI-1** Account → API tokens lists one's own tokens with their workspace, rights, end and last use, makes one
  (workspace, name, rights, deletions, end; password and code) and shows its secret once in a dialog that closes only by
  its button. The password form says how many tokens go on working, or, when the list could not be read, that
  tokens do. English and Russian. `[manual]`
- **S26-UI-2** The settings of a workspace show its owner the tokens of all members and revoke them. `[manual]`
