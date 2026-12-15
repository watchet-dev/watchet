# Stage 1 Block B — Work packages

Execute in order. Each package: write the listed tests first and see them fail, implement, run its check, make
one commit, report (format in [00-brief.md](00-brief.md#report-format)). After each package append its finished
prefixes to `IMPLEMENTED` in the `Makefile`, so `make trace` enforces them from then on. Prefixes Block A also uses
(`S1-DB-`, `S1-API-`, `S1-MAT-`, `S1-WIRE-`, `S1-A`) are appended as exact IDs (`S1-DB-7`, …), never as prefixes.

While Block B is built, `VERIFY_REQUIRED` is `S0-,$(IMPLEMENTED)` and Block A is in `IMPLEMENTED` as
`STAGE1_BLOCK_A` (set in the commit that added this spec), so `make verify` stays green on `main`; WP-09 sets it
back to `S0-,S1-,$(IMPLEMENTED)`.

---

## WP-01 Setup, migration, stores, protocol

**Creates:** `internal/hub/db/migrations/0006_agents.sql`; golden schema; upgrade fixture from a Block A DB;
stores `servers/store.go`, `gateway/store.go`; settings fields `agent_min_version`, `retention_commands_d` in
`settings.Settings` and the settings PATCH; `internal/proto` (envelope, data types, limits, directions,
`Negotiate`, `PlainAllowed`, close and error codes, `FuzzDecode`); `internal/hub/app/config.go` switched to
`proto.PlainAllowed`; `coder/websocket` in `go.mod`, `docs/deps.md`, `depguard`.
**IDs:** S1-DB-7…11, S1-PRO-1…7, S1-WIRE-3.
**Check:** `go test -race ./internal/proto/... ./internal/hub/db/... ./internal/hub/servers/...
./internal/hub/gateway/... ./internal/hub/settings/... ./internal/hub/app/...`, `make lint`, `make trace
PREFIX=S1-DB-,S1-PRO-`.

## WP-02 Servers

**Creates:** `internal/hub/servers` (service, create, enroll, rotate, delete with purge hooks, field registry,
source type `server`, quota `servers`, restore hook, workspace purge hook, `outdated`), the `Revoker` interface,
`App.Servers`, access `Principal.Agent`.
**IDs:** S1-SRV-1…11, S1-WIRE-4 (servers part).
**Tests first:** code single use under 20 concurrent enrolls (exactly one 200); expiry at 30 min on the fake clock;
code of W never enrolls a server of W2; inactive workspace → 403; rotate kills the token and issues a working
code; delete runs `ResolveAll`, hooks in order, cascade, and rolls back on a failing hook; restore hook clears
codes; field registry errors and a test column round trip; version comparison table.
**Check:** `go test -race ./internal/hub/servers/...`, `make trace PREFIX=S1-SRV-`.

## WP-03 Gateway

**Creates:** `internal/hub/gateway` (machine authenticator `agent`, `httpx.Upgrade()`, endpoint, handshake,
session registry, heartbeat, limits, `Session.Write`, registries, acks, reports, config push, `Revoke`,
`AuthenticateHTTP`, workspace status hook), `App.Gateway`, `apptest.WithAgents` with a minimal test agent
(connect, hello, raw frames).
**IDs:** S1-GW-1…13, S1-WIRE-4 (gateway part), S1-WIRE-5.
**Tests first:** 401 before upgrade for a missing, malformed and unknown token; hello timeout → 4002; bad hello →
4002; version window → welcome `protocol` or 4001; second connection → first closed 4009 and the server stays
connected; disconnect of a replaced session leaves `connected` 1; wrong direction → `bad_message`; 50 msg/s
limit; ping timeout; `Session.Write` after a rotation → rollback, no ack, 4003; after delete → 4005; ack only
after commit (failing write → `error`, no ack); unregistered report → `bad_message`; welcome sections in order;
`PushConfig` reaches the live session; oversized config → 1011; `Revoke` closes and cancels an open
`AuthenticateHTTP` request within 1 s; suspend → 4003 at once and on redial.
**Check:** `go test -race ./internal/hub/gateway/... ./internal/hub/httpx/...`, `make trace PREFIX=S1-GW-`.

## WP-04 Command framework (hub)

**Creates:** `Send`, `Call`, `OnResult`, `OnProgress`, the sweeper, redelivery on connect, restart handling,
`agent.info` constant on the hub side, maintenance task `agent`.
**IDs:** S1-CMD-1…9.
**Tests first:** validation table; offline without redeliver → `ErrAgentOffline` and no row; ack, progress,
result transitions; a result for another server's command → `bad_message`, nothing changes; timeout restarted by
progress (fake clock); `outcome_unknown` then a late result → `done`; redelivery after reconnect including `sent`
redeliver rows; `Until` expiry; restart turns non-redeliver `pending` into `failed`; duplicate result → second
ack, one change; `OnResult` runs in the ack transaction and its failure prevents the ack; prune keeps live
states.
**Check:** `go test -race ./internal/hub/gateway/...`, `make trace PREFIX=S1-CMD-`.

## WP-05 Agent skeleton

**Creates:** `cmd/agent` (`run`, `enroll`, `uninstall`, `version`), `internal/agent/config`,
`internal/agent/conn`, `internal/agent/module`, `internal/agent/enroll`.
**IDs:** S1-AGT-1…8.
**Tests first:** config table (scheme and plain rule, path, userinfo, token format, flag over env, token never
from a flag); enroll against an `httptest` hub: origin mismatch refused, file mode and atomic write, error text
without code or token; backoff sequence with the fake clock and jitter bounds; 401/4003/4005/4001 → 10 min;
reset after 5 min connected; welcome config to modules, unknown key ignored, failing `ApplyConfig` keeps the old
one and still acks.
**Check:** `go test -race ./cmd/agent/... ./internal/agent/...`, `make lint` (depguard), `make trace
PREFIX=S1-AGT-1,S1-AGT-2,S1-AGT-3,S1-AGT-4,S1-AGT-5,S1-AGT-6,S1-AGT-7,S1-AGT-8`.

## WP-06 Agent commands, journal, spool

**Creates:** `internal/agent/cmd` (registry, dedupe, journal, recovery, progress throttle, `agent.info`),
`internal/agent/spool`, the `agenttest` module and commands, `make build-agenttest-agent`, the full `TestAgent`
in `apptest`.
**IDs:** S1-AGT-9…14, S1-CMD-8.
**Tests first:** duplicate id while running → `command_ack`, after done → cached result; busy at 5 running;
`bad_args`, `internal`, `timeout` codes; journal bound 256; restart with a `started` entry → rerun or fail per
`Recovery`; crash between journal result and `done` reruns nothing; progress at most one per 5 s, latest kept;
spool bounds 64 / 5 MiB with `spool_dropped`; spool order before live data after welcome; entry removed only on
ack; spool survives restart; O-8 with `WithFailingWrite`: the first result write fails → no ack → resent after
reconnect → one final row.
**Check:** `go test -race ./internal/agent/... ./internal/hub/gateway/...`, `make trace PREFIX=S1-AGT-`.

## WP-07 Install script

**Creates:** `internal/hub/agentdist/install-agent.sh.tmpl`, its renderer and route 88, `S1-AGT-15` in
`cmd/agent`, `test/install` with its Dockerfile, `make installtest` (in `make verify`), `shellcheck` in `make
lint` for the rendered script (rendered by a test with fixed values into `dist/`).
**IDs:** S1-INS-2, S1-INS-4…7, S1-AGT-15, S1-A15.
**Tests first:** renderer golden file; refusal of invalid values (500, no partial body); 404 without the
`agents` tag; the container scenario S1-A15.
**Check:** `go test -race ./internal/hub/agentdist/...`, `go test -tags agents ./internal/hub/agentdist/...`,
`make lint`, `make installtest`.

## WP-08 Routes, audit, matrix

**Creates:** routes 78–86 handlers in `servers/api` (87 and 88 exist from WP-03 and WP-07), access actions,
audit entries, rate limiters `agent_enroll` and `servers.command`, matrix rows.
**IDs:** S1-API-11…18, S1-MAT-3, S1-MAT-4.
**Tests first:** each route's contract (writable fields, quota, `no-store`, the debug command's 503 and 504 and
`not_allowed`, filters and paging); cross-workspace ids → 404; audit rows on success only and without secrets;
matrix.
**Check:** `go test -race ./internal/hub/...`, `make trace PREFIX=S1-API-,S1-MAT-`.

## WP-09 Acceptance, memory, docs

**Creates:** `test/acceptance/agent_test.go` (S1-A9…A12, A16), L2 scenario tests (S1-A13, A14), `tools/memtest`
profiles `agents` and `agent`, `docs/agent.md`, README link, CHANGELOG entry, evidence rows (`S1-3`, `S1-4`,
`S1-MAN-2` pending for the owner).
**IDs:** S1-A9…A14, S1-A16, S1-3, S1-4, S1-5, S1-6, S1-MAN-2 (`[manual]`, owner), S1-COMPAT-1 (`[out]`).
**Check:** `make verify`; then set `VERIFY_REQUIRED := S0-,S1-,$(IMPLEMENTED)` in the `Makefile` and run it again.
**Done when:** the Block B Definition of Done in
[04-verification.md](04-verification.md#block-b-definition-of-done) holds except the owner's `[pi]`/`[manual]`
rows, which are listed in the final report as pending.
