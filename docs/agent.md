# Watchet agent

A workspace developer creates a server to get a one-time enrollment code and an install command.
Run the command from the creation or rotation response on a Linux host with systemd:

```sh
curl -fsSL 'https://github.com/watchet-dev/watchet/releases/download/v<version>/install-agent.sh' \
  | sudo sh -s -- --hub '<machine URL>' --enroll <code>
```

The hub serves no agent and no install script. Both come from the GitHub release of the hub's version: a hub
built from tag `v0.2.0`, or from a later commit such as `0.2.0-3-gabc1234`, installs the agent of `v0.2.0`.
Before you run a command, check that it downloads from `github.com/watchet-dev/watchet`. A hub built without a
release version (a checkout with no tags) still issues the enrollment code but shows no install command.

## Install and operate

The enrollment code in `install_cmd` is visible in the target machine's shell history, process list and
sudo log. The code is single-use and expires in 30 minutes. The installer spends it first, before it downloads
anything, so another local user has only a moment to read it from the process list. If the installer says
the code was already used and you did not use it, use `rotate-token` to issue a new one: rotation revokes any
token issued from the old code. Do the same if a code leaks. When the server already holds an enrollment for the
same hub, the installer says so instead: an earlier run most likely spent the code, and a rerun without `--enroll`
finishes the install.

- `--enroll CODE` exchanges the code for a server token and writes `/etc/watchet-agent/agent.env` with mode
  `0640`, then downloads and installs the agent. It needs `--hub URL`, the hub's machine origin, which the
  command already carries. If you pass another URL for the same hub, the hub refuses before it spends the code
  and the installer prints the URL to use. The installer creates the service account and starts the service as
  `watchet-agent`. If a later step fails, such as a download, the installer says the server is enrolled: rerun
  it without `--enroll`.
- `--ca-file FILE`, with `--enroll`, trusts the CA certificates in `FILE` (PEM) for a hub whose certificate does
  not chain to a public CA. The installer sends the enrollment request with it, copies it to
  `/etc/watchet-agent/ca.pem` and sets `WATCHET_AGENT_CA_FILE` in `agent.env`, so the agent and its backups use
  it too. A rerun without `--enroll` keeps it.
- Rerun the installer without `--enroll` to upgrade with the existing token. To replace a token, rotate it on
  the hub and rerun with the new code. Rotation immediately revokes the previous credential.
- `--docker` adds the account to the Docker group, whose members have root-equivalent access.
  Enable `docker_enabled` in the server configuration to collect container observations. For intervals,
  metrics history, and alerts, see the [server metrics guide](servers.md).
- `--backup` installs pinned restic and prepares the agent to run encrypted database backups. See the
  [backup guide](backups.md) for setup, retention, and restore.
- `--uninstall` removes the agent service, binary, agent-only user and group, configuration, state and cache.
  The restic installed by `--backup` stays in `/usr/local/lib/watchet-agent`; a later install without
  `--backup` does not turn backups on.
  It can be run repeatedly. An existing binary also supports `watchet-agent uninstall` as root.

The script checks the agent against the SHA-256 it carries, which comes from the release's `SHA256SUMS`. The
checksum proves the download was not corrupted, not who built it: trust rests on the release itself.

### Remote updates

Members with `servers.commands` in the server's workspace can confirm Update agent in Commands. The hub
queues its agent release, the one its install command uses, for up to 15 minutes. Repeat submissions reuse the command
ID. Commands shows download, verification, restart and the final result or failure reason.

The agent accepts only a newer stable version (an agent built after a tag, such as `0.1.0-5-gabc123`,
updates to the next tag; `dev` and `main` builds never update remotely) and downloads over HTTPS from a GitHub repository fixed
at build time. Under `releases/download/v<version>/`, it fetches `watchet-agent-<arch>` (amd64, arm64
or armv7) and `SHA256SUMS` with one standard sha256sum line per asset (lowercase digest, two spaces,
filename). The privileged start hook fetches the checksum file again before replacing the executable.
If startup and reconnection do not complete within the 60-second systemd start timeout, the next start
restores the previous executable. Check `journalctl -u watchet-agent` if the host stays offline.

The agent uses `wss://` for an HTTPS hub and verifies certificates. It accepts `http://` and `ws://` for
localhost, loopback or private IPs, Tailscale addresses in `100.64.0.0/10`, and names with a label before
`.ts.net`. For an additional CA, pass `--ca-file` to `watchet-agent run` or `watchet-agent enroll`, or set
`WATCHET_AGENT_CA_FILE`; `enroll` writes the file's absolute path into `agent.env`. restic receives it as
`RESTIC_CACERT` for the backup repository on the hub, so use a file that the hub's certificate chains to.

The `--hub` of the installer is an origin: `https://` or `http://`, a host name of letters, digits, `.`, `_` and
`-` or a bracketed IPv6 address, and an optional port. Plain `http://` works only for the hosts above: localhost,
a loopback, private or Tailscale IPv4 address, `::1` or an IPv6 address in `fc00::/7`, or a `.ts.net` name. The
hub issues no enrollment code for a machine URL with an IPv4-mapped IPv6 address such as `[::ffff:10.0.0.1]`:
set the IPv4 address as the machine URL instead.

Workspace members can read command history at `GET /api/watchet/w/{ws}/servers/{id}/commands`.
Use `state` to filter and `cursor` to continue through the newest-first results. A developer can POST
`{"name":"agent.info","args":{}}` to the same path. The request returns the completed command, 503 if the
agent is offline, or 504 with the command ID if no result arrives within 30 seconds. POSTing
`{"name":"agent.update","args":{}}` returns the queued command, or the one already in progress, at once;
409 `update_disabled` from a hub without a release version.

## Protocol

The agent opens `GET /api/watchet/agent/ws` with its bearer token on the hub's machine origin. Each WebSocket
text frame holds one JSON envelope with `v`, `type`, a ULID `id`, optional ULID `re`, `ts` in Unix seconds,
and an object `data`. Senders limit messages to 512 KiB. The receiver closes a connection on frames over
1 MiB.

The agent starts with `hello` and includes its version range. The hub chooses the highest common version
within its current and previous versions, with a minimum of 1. Both use the chosen version after `welcome`.

| Message | Direction | Purpose |
| --- | --- | --- |
| `hello` | Agent to hub | Send version range, host facts and capabilities. |
| `welcome` | Hub to agent | Agree on protocol and send the server ID and initial config, referencing `hello`. |
| `config` | Hub to agent | Apply updated configuration and acknowledge its envelope. |
| `command` | Hub to agent | Run a named command with arguments and a deadline. |
| `command_ack` | Agent to hub | Confirm receipt after journaling the command. |
| `command_progress` | Agent to hub | Send progress at most once per five seconds per command. |
| `command_result` | Agent to hub | Deliver a durable result or error, referencing the command. |
| `report` | Agent to hub | Deliver a durable named report. |
| `metrics` | Agent to hub | Deliver live or replayed host samples and live Docker observations. |
| `ack` | Both | Acknowledge the envelope identified by `re`. |
| `error` | Both | Report a protocol or handler error. |

The hub acknowledges durable messages after the writer transaction commits. The agent keeps each spooled
envelope until it receives that acknowledgement and replays the spool oldest first after `welcome`. A
handler must tolerate repeated delivery of the same envelope ID. The agent journals commands by ID and
replays stored results when a command is redelivered.
The metrics module holds unacknowledged samples for one hour in memory at its default setting. It sends
new samples and replays the backlog separately. Docker observations travel with the newest live sample.

| Close code | Meaning |
| --- | --- |
| 4001 | No supported protocol version in common. |
| 4002 | Missing, invalid or late `hello`. |
| 4003 | Revoked credential or inactive workspace. |
| 4005 | Deleted server. |
| 4009 | Replaced by a new session for the same server. |
| 1001 | Hub shutdown. |
| 1008 | Message rate limit. |
| 1009 | Frame exceeds the read limit. |
| 1011 | Heartbeat or hub session failure. |

The agent retries authentication rejection, deletion, and unsupported versions after ten minutes. Other
disconnects use jittered backoff capped at sixty seconds.

## Extend the agent link

Register extensions before the hub freezes its registries or the agent starts.

- Add a feature message with `Gateway.OnMessage`. Derive server and workspace identity from the session's
  `Peer`. Use `Session.Write` for durable writes and return success only after commit.
- Add a named report with `Gateway.OnReport`. Use the supplied transaction, authenticated peer, and envelope
  ID. Deduplicate by envelope ID in that transaction. The agent module sends through `Sender.Durable`.
- Add a config section with `Gateway.RegisterConfig`. Use the same key as the agent module name. The
  module's `ApplyConfig` handles initial config and later updates. Call `PushConfig` after saving a change.
- Register commands with the agent command registry. Choose whether an unfinished command reruns or fails
  on restart. The hub's dispatcher exposes `Send` and `Call`, plus `OnResult` and `OnProgress`.
  `agent.info` returns version, uptime, enabled modules, spool counters and protocol.
- Add server fields through a migration and `servers.RegisterFields`. Declare the writable subset and a
  validator. Use `servers.RegisterPurge` for SQLite cleanup in the server deletion transaction.

## Memory checks

Run `make memtest RACE=0 MEMTEST_FLAGS='-run ^TestS1_3_AgentsProfile$'` for the hub with the alerting fixture
and ten connected agents. Run `make memtest RACE=0 MEMTEST_FLAGS='-run ^TestS1_4_AgentProfile$'` for the
stripped release agent on its own. Both sample RSS after 60 seconds connected.

