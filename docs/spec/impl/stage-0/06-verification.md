# Stage 0 — Verification

How every requirement is proven, the acceptance scenarios, the evidence kept outside CI, the reviewer's
checklist and the stage Definition of Done.

## Test levels

| Level | Where | Runs | Proves |
|---|---|---|---|
| L1 unit | next to the code, `*_test.go` | `make test` (locally; in CI with `-race`) | package behaviour with the fake clock and injected I/O |
| L2 in-process API | `internal/hub/apptest` harness | `make test` | routes, access matrix, auth, throttling, expiry — the full app in-process on a temp dir with a fake clock |
| L3 acceptance | `test/acceptance`, build tag `itest` | `make itest` (locally, in `make verify`) | the real binary: process lifecycle, logs, files, signals, CLI, crash safety |
| L4 proxy | `test/proxy`, tag `proxytest`, Docker | `make proxytest` (locally, in `make verify`) | the root `compose.yaml` run, Caddy single and split origin, HTTPS cookies, forwarded headers |
| L5 fuzz | `Fuzz*` in L1 packages | `make fuzz` (60 s per target, nightly in CI; not in `make verify`, owner 2026-12-16) | parsers never panic and keep their invariants |
| L6 memory and size | `tools/memtest` (tag `memtest`), `tools/size` (tag `size`) — Go tests that start the built binary | `make memtest` and `make size` (locally, in `make verify`) | NFR S0-1, S0-2 |
| Evidence | `docs/evidence/stage-0.md` | by hand | `[pi]`, `[manual]` items |

Rules for all tests:

- Behaviour through public interfaces: HTTP status, body and DB state for routes; inputs and outputs for packages.
  No test reaches into unexported state of another package.
- No real sleeping in L1/L2: time moves only through `clock.Fake`. L3/L4 may wait on the real clock, always with
  a deadline and polling, never a fixed sleep longer than needed.
- `go test -race -shuffle=on -count=1`; tests are independent and parallel-safe (`t.Parallel()` where possible,
  every test on its own temp dir).
- A test that proves a requirement carries its ID in the test or subtest name (`../README.md`).

## `apptest` harness (L2)

```go
func New(t *testing.T, opts ...Option) *Hub // temp dir, fake clock at 2026-01-01T00:00:00Z, every Stage 0 module,
                                            // httptest TLS server; public URL = the server's https origin
func WithAdmin() Option                     // admin "admin@test.local" (as create-admin makes it) and workspace "w"
func WithModules(m ...app.Module) Option    // test-only modules (matrix test routes, failing hooks)
func WithEnv(kv map[string]string) Option

func (h *Hub) Clock() *clock.Fake
func (h *Hub) Seed() Seed                   // matrix actors: other, obs, dev, adm, mach; workspaces W and W2
func (h *Hub) Anon() *Client
func (h *Hub) Login(email, password string) *Client
func (h *Hub) Logs() string                 // everything the logger wrote
func (h *Hub) Read(t *testing.T, query string, args ...any) []map[string]any // read-only SQL for assertions
func (h *Hub) Restart()                     // stop and start on the same dir; the fake clock continues

func (c *Client) Do(method, path string, body any, opts ...ReqOption) *Response // JSON; same-origin Origin header by default
func Confirm(action, target string) ReqOption // fetches a confirm token first with the client's password
func Header(k, v string) ReqOption
func CrossOrigin() ReqOption                  // Sec-Fetch-Site: cross-site, Origin: https://evil.example
func FromIP(ip string) ReqOption              // sets X-Forwarded-For; the harness peer is a trusted proxy
func (r *Response) Status() int; func (r *Response) Code() string; func (r *Response) Decode(v any)
```

## Acceptance scenarios (L3 unless marked)

The L3 harness builds `./cmd/hub` once per run, starts it on a free port with a temp data dir and
`WATCHET_PUBLIC_URL=http://127.0.0.1:<port>`, captures stdout, and talks HTTP with a cookie jar. Each scenario
below is one test (subtests per numbered step allowed); IDs go in the test names.

- **S0-A1** First run. (1) Start on an empty dir: health 200 within 3 s; the log holds the `create-admin` hint
  line; `encryption.key` exists with mode 0600 and a warning line says to back it up. (2) `GET /api/watchet/me` →
  401; sign-in → 400 `invalid_credentials`. (3) `watchet user create-admin` while the hub runs → exit 0; a second
  call with the same email → exit 1 `user already exists`. (4) Sign-in → 200 and a session cookie; `me` shows
  `is_admin` and no workspaces. (5) Audit holds `user.create_admin` (actor `cli`) and `auth.login`. (6) Restart:
  no hint line in the new log; the session still works.
- **S0-A2** Sign-in and sessions. Wrong password → 400 `invalid_credentials`; right → 200 with a new cookie value;
  sessions list shows both sessions; revoking the first → its cookie gets 401; password change → the other
  sessions get 401 and the old password fails; logout-all → every session 401.
- **S0-A3** Invite an observer. Admin creates workspace W2 and invites an
  observer with a confirm token; the link has the form `<public_url>/invite#wti_…`. Signed out: `join/view` → 200
  with the invited email; `join/accept` with name and password → 201 and a cookie. The observer: `GET
  /w/W2/members` → 200, `POST /w/W2/invites` → 403, `GET /w/<other>/members` → 404. A second accept → 410. Audit
  of W2 shows `invite.create` and `invite.accept` with the IP. Admin disables the observer (confirm) → the
  observer's next request 401, sign-in → `invalid_credentials`.
- **S0-A4** Admin boundary. The admin, not a member of W2: `GET /w/W2/members` 200, `GET /w/W2/audit` shows only
  `member.*`, `invite.*`, `workspace.*` entries; `POST /w/W2/members/self {developer}` with confirm → 200 and
  `member.self_add` in W2's audit, which a developer of W2 can read; `PATCH /w/W2/members/<own id>` → 403
  `self_action`; a confirm token issued for `workspace.suspend` used for `workspace.delete` → 403.
- **S0-A5** Workspace lifecycle. Suspend W2 → its developer's invite creation 409 `workspace_suspended`, reads 200;
  resume; delete → the developer gets 404 everywhere and W2 is absent from their `me`; the admin sees `purge_at`
  = now + 7 d; restore → active, same slug; creating a workspace with W2's slug → 409 `slug_taken`.
- **S0-A6** Host and forwarded headers. `Host: evil.example` → 421, empty body; `Host: localhost:<port>` from the
  loopback peer → 200. With the default trusted proxies (loopback): 5 failed sign-ins with `X-Forwarded-For:
  203.0.113.7` → the 6th from that address 429, one from `X-Forwarded-For: 203.0.113.8` → 400 (not throttled).
  With `WATCHET_TRUSTED_PROXIES=none`: the header is ignored and both addresses share one key.
- **S0-A7** Backup and restore drill (R-13). With data (users, an open invite, sessions): `POST /self-backups` →
  201 and listed; `watchet backup create --out` while the hub runs; `backup download`. `backup restore` while
  running → exit 1. Stop; restore → start: old sessions 401, the invite → 410, row counts of users, workspaces,
  members equal, audit + 1 (`hub.restored`), `pre-restore-*.db` exists. Clean-dir drill: an empty dir plus only a
  copy of the key file, restore, start: sign-in with the old password works. Restore with another key file →
  refused, naming the missing kid. Every archive scanned: no key bytes or hex.
- **S0-A8** Crash safety. A client creates workspaces `crash-<i>` in a loop, recording each 201; the hub is killed
  with SIGKILL at a random moment (3 rounds); after each restart `PRAGMA integrity_check` = ok and every recorded
  workspace exists.
- **S0-A9** Shutdown. SIGTERM under light load → exit 0 within 10 s, `-wal` empty or absent, data present after
  restart. A second signal during a slowed shutdown → exit 1, and the next start finds an intact DB.
- **S0-A10** Migrations. A fixture dir at the previous version starts, migrates, keeps its rows, and leaves the
  `pre-*.db` snapshot. A binary built with test tag `failmigration` (adds a broken `9999_fail.sql`) exits 1, logs
  the snapshot path, and leaves the DB at the previous version. A DB whose version row says 9999 is refused
  (exit 1) and stays byte-identical.
- **S0-A11** Keys. Group/other permission on the key file → exit 1 with `chmod 600`; key file removed while the
  DB has a key check → exit 1 "encryption key missing"; `WATCHET_ENCRYPTION_KEY` set to another key → exit 1
  "does not match"; new env key with the old one in `WATCHET_ENCRYPTION_KEYS_OLD` → start ok and `key status`
  shows the key check under the new kid; `key reencrypt` (hub stopped) → only the new kid in use; then without
  the old key → start ok.
- **S0-A12** CLI. Every row of the CLI table: success output, failure message, exit code; `user reset-password`
  and `user disable` while the hub runs → the user's session 401 on its next request; `--password-stdin`; `user
  disable` of the last admin refused; `healthcheck` 0 while running, 1 when stopped; a CLI write while a client
  keeps the hub's writer busy succeeds (`S0-DB-13`).
- **S0-A13** Health and heartbeat. The heartbeat is L2, fake clock (owner 2026-12-16: nothing there needs the
  binary): with a local HTTP server as `WATCHET_HEARTBEAT_URL` (`--dev`), hits arrive at 60 s and 120 s after start
  and none a second earlier; with `WATCHET_MIN_FREE_MB=1048576`, after three probes health → 503 with component
  `disk` and a heartbeat run sends nothing. The binary with the same setting: health → 503 with component `disk`
  within 40 s, `healthcheck` exits 1.
- **S0-A14** Proxy-backed auth (L4). Compose with Caddy (`tls internal`)
  in front: sign-in over HTTPS (admin from `create-admin`) sets `__Host-wt_session` with `Secure`; a POST with `Origin:
  https://evil.example` → 403 `cross_origin`; a client-sent `X-Forwarded-For: 9.9.9.9` does not become the
  audited IP or the throttling key (Caddy's view of the client does); split origin: the machine host passes
  `/api/watchet/agent/ws` to the hub (401 without a token) and answers 404 for `/` and `/api/watchet/me`, the UI host
  serves both.
- **S0-A15** Canary (redaction, end to end). The run uses canary values: password
  `Canary-Pass-<random>`, metrics token `canary-metrics-<random>`, heartbeat URL with path `/canary-hb-<random>`,
  and records every issued session token (from `Set-Cookie`), invite token and confirm token. It runs
  A1–A3 flows plus error paths (wrong password, unknown JSON field named after a canary, oversized body
  containing a canary, malformed confirm header). Then: no canary appears in stdout/stderr, in any `audit_log` row, in `/system` or `/self/metrics` output, in any response
  body except the one that legitimately returns it (invite link, confirm token), or — for the password and the
  raw tokens — anywhere in the bytes of `watchet.db`, `-wal` and the self-backup archives.
- **S0-A16** Throttling. 5 wrong passwords for one email from one address → the 6th → 429 with `Retry-After`;
  after 10 failures for one email from 10 addresses, the right password from an 11th address succeeds and takes
  ≥ 2 s.

## Fuzz targets (L5)

Each never panics; the invariant is checked on every input. Seed corpora live in `testdata/fuzz/`.

| Target | Package | Invariant |
|---|---|---|
| `FuzzDecode` | httpx | unknown fields and trailing data are always rejected |
| `FuzzClientIP` | httpx | the result is the peer or an address from the header, never a trusted address unless all are trusted |
| `FuzzCursor` | httpx | decode of an encoded cursor returns the same values |
| `FuzzHost` | httpx | only the configured hosts and loopback-from-loopback are accepted |
| `FuzzOrigin` | app | an accepted value normalizes to itself on a second pass |
| `FuzzEnvelopeOpen` | secrets | any change to a valid envelope or its additional data fails; no plaintext on failure |
| `FuzzKeyringParse` | secrets | errors carry line numbers, never input bytes |
| `FuzzRedact` | redact | output never contains a full `wt?_` token; redaction is idempotent |
| `FuzzSPAPath` | webui | never opens a file outside the embedded FS |
| `FuzzRestoreArchive` | selfbackup | validation never writes outside its temp dir and respects the size caps |

## NFR proof

- **S0-1** Hub idle RSS ≤ 60 MB (target 40 MB) after the first admin signs in, one SPA load and 60 s idle; peak ≤ 100 MB during 10
  parallel sign-ins (`tools/memtest` profiles `idle` and `signin`).
- **S0-2** Hub ≤ 45 MB, agent ≤ 15 MB (`tools/size`, `S0-CI-4`).
- **S0-PERF-1** The `idle` and `signin` memtest profiles meet S0-1's limits on the reference Pi 5 (arm64, data dir
  on the SSD) `[pi]`.
- **S0-3** Cold start to health 200: first run ≤ 3 s, existing DB ≤ 2 s on a Pi 5 (L3 logs the times on CI for
  information) `[pi]`.
- **S0-5** SIGTERM → exit 0 ≤ 10 s with the WAL checkpointed: `S0-A9`.
- **S0-6** No outbound connections while the heartbeat is unset: `S0-ARCH-7` and `S0-HB-3`.
- **S0-7** Sign-in ≤ 500 ms p95 over 100 sequential sign-ins on a Pi 5, argon2id included `[pi]`.

- **S0-4** SPA bundle within budget — belongs to the frontend, not proven in this spec `[out]`.

## Evidence file

`docs/evidence/stage-0.md`, created in WP-01, filled during the stage:

```markdown
# Stage 0 evidence

## Pi measurements
| ID | Command | Hardware, OS, disk | Result | Date | Commit |

## Manual checks
| ID | Steps | Result | Date | Commit |

## Questions and deviations
| # | Item (ID) | Found | Proposal | Owner decision |
```

`make trace` treats an ID as evidenced only when its row has a result, a date and a commit.

## Traceability (`tools/trace`)

How IDs are written and what the tags mean: [../README.md](../README.md#requirement-ids-and-traceability). Each rule
has a test over a fixture directory.

- **S0-TRC-1** Definitions are bold IDs at the start of a list item in `docs/spec/impl/**/*.md`; an ID defined twice
  fails with both locations.
- **S0-TRC-2** References in `docs/spec/impl/**`, test names and the evidence file to an undefined ID fail.
- **S0-TRC-3** Every untagged ID needs at least one passing test naming it in the `go test -json` files given
  (`-results a.json,b.json`); a failed or skipped test naming an ID fails that ID.
  `-except S0-2,S0-A14` names the IDs whose tests these results leave out: one without a test passes, one with a
  passing test fails, so that the list stays true. It replaced `IMPLEMENTED` and `VERIFY_REQUIRED`, the lists of required
  IDs that the plans of the first stages mention.
- **S0-TRC-4** `[pi]` and `[manual]` IDs need an evidence row with result, date and commit: missing → "pending"
  (exit 0), or a failure with `-release`; `[review]` IDs are printed for the reviewer; `[out]` IDs are ignored.
- **S0-TRC-5** Relative Markdown links in `README.md` and `docs/**/*.md` must resolve to an existing file and, when
  they carry `#anchor`, to a heading with that GitHub-style slug.
- **S0-TRC-6** `-prefix S0-DB-,S0-MIG-` limits the report to those IDs (used per work package).

## Reviewer checklist

Done by someone other than the implementer, on the final branch. Each item is answered yes/no with a note.

1. `make verify` passes from a clean clone; `make trace` lists no uncovered untagged ID.
2. `go list -m all` contains only the allowed modules (01-architecture.md) and their dependencies; each direct
   requirement has a reason in `docs/deps.md`.
3. Migrations are byte-for-byte the DDL in 02-database.md (allowing only whitespace), and the golden schema
   matches.
4. Grep for `//nolint`, `#nosec`, `t.Skip`, `context.Background()` (outside `main`, tests and job runner
   roots), `fmt.Sprintf` near SQL keywords, `+` concatenation into SQL strings, `==` on tokens, codes, hashes or
   passwords (`subtle.ConstantTimeCompare` or a hash lookup is required): every hit is justified or fixed.
5. Every handler's request type contains only the writable fields listed for its route in 03-api.md (R-11).
6. Every write handler does exactly one `db.Write` with `Require` (+ `RequireConfirm`) and `Audit` inside, and
   side effects only in `AfterCommit`.
7. No handler writes `err.Error()` into a response; no log call passes a request body, header map or raw path.
8. The matrix test's table equals the matrix in 03-api.md, and the test registers the T1/T2 routes.
9. The canary test (`S0-A15`) issues and searches for every token kind in the token table and scans DB, WAL and
   archives.
10. Cookie attributes, CSRF rejection and forwarded-header handling are visible in the L4 test output.
11. govulncheck is clean; gosec findings (through golangci) are fixed or justified.
12. The evidence file has real commands and raw outputs for every `[pi]` and `[manual]` item.
13. `docs/install.md` was followed verbatim from a published release (`S0-DEP-6`) and every step worked.
14. [docs/architecture.md](../../../architecture.md) still matches the built hub (canonical values, conventions).

## Stage Definition of Done

Stage 0 (backend) is done when all of these hold:

1. Every work package is committed with its report; no item is left "partial" without an owner decision in the
   evidence file.
2. `make verify RELEASE=1` is green: lint, tests with `-race`, coverage gates, architecture tests, trace with all
   `[pi]`/`[manual]` items evidenced, acceptance, fuzz smoke, size.
3. `make verify RACE=0` passed locally on the branch's last commit; in `watchet-dev/watchet` CI's
   `-race` tests are green too.
4. NFRs S0-1, S0-2, S0-3, S0-5, S0-6, S0-7, S0-PERF-1, S0-AUTH-21 and S0-AUTH-22 are met with evidence.
5. The Docker install from a published release worked (`S0-DEP-6`).
6. The restore drill passed on a clean dir (`S0-A7`).
7. The reviewer checklist is fully "yes" or each "no" has an owner decision.
8. `docs/dev/README.md` documents the extension points (Module, `db.Write`/`WriteLow`, `Tx.AfterCommit`, batcher, clock, rate
   limiter, router with policies, `RegisterMachineAuth`, `RegisterAction`, jobs, health registry, workspace hooks
   `OnCreate`/`OnStatusChange`/`OnMemberChange`/`RegisterCounter`, `selfbackup.OnRestore`, `secrets.RegisterField`,
   settings field namespaces, the audit writer), `docs/configuration.md` the env table;
   `docs/deps.md`, `docs/install.md` and `CHANGELOG.md` exist.
