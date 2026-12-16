# Stage 1 Block B — Verification

Test levels, harness rules and the evidence format are Stage 0's
([`../stage-0/06-verification.md`](../stage-0/06-verification.md#test-levels)). This file lists what Block B
adds.

## Harness additions

- `apptest.WithAgents()` keeps the gateway on the harness's TLS server and gives `Hub.Agent(t, serverID, token,
  opts…) *TestAgent`: an in-process agent built from `internal/agent/conn`, `cmd` and `spool` on a temp data dir
  and the hub's fake clock, with `Connect`, `Disconnect`, `Restart` (same data dir), `Sent()` / `Received()`
  message logs, a scripted command table, and hooks to drop the next ack or hold a frame.
- `apptest.Hub.Enroll(t, ws) (serverID, token string)` creates a server and enrolls it through the routes.
- `apptest.WithFailingWrite(match func(sql string) bool)` makes the next matching store write fail once, for the
  O-8 durability tests.
- L3 binaries: the hub from `make build`, and the agent for the host arch with tag `agenttest`
  (`make build-agenttest-agent` → `dist/watchet-agent-test`, added to `make itest`'s prerequisites).
  Release builds never contain the `agenttest` code (architecture test).
- `test/install` (tag `installtest`, Docker, `make installtest`, part of `make verify` like `proxytest`): a
  Debian 12 image with systemd, `curl`, `ca-certificates` (`test/install/Dockerfile`), started with its own cgroup
  namespace; the hub runs on the host on a free port next to a stand-in release server that serves `make agents`
  output (S8-INS-1), both reached from the container through the Docker host gateway address (a private address,
  so the plain rule allows `http`).

## Unit and in-process tests (L1, L2)

Each `S1-*` requirement in 01–03 has at least one test named by its ID. The tests the original stage spec asked for the
agent link, durability (O-8) and the install script are covered by these IDs. `FuzzDecode` (S1-PRO-3) joins `make fuzz`.

## Acceptance scenarios

L3 unless marked; real hub binary, real agent binary, real clock, loopback.

- **S1-A9** Enroll and connect. (1) A developer of W creates server "pi" → 201 with a `wte_` code, an
  `install_cmd` with the hub's machine URL. (2) `watchet-agent enroll --hub-url <machine url> --code <code>
  --config-dir <tmp>` writes `agent.env` with mode 0640. (3) `watchet-agent run` with that env and a temp data dir
  → `GET servers/{id}` shows `connected` true, `agent_version`, `host_info.hostname` within 3 s of the process
  start (S1-6). (4) Route 85 `agent.info` → 200 `done` with `agent_version` and `uptime_s`. (5) A second enroll
  with the same code → 403 `enroll_invalid`.
- **S1-A10** Rotation cuts off. With the agent of S1-A9 connected: rotate with confirm → the hub closed the session
  with 4003 within 1 s of the 200 (hub log line with the close code and time); the agent logs `token rejected` and
  keeps running; a dial with the old token → 401. Enroll with the new code and restart the agent → connected,
  `token_gen` is 2 higher than before the rotation, `name` and `tags` unchanged.
- **S1-A11** Agent crash keeps results. (1) `test.once` with `Redeliver`; SIGKILL the agent after the file has its
  line and before the result; restart → the command ends `failed` with `interrupted by agent restart`, the file has
  one line. (2) `test.sleep {s:3}`; SIGKILL the hub after `command_ack`, restart it on the same dir → the agent
  reconnects and delivers the spooled result: the row is `done` once, no second row, the agent's spool is empty
  after the ack.
- **S1-A12** Hub restart resumes commands. With the agent stopped: a `Redeliver` command without `Until` and one
  with `Until` = now + 5 s; restart the hub; wait 10 s; start the agent → the first is `done`, the second
  `failed` with `agent offline`; a non-redeliver command sent while connected and still `pending` at a hub SIGKILL
  is `failed` with `hub restarted` after restart.
- **S1-A13** Server delete (L2). A server with an open incident of a test kind on source `server`, a pending
  command and a test purge hook: delete with confirm → the agent's session closed 4005 within 1 s, the incident
  resolved with reason `server deleted`, the hook ran once, the row and its commands are gone, audit
  `server.delete`; the agent's redial → 401.
- **S1-A14** Workspace suspend (L2, fake clock for the agent's retry). Suspend W → every W agent closed 4003 within
  1 s; a redial is closed 4003 again; resume → the agent connects at its next 10 min retry.
- **S1-A15** Install script (`installtest`). In the container: (1) install with `--enroll` → the unit is active, runs
  as `watchet-agent` (not root), the hub shows the server connected; the user cannot write `/etc/watchet-agent`.
  (2) Rerun without `--enroll` → `token_gen` unchanged, the service restarted, still connected. (3) Rerun with a
  new code from rotate → connected with the new token. (4) A script rendered with a wrong checksum (served by the
  test's own `httptest` through the renderer) → exit 1 and no binary installed. (5) `--uninstall` → the unit,
  binary, `/etc/watchet-agent`, `/var/lib/watchet-agent`, `/usr/local/lib/watchet-agent` and user are gone,
  a pre-created `/etc/watchet` and user `watchet` are untouched; a second `--uninstall` exits 0.
  `shellcheck -s sh` passes on the rendered script.
- **S1-A16** Canary. Through S1-A9 and S1-A10 with a hub `debug` log level: the `wte_` codes and `wta_` tokens appear
  in no hub or agent log line, no audit row, no API response other than create/rotate (code) and enroll (token),
  no spool or journal file, and the DB holds only their 32-byte hashes (scan of DB, WAL and a self-backup
  archive).

## NFR proof

- **S1-3** Hub idle RSS ≤ 60 MB (target 45) with Blocks A and B and 10 connected agents: `tools/memtest` profile
  `agents` (10 agents from `internal/agent/conn` in the test process, Block A seed of `S1-PERF-1`), on the reference
  Pi 5 `[pi]`.
- **S1-4** Agent binary ≤ 15 MB stripped (existing `tools/size` gate, `S0-CI-4`) and agent idle RSS ≤ 15 MB without
  feature modules after 60 s connected: `tools/memtest` profile `agent`, on the reference Pi 5 `[pi]`.
- **S1-5** Tokens of 256 bits stored as SHA-256 and a revoked token, including an open session, rejected ≤ 1 s:
  `S1-SRV-3`, `S1-SRV-4`, `S1-GW-12`, `S1-A10`.
- **S1-6** Agent start → `welcome` ≤ 3 s on LAN: `S1-A9` step 3 (loopback in CI) and the manual Pi run `S1-MAN-2`.
- **S1-COMPAT-1** Agent N-1 against hub N and agent N against hub N-1 (handshake, `agent.info`, a spooled result),
  run by `test/compat` (tag `compat`) against the previous release's binaries; it starts with the first release
  that has a predecessor `[out]`.

## Evidence file

`docs/evidence/stage-1.md` (exists). Block B adds rows for:

- **S1-MAN-2** On the reference Pi: run the `install_cmd` of a new server on the Pi host against the hub's plain
  `http` machine URL on a private address; the server connects within 3 s of the service start, `agent.info`
  answers, a rotation disconnects it within 1 s, and the re-run install command with the new code reconnects it
  `[manual]`.

## Reviewer checklist

Stage 0's checklist items 1, 2, 4, 5, 6, 7, 11 apply as written. In addition:

1. Migration 0006 is byte-for-byte the DDL in 02-database.md (whitespace aside) and the golden schema matches.
2. Every write of agent data goes through `Session.Write`; no handler reads a server id from a message body; no
   ack is sent before a commit (read every `OnMessage`, `OnReport`, result path).
3. Every requirement ID of 01–03 maps to a named test, or to `S1-COMPAT-1` (`make trace`).
4. `go list -deps ./cmd/agent` has nothing under `internal/hub`; `coder/websocket` appears only in the two allowed
   packages.
5. No code path writes the token or code to a log, error, audit meta, file other than `agent.env`, or response
   other than the three named in S1-A16.
6. The matrix test table equals the matrix in 03-api.md.
7. [docs/agent.md](../../../agent.md) and [docs/architecture.md](../../../architecture.md) match the built behavior.
8. The install script runs nothing downloaded before its checksum matched, and uses only the rendered origin.

## Block B Definition of Done

1. Every work package is committed with its report; nothing "partial" without an owner decision in the evidence
   file.
2. `make verify` is green with trace enforcing every untagged `S1-` ID of Block B (`VERIFY_REQUIRED` = `S0-,S1-`
   again, as in WP-09).
3. `S1-3`, `S1-4` and `S1-MAN-2` evidenced or listed as pending owner runs.
4. The reviewer checklist is "yes" or each "no" has an owner decision.
5. `docs/agent.md` describes the protocol (message table, close codes, version window, acks), how a feature adds a
   message type, report, config section, command or server field, the install script and its flags, the plain
   transport rule, uninstall, and that the checksum proves integrity, not origin; README links it;
   `CHANGELOG.md` has an Unreleased entry; the trace link check passes.
