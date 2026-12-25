# Stage 0 — Security

Threat model, then the mechanics behind every security-relevant route: setup, passwords, sessions, throttling,
confirm tokens, keys and the secrets envelope, redaction. Host checks, client IP, CSRF and
headers are HTTP conventions in [03-api.md](03-api.md#conventions) (`S0-HTTP-3/4/10/11/13`).

## Threat model

Assets: accounts and sessions; workspace boundaries (a client must not see another client's data, the hub admin
must not see contents without a visible trace); channel and other secrets stored by later stages; the audit
trail; the hub's availability.

| Attacker | Can | Must not be able to | Covered by |
|---|---|---|---|
| Internet, no account | reach the public UI and machine URLs | create the first admin, guess passwords at speed, lock the owner out, learn which emails have accounts, exhaust memory | `S0-SETUP-*`, `S0-AUTH-1…5`, `S0-AUTH-14…16`, `S0-AUTH-23…28`, `S0-HTTP-5/14`, `S0-RL-2` |
| Malicious site in the victim's browser | make the browser send requests with cookies | perform any unsafe action, read responses | `S0-HTTP-3/4/9`, `S0-AUTH-9` (SameSite, `__Host-`) |
| DNS rebinding / foreign Host | send requests with an attacker-chosen `Host` | be served, or poison links | `S0-HTTP-11`, links only from the public URL (`S0-INV-1`) |
| Spoofed proxy headers | send `X-Forwarded-For` | change its throttling key or audited IP | `S0-HTTP-13` |
| Observer or developer of workspace A | use their own account | read or change workspace B, raise their role, add people without an invite | `S0-HTTP-15`, `S0-MAT-*`, `S0-MEM-*`, `S0-INV-*`, `S0-ACC-1` |
| Holder of a stolen admin session | act as the admin | read workspace contents without a trace, act without the password on dangerous actions, keep access after revocation | `S0-MEM-3`, `S0-AUTH-17…20`, `S0-AUTH-10` |
| Holder of an invite link | open it | use it twice, for another email, after revocation or expiry, after its creator lost the right | `S0-INV-4…7` |
| Reader of logs, backups or proxy logs | read those files | recover tokens, passwords or keys | `S0-RED-*`, `S0-KEY-12`, `S0-INV-9`, `S0-BAK-4` |
| Someone restoring an old backup | restore | revive revoked sessions, invites or reuse identifiers | `S0-BAK-8` |
| Root on the hub server | everything on that host | — (out of scope, [non-goals](../../../architecture.md#non-goals)); dump contents stay safe by O-19 | — |

## Token formats

Every bearer secret the hub issues is 32 bytes from `crypto/rand`, encoded base64url without padding (43 chars)
after a type prefix, so redaction can recognise it anywhere. Only `SHA-256(full token string)` is stored.

| Kind | Format | Stored | Lifetime |
|---|---|---|---|
| Session | `wts_<43>` | `sessions.token_hash` | 14 d idle, 30 d absolute |
| Invite | `wti_<43>` | `invites.token_hash` | 7 d, one use |
| Confirm | `wtc_<43>` | in memory | 5 min, one use |
| Later stages | `wte_` enrollment code, `wta_` agent token (Stage 1), `wtr_` restic read token (Stage 5) | per stage | per stage |

- **S0-TOK-1** Tokens are generated only by `auth.NewToken(prefix)` (crypto/rand, 32 bytes) and compared only by
  looking up their SHA-256; a test generates 10 000 tokens and checks format, uniqueness and length.

## First admin

There is no setup page, route or code (owner, 2026-11-25). The first admin comes from the CLI on the hub's machine:
whoever can run it already holds the data dir and the key.

- **S0-SETUP-1** On a start with an empty `users` table the hub logs one info line: `no users yet; create the
  admin with: watchet user create-admin <email> --name <name>` (in Docker: `make prod-admin`). No route is gated by it:
  `/api/watchet/me` answers 401 and sign-in answers 400 `invalid_credentials` until an admin exists.
- **S0-SETUP-2** `watchet user create-admin <email> --name <name> [--password-stdin]` creates an enabled user with
  `is_admin=1`, `lang=en`, `tz=UTC` and the audit row `user.create_admin` (actor `cli`, meta `email`) in one
  transaction. The email and name are validated like invite accept; the password is the first stdin line
  (validated like every password) or, without the flag, generated and printed once like `reset-password`. An
  existing email → exit 1 `user already exists`, nothing written.
- **S0-SETUP-3** It works while the hub runs: the new admin signs in on the next request, without a restart.

## Passwords

- **S0-AUTH-1** Hashes are argon2id PHC strings (`$argon2id$v=19$m=…,t=…,p=…$salt$hash`), 16-byte random salt,
  32-byte key. Starting parameters `m=19456` KiB, `t=2`, `p=1` (final constants per `S0-AUTH-21`). Verification
  uses the parameters stored in the hash and compares in constant time. After each hash the production hasher
  calls `debug.FreeOSMemory()`: otherwise the work area stays resident until the next GC, which an idle hub may
  not run for minutes, and pushes idle RSS past `S0-1`.
- **S0-AUTH-2** A successful sign-in whose stored parameters differ from the current constants rehashes the
  password in the same transaction as the session.
- **S0-AUTH-3** At most 2 hash computations run at once; a waiter gives up after 5 s with 503 `busy`; a cancelled
  request frees its slot (test with an injected slow hasher).
- **S0-AUTH-4** An unknown email or a disabled user costs exactly one verification against a dummy hash made at
  start with the current parameters (structural test: the injected hasher is called once), so timing does not
  reveal accounts (measured by `S0-AUTH-22`).
- **S0-AUTH-5** Every failed sign-in answers the same status, code and message.
- **S0-AUTH-21** With the final argon2id constants one hash takes ≤ 250 ms on a Pi 5 (median of 20); the constants
  and the measurement are recorded together `[pi]`.
- **S0-AUTH-22** On a Pi 5 the median sign-in time for an unknown email is within ±20 % of a wrong password for an
  existing user (50 attempts each, spread over `X-Forwarded-For` addresses and emails so no limiter trips) `[pi]`.

## Sessions and cookies

- **S0-AUTH-6** Each request resolves its session afresh: token from the cookie → SHA-256 → row joined with the
  user; valid only if not revoked, `now < idle_expires_ms`, `now < expires_ms` and the user is not disabled.
  Roles and memberships are read per request, never cached.
- **S0-AUTH-7** A new session (new token) is created on every sign-in, setup and invite accept; `ip` = client IP,
  `user_agent` truncated to 256 bytes with control characters removed; idle timeout 14 d, absolute 30 d. A user
  has at most 50 active sessions: creating the 51st revokes the one with the oldest `last_seen_ms`.
- **S0-AUTH-8** When a request finds `now - last_seen_ms ≥ 5 min`, it queues a touch on the `session_touch`
  batcher (flush 10 s or 500 rows) that sets `last_seen_ms = now` and `idle_expires_ms = min(now + 14 d,
  expires_ms)`; a busy or failed touch is dropped and logged at debug; the request never waits for it.
- **S0-AUTH-9** Cookie: `__Host-wt_session` with `Secure; HttpOnly; SameSite=Lax; Path=/`, no `Domain`,
  `Max-Age` up to the absolute expiry, when the effective public URL is https; `wt_session` without `Secure` only
  when it is http (a host the origin rule accepts over http, or `--dev`). The hub reads only the cookie name of its current mode. Clearing sends
  the same attributes with `Max-Age=0`.
- **S0-AUTH-10** Revocation: logout revokes the current session; logout-all revokes all the user's sessions;
  password change revokes all others; disabling a user, CLI `user reset-password` and `user disable` revoke all;
  `DELETE /auth/sessions/{id}` revokes one. A revoked session's next request → 401 (test per path).
- **S0-AUTH-11** A session expires after 14 d without a touch, and after 30 d even with activity (fake clock).
- **S0-AUTH-12** The session token appears only in `Set-Cookie`; never in a body, log line or audit row.
- **S0-AUTH-13** Sign-in, setup and invite accept are unsafe requests under CSRF protection (`S0-HTTP-3`), so a
  foreign site cannot sign a victim into an attacker's account.

## Throttling

Limiters from `internal/hub/ratelimit`. Before hashing, an attempt reserves one failure in `login_email_ip`,
`login_ip` and, for an IPv6 client, `login_net` (a confirmation in `confirm_session` and `confirm_user`); a failure
keeps it, and so does an attempt abandoned after the hash (`S0-AUTH-23`) or during the `login_email` delay
(`S0-AUTH-24`); a completed success or an error before the hash ran returns it. Every attempt also reserves one
password check in `hash_ip` (a confirmation also in `hash_user`), which only an error or an abandon before the hash
returns: every check counts, right password or wrong (`S0-AUTH-25`). Concurrent attempts therefore cannot pass a
limit together, and a throttled request does no password hashing. An attempt that one limiter refuses is counted by
none of the others (`S0-AUTH-27`). `login_email` is charged after an attempt fails
and checked before the next one.

| Limiter | Key | Rule | Exceeded |
|---|---|---|---|
| `login_email_ip` | email + `IPKey` | 5 failures / 15 min | 429 |
| `login_ip` | `IPKey` | 20 failures / 15 min | 429 |
| `login_net` | `NetKey`: IPv6 /48, none for IPv4 | 100 failures / 15 min | 429 |
| `login_email` | email | 10 failures / 15 min | each further attempt for that email, right or wrong, is answered after a 2 s delay; at most 32 delayed attempts at once, beyond → 429 |
| `hash_ip` | `IPKey` | 60 password checks / 15 min (sign-in, confirm, password change) | 429 |
| `hash_user` | user id | 60 password checks / 15 min (confirm, password change) | 429 |
| `code_user` | user id | 20 wrong authenticator codes at sign-in / hour (`S18-LOG-5`) | 429; a recovery code passes |
| `setup` | `IPKey` | 10 failures / 15 min | 429 |
| `confirm_session` | session id | 5 failures / 15 min (confirm and password change) | 429 |
| `confirm_user` | user id | 10 failures / 15 min | 429 |
| `join_view` | `IPKey` | 30 requests / 15 min | 429 |
| `join_accept` | `IPKey` | 10 requests / 15 min | 429 |
| `join_net` | `NetKey`: IPv6 /48, none for IPv4 | 200 requests to both join routes / 15 min | 429 |
| `invite_create` | user id | 20 requests / hour | 429 |
| `download` | — | 4 concurrent agent downloads (semaphore) | 503 `busy` |

- **S0-AUTH-14** Each limiter above trips at its threshold and answers with `Retry-After` equal to the limiter's
  wait, rounded up to whole seconds (fake clock; one test per row).
- **S0-AUTH-15** 10 failures for one email from 10 different IPs make further attempts slow (2 s on the fake clock)
  but never refused, and the right password still signs in — the account cannot be locked (O-18).
- **S0-AUTH-16** A request refused by `login_email_ip`, `login_ip`, `login_net`, `hash_ip`, `hash_user`,
  `confirm_session` or `confirm_user` does not call the hasher, also while earlier attempts are still hashing
  (after 3 failures and with 2 attempts in the hasher, the next attempt is refused); a successful sign-in resets
  `login_email_ip` for that pair only.
- **S0-AUTH-23** Once the hash has run, an attempt that does not complete (the client disconnects, the sign-in,
  confirmation or password change write fails) keeps its reserved failure, right password or wrong: five sign-ins
  or confirmations abandoned during the hash, or five confirmations whose write fails, make the next one refused, so
  a client that drops its requests cannot hold the hash slots for free.
- **S0-AUTH-24** An attempt abandoned while it waits in the `login_email` delay keeps its reserved failure in
  `login_email_ip`, `login_ip` and `login_net` (its `hash_ip` reservation returns: nothing was hashed). Holding the
  32 delay slots therefore uses up addresses: after 10 failures put an email under the delay, an address whose five
  attempts waited in the delay and were abandoned is refused for that email in the next round, and the right
  password from another address still signs in.
- **S0-AUTH-25** Every password check counts against `hash_ip`, and a confirmation or password change also against
  `hash_user`, success or failure. A check costs at most two hashes: a password change hashes the new password,
  and a sign-in rehashes after a parameter change, only after a counted check succeeds. The 61st sign-in with the
  right password from one address within 15 minutes is refused with 429 without hashing, and so are the 61st
  confirmation from one address (of different users) and the 61st of one user from different addresses. Sign-in
  has no per-account budget: anyone could spend it and lock the account (`S0-AUTH-15`).
- **S0-AUTH-26** `login_net` keys IPv6 clients by /48: 100 failed sign-ins from 100 different /64s of one /56 make
  the next attempt from any address of that /48 refused; IPv4 clients have no `login_net` key.
- **S0-AUTH-27** An attempt that any of its limiters refuses creates and charges nothing in the others: an address
  already over its limit that goes on trying new emails evicts no other client's failures from the limiters, whose
  number of keys is bounded.

- **S0-AUTH-28** The two sign-in routes read at most 8 KiB, and only after the address passed a check that charges
  nothing: one without a failure left in `login_ip` or `login_net` gets 429, and so does the 21st sign-in request in work
  of one `IPKey`, the 101st of one IPv6 /48 and the 1001st of the hub. A request is in work from its headers until its
  answer. One without a usable body within the request's deadline, and one with an invalid sign-in ticket, costs its
  address a failure in `login_ip` and `login_net`, and a refused one gets
  its answer within a second also when its body never arrives, so unfinished requests cannot fill the hub's memory or
  hold the places for free. The two join routes have the same body limit and the same numbers of places, counted apart.

## Confirm tokens

- **S0-AUTH-17** `POST /auth/confirm` verifies the current user's password, then issues `wtc_…` bound to the session
  id, user id, action and target, expiring in 5 min; the store keeps at most 1000 live tokens (the oldest is
  dropped). The response has `Cache-Control: no-store`.
- **S0-AUTH-18** The router copies `X-Watchet-Confirm` into the request context; `access.RequireConfirm(ctx, tx,
  action, target)` inside the write transaction answers 403 `confirm_required` when absent and removes any
  presented token from the store on first use whatever the outcome; a token for another session, action or
  target, or an expired one, → 403 `confirm_invalid`.
- **S0-AUTH-19** A token consumed by a transaction that then fails stays consumed (the client asks for a new
  one); request validation runs before the transaction, so a 400 does not consume it.
- **S0-AUTH-20** Tokens die with their session (revocation, sign-out) and with a restart (memory only).

## Keys and the secrets envelope

The key protects only the hub's own secrets (channel tokens and header values from Stage 1 on; Stage 0 stores
only the key check). Restic passwords never reach the hub (O-19).

- **S0-KEY-1** A key is 32 bytes. Its id is `kid` = the first 8 bytes of `SHA-256("watchet/kid/v1" ‖ 0x00 ‖ key)`
  as 16 lower-case hex chars; ids are derived, never stored next to the key.
- **S0-KEY-2** Sources: when `WATCHET_ENCRYPTION_KEY` is set, the keyring is that key (active) plus
  `WATCHET_ENCRYPTION_KEYS_OLD` (read-only), and `<dir>/encryption.key` is ignored with an info line. Otherwise
  the keyring comes from `<dir>/encryption.key`.
- **S0-KEY-3** Key file format, UTF-8 text:
  ```
  # Watchet keyring v1 — keep a copy outside this server
  active 3f…(64 hex)
  old    9a…(64 hex)
  ```
  Exactly one `active` line, 0–15 `old` lines, blank lines and `#` comments; hex is case-insensitive; any other
  line, a duplicate key or a wrong length refuses the start with the line number (never the line content).
- **S0-KEY-4** The key file must be a regular file (not a symlink), owned by the process user, with no group or
  other permission bits; otherwise the start is refused with "chmod 600 <path>".
- **S0-KEY-5** The key file is generated only when the env key is unset, the file is absent and the DB has no
  `key_check` yet (a fresh install): 32 random bytes written to a temp file opened `O_CREATE|O_EXCL` mode `0600`
  in the data dir, `fsync`, hard-linked to `encryption.key` (an existing file wins: the temp file is removed and
  the existing one loaded), temp removed, directory `fsync`ed; one warning line says to back it up separately.
  When the file is absent but the DB has a `key_check`, the start is refused: "encryption key missing (key id
  <kid>)". An existing key file is never overwritten.
- **S0-KEY-6** Envelope `v1:<kid>:<base64url-nopad(nonce ‖ ciphertext ‖ tag)>`; AES-256-GCM with a data key
  `HKDF-SHA256(ikm=key, salt=nil, info="watchet/secrets/v1")`; a 12-byte random nonce per seal; additional data
  `"watchet/v1" ‖ 0x00 ‖ table ‖ 0x00 ‖ column ‖ 0x00 ‖ rowID`, so a value copied to another row, column or table
  does not decrypt; plaintext ≤ 64 KiB.
- **S0-KEY-7** `Open` fails closed on an unknown version, unknown kid, bad encoding, short input, other additional
  data or any tampering, returns no plaintext on failure and never panics (fuzz target).
- **S0-KEY-8** Encrypted columns are declared with `secrets.RegisterField(table, column)` before start; `Seal` and
  `Open` refuse an unregistered field. Stage 0 registers `settings.key_check`.
- **S0-KEY-9** Start-up key check: an empty `key_check` is sealed with the active key (plaintext
  `watchet-key-check-v1`, row `global`); a non-empty one must open (else exit 1: "encryption key does not match
  this database (key id <kid>)") and is resealed when its kid is not the active one. Then the kids used in every
  registered field are collected; any kid missing from the keyring refuses the start with
  `<table>.<column>: <kid> (<n> rows)` per missing kid — this covers a partial restore with mixed key ids.
- **S0-KEY-10** `secrets.Mask(s)` returns `••••` for values shorter than 12 characters and `••••` + the last 4
  otherwise; API responses show secrets only masked.
- **S0-KEY-11** CLI: `watchet key generate` prints a new random key as 64 hex chars; `watchet key status` lists the
  keyring's kids, the active one and the rows per field and kid (read-only, works while the hub runs); `watchet key
  reencrypt` (hub stopped, data dir lock taken) reseals every registered field value with the active key in one
  transaction and writes the audit entry `key.reencrypt`; afterwards `key status` shows only the active kid in use.
- **S0-KEY-12** No key material leaves the keyring: not in logs, `/api/watchet/system` (kids only), errors,
  self-backup archives, or the DB file (canary scan of DB, WAL and archives for the raw key bytes and their hex).
- **S0-KEY-13** The rotation procedure (generate → new `active` + previous as `old` → restart → `key reencrypt` →
  drop the old key → restart) is documented in `docs/install.md` and rehearsed once on a real install `[manual]`.

## Redaction

One contract, `internal/redact`, for everything that writes text other people may read: logs, error responses,
audit meta, and — from Stage 1 on — notifier error texts, agent command output and proxy guidance.

- **S0-RED-1** Any token of the form `wt[a-z]_` + 43 base64url chars in a log message, attribute value (nested
  groups included) or error text is replaced by its prefix + `***` (`wts_***`).
- **S0-RED-2** Attributes whose key, case-insensitively, equals or ends with `password`, `passwd`, `secret`,
  `token`, `authorization`, `cookie`, `setup_code`, `api_key`, `private_key` or `encryption_key` are logged as
  `***` unless the value is a `redact.Allowed`.
- **S0-RED-3** Values registered with `redact.Secret` (≥ 8 bytes: the metrics token, the heartbeat URL and its
  path, every key in hex) are replaced by `***` wherever they appear as a substring.
- **S0-RED-4** URLs are logged only through `redact.URL` (userinfo dropped, a non-empty query → `?***`, fragment
  dropped); request lines log the route pattern, never the path (`S0-LOG-2`).
- **S0-RED-5** Error responses never contain submitted values; validation messages are fixed texts.
- **S0-RED-6** Audit `meta` is built from a typed struct per action (no request maps copied in) and the encoded JSON
  passes through `redact.String` before insert as a backstop.
- **S0-RED-7** The canary scenario `S0-A15` proves the whole contract end to end.
