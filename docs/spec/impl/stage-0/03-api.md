# Stage 0 — HTTP API

Every route of Stage 0 with its exact contract, the shared HTTP conventions, the access action table, the audit
catalog and the access matrix. Auth mechanics (passwords, sessions, cookies, CSRF, throttling, confirm tokens)
are in [04-security.md](04-security.md); operational routes (health, metrics, system, self-backups, SPA, agent
download) are detailed in [05-operations.md](05-operations.md) and only listed here.

## Router and policies (`internal/hub/httpx`, `internal/hub/access`)

```go
type Handler func(w http.ResponseWriter, r *http.Request) error // a returned *httpx.Error is rendered; any other error → 500

func NewRouter(d RouterDeps) *Router
func (r *Router) Handle(pattern string, p access.Policy, h Handler, opts ...RouteOption) // pattern = "METHOD /path/{param}"
func (r *Router) Workspace(prefix string) *WorkspaceRouter                               // prefix contains {ws}
func (w *WorkspaceRouter) Handle(pattern string, p access.Policy, h Handler, opts ...RouteOption)
func (r *Router) Routes() []RouteInfo // Method, Pattern, Policy name, HostClass, BodyLimit, ConfirmAction
func (r *Router) ServeHTTP(w http.ResponseWriter, req *http.Request)

func BodyLimit(n int64) RouteOption
func Hosts(c HostClass) RouteOption      // UIHost (default), MachineHost, AnyHost
func LongWrite(d time.Duration) RouteOption // raises the write deadline for streaming routes

func Decode[T interface{ Validate() FieldErrors }](r *http.Request) (T, error)
func JSON(w http.ResponseWriter, status int, v any) error
type Error struct { Status int; Code, Message string; Fields FieldErrors; RetryAfter time.Duration }
type FieldErrors map[string]FieldError // key = JSON field name
type FieldError struct{ Code, Message string }
func ParsePage(r *http.Request) (Page, error)
func ClientIP(ctx context.Context) netip.Addr
func RequestID(ctx context.Context) string

// access
var Public, Session, Admin, Member, Developer, MemberOrAdmin, DeveloperOrAdmin Policy
func Machine(kind string) Policy
func RegisterMachineAuth(kind string, fn func(r *http.Request) (Principal, func(), error)) // the func() runs when the request ends
func UserFrom(ctx context.Context) (User, bool)
func WorkspaceFrom(ctx context.Context) (Workspace, Role, bool) // Role = RoleNone for an admin who is not a member
```

| Policy | Passes when | Otherwise |
|---|---|---|
| `Public` | always (handlers may still read an optional session) | — |
| `Session` | valid session cookie | 401 |
| `Admin` | session and `is_admin` | 401 / 403 `forbidden` |
| `Member` | session and membership of `{ws}` (any role) | 401 / 404 (non-member) / 403 `not_member` (hub admin who is not a member) |
| `Developer` | session and developer of `{ws}` | as `Member`; observer → 403 `forbidden` |
| `MemberOrAdmin` | member of `{ws}` or hub admin | 401 / 404 |
| `DeveloperOrAdmin` | developer of `{ws}` or hub admin | 401 / 404 (non-member) / 403 `forbidden` (observer) |
| `Machine(kind)` | the authenticator registered for `kind` accepts the request | 401 (never reads the cookie) |

## Conventions

- **S0-HTTP-1** `Handle` cannot register a route without a policy: the zero `Policy` value panics at registration,
  as does a duplicate pattern. `Routes()` lists every registered route with its policy and host class.
- **S0-HTTP-2** The access matrix test (`internal/hub/access/matrix_test.go`) fails, naming the route, when a
  route in `Routes()` has no row in its table, and when a table row matches no registered route.
- **S0-HTTP-3** Unsafe methods (`POST`, `PUT`, `PATCH`, `DELETE`) on every route whose policy is not `Machine`
  pass `http.CrossOriginProtection` first; a cross-origin request gets 403 `cross_origin` before any handler or
  rate limiter runs.
- **S0-HTTP-4** An unsafe request with a non-empty body must have `Content-Type: application/json` (parameters
  such as `charset=utf-8` allowed); anything else → 415 `unsupported_media_type`. Routes registered with
  `httpx.RawBody()` (Stage 4 ingest, `S4-HTTP-1`) are exempt; their body limit still applies.
- **S0-HTTP-5** Request bodies are read through `http.MaxBytesReader` with 64 KiB unless the route sets
  `BodyLimit`; over the limit → 413 `payload_too_large`.
- **S0-HTTP-6** `Decode` accepts exactly one JSON object: unknown fields, trailing data after the object, a
  non-object, or an empty body where one is required → 400 `bad_request`; a value of the wrong JSON type → 400
  `validation` with that field. Request types contain only the writable fields of the route (R-11).
- **S0-HTTP-7** `Validate()` reports every invalid field at once; the response is 400 `validation` with all of
  them in `fields`.
- **S0-HTTP-8** Every non-2xx response under `/api/` (except 421, 304, 405 bodies for `HEAD`, and the health
  route's 503, whose body is the health snapshot of S0-HLT-1) has the body
  `{"code","message","fields"?,"request_id"}`, `request_id` equals the `X-Request-Id` header, and a 500 carries
  only the generic message `internal error` — never the error text, which goes to the log.
- **S0-HTTP-9** Unknown paths under `/api/` → 404 `not_found` JSON (never the SPA); a known path with another
  method → 405 `method_not_allowed` JSON with an `Allow` header; `OPTIONS` is not served (405), and no response
  carries `Access-Control-*` headers. The only exception is a `Machine` route registered with `httpx.CORS()`
  (Stage 4 ingest, `S4-HTTP-2`), which answers `OPTIONS` and carries fixed CORS headers.
- **S0-HTTP-10** Every response under `/api/` carries `Cache-Control: no-store`, `X-Content-Type-Options:
  nosniff`, `Referrer-Policy: same-origin` and `X-Frame-Options: DENY`; when the public URL is https every
  response also carries `Strict-Transport-Security: max-age=31536000`.
- **S0-HTTP-11** Host check — once a public URL is known (env or settings): a request whose `Host` (lower-cased,
  default port removed) is neither the public host, nor the machine host, nor a loopback host from a loopback
  peer gets 421 with no body. On the machine host (when it differs from the public host) only routes with host
  class `MachineHost` or `AnyHost` are served; others → 404. Before a public URL is known, any `Host` is accepted.
- **S0-HTTP-12** No setup gate: with an empty `users` table every route is served as usual (`me` → 401, sign-in → 400
  `invalid_credentials`); the first admin comes from the CLI (04 `S0-SETUP-*`).
- **S0-HTTP-13** Client IP: when the TCP peer is not in `WATCHET_TRUSTED_PROXIES`, it is the peer and
  `X-Forwarded-*` headers are ignored. When it is, all `X-Forwarded-For` header lines are joined in order and
  walked from the right, skipping trusted addresses; the first untrusted address is the client IP; when all are
  trusted, the left-most; an unparsable entry reached during the walk → the peer. `X-Forwarded-Host` and
  `X-Forwarded-Proto` are never used for decisions (the public URL decides scheme and host). Fuzzed
  (06-verification.md).
- **S0-HTTP-14** Server limits: `ReadHeaderTimeout` 10 s, `ReadTimeout` 30 s, `WriteTimeout` 60 s, `IdleTimeout`
  120 s, `MaxHeaderBytes` 16 KiB; API request contexts carry a 15 s deadline; `LongWrite` raises the write
  deadline through `http.ResponseController` for its route only.
- **S0-HTTP-15** Workspace routes resolve `{ws}` (the slug) after authentication: anonymous → 401 before any
  lookup; an unknown slug and a workspace the caller may not see (a non-member who is not a hub admin, or any
  non-admin when the workspace is `deleted`) → identical 404 responses (body equal except `request_id`); then the
  policy table above applies.
- **S0-HTTP-16** List routes take `?cursor=&limit=` (`limit` 1–200, default 50) and answer
  `{"items":[…],"next_cursor":"…"|null}`; bad `limit` or `cursor` → 400 `bad_request`.
- **S0-HTTP-17** Every response has `X-Request-Id` (a new ULID per request); an incoming `X-Request-Id` is ignored.
- **S0-HTTP-18** Routes with a `Machine` policy never read the session cookie, and routes with other policies never
  accept an `Authorization` header as credentials (a valid metrics token on `/api/watchet/me` → 401), except an API token
  on the routes open to it (S26-ACC-1, S26-ACC-2).
- **S0-HTTP-19** A write handler runs one `db.Write`: `access.Require` (and `RequireConfirm` when the action needs
  it) inside the transaction, the change, then `access.Audit` — all or nothing. Test: a test-only route whose
  function fails after the audit insert leaves neither the change nor the audit row.
- **S0-HTTP-20** The create of a site, a channel (of a workspace or the hub), a heartbeat, a server or an error project
  may carry `rid` (1 to 64 characters `[A-Za-z0-9._-]`), which the form makes once per draft: a repeat with a `rid`
  that already made an object there answers 201 with that object, checks no quota and creates, changes and audits
  nothing, as long as the object exists. A repeated channel shows a webhook secret as the first answer did. A
  repeated server gets a new enrollment code, because only the hash of the first one is stored; once an agent has
  enrolled or the token was rotated it keeps its token, and the answer carries no code.

### Error codes

| Status | `code` | When |
|---|---|---|
| 400 | `bad_request` | malformed JSON, unknown field, trailing data, bad cursor/limit/query parameter |
| 400 | `validation` | one or more fields invalid; `fields` lists them |
| 400 | `invalid_credentials` | sign-in failed (one message for every reason) |
| 401 | `unauthenticated` | no valid session (or machine credential) |
| 403 | `forbidden` | role too low, or hub route for a non-admin |
| 403 | `not_member` | hub admin on a `Member`/`Developer` route of a workspace they did not join |
| 403 | `cross_origin` | rejected by CSRF protection |
| 403 | `confirm_required` / `confirm_invalid` | confirm token missing / wrong, expired, used, or for another session, action or target |
| 403 | `password_invalid` | wrong current password (confirm, password change) |
| 403 | `self_action` | acting on one's own membership or admin/disabled flag |
| 403 | `invite_email_mismatch` | invite accepted by a signed-in user with another email |
| 404 | `not_found` | unknown or invisible object or path |
| 405 | `method_not_allowed` | — |
| 409 | `slug_taken`, `invite_exists`, `already_member`, `account_exists`, `last_admin`, `last_developer`, `workspace_suspended`, `workspace_deleted`, `invalid_state`, `purge_due`, `url_locked`, `backup_running`, `backup_too_large` | see the routes |
| 410 | `invite_invalid` | expired, revoked, used, creator lost the right, or workspace not active |
| 413 | `payload_too_large` | — |
| 415 | `unsupported_media_type` | — |
| 421 | (no body) | foreign `Host` |
| 429 | `rate_limited` | with `Retry-After` in whole seconds, rounded up |
| 500 | `internal` | — |
| 503 | `busy` | writer queue full, password hashing slots busy for 5 s, or the request's deadline (`S0-HTTP-14`) ran out before the hub could answer; `Retry-After: 1` |
| 503 | `disk_low` | self-backup refused for free space |
| 411, 503, 507 | `length_required`, `agent_offline`, `storage_quota`, `storage_reserve` | Stage 5 storage endpoint and command routes (`S5-HTTP-2`) |

Field error codes: `required`, `invalid`, `too_short`, `too_long`, `out_of_range`, `mismatch`, `taken`,
`not_allowed`. Field validation messages never echo the submitted value.

### Field rules used below

| Field | Rule |
|---|---|
| email | trimmed, lower-cased, 3–254 bytes, exactly one `@` with non-empty parts, parses with `net/mail.ParseAddress` to the same bare address, no display name |
| password | 10–256 Unicode code points; not all whitespace; compared and hashed as given (no trimming) |
| name | trimmed; 1–80 code points; no control characters |
| tz | a name `time.LoadLocation` accepts (the binary embeds `time/tzdata`), not `Local` |
| lang | `en` or `ru` |
| slug | 2–40 chars of `[a-z0-9-]`, no leading, trailing or double `-` |
| workspace name | as name |
| role | per route: `developer|observer`, or `admin` on hub invites |

## Shared JSON types

All times are integers in unix ms. IDs are ULID strings, except `AuditEntry.id`, which is the integer row id of
`audit_log` (its keyset order).

```text
Me          { user: SelfUser, memberships: [ {workspace: WorkspaceRef, role} ], public_url, machine_url,
              thresholds: {ssl_warn_d, ssl_crit_d, domain_warn_d, domain_crit_d},
              session: {id, expires_ms, idle_expires_ms} }
SelfUser    { id, email, name, tz, lang, is_admin, created, nav: {order: [id, …], hidden: [id, …]} }   // nav: S0-NAV-1
WorkspaceRef{ id, slug, name, status }
Workspace   { id, slug, name, status, purge_at|null, created, role: "developer"|"observer"|null,
              counts: {<name>: n, …} }            // counts only for admins: members, invites_open + registered counters
Member      { user: {id, name, email}, role, created }
Invite      { id, email, role, created_ms, expires_ms, created_by: {id, name} }
Session     { id, created_ms, last_seen_ms, ip, user_agent, current: bool }
AdminUser   { id, email, name, is_admin, disabled, created, last_seen_ms|null, memberships: n }
AuditEntry  { id, ts_ms, actor: {kind: "user"|"cli"|"system", id|null, name|null, email|null}, ip,
              workspace: {id, slug}|null, action, target: {type, id}, meta: {…} }
Settings    { public_url, machine_url, public_url_locked, machine_url_locked, effective_public_url,
              effective_machine_url, self_backup_cron, self_backup_keep, retention_raw_h, retention_1m_d,
              retention_1h_d, retention_checks_d, retention_checks_1h_d, retention_incidents_d, retention_runs_d,
              retention_audit_d, ssl_warn_d, ssl_crit_d, domain_warn_d, domain_crit_d, updated }
```

`Me.memberships` excludes `deleted` workspaces and is sorted by workspace name. `public_url`/`machine_url` in `Me`
are the effective values.

## Route catalog

Confirm = the `X-Watchet-Confirm` action required (04-security.md § Confirm tokens); target in brackets. RL = rate
limit (04-security.md § Throttling). Audit = action written on success (catalog below).

| # | Route | Policy | Confirm [target] | RL | Audit | Success |
|---|---|---|---|---|---|---|
| 1 | `GET /api/watchet/health` | Public, AnyHost | — | — | — | 200 / 503 (05) |
| 2–3 | removed 2026-11-25 (setup; the first admin comes from the CLI) | | | | | |
| 4 | `POST /api/watchet/auth/login` | Public | — | login | `auth.login` | 200 `Me` + cookie |
| 5 | `POST /api/watchet/auth/logout` | Session | — | — | — | 204, cookie cleared |
| 6 | `POST /api/watchet/auth/logout-all` | Session | — | — | `auth.logout_all` | 204, cookie cleared |
| 7 | `GET /api/watchet/auth/sessions` | Session | — | — | — | 200 `{items:[Session]}` |
| 8 | `DELETE /api/watchet/auth/sessions/{id}` | Session | — | — | `session.revoke` | 204 |
| 9 | `POST /api/watchet/auth/confirm` | Session | — | confirm | — | 200 `{confirm_token, expires_ms}` |
| 10 | `GET /api/watchet/me` | Session | — | — | — | 200 `Me` |
| 11 | `PATCH /api/watchet/account` | Session | — | — | `account.update` | 200 `SelfUser` |
| 12 | `POST /api/watchet/account/password` | Session | — | confirm | `account.password_change` | 204 |
| 13 | `GET /api/watchet/settings` | Admin | — | — | — | 200 `Settings` |
| 14 | `PATCH /api/watchet/settings` | Admin | `settings.urls` [`global`] when a URL field changes; `settings.netcheck` (S1-NET-5); `settings.retention` (S0-SET-5) | — | `settings.update` | 200 `Settings` |
| 15 | `GET /api/watchet/workspaces` | Session | — | — | — | 200 page of `Workspace` |
| 16 | `POST /api/watchet/workspaces` | Admin | — | — | `workspace.create` | 201 `Workspace` |
| 17 | `PATCH /api/watchet/workspaces/{id}` | Admin | — | — | `workspace.rename` | 200 `Workspace` |
| 18 | `POST /api/watchet/workspaces/{id}/suspend` | Admin | `workspace.suspend` [id] | — | `workspace.suspend` | 200 `Workspace` |
| 19 | `POST /api/watchet/workspaces/{id}/resume` | Admin | `workspace.resume` [id] | — | `workspace.resume` | 200 `Workspace` |
| 20 | `POST /api/watchet/workspaces/{id}/delete` | Admin | `workspace.delete` [id] | — | `workspace.delete` | 200 `Workspace` |
| 21 | `POST /api/watchet/workspaces/{id}/restore` | Admin | `workspace.restore` [id] | — | `workspace.restore` | 200 `Workspace` |
| 22 | `GET /api/watchet/w/{ws}/members` | MemberOrAdmin | — | — | — | 200 page of `Member` |
| 23 | `PATCH /api/watchet/w/{ws}/members/{userId}` | DeveloperOrAdmin | `member.update` [`<wsID>:<userId>`] | — | `member.role_change` | 200 `Member` |
| 24 | `DELETE /api/watchet/w/{ws}/members/{userId}?disable_channels=true` (S0-MEM-6) | DeveloperOrAdmin | `member.remove` [`<wsID>:<userId>`] | — | `member.remove` | 204 |
| 25 | `POST /api/watchet/w/{ws}/members/self` | Admin | `member.self` [wsID] | — | `member.self_add` | 200 `Member` |
| 26 | `GET /api/watchet/w/{ws}/invites` | DeveloperOrAdmin | — | — | — | 200 page of `Invite` |
| 27 | `POST /api/watchet/w/{ws}/invites` | DeveloperOrAdmin | `invite.create` [wsID] | invite | `invite.create` | 201 `{invite, link, expires_ms}` |
| 28 | `DELETE /api/watchet/w/{ws}/invites/{id}` | DeveloperOrAdmin | — | — | `invite.revoke` | 204 |
| 29 | `GET /api/watchet/invites` | Admin | — | — | — | 200 page of `Invite` |
| 30 | `POST /api/watchet/invites` | Admin | `hub_invite.create` [`hub`] | invite | `invite.create` | 201 `{invite, link, expires_ms}` |
| 31 | `DELETE /api/watchet/invites/{id}` | Admin | — | — | `invite.revoke` | 204 |
| 32 | `POST /api/watchet/join/view` | Public | — | join_view | — | 200 join view |
| 33 | `POST /api/watchet/join/accept` | Public (optional session) | — | join_accept | `invite.accept` | 201 / 200 `Me` |
| 34 | `GET /api/watchet/w/{ws}/audit` | MemberOrAdmin | — | — | — | 200 page of `AuditEntry` |
| 35 | `GET /api/watchet/audit` | Admin | — | — | — | 200 page of `AuditEntry` |
| 36 | `GET /api/watchet/users` | Admin | — | — | — | 200 page of `AdminUser` |
| 37 | `PATCH /api/watchet/users/{id}` | Admin | `user.status` or `user.admin` [id] | — | `user.*` | 200 `AdminUser` |
| 38 | `GET /api/watchet/self-backups` | Admin | — | — | — | 200 `{items:[{name,size,created}]}` |
| 39 | `POST /api/watchet/self-backups` | Admin | — | — | `selfbackup.create` | 201 `{name,size,created}` |
| 40 | `GET /api/watchet/system` | Admin | — | — | — | 200 (05) |
| 41 | `GET /api/watchet/self/metrics` | `Machine(metrics)`, AnyHost | — | — | — | 200 text (05) |
| 43 | `GET /{path...}` | Public | — | — | — | SPA (05) |

## Route details

### Sign-in, sessions, account (routes 4–12)

Mechanics in 04-security.md (§ First admin, § Sessions, § Throttling, § Confirm tokens). Contracts:

- `POST /api/watchet/auth/login` body `{email, password}`. Any failure, including a malformed email, a disabled
  user or an unknown email → 400 `invalid_credentials` with one fixed message.
- `POST /api/watchet/auth/confirm` body `{password, action, target}`; `action` must be an action with
  confirmation in the action table (else 400 `validation` `action: not_allowed`), `target` 1–128 bytes.
- `PATCH /api/watchet/account` body `{name?, tz?, lang?, nav?}`, at least one (else 400 `bad_request`).
- `POST /api/watchet/account/password` body `{current, new}`; wrong `current` → 403 `password_invalid` (counts
  as a confirm failure); `new` equal to `current` → 400 `validation` `new: invalid`; success revokes every other
  session of the user, keeps the current one.
- `DELETE /api/watchet/auth/sessions/{id}`: only an active session of the caller (else 404); revoking the current
  session also clears the cookie.

### Sidebar menu (route 11)

Every user arranges the sidebar for themselves: the order of the sections and which of them are put away under "More".
One layout serves all workspaces and devices of the account. The hub only keeps it; the sections are the SPA's.

- **S0-NAV-1** `nav` in `SelfUser` holds `order`, the section ids in the user's order, and `hidden`, the ids under
  "More"; both empty is the standard menu, which every account starts with. `PATCH /account` `{nav: {order, hidden}}`
  replaces both lists, so a repeated request changes nothing; an omitted list is empty. It changes the caller's menu
  only, and `nav` alone writes no audit entry.
- **S0-NAV-2** A list has at most 50 ids of 1 to 32 characters `[a-z0-9_-]`, each once: more → `too_long`, a bad or
  repeated one → `invalid`, both on `nav`. The hub does not check that a section exists.
- **S0-NAV-3** Migration 0037 adds `users.nav`; existing accounts get the standard menu and keep everything else.
- **S0-NAV-4** The SPA leaves out ids it does not know and shows a section the stored order does not name, one that came
  with an update, at its standard place and visible. Notifications, Settings and Admin stay a group of their own at
  the end; a section moves within its group. Overview moves but is never hidden. `[manual]`
- **S0-NAV-5** "Customize menu" under the sections turns them into rows with a handle and an eye: a row is dragged by
  mouse or touch, or moved with the arrow keys on its handle; the eye or a drag to "Hidden" puts it away, the eye or a
  drag back returns it. Every change is saved at once and rolled back with a message when the save fails; "Reset"
  brings the standard menu back, "Done" and Esc close the mode. A collapsed sidebar expands meanwhile; the mobile
  drawer works the same. `[manual]`
- **S0-NAV-6** Hidden sections open from "More" at the end of the menu, which carries the sum of their problem counts
  while it is closed and opens by itself on the page of a hidden section. A right click on a section offers a new
  tab, hiding it (with an undo in the message) or showing it, and the customizing mode. `[manual]`

### What the app shows and keeps

- **S0-APP-1** Only a 401 signs the user out. A `/me` that fails in another way (no network, a 5xx) keeps the signed-in
  user, and the app asks again after 15 s; when the first `/me` of a tab gets no answer, the page shows the error with
  Retry instead of the sign-in page. `[manual]`
- **S0-APP-2** "Sign out" leaves the app only when the hub ended the session or answers 401; otherwise the user stays
  signed in and a message says so. The sign-in page then opens without the page the user was on. `[manual]`
- **S0-APP-3** An answer 2xx other than 204 whose body cannot be read (cut off, or a page of a proxy) is a network error:
  a page keeps its last data and a form stays open. `[manual]`
- **S0-APP-4** An answer that comes after a newer request of the same view started is dropped, and so is one that comes
  after the user signed in or out, a 401 included. `[manual]`
- **S0-APP-5** A list with a filter shows only rows of that filter: the incidents (of a workspace and of the hub) and the
  commands of a server refresh every loaded page, the incidents every 15 s, so a row that left the filter goes. After
  a filter change the old rows are dimmed until the answer and go when it fails; an error stands above the rows, and its
  Retry repeats what failed. `[manual]`
- **S0-APP-6** Dates and times a person types (a restore's "as of", "Mute until", the custom range of the charts) are read
  in the time zone of the account, which the form names. An hour that comes twice counts as its first pass, a skipped one
  moves on by the hour, and an untouched field keeps its exact time. A half-typed "as of" or "Mute until" is
  refused. `[manual]`
- **S0-APP-7** An open form keeps what was typed while the app reloads data: `/me`, the member list and a language switch
  change nothing in it. In the settings of a server a field nobody touched follows a change made elsewhere, so saving
  sends only what the user edited. A site opens in its form only with its own data, and saves only after they were
  read. `[manual]`
- **S0-APP-8** The overview names the parts the hub could not read. It shows the first steps only when every part was
  read and is empty, an error project without issues and a certificate switched off included, and calls all systems
  operational only when every part was read. A list whose groups could not be read says so instead of "No groups yet".
  `[manual]`
- **S0-APP-9** A dialog that shows a value once (recovery codes, an invite link, a webhook secret, an install command,
  a restore token) closes only by its button, not by Escape or a click outside. `[manual]`
- **S0-APP-10** A switch in a list shows what the hub holds: after a failed save it stands where it was. `[manual]`

### Settings (routes 13–14)

- **S0-SET-1** `PATCH` accepts any subset of: `public_url`, `machine_url` (empty string = "same as public URL"),
  `self_backup_cron` (5-field, parsed by the job runner's parser, with a run within the next 366 days),
  `self_backup_keep`, the `retention_*` and the threshold fields with the DDL ranges, and `ssl_crit_d <
  ssl_warn_d`, `domain_crit_d < domain_warn_d` evaluated on the merged result. Validation errors name every field.
- **S0-SET-2** A request that changes `public_url` or `machine_url` needs confirm `settings.urls` [`global`]; a
  URL field whose env var is set → 409 `url_locked` (the request changes nothing).
- **S0-SET-3** After commit a changed `self_backup_cron` reschedules job `selfbackup`; the next run time in
  `/system` changes accordingly.
- **S0-SET-4** The audit entry lists the changed field names and, for URL fields and `netcheck_targets`, `{from, to}`.
- **S0-SET-5** A request that lowers `self_backup_keep` or a `retention_*` value, or changes `self_backup_cron` (a rare
  schedule stops the backups), needs confirm `settings.retention`
  [`global`], with an authenticator code when two-factor sign-in is on (`S18-CNF-1`): what is over the new limit is
  deleted for good. Raising one, or repeating the stored value, needs none. A request has one confirm token, so
  `settings.urls` and `settings.netcheck` cover a limit lowered by the same request.

### Workspaces (routes 15–21)

- **S0-WS-1** `GET /api/watchet/workspaces`: a non-admin gets the `active` and `suspended` workspaces they are a
  member of, with `role`; an admin gets all workspaces including `deleted`, with `role` (null when not a member)
  and `counts`. Optional `?status=` filter (admin). Sorted by name, then id.
- **S0-WS-2** `POST {name, slug?}`: an explicit taken slug → 409 `slug_taken`; without `slug` it is derived from
  the name (lower-case ASCII letters and digits kept, every other run → `-`, trimmed, cut to 40; shorter than 2 →
  `ws-` + 6 random `[a-z2-7]`), with `-2` … `-99` appended on collision, then 409. Slugs of deleted workspaces
  stay taken forever (O-6). `workspaces.OnCreate` hooks run in the transaction.
- **S0-WS-3** `PATCH {name}` renames; `slug` in the body → 400 `bad_request` (unknown field); a deleted workspace →
  409 `workspace_deleted`.
- **S0-WS-4** Status transitions, each with its confirm and audit, `OnStatusChange` hooks inside the transaction:
  `suspend` active→suspended; `resume` suspended→active; `delete` active|suspended→deleted with
  `purge_at = now + 7 d`; `restore` deleted→active with `purge_at` cleared, only while `now < purge_at` (else 409
  `purge_due`). Any other starting state → 409 `invalid_state`, except that every transition but `restore` on a
  `deleted` workspace answers 409 `workspace_deleted` (S0-WS-6 takes precedence).
- **S0-WS-5** A suspended workspace: members keep read access; a developer's workspace writes (members, invites)
  → 409 `workspace_suspended`; an admin's still work; invite accepts → 410.
- **S0-WS-6** A deleted workspace: invisible to members (404 on every `/w/{ws}` route, absent from lists and `Me`);
  an admin can read its members, invites and audit; every write except `restore` → 409 `workspace_deleted`.
- **S0-WS-7** Hook errors abort the transaction: a test hook returning an error makes create, and each status
  change, fail with 500 and leave no change and no audit row.

Workspace service hooks (`internal/hub/workspaces`), registered before start (after start → error):

```go
func (s *Service) OnCreate(f func(ctx context.Context, tx *db.Tx, ws Workspace) error)
func (s *Service) OnStatusChange(f func(ctx context.Context, tx *db.Tx, ws Workspace, from, to Status) error)
func (s *Service) OnMemberChange(f func(ctx context.Context, tx *db.Tx, ev MemberEvent) error)
func (s *Service) RegisterCounter(name string, f func(ctx context.Context, q db.Querier, wsID string) (int64, error))

type MemberEvent struct {
    Kind         string // "self_add" | "role_change" | "remove" | "invite_accept"
    WorkspaceID  string
    UserID       string // the member concerned
    ActorID      string // who did it
    Role         string // new role ("" on remove)
    PreviousRole string // "" when there was none
}
```

- **S0-WS-8** Hooks run inside the transaction of the change, in registration order: `OnMemberChange` once per
  member change with the fields above (a recording test hook checks all four kinds), `OnCreate` on create,
  `OnStatusChange` on each transition. Values of `RegisterCounter` appear under their name in an admin's
  `Workspace.counts`; Stage 0 registers `members` and `invites_open`.

### Members (routes 22–25)

- **S0-MEM-1** `PATCH {role}` and `DELETE` act on another member only: the caller's own user id → 403
  `self_action` (also for admins); a user who is not a member → 404.
- **S0-MEM-2** A change that would leave the workspace without a developer is refused with 409 `last_developer`
  unless the caller is a hub admin. Two developers removing each other concurrently: exactly one succeeds (the
  second fails `Require` in its transaction and gets 403/404), never zero developers.
- **S0-MEM-3** `POST members/self {role}` is the only way to add a member without an invite and the only way to
  change one's own role: hub admin only, creates or changes the caller's membership, audited as
  `member.self_add` with `{role, previous_role}` in that workspace; `workspaces.OnMemberChange` runs in the
  transaction (Stage 1 sends the mandatory notice). An unchanged role answers 200 without audit or hook.
- **S0-MEM-4** There is no route that adds a member by email or user id (the matrix test lists every route).
- **S0-MEM-5** Removal and role change apply on the caller's next request: roles are read per request (04
  `S0-AUTH-6`).
- **S0-MEM-6** A notification channel keeps the user who added it (`created_by`; for a channel added by a bot link,
  the link's author). `DELETE …?disable_channels=true` also turns off, in the same transaction, the workspace's
  enabled channels the removed member added, each audited as `channel.update`; it needs the permission to manage
  channels too (else 403, nobody removed). Without the parameter the channels stay as they are, and repeating the
  request changes nothing (404). Migration 0027 fills `created_by` from the audit log; a channel whose creation is no
  longer there has none.

### Invites and join (routes 26–33)

- **S0-INV-1** `POST /w/{ws}/invites {email, role}` (role `developer|observer`) and `POST /invites {email}` (role
  `admin`) create an invite: token `wti_` + 43 base64url chars (32 random bytes), only its SHA-256 stored,
  `expires_ms = now + 7 d`. Response 201 `{invite, link: "<public_url>/invite#<token>", expires_ms}` with
  `Cache-Control: no-store`; the token is never returned again.
- **S0-INV-2** A live open invite for the same workspace (or hub) and email → 409 `invite_exists`; an expired open
  one is revoked in the same transaction and the new one is created. An email that is already a member of the
  workspace → 409 `already_member`.
- **S0-INV-3** Lists show only open, unexpired invites, newest first. `DELETE` revokes an open invite (else 404).
- **S0-INV-4** `POST /join/view {token}`: unknown token → 404; expired, revoked, accepted, creator disabled or no
  longer allowed to invite with that role, or workspace not `active` → 410 `invite_invalid`; else 200
  `{kind: "workspace"|"admin", workspace: {name, slug}|null, role, email, inviter: {name}, expires_ms}`.
- **S0-INV-5** `POST /join/accept {token, name?, password?, lang?, tz?}` signed out: `name` and `password`
  required; an existing account with the invite's email → 409 `account_exists`; otherwise creates the user with
  the invite's email (`is_admin` for an admin invite), the membership, consumes the invite, creates a session,
  201 `Me` with the cookie.
- **S0-INV-6** Signed in: `name`/`password` present → 400 `validation` `not_allowed`; the user's email differs →
  403 `invite_email_mismatch`; already a member (or already admin for an admin invite) → 409 `already_member`;
  otherwise adds the membership (or sets `is_admin`), consumes the invite, 200 `Me`.
- **S0-INV-7** The accept transaction re-checks everything in S0-INV-4 (410 when any fails) and consumes the
  invite; of concurrent accepts of one token exactly one succeeds, the others get 410.
- **S0-INV-8** The accept is audited as `invite.accept` with the accepting user as actor and the client IP, and
  runs `workspaces.OnMemberChange`.
- **S0-INV-9** No token ever appears in a request path, a query string, a log line or an audit row (tests: grep
  logs and `audit_log` for issued tokens; part of `S0-A15`).

### Users (routes 36–37)

- **S0-USR-1** `PATCH /users/{id}` takes exactly one of `{disabled: bool}` or `{is_admin: bool}` (both or neither
  → 400 `bad_request`), with confirm `user.status` or `user.admin` [id].
- **S0-USR-2** The caller's own id → 403 `self_action`. A change that would leave no enabled admin → 409
  `last_admin`; concurrent revocations of the last two admins: exactly one succeeds.
- **S0-USR-3** Disabling revokes all the user's sessions in the same transaction; the user's next request gets
  401 and sign-in fails with `invalid_credentials`. Enabling does not restore sessions.

### Audit (routes 34–35)

- **S0-AUD-1** `GET /w/{ws}/audit?action=&target=&cursor=&limit=`: newest first; `action` is an exact action name
  or a prefix ending in `.` (`member.`); `target` is an exact target id (both routes). A member sees all entries of the workspace; an admin who is not a member sees
  only `member.*`, `invite.*` and `workspace.*` entries; `ip` is an empty string for observers.
- **S0-AUD-2** `GET /audit?workspace=&action=&target=&cursor=&limit=` (admin): hub-level entries plus `member.*`,
  `invite.*` and `workspace.*` entries of every workspace; `workspace=<slug>` narrows to that workspace's
  entries of those kinds.
- **S0-AUD-3** No route updates or deletes audit entries; `meta` never contains a secret (canary `S0-A15`), is a
  JSON object built from a typed struct per action, and is at most 4 KiB.
- **S0-AUD-4** The app shows the action and the details of an entry in words, in the user's language; a code or a field it
  does not know stays as it is. `[manual]`

## Access action table (`internal/hub/access`)

`Can(user, action, workspace)` and `Require` use this table; routes reference actions by name. Later stages add
rows through `access.RegisterAction` before start.

| Action | Scope | Allowed | Confirm |
|---|---|---|---|
| `settings.read`, `settings.update` | hub | admin | — |
| `settings.urls`, `settings.netcheck`, `settings.retention` | hub | admin | yes |
| `workspace.list` | hub | any session | — |
| `workspace.create`, `workspace.rename` | hub | admin | — |
| `workspace.suspend`, `workspace.resume`, `workspace.delete`, `workspace.restore` | hub | admin | yes |
| `member.list` | workspace | member, admin | — |
| `member.update`, `member.remove` | workspace | developer, admin | yes |
| `member.self` | workspace | admin | yes |
| `invite.list`, `invite.revoke` | workspace | developer, admin | — |
| `invite.create` | workspace | developer, admin | yes |
| `hub_invite.list`, `hub_invite.revoke` | hub | admin | — |
| `hub_invite.create` | hub | admin | yes |
| `audit.workspace` | workspace | member, admin (filtered) | — |
| `audit.hub`, `users.list`, `selfbackup.list`, `selfbackup.create`, `system.read` | hub | admin | — |
| `user.status`, `user.admin` | hub | admin | yes |

- **S0-ACC-1** `Require(ctx, tx, action, wsID)` re-reads, inside the transaction, the user's `disabled` and
  `is_admin` flags, the membership and role, and the workspace status, and fails exactly as the policy would.
  Test: a membership removed between the router check and the transaction → the write fails and nothing changes.
- **S0-ACC-2** `RegisterAction` after start, a duplicate action name, or an action with workspace scope but no
  workspace role → error (later stages rely on this).

## Audit catalog

`access.Audit(ctx, tx, Entry)` writes one row. Actor = user id, `cli` or `system`; `ip` = client IP for HTTP,
empty otherwise. Scope `ws` = `workspace_id` set; `hub` = NULL.

| Action | Scope | Target | `meta` keys |
|---|---|---|---|
| `user.create_admin` (CLI) | hub | user | `email` |
| `auth.login` | hub | session | — |
| `auth.logout_all` | hub | user | `sessions_revoked` |
| `session.revoke` | hub | session | — |
| `account.update` | hub | user | `fields` |
| `account.password_change` | hub | user | `sessions_revoked` |
| `settings.update` | hub | settings `global` | `fields`, `public_url{from,to}`, `machine_url{from,to}`, `netcheck_targets{from,to}` |
| `workspace.create` | ws | workspace | `name`, `slug` |
| `workspace.rename` | ws | workspace | `from`, `to` |
| `workspace.suspend`, `.resume`, `.delete`, `.restore` | ws | workspace | `from_status`, `purge_at` (delete) |
| `member.role_change` | ws | user | `from`, `to` |
| `member.remove` | ws | user | `role` |
| `member.self_add` | ws | user | `role`, `previous_role` |
| `invite.create`, `invite.revoke` | ws or hub | invite | `email`, `role` |
| `invite.accept` | ws or hub | invite | `email`, `role`, `created_by`, `new_account` |
| `user.disable`, `user.enable`, `user.admin_grant`, `user.admin_revoke` | hub | user | `sessions_revoked` (disable) |
| `user.reset_password`, `user.make_admin` (CLI) | hub | user | `sessions_revoked` |
| `selfbackup.create` | hub | selfbackup | `name`, `size`, `trigger` (`api`, `schedule`, `cli`) |
| `selfbackup.download` (CLI) | hub | selfbackup | `name` |
| `hub.restored` (CLI) | hub | selfbackup | `name`, `backup_created`, `backup_version` |
| `key.reencrypt` (CLI) | hub | keyring | `kid`, `rows` |

Failed sign-ins are not audited (an attacker could fill the table); they are counted in self metrics.

## Access matrix

`internal/hub/access/matrix_test.go` holds this table as data and runs every row against a hub built by
`apptest` with: workspace W (active), workspace W2, and the actors below. Each request is valid (well-formed body,
an existing target in W — another member for member routes —, a valid confirm token where required), so the
status shows the policy alone.

Actors: `anon` no session · `other` developer of W2 only · `obs` observer of W · `dev` developer of W · `adm` hub
admin, not a member of W · `mach` valid metrics bearer token, no cookie.

| # | Route | anon | other | obs | dev | adm | mach |
|---|---|---|---|---|---|---|---|
| 1 | health | 200 | 200 | 200 | 200 | 200 | 200 |
| 4 | login (valid credentials) | 200 | 200 | 200 | 200 | 200 | 200 |
| 5–12 | logout, logout-all, sessions, revoke own session, confirm, me, account, password | 401 | 2xx | 2xx | 2xx | 2xx | 401 |
| 13–14, 16–21, 29–31, 35–40 | hub admin routes | 401 | 403 | 403 | 403 | 2xx | 401 |
| 15 | list workspaces | 401 | 200 | 200 | 200 | 200 | 401 |
| 22, 34 | members, audit of W | 401 | 404 | 200 | 200 | 200 | 401 |
| 23–24, 26–28 | member update/remove, invites of W | 401 | 404 | 403 | 2xx | 2xx | 401 |
| 25 | members/self in W | 401 | 404 | 403 | 403 | 200 | 401 |
| 32–33 | join view, accept (signed out, new email) | 200/201 | — | — | — | — | 200/201 |
| 41 | self metrics | 401 | 401 | 401 | 401 | 401 | 200 |
| 43 | SPA | 200 | 200 | 200 | 200 | 200 | 200 |
| T1 | test-only `GET /w/{ws}/t-member` (`Member`) | 401 | 404 | 200 | 200 | 403 | 401 |
| T2 | test-only `POST /w/{ws}/t-dev` (`Developer`) | 401 | 404 | 403 | 200 | 403 | 401 |

- **S0-MAT-1** Every row above holds, for every route the row covers.
- **S0-MAT-2** The same table run against W while `suspended`: reads unchanged; `dev` writes → 409
  `workspace_suspended`; `adm` writes unchanged.
- **S0-MAT-3** Against W while `deleted`: `obs` and `dev` → 404 on every `/w/{ws}` route; `adm` reads 200, writes
  409 `workspace_deleted`; `restore` (route 21) 200.
- **S0-MAT-4** A disabled `dev` (sessions revoked) and a removed `dev` (membership deleted) lose access on their
  next request: 401 and 404 respectively.
- **S0-MAT-5** For every confirm route: no header → 403 `confirm_required`; a token for another action, another
  target or another session, an expired one (fake clock + 5 min + 1 ms) or a used one → 403 `confirm_invalid`.
