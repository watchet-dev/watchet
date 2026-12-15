# Stage 0 Foundation — implementation brief

You are implementing the backend of Stage 0 of watchet: a deployable, empty hub you can sign in to, with
workspaces, roles, invites, audit log, settings, health, self-backup, CLI, CI and a local Docker run. This brief
is your entry point. Read it fully before writing anything.

**Revision 2026-11-25 (owner).** Stage 0 was built as specified below, then changed: no setup page, route or code
(the first admin comes from `watchet user create-admin`, 04 § First admin); one install path, Docker built
locally from the checkout with `compose.yaml`, `make prod` and `make dev` (05 § Deployment); no release workflow, goreleaser,
signatures, registry image, systemd unit or Caddy deployment; plain `http` origins accepted for private and
Tailscale hosts. Where the history below (decision table, work packages) still mentions setup, release or
systemd, the requirement files win.

## Reading order

1. [`../../../architecture.md`](../../../architecture.md): goal, glossary, canonical values, conventions,
   extension points and owner decisions (O-n).
2. The user guide [`../../../install.md`](../../../install.md) for what the feature does for its users.
3. This directory, in order:
   - [01-architecture.md](01-architecture.md) — repo layout, package APIs, config, startup and shutdown, logging,
     architecture rules;
   - [02-database.md](02-database.md) — SQLite setup, the single writer, batcher, migrations with full DDL,
     invariants, disk limits;
   - [03-api.md](03-api.md) — HTTP conventions, every route's contract, the access action table, the audit
     catalog, the access matrix;
   - [04-security.md](04-security.md) — threat model, auth, sessions, CSRF, throttling, keys and the encryption
     envelope, redaction, host and proxy handling;
   - [05-operations.md](05-operations.md) — CLI, self-backup and restore, health, metrics, jobs, heartbeat, SPA and
     agent serving, deployment, CI and release;
   - [06-verification.md](06-verification.md) — test levels and harness, acceptance scenarios, fuzzing, coverage,
     evidence, the reviewer checklist, the stage Definition of Done;
   - [07-work-packages.md](07-work-packages.md) — the ordered work packages you execute.

You do not need the other stages' specs. Later stages are mentioned only where Stage 0 must leave an
extension point for them; build the extension point, never the later feature.

## Scope

**In:** repo and build, hub runtime, DB layer, router and
access policies, auth, workspaces, members, invites, audit, setup, settings, secrets, health, jobs, self-backup,
CLI, self metrics, system page API, heartbeat, agent binary serving, the SPA *handler* (serving whatever is in
`web/build`), the `cmd/agent` stub, CI, Docker, systemd, compose + Caddy, goreleaser, memtest, docs.

**Out:** the SvelteKit app itself (`web/` sources, components, i18n, theme, stores, Playwright e2e, bundle budget
S0-4, frontend lint steps). You create only `web/embed.go`, `web/build/.gitkeep` and the `.gitignore` lines for
`web/build/` (see `S0-WEB-1`). The end-to-end checks are the API acceptance scenarios in
06-verification.md.

## Ground rules

These are part of the acceptance; the reviewer checks each one.

1. **Requirements are numbered.** Every bold `S0-…` item in this directory is a MUST. Each untagged one needs a
   test whose name contains the ID (format in [../README.md](../README.md)); `make trace` enforces it.
2. **Test first.** For each work package write the tests for its IDs, run them, see them fail for the right
   reason, then implement. The WP report says which tests you saw failing.
3. **No unlisted dependencies.** The only third-party Go modules allowed are in
   [01-architecture.md § Dependencies](01-architecture.md#dependencies). Needing another one is a stop condition.
4. **Never weaken a check to pass it.** No deleted or loosened assertions, no `t.Skip` outside the documented
   build tags, no new `//nolint` or `// #nosec` without a one-line reason next to it and a line in your report,
   no lowered coverage gates, no edits to `.golangci.yml` rules other than adding the module path.
5. **No secrets anywhere they can leak.** Not in logs, errors, audit meta, test fixtures committed with real
   values, or commit messages. The redaction rules in 04-security.md apply to your debug output too.
6. **Time only through `internal/clock`, randomness for secrets only from `crypto/rand`, SQL only in store
   files, routes only through `httpx.Router`.** The architecture tests (`S0-ARCH-*`) enforce these; do not add
   exceptions to them.
7. **Stay in scope.** No features of later stages, no speculative options, no refactors outside the WP. Extension
   points are built exactly as specified and tested with a test-only consumer.
8. **One commit per work package**, Conventional Commits, English, subject ≤ 72 characters, no AI attribution
   lines. Stage files by path. Never commit data dirs, keys, `.env` files or binaries.
9. **Spec documents are read-only for you**, except `docs/evidence/stage-0.md` (yours to fill) and `README.md` /
   `docs/*.md` where a WP says to write docs.

## Stop conditions

Stop the item (not the whole stage), write it under "Questions" in `docs/evidence/stage-0.md` with what you
found and a proposal, and continue with the next item that does not depend on it, when:

- two requirements contradict each other, or a requirement contradicts this brief or `docs/architecture.md`;
- a requirement cannot be tested the way it is written;
- you need a dependency, an env var, a table, a route or a CLI command that is not specified;
- a measured NFR misses its target after reasonable effort;
- a security requirement seems wrong to you — say why; do not implement a weaker variant.

## Changes from the original stage spec

The original product spec of this stage (`docs/spec/stage-0-foundation.md`) is in the git history. These
changes were made to it together with this spec; they are listed so a reviewer comparing with older copies
knows they are deliberate.

| # | Change | Why |
|---|---|---|
| 1 | Relation columns are named `<field>_id` (`workspace_id`, `user_id`) | `user` is reserved in PostgreSQL (PostgreSQL-ready discipline) |
| 2 | Agent binaries are embedded only with build tag `agents` (release builds); the default build has none and `/dl/agent/*` answers 404 with a hint (Stage 8 removed the embedding: agents come from GitHub releases) | `go build ./...`, `go vet` and lint work on a clean checkout without generated files |
| 3 | Invite links are `<public_url>/invite#<token>`; the join API takes the token in the JSON body (`POST /api/watchet/join/view`, `POST /api/watchet/join/accept`) | the fragment never reaches the server or proxy logs; no token in any request path |
| 4 | Session cookie is `__Host-wt_session` when the public URL is https, `wt_session` only on an http origin the origin rule accepts or `--dev` | the `__Host-` prefix blocks cookie injection from sibling subdomains |
| 5 | Keyring file format, key ids, per-field authenticated context, `WATCHET_ENCRYPTION_KEYS_OLD`, `settings.key_check`, CLI `watchet key status|reencrypt` | the original spec left the key file format open |
| 6 | Hub-issued bearer secrets carry a type prefix (`wts_`, `wti_`, `wtc_`, later `wte_`, `wta_`) and one redaction contract covers logs, errors, audit meta and responses | the original spec left the redaction contract open |
| 7 | Writer queue limits, `WATCHET_MIN_FREE_MB`, health component `disk`, WAL size limit | the original spec left the Stage 0 write and disk limits open |
| 8 | Lists, the audit log included, page with `cursor`; a hub admin who is not a member sees only `member.*`, `invite.*` and `workspace.*` entries of a workspace | one paging helper; resolves "admin sees metadata, never contents" vs "audit: member or admin" |
| 9 | `selfbackup.OnRestore` hooks receive a report writer; restore keeps the replaced DB as `pre-restore-<UTC>.db` | later stages print their reminders; a wrong restore can be undone |
| 10 | New hook `workspaces.OnMemberChange` | Stage 1 sends `workspace_admin_joined` from it |
| 11 | Unsafe API requests need `Content-Type: application/json` (415 otherwise) | defence in depth against form-based CSRF |
| 12 | Before setup, API routes other than health and setup answer 503 `setup_required` | "answers only the setup page" made testable |
| 13 | A loopback `Host` is accepted only from a loopback peer | `watchet healthcheck` keeps working; a remote peer cannot use `Host: localhost` to skip the host check |
| 14 | CLI `watchet user list`; `reset-password` prints a generated password or reads one from stdin | recovery without an interactive terminal library |
| 15 | Setup attempts limited to 10 / 15 min per IP; at most 50 active sessions per user; job `sessions_gc` | bounded abuse and table growth |

## Work packages

Execute in order; each depends on the ones before it. Details in [07-work-packages.md](07-work-packages.md).

| WP | Delivers |
|---|---|
| 01 | Repo skeleton, toolchain, Makefile, lint config, `tools/trace`, architecture tests, CI lint/test/build |
| 02 | `internal/clock`, `internal/hub/ratelimit`, `internal/redact` |
| 03 | `internal/hub/db`: open, pragmas, writer, read pool, `Tx`, batcher, disk guard |
| 04 | Migrations 0001–0004, pre-migration snapshot, stores for every Stage 0 table, counters |
| 05 | `internal/hub/secrets`: keyring file, envelope v1, key check |
| 06 | Config, logging with redaction, `internal/hub/app` bootstrap, modules, `jobs`, `health`, shutdown, data dir lock |
| 07 | `internal/hub/httpx`: router with policies, host check, client IP, decode, errors, paging, headers, timeouts |
| 08 | `internal/hub/auth`: passwords, sessions, cookies, CSRF, throttling, confirm tokens |
| 09 | `internal/hub/access`: action table, `Require`, workspace resolution, audit writer; `apptest` harness |
| 10 | Setup, `me`, account, sessions, login/logout routes |
| 11 | Workspaces, members, invites, join, users, audit routes; lifecycle hooks; access matrix |
| 12 | Settings, system, self metrics, heartbeat, `sessions_gc` |
| 13 | Self-backup, restore, CLI (`backup`, `user`, `key`, `healthcheck`, `version`) |
| 14 | SPA handler, `agentdist`, `cmd/agent` stub |
| 15 | Acceptance suite against the real binary, canary test, fuzz targets, `tools/memtest` |
| 16 | Docker, compose + Caddy (single and split origin), systemd, goreleaser, release workflow, proxy test, docs |

## Report format

After each work package, report in this shape (English):

```
WP-NN <title> — done | partial | blocked
IDs covered: S0-…, S0-… (tests seen failing first: yes/no per test file)
Checks: <command> → <last lines of output>
Not done / not verified: …
Deviations and questions: … (also in docs/evidence/stage-0.md)
Commit: <hash> <subject>
```

At the end of the stage: the output of `make verify`, the list of `[pi]` and `[manual]` items with their state,
and every `//nolint` / `#nosec` you added with its reason.
