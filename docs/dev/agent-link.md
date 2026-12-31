# Agent link

How the hub and `watchet-agent` talk, and how a feature adds to that conversation. Installing and running the
agent is in the [agent guide](../agent.md); the binding requirements are in the
[agent platform spec](../spec/impl/stage-1b/00-brief.md).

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
envelope until it receives that acknowledgement and replays the spool oldest first after `welcome`. When the hub
answers `internal` or `busy`, the agent sends the same envelope again after 10 seconds, then less often. A
handler must tolerate repeated delivery of the same envelope ID. The agent journals commands by ID and
replays stored results when a command is redelivered.

The metrics module holds unacknowledged samples in memory (`WATCHET_AGENT_BUFFER`, one hour by default). It
sends new samples and replays the backlog separately. Docker observations travel with the newest live sample.

| Close code | Meaning |
| --- | --- |
| 4001 | No supported protocol version in common. |
| 4002 | Missing, invalid or late `hello`. |
| 4003 | Revoked credential or inactive workspace. |
| 4005 | Deleted server. |
| 4009 | Replaced by a new session for the same server. Again and again: two machines share the token. |
| 1001 | Hub shutdown. |
| 1008 | Message rate limit. |
| 1009 | Frame exceeds the read limit. |
| 1011 | Heartbeat or hub session failure. |

The agent retries authentication rejection, deletion, and unsupported versions after ten minutes. Other
disconnects use jittered backoff capped at sixty seconds.

## Commands over HTTP

The SPA reads command history at `GET /api/watchet/w/{ws}/servers/{id}/commands`, with `state` to filter and
`cursor` to continue through the newest-first results. POSTing `{"name":"agent.info","args":{}}` to the same
path returns the completed command, 503 if the agent is offline, or 504 with the command ID if no result arrives
within 30 seconds. POSTing `{"name":"agent.update","args":{}}` returns the queued command, or the one already in
progress, at once; 409 `update_disabled` from a hub without a release version. Both need the
`servers.commands` permission.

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
