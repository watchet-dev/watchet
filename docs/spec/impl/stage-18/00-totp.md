# Stage 18. TOTP two-factor sign-in

Any account can turn on two-factor sign-in with an authenticator app (TOTP, RFC 6238), and a workspace owner can
require it from the workspace's members. It is optional for every account, hub admins included (O-20, owner,
2026-12-21). The user guide is [accounts.md](../../../accounts.md).

Out of scope: passkeys and WebAuthn, codes by SMS or email, mandatory TOTP for admins, a hub-wide requirement,
"remember this device".

## Codes

- **S18-OTP-1** Codes follow RFC 6238 with HMAC-SHA1, 6 digits and a 30-second step; the secret is 20 random
  bytes, shown as unpadded base32 and as an `otpauth://totp/` URI with issuer `Watchet`. A code of the current
  step or of one step before or after it is accepted. The hub keeps the last accepted step per user and refuses
  a code of that step or an earlier one, whether it was used to sign in or to confirm an action.
- **S18-OTP-2** Ten recovery codes, each 10 characters from a 32-character alphabet without look-alikes, shown
  as `xxxxx-xxxxx`; input ignores case, spaces and dashes. The hub stores only their keyed hash (S18-OTP-4)
  and marks a used code; a used code is refused. Recovery codes are accepted only at sign-in and for turning TOTP
  off (S18-ENR-3) (owner, 2026-12-21).
- **S18-OTP-3** The secret is sealed with the hub key as the keyring field `users.totp_secret`, so key rotation
  reseals it; no route returns the secret or a recovery code after enrolment, and neither appears in a log or
  an audit row.
- **S18-OTP-4** A recovery code is stored as HMAC-SHA256 of its SHA-256 (with the user ID) under a random key, itself
  sealed with the hub key as the keyring field `settings.recovery_key`: a code is short enough to be found by trial from
  a plain hash, so a copy of the database without the hub key must not be enough. The transaction that creates the key
  rewrites the hashes stored before it, so codes given out earlier still work; a second start changes nothing.

## Enrolment

All routes need a session. Wrong passwords answer `403 password_invalid` and count as confirm failures, as the
password change does (`S0-AUTH-23`).

- **S18-ENR-1** `POST /api/watchet/account/totp/setup` `{password}` starts an enrolment: it returns `secret`,
  `uri`, `qr` (a PNG data URL of the URI, rendered by the hub with `rsc.io/qr`) and `expires_ms`. The pending
  secret lives in memory for 10 minutes, bound to the session; a new setup replaces it. An account with TOTP
  on gets `409 totp_enabled`.
- **S18-ENR-2** `POST /api/watchet/account/totp/enable` `{code}` with a code of the pending secret turns TOTP on:
  it stores the sealed secret, creates ten recovery codes and returns them once (`recovery_codes`), ends the
  user's other sessions, drops the confirm tokens the user got with the password alone (`S18-CNF-1`) and audits
  `account.totp_enable` with the number of sessions ended. A wrong code answers
  `400 totp_code_invalid`; after 10 wrong codes, after 10 minutes or without a setup it answers
  `409 totp_setup_expired`.
- **S18-ENR-3** `POST /api/watchet/account/totp/disable` `{password, code}` with an authenticator code or an unused
  recovery code turns TOTP off: it deletes the secret and the recovery codes, ends the user's other sessions and
  audits `account.totp_disable`.
- **S18-ENR-4** `POST /api/watchet/account/totp/recovery-codes` `{password, code}` replaces all ten recovery
  codes, returns the new ones once and audits `account.totp_recovery_codes`.
- **S18-ENR-5** `GET /api/watchet/account/totp` returns `enabled`, `since_ms` and `recovery_codes_left`;
  `GET /api/watchet/me` returns `user.totp`. A code missing from disable or recovery-codes answers
  `403 totp_code_required`, a wrong one `403 totp_code_invalid` (a confirm failure); without TOTP on, both
  routes answer `409 totp_not_enabled`.

## Sign-in

- **S18-LOG-1** `POST /api/watchet/auth/login` with the right password for an account with TOTP on creates no
  session: it answers `200` with `{"totp_required": true, "ticket": "...", "expires_ms": ...}`. A wrong password
  answers `400 invalid_credentials` as before, without saying whether TOTP is on.
- **S18-LOG-2** `POST /api/watchet/auth/login/totp` `{ticket, code}` takes an authenticator code or an unused
  recovery code. On success it creates the session and answers as a sign-in without TOTP (`Me` and the cookie);
  the `auth.login` audit row names the method (`totp` or `recovery_code`) and, for a recovery code, how many are
  left. A wrong code answers `400 totp_code_invalid`.
- **S18-LOG-3** A ticket is valid for 5 minutes, for one request at a time, once, and for at most 5 wrong codes;
  an account keeps at most 5 pending tickets. It also stops being valid when the account changes after the
  password step: disabled (even if enabled again), a new password, TOTP turned off or reset, a profile edit. An
  invalid ticket answers `400 totp_ticket_invalid`, and the SPA returns to the password step.
- **S18-LOG-4** The code step is throttled with the sign-in rules (`S0-AUTH-*`): a wrong code counts as a failed
  sign-in for the email and address pair, the address, its network and the email delay, and a right one clears
  them as a sign-in does; nothing locks the account. The password step of an account with TOTP on counts no
  failure and clears none. An invalid ticket counts as a failure of the address and its network.
- **S18-LOG-5** An account takes at most 20 wrong authenticator codes at sign-in per hour, from all addresses and
  tickets together; past that a code step answers `429 rate_limited` with `Retry-After`, a right code included. Only
  someone who knows the password gets this far, and a recovery code is neither counted nor refused by this limit, so
  the account's owner can still sign in. The SPA says so while it waits.

## Confirmations

- **S18-CNF-1** For a user with TOTP on, these actions also need an authenticator code: changing the password,
  turning TOTP off, new recovery codes, granting and revoking hub admin (`user.admin`), disabling and enabling a
  user (`user.status`), deleting a workspace (`workspace.delete`), transferring one (`workspace.owner`,
  `ownership_invite.create`, `owner.transfer`), backup read access (`backup.read_access`), allowing a large
  backup cleanup (`backup.allow_large_cleanup`), resetting another user's TOTP (`user.totp_reset`), proposing
  and approving a change of a workspace's backup storage and replacing its bucket's key (`backup.target_propose`,
  `backup.target_approve`, `backup.target_key`, Stage 14), removing a workspace member (`member.remove`), changing a member's role or permissions
  (`member.update`), inviting someone to a workspace (`invite.create`) or to make a new one
  (`workspace_invite.create`), a hub admin joining one (`member.self`), changing a workspace's limits
  (`workspace.limits`),
  turning off a workspace's requirement (`workspace.totp_off`, `S18-WS-1`), the hub's addresses (`settings.urls`) and
  a lowered limit on history or archives (`settings.retention`, `S0-SET-5`),
  and the hub settings that can redirect or silence alerts: the SMTP settings (`smtp.update`, `smtp.delete`,
  Stage 15), the Telegram bot (`telegram_bot.update`, `telegram_bot.delete`, Stage 9) and the network check
  targets (`settings.netcheck`, Stage 1).
  `POST /api/watchet/auth/confirm` takes `code` for them: missing, `403 totp_code_required` before the password
  is checked; wrong, `403 totp_code_invalid`, counted as a confirm failure. A recovery code is not accepted.
  Other confirmations, and users without TOTP, are unchanged.
- **S18-CNF-2** `POST /api/watchet/account/password` takes `code` under the same rule.

## Lost phone

- **S18-RST-1** `DELETE /api/watchet/users/{id}/totp` (hub admin, confirmation `user.totp_reset`) turns off a
  regular user's TOTP: it deletes the secret and recovery codes, ends all of that user's sessions and audits
  `user.totp_reset`. A hub admin as the target, the caller included, answers `409 target_admin`: an admin's TOTP
  is reset only with the CLI. A user without TOTP answers `204` and nothing is changed or audited.
- **S18-RST-2** `watchet user reset-2fa <email>` does the same for any account, admins included, and audits
  `user.reset_2fa` with actor `cli`; for an account without TOTP it prints that and changes nothing.
- **S18-RST-3** `GET /api/watchet/users` returns `totp` for each account.

## Workspace requirement

- **S18-WS-1** `PATCH /api/watchet/w/{ws}/settings` `{totp_required}` (owner only) sets the workspace's
  requirement, off by default. Turning it on while the owner has no TOTP answers `409 totp_not_enabled`. Turning it
  off needs confirm `workspace.totp_off` [workspace id], with a code when TOTP is on (`S18-CNF-1`). A
  change audits `workspace.totp_required`; a request that changes nothing audits nothing.
- **S18-WS-2** While the requirement is on, every `/api/watchet/w/{ws}/…` route answers `403 totp_required` to a
  signed-in caller without TOTP, a member or a hub admin, checked at dispatch and again inside a write. A caller
  who would get `404` still gets it. The caller's other workspaces, the account routes and the hub admin's routes
  on the workspace outside `/w/{ws}/` are unaffected. On such an answer the SPA reads `/me` again, so an open page
  switches to the screen of S18-UI-1 without a reload. The admin's "Transfer ownership" dialog lists the members
  through `/w/{ws}/members`, so a hub admin without TOTP cannot pick a new owner there.
- **S18-WS-3** `GET /api/watchet/me` returns `totp_required` on each membership's workspace.
- **S18-WS-4** The members list returns `totp` for each member to the owner, members holding `members.manage`
  and hub admins; others get no such field.

## Data

- **S18-MIG-1** Migration 0017 adds `users.totp_secret`, `users.totp_since`, `users.totp_step`,
  `workspaces.totp_required` and the table `totp_recovery_codes`.

## Interface

- **S18-UI-1** Account has a "Two-factor sign-in" section: turning on asks for the password, then shows the QR
  code and the secret and takes a code, then shows the recovery codes once with Copy and Download; turning off and
  new recovery codes ask for the password and a code. Sign-in shows a code step that also takes a recovery code.
  The dialogs of the actions in S18-CNF-1 and the password form ask for a code when TOTP is on. Admin → Users
  shows a 2FA column and "Reset two-factor" for regular users. Workspace settings have a Security tab for the
  owner with the requirement switch; the members list shows a 2FA mark per S18-WS-4; a member without TOTP sees
  only a "Turn on two-factor sign-in" screen in such a workspace. English and Russian. `[manual]`
- **S18-A1** With a real authenticator app: scan the QR code, sign in with its codes and with a recovery code,
  turn TOTP off and on again. `[manual]`
