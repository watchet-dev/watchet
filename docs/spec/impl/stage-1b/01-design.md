# Stage 1 Block B — Design

Package APIs, behaviour rules and wiring. Field names refer to the DDL in [02-database.md](02-database.md); route
contracts are in [03-api.md](03-api.md). The brief says what and why; this file says exactly how.

**Later additions (2026-12-05).** Stage 3 adds to these packages, without changing anything below:
`OnMessageAsync` and an exported `Session.Verify` (`S3-GW-1`…`3`), `RegisterTokenHook`,
field errors with details and `FieldSet.Derived` (`S3-SRV-1`…`3`), `Sender.Request` and `WaitOnline`
(`S3-AMD-1`, `S3-AMD-2`); see [../stage-3/01-design.md](../stage-3/01-design.md#additions-to-earlier-stages).
Stage 5 (2026-12-07) adds basic credentials to `AuthenticateHTTP`, `SendTx`, `OnResult` for hub-set final states,
`OnSent`, agent command queues and the installer's `--backup` (`S5-GW-1`…`4`, `S5-CMD-1`, `S5-CMD-2`, `S5-INS-*`);
see [../stage-5/01-design.md](../stage-5/01-design.md#additions-to-earlier-stages).

## Dependencies

Block B adds one module to the Stage 0 list:

| Module | Used for | Where |
|---|---|---|
| `github.com/coder/websocket` | WebSocket server and client | `internal/hub/gateway`, `internal/agent/conn` only |

- **S1-WIRE-3** `.golangci.yml` `depguard` allows `github.com/coder/websocket` only in those two packages, and
  `docs/deps.md` has its line.

## Wiring

- **S1-WIRE-4** `app.App` gains `Servers *servers.Service` and `Gateway *gateway.Gateway` (the gateway also
  implements `gateway.Dispatcher`), built after the Block A services and before modules register, frozen with the
  other registries. Both are `Module`s in `app.Modules()`; on stop the gateway closes every session with
  `1001 going away` and stops its sweeper before the DB closes.
- **S1-WIRE-5** Packages depend only downward: `internal/proto` on the standard library and `internal/version`
  only; `servers` on Stage 0, `alerting`, `quota`, `maintenance`; `gateway` on `servers`, `proto` and Stage 0;
  `servers` never imports `gateway` (it calls revocation through a `Revoker` interface set at wiring). Agent
  packages import only `internal/proto`, `internal/redact`, `internal/clock`, `internal/version` and the
  standard library plus `coder/websocket` in `conn`. An architecture test in `internal/archtest` enforces it.

## Plain transport rule (shared)

- **S1-PRO-1** `proto.PlainAllowed(u *url.URL) bool` holds the rule the hub uses for its own plain-http URLs:
  true when the host is `localhost`, a loopback, private (`IsPrivate`) or `100.64.0.0/10` address (IPv4-mapped
  forms unmapped first), or a name ending in `.ts.net` with at least one label before it; false for everything
  else, including an empty host. `internal/hub/app/config.go` calls it instead of its own `plainHTTPHost`, so
  hub and agent can never disagree (the Stage 0 config tests keep passing unchanged).

## Protocol (`internal/proto`)

```go
const Current = 1 // highest protocol version this build speaks

type Envelope struct {
    V    int             `json:"v"`
    Type string          `json:"type"`
    ID   string          `json:"id"`
    Re   *string         `json:"re"`
    TS   int64           `json:"ts"`   // Unix seconds at the sender
    Data json.RawMessage `json:"data"`
}

func Encode(e Envelope) ([]byte, error)          // ErrTooLarge over MaxMessage
func Decode(frame []byte) (Envelope, error)      // ErrBadMessage (wrapped with the reason)
func Negotiate(agentMin, agentMax int) (int, bool)
func DirectionOf(msgType string) (Direction, bool) // built-in types only
```

Data types `Hello`, `Host`, `Welcome`, `Ack`, `Error`, `Command`, `CommandAck`, `CommandProgress`,
`CommandResult`, `ResultError`, `Report`, with the JSON names of the examples below. Times in
`started_at`, `finished_at`, `server_time` are Unix seconds.

```json
{"v":1,"type":"<type>","id":"01J…ULID","re":null,"ts":1763884800,"data":{}}
{"v":1,"type":"hello","id":"…","data":{"agent_version":"0.2.0","protocol":{"min":1,"max":1},
 "host":{"hostname":"vps1","os":"linux","platform":"debian 12","kernel":"6.1.0","arch":"arm64",
         "cpu_model":"Cortex-A72","cores":4,"mem_total":4000000000,"tz":"Europe/Berlin"},
 "capabilities":["metrics","docker","backup"]}}
{"v":1,"type":"welcome","re":"…","data":{"server_id":"s1","protocol":1,"server_time":1763884800,
 "config":{"metrics":{…},"backup":{…}}}}
{"type":"report","data":{"name":"backup.agent_status","data":{…}}}
{"type":"error","re":"<id|null>","data":{"code":"bad_message|unsupported_version|unauthorized|busy|unknown_command|timeout|internal","message":"…"}}
{"v":1,"type":"command","id":"c9","data":{"name":"agent.info","args":{},"timeout_s":30}}
{"type":"command_ack","re":"c9"}
{"type":"command_progress","re":"c9","data":{…}}
{"type":"command_result","re":"c9","data":{"name":"agent.info","ok":true,"started_at":…,"finished_at":…,"result":{…},"error":null}}
```

- **S1-PRO-2** Limits: a frame larger than `MaxFrame` (1 MiB) is refused by the reader (WebSocket read limit;
  close `1009`); `Encode` refuses an envelope larger than `MaxMessage` (512 KiB) with `ErrTooLarge`, so no sender
  can produce one.
- **S1-PRO-3** `Decode` rejects, with `ErrBadMessage`: invalid JSON or trailing data; `v` < 1; `type` not matching
  `^[a-z][a-z0-9_.]{0,63}$`; `id` not a ULID; `re` not null and not a ULID; `data` not a JSON object; unknown
  top-level fields are ignored. `FuzzDecode` never panics and every accepted envelope re-encodes to a value
  `Decode` accepts again.
- **S1-PRO-4** Directions: `hello`, `command_ack`, `command_progress`, `command_result`, `report` are agent → hub;
  `welcome`, `config`, `command` are hub → agent; `ack` and `error` go both ways. Feature types registered on the
  hub (`gateway.OnMessage`) are agent → hub.
- **S1-PRO-5** `Negotiate(min, max)` returns the highest version `v` with `min ≤ v ≤ max` and `max(1, Current-1)
  ≤ v ≤ Current`; none → `false`. Table test: `(1,1)` → 1; `(1,5)` → `Current`; `(Current+1, Current+3)` → false;
  `(0,0)` → false; `min > max` → false.
- **S1-PRO-6** `Hello` validation (`Hello.Validate() error`): `agent_version` 1–32 bytes of `[0-9A-Za-z.+-]`;
  `protocol.min` ≥ 1 and ≤ `protocol.max` ≤ 1000; host strings at most 128 bytes each (`hostname`, `os`,
  `platform`, `kernel`, `arch`, `cpu_model`, `tz`), `cores` 0–4096, `mem_total` ≥ 0; `capabilities` at most 16
  entries matching `^[a-z][a-z0-9_]{0,31}$`, no duplicates. `tz` empty or a name `time.LoadLocation` accepts.
- **S1-PRO-7** Close codes are constants in `proto`: `CloseUnsupported` 4001, `CloseHello` 4002, `CloseRevoked`
  4003, `CloseDeleted` 4005, `CloseReplaced` 4009. Error codes: `bad_message`, `unsupported_version`,
  `unauthorized`, `busy`, `unknown_command`, `bad_args`, `timeout`, `internal`.

## Gateway (`internal/hub/gateway`)

```go
type Peer struct {
    WorkspaceID string
    ServerID    string
    TokenGen    int64
}

type Session interface {
    Peer() Peer
    // Write runs fn in one db.Write after re-checking the peer (S1-GW-8). ErrRevoked when the check fails.
    Write(ctx context.Context, fn func(tx *db.Tx) error) error
}

type RevokeReason int // RevokeToken (4003), RevokeWorkspace (4003), RevokeDeleted (4005)

func (g *Gateway) OnMessage(msgType string, h func(ctx context.Context, s Session, m proto.Envelope) error) error
func (g *Gateway) OnReport(name string, h func(ctx context.Context, tx *db.Tx, peer Peer, id string, data json.RawMessage) error) error
func (g *Gateway) RegisterConfig(key string, f func(ctx context.Context, serverID string) (any, error)) error
func (g *Gateway) OnConnect(h func(ctx context.Context, peer Peer, hello proto.Hello)) error
func (g *Gateway) PushConfig(ctx context.Context, serverID string) error
func (g *Gateway) Connected(serverID string) bool
func (g *Gateway) AuthenticateHTTP(r *http.Request) (Peer, func(), error)
func (g *Gateway) Revoke(serverID string, why RevokeReason)
```

`Revoke` takes the reason, so the close code does not need a DB read after the row is
gone; `OnReport` handlers also get the report's envelope `id`.

### Authentication

- **S1-GW-1** Machine authenticator kind `agent`, registered with `access.RegisterMachineAuth`: reads
  `Authorization: Bearer wta_<43>`; anything else, or a hash that matches no `servers.token_hash` → 401
  `unauthenticated`, no upgrade, and the same body for every case. A match yields `access.Principal{Machine:
  "agent", Agent: &access.Agent{WorkspaceID, ServerID, TokenGen}}` (Stage 0's `Principal` gains the `Agent`
  field). Lookup is by `SHA-256(token)` only (`S0-TOK-1`).
- **S1-GW-2** `AuthenticateHTTP` uses the same check, additionally requires the workspace to be `active` (else 403
  `workspace_inactive`), registers a cancel function for the request under the server id and returns the func
  that unregisters it. `Revoke` cancels every registered request of that server within 1 s.

### Handshake and session

- **S1-GW-3** Route 87 (`GET /api/watchet/agent/ws`, `Machine("agent")`, machine host) upgrades with
  `coder/websocket`, read limit `MaxFrame` (S1-GW-14 before the hello), no compression. `httpx` gains the route
  option `Upgrade()` (allowed only on `Machine` routes; the router panics at registration otherwise) that clears the
  server's read and write deadlines for that connection, so the Stage 0 `ReadTimeout`/`WriteTimeout` do not cut a
  live session.
- **S1-GW-4** After the upgrade the workspace must be `active`, else the hub closes `4003` "workspace inactive"
  at once. The first message must be a valid `hello` (S1-PRO-6) within 10 s, else close `4002`. No common
  version → `error{code:"unsupported_version"}`, then close `4001`.
- **S1-GW-5** On a valid hello, one `Session.Write`: `connected` 1, `session_id` = a new ULID, `last_seen_ms` =
  now, `connected_ms` = now, `agent_version`, `host_info` (the `host` object as JSON), `capabilities`. Then the
  previous live session of that server, if any, is closed with `4009` "replaced"; then `welcome` is sent (`re` =
  hello id, `server_id`, `protocol` = the negotiated version, `server_time`, `config` = one key per
  `RegisterConfig` section in registration order); then every `OnConnect` handler runs; then pending commands are
  redelivered (S1-CMD-6). From `welcome` on, both sides send the negotiated `v`; a message with another `v` →
  `error{bad_message}`, dropped.
- **S1-GW-6** On close for any reason: `UPDATE servers SET connected = 0, session_id = NULL WHERE id = ? AND
  session_id = ?` with the session's own id, so a replaced session never marks its successor disconnected. On hub
  start every row gets `connected` 0 and `session_id` NULL.
- **S1-GW-7** Heartbeat and limits: the hub pings every 20 s; no pong within 10 s → close `1011`. Any received
  message or pong updates `last_seen_ms` through `db.WriteLow`, at most once per 10 s per session. More than 50
  messages per second (token bucket 50/s, burst 100) → close `1008` "rate limit". A message in the wrong
  direction, an unknown built-in shape, or `Decode` failure → `error{code:"bad_message", re}` and the message is
  dropped; an unknown `type` is dropped with a debug log and no error (B.1).
- **S1-GW-8** Identity in every write: `Session.Write` first reads `servers.token_gen` and the workspace status
  for `peer.ServerID` inside the transaction. A missing row → rollback, close `4005`; a `token_gen` other than
  `peer.TokenGen` or a workspace not `active` → rollback, close `4003`. Nothing is acked in either case.
  Handlers get the `Peer`, never a server id from a message body.
- **S1-GW-9** Acks (O-8): for `command_result`, `report` and every registered `OnMessage` type, the hub sends
  `ack{re: <message id>}` only after the handler's `Session.Write` committed and the handler returned nil. A
  handler error → `error{code:"internal", re}`, no ack. On `internal` or `busy` for a spooled frame the agent sends
  the same envelope (same id) again in the same session, 10 s later, doubling up to 5 min, until it is acked; a new
  session sends the whole spool anyway. On `bad_message` for a spooled frame the agent drops it, counts it in
  `spool_dropped` and logs a warning: it would be refused at every connect.
- **S1-GW-10** Reports: `report{name, data}` with an unregistered `name` → `error{code:"bad_message"}`, not acked.
  Registered → the handler runs inside `Session.Write`; handlers must be idempotent by the report's envelope
  `id` (the agent may resend after a lost ack).
- **S1-GW-11** Config: `PushConfig(serverID)` builds the same `config` object as `welcome` and sends it to the live
  session (no session → nil, nothing sent; the next `welcome` carries it). The snapshot is taken and sent under one
  lock per session, so of two pushes at the same time the last one sent is the newest. The agent answers `ack{re}`; a missing
  ack is logged at warn after 30 s, nothing retries. A `welcome` or `config` over `MaxMessage` → error log naming
  each section and its size, session closed `1011` (features prevent it when the config is saved, R-26).
- **S1-GW-12** `Revoke(serverID, why)`: closes the live session with `4003` (token, workspace) or `4005`
  (deleted) and cancels the server's registered HTTP requests; the close frame is written and the session's
  goroutines stop within 1 s (fake clock does not apply; real-time test with a 1 s deadline). Callers run it from
  `tx.AfterCommit` of the change that caused it.
- **S1-GW-13** Workspace status: a `workspaces.OnStatusChange` hook registers an `AfterCommit` that revokes
  (`RevokeWorkspace`) every server of the workspace when the new status is not `active`. A suspended workspace's
  agents are refused at every reconnect (S1-GW-4) until it is resumed.
- **S1-GW-14** Before the hello is accepted the read limit is 16 KiB (a larger frame closes `1009`), and one server
  holds at most 4 such connections: a fifth gets 429 `rate_limited` with `Retry-After` and no upgrade. `MaxFrame`
  applies from the accepted hello on. So a token bounds the memory its connections take before the rule of one
  session per server (S1-GW-5) applies.
- **S1-GW-15** Two agents with one token (a cloned machine): neither is refused, because a server moved to new hardware
  looks the same at first. The gateway counts the sessions closed `4009` whose agent answered the close frame (a server
  that only lost its network does not answer on the old connection). Three within 10 minutes → `token_shared` true in
  the `Server` response until the third newest is older than 10 minutes, and one warning in the hub's log per hour.
  Rotating the token clears it. The server page shows a warning that says to rotate the token.

## Command framework (hub side, `internal/hub/gateway`)

```go
type SendOpts struct {
    TimeoutS  int       // 1–86400, default 30
    Redeliver bool
    Until     time.Time // only with Redeliver; zero = no limit
}
type CommandResult struct {
    ID, Name, State string          // done | failed | outcome_unknown
    Result          json.RawMessage
    Error           string
}
type ProgressEvent struct{ ID, ServerID, Name string; Data json.RawMessage; At time.Time }

func (g *Gateway) Send(ctx context.Context, serverID, name string, args any, opt SendOpts) (string, error)
func (g *Gateway) Call(ctx context.Context, serverID, name string, args any, opt SendOpts) (CommandResult, error)
func (g *Gateway) OnResult(name string, h func(ctx context.Context, tx *db.Tx, peer Peer, res CommandResult) error) error
func (g *Gateway) OnProgress(name string, h func(ProgressEvent)) error
var ErrAgentOffline = errors.New("agent offline")
```

- **S1-CMD-1** `Send` validates: `name` matches `^[a-z][a-z0-9_]{0,31}\.[a-z][a-z0-9_]{0,31}$` and is not
  `agent.update`; encoded `args` ≤ 64 KiB and a JSON object; `TimeoutS` in range; `Until` set only with
  `Redeliver` and later than now. Invalid → an error wrapping `ErrInvalidCommand`, nothing written.
- **S1-CMD-2** Agent not connected and not `Redeliver` → `ErrAgentOffline`, nothing written. Otherwise one
  `db.Write` inserts the row (`id` = a new ULID, also the envelope id; `state` pending; every `SendOpts` field
  persisted). After commit, when a session is live: `state` sent, `sent_ms` (one `db.Write`, so a low disk does not hold
  back a command it let in), then the
  `command` frame. A frame write failure turns the row back to `pending` when `Redeliver`, else `failed` with
  error `agent offline`, and `Send` returns `ErrAgentOffline`.
- **S1-CMD-3** Agent messages, all matched by `(id, peer.ServerID)`: an id that is not a command of this server →
  `error{bad_message}`, nothing changes (S1-GW-8 still applies). `command_ack` on `pending`/`sent` → `acked`,
  `acked_ms`. `command_progress` → `last_progress_ms` (stored at most once per 5 s per command) and every
  `OnProgress` handler of that name, outside the transaction. `command_result` → in `Session.Write`: a row already
  `done` or `failed` → ack again, nothing changes; else `state` = `done` when `ok` else `failed`, `result` (≤ 64
  KiB, larger → `failed` with error `result too large`), `error` (`code: message`, redacted, ≤ 500 bytes),
  `finished_ms`, then the `OnResult` handler of that name in the same transaction; commit; ack; wake `Call`.
- **S1-CMD-4** Timeout: a sweeper on the gateway's clock runs every 5 s: rows `sent` or `acked` whose last of
  `sent_ms`, `acked_ms`, `last_progress_ms` is older than `(timeout_s + 30) s` → `outcome_unknown`,
  `finished_ms`, error `agent did not report`. A later `command_result` overrides `outcome_unknown` (S1-CMD-3
  treats it as not final). `Call` returns at `done`, `failed` or `outcome_unknown`, or when its context ends.
- **S1-CMD-5** `Until`: the sweeper sets `pending` rows with `until_ms ≤ now` to `failed`, error `agent offline`,
  `finished_ms`.
- **S1-CMD-6** Redelivery: after `welcome` and the `OnConnect` handlers, the gateway sends, oldest first, every row
  of that server that is `pending`, or `sent` with `redeliver` 1, and whose `until_ms` is NULL or in the future
  (the agent deduplicates by id, S1-AGT-9). A row the hub fails to send (a database or sent-hook error) keeps its
  previous state, and the later rows are still sent. A row with `redeliver` 1 that failed this way, also at its first
  delivery, is tried again in the same session after 5 s, doubling up to 1 min; a row whose frame went out on this
  connection is sent again only at the next connect.
- **S1-CMD-7** Hub restart: nothing in memory is needed. On start, `pending` rows with `redeliver` 0 → `failed`,
  error `hub restarted`; `sent`/`acked` rows keep their times and the sweeper applies S1-CMD-4 to them; `pending`
  redeliver rows wait for the agent (S1-CMD-6).
- **S1-CMD-8** Platform command `agent.info` (no args, `Recovery` rerun on the agent) returns `{agent_version,
  uptime_s, modules:[…], spool_entries, spool_dropped, protocol}`.
- **S1-CMD-9** Maintenance task `agent` (`maintenance.Register`): prune deletes `agent_commands` rows in `done`,
  `failed`, `outcome_unknown` whose `finished_ms` is older than `settings.retention_commands_d`, in chunks of
  5000; rows in other states are never pruned.

## Servers (`internal/hub/servers`)

```go
type FieldSet struct {
    Name     string                                                  // the owning stage, e.g. "metrics"
    Columns  []string                                                // servers columns added by that stage's migration
    Writable []string                                                // subset of Columns that PATCH accepts
    Validate func(column string, raw json.RawMessage) (any, error)   // value to store, or a validation error
}
func (s *Service) RegisterFields(f FieldSet) error
func (s *Service) RegisterPurge(name string, f func(ctx context.Context, tx *db.Tx, serverID string) error) error
```

### Identity and tokens

- **S1-SRV-1** Create (route 79) in one `db.Write`: `quota.Check(tx, ws, "servers", count)` (registered as
  `servers`, `limit_servers` default 10), insert the row with no token, a new enrollment code `auth.NewToken("wte_")`
  (hash stored, `enroll_expires_ms` = now + 30 min), audit `server.create`. Response: the `Server`, the code,
  `install_cmd` and `enroll_expires_ms`. The code appears only in this response.
- **S1-SRV-2** `install_cmd` is the command of S8-HUB-3, with the machine URL from the current settings (never from
  the request).
- **S1-SRV-3** Enroll (route 86, `POST /api/watchet/agent/enroll`, public, machine host): rate limiter
  `agent_enroll`, `IPKey`, 10 requests / 15 min, charged on every request → 429 with `Retry-After`. Body `{code,
  hostname, hub_url?}` (`hostname` 1–128 bytes; `hub_url`, the origin the agent enrolls through, an `http(s)` origin
  or 400 `validation`). A `hub_url` of another origin than the machine URL (scheme, case-insensitive host, port with
  defaults) → 409 `hub_url_mismatch` with `hub_url` = machine URL, before the code is looked up, so the code stays
  valid. `Accept: text/plain` asks for `agent.env` lines instead of JSON, for the install script: 200
  `WATCHET_HUB_URL=<machine URL>` and `WATCHET_AGENT_TOKEN=<token>`, 403 `WATCHET_ERROR=enroll_invalid`, 409
  `WATCHET_ERROR=hub_url_mismatch` and `WATCHET_HUB_URL=<machine URL>`, one per line; other errors stay JSON.
  One `db.Write` with a conditional update: `enroll_code_hash = H(code) AND
  enroll_expires_ms > now AND workspace active` → `token_hash` = H(new `wta_` token), `token_prefix` = its first
  12 chars, `token_gen + 1`, `enroll_code_hash` and `enroll_expires_ms` NULL, `enrolled_ms` = now; audit
  `server.enroll` (actor `agent:<server_id>`, meta `hostname`). No row updated → 403 `enroll_invalid` (same body
  for unknown, used, expired code and inactive workspace). Response `{server_id, token, hub_url}`, `hub_url` =
  machine URL. Two concurrent requests with one code: exactly one 200.
- **S1-SRV-4** Rotate (route 82, confirm `server.rotate_token` [id]) in one `db.Write`: `token_hash` and
  `token_prefix` cleared, `token_gen + 1`, `connected` 0 and `session_id` NULL, a new enrollment code as in S1-SRV-1; audit; after commit
  `Revoke(id, RevokeToken)`. Response `{enroll_code, install_cmd, enroll_expires_ms}`. It also serves the
  never-connected page's "New install command" (a lost enroll response): the unused token dies, a new code works.
  For a server with backups it also raises a notice (`S5-ALR-5`).
- **S1-SRV-5** Delete (route 83, confirm `server.delete` [id]) in one `db.Write`: `alerting.ResolveAll("server",
  id, "server deleted")`, every `RegisterPurge` hook in registration order with the transaction, delete the row
  (`agent_commands` cascade), audit. After commit `Revoke(id, RevokeDeleted)`. A failing hook rolls everything
  back → 500, nothing deleted.
- **S1-SRV-6** Workspace purge: `servers` registers a Block A purge hook (`maintenance.RegisterPurge("servers",
  …)`) that, per server of the workspace, runs S1-SRV-5's steps without audit and without confirm, one
  `db.WriteLow` per server.
- **S1-SRV-7** Restore hook (`selfbackup.OnRestore`): clears every `enroll_code_hash` and `enroll_expires_ms`, sets
  `connected` 0 and `session_id` NULL, and prints the number of cleared codes to the report writer.
- **S1-SRV-8** Source type `server` registered with the alert engine: `Channels` → nil; `MutedUntil` →
  `muted_until_ms`; `Exists(q, ws, id)` → a server row of that workspace. Block B registers no kinds.
- **S1-SRV-9** PATCH (route 81) writable fields: `name` (1–80), `tags` (array of at most 10 distinct strings
  matching `^[a-z0-9][a-z0-9_.-]{0,31}$`), `muted_until_ms` (null or a time within 1 year), plus registered
  writable columns. Anything else → 400 `bad_request`. After commit `PushConfig(id)`.
- **S1-SRV-10** Field registry: `RegisterFields` before freeze; a column name not matching
  `^[a-z][a-z0-9_]{1,62}$`, a Block B column, a column of another set, or a writable column not in `Columns` →
  error. Registered columns are read into every `Server` response and written by PATCH after `Validate`; the
  column must exist in the schema at start (checked with `PRAGMA table_info`, the hub refuses to start
  otherwise). Tested with a test field set and a column added by the test.
- **S1-SRV-11** `outdated` in responses: true when `settings.agent_min_version` is set and the stored
  `agent_version` is a lower `MAJOR.MINOR.PATCH` (pre-release and build suffixes ignored); a version that does not
  parse (`dev`) is never outdated. The setting is `''` or `^\d+\.\d+\.\d+$` (settings PATCH validation).
- **S1-SRV-12** `update_available` in responses: true when the hub has an agent release (S8-HUB-2) and the stored
  `agent_version` is older: a lower `MAJOR.MINOR.PATCH`, or a version that does not parse (`dev`, `main`); an
  empty one (never connected) is not, and neither is the same release with commits on top. `update_cmd` then
  holds the command of S8-HUB-3, `''` otherwise; the UI shows "Update available" and an "Update agent" dialog with that command, with no extra request.

## Agent (`cmd/agent`, `internal/agent/...`)

### CLI and config

- **S1-AGT-1** `watchet-agent run | enroll | uninstall | version`; anything else → usage, exit 2. `run` reads
  `WATCHET_HUB_URL`, `WATCHET_AGENT_TOKEN`, `WATCHET_AGENT_DATA_DIR` (default `/var/lib/watchet-agent`),
  `WATCHET_AGENT_CA_FILE`; flags `--hub-url`, `--data-dir`, `--ca-file` win over env. The token is read only from
  the environment (never a flag, so it is not visible in `ps`). Invalid config → one error line naming the
  variable (never its value), exit 2.
- **S1-AGT-2** Hub URL: `https://…` → `wss://<host>/api/watchet/agent/ws`; `http://…` only when
  `proto.PlainAllowed` → `ws://…`; any other scheme, a path other than `/` or empty, userinfo, query or fragment →
  config error. TLS uses the system roots plus `--ca-file` when given; certificates are always verified. The same
  file is trusted by `enroll` (S1-AGT-4) and passed to restic (S5-AGT-2).
- **S1-AGT-3** Runtime: `time.Local = time.UTC`; when `GOMEMLIMIT` / `GOGC` are unset the agent sets 18 MiB and 50.
  Logs: `log/slog` text to stderr (journald), every value through `internal/redact` (the token is registered
  with `redact.Secret` at start).
- **S1-AGT-4** `enroll --hub-url <url> --code <code> [--config-dir /etc/watchet-agent] [--ca-file <file>]` (root):
  `POST <hub>/api/watchet/agent/enroll` with `{code, hostname, hub_url}` (`hub_url` = `<url>`'s origin, so the hub
  refuses another origin before it spends the code, S1-SRV-3), 30 s timeout, no redirects; refuses a response whose
  `hub_url` origin differs from `<url>`'s origin or whose token is not `wta_<43>`; writes
  `<config-dir>/agent.env` (`WATCHET_HUB_URL=…`, `WATCHET_AGENT_TOKEN=…`, and `WATCHET_AGENT_CA_FILE=<absolute
  path>` when `--ca-file`, default `WATCHET_AGENT_CA_FILE`, is set: trusted as by `run` and kept for it; a path
  outside `[0-9A-Za-z._/@+,-]` → error before the request) atomically (temp file, fsync, rename)
  with mode 0640, owner root, group `watchet-agent` (group missing → error before the request). Errors print the
  HTTP status and the hub's `code`, never the code or token; `enroll_invalid` adds "the enrollment code was already
  used or has expired; if you did not use it, rotate the server's token in the hub", `hub_url_mismatch` names the
  hub's URL and says to run again with `--hub-url <it>`.

### Connection (`internal/agent/conn`)

- **S1-AGT-5** Dial with `Authorization: Bearer <token>`, 10 s handshake timeout; send `hello` (protocol `{min:1,
  max: proto.Current}`, host facts, capabilities = enabled module names) at once; wait ≤ 10 s for `welcome`.
- **S1-AGT-6** Reconnect: exponential backoff from 1 s, ×2, cap 60 s, full jitter; reset after 5 min connected.
  HTTP 401, close `4003`, `4005` or `4001` → wait 10 min, log once per attempt at warn (`token rejected`, `server
  deleted on the hub`, `protocol not supported by the hub`). `4009` and every other failure → normal backoff, logged
  at warn with its reason when it is new and once an hour while it goes on, else at debug; a session of 2 min or more
  makes every reason new again. The reconnect after a logged failure is logged at info. `4009` says that another
  agent uses this server's token.
  `run` never exits because the hub is unreachable; it exits only on SIGTERM/SIGINT (graceful, ≤ 5 s).
- **S1-AGT-7** After `welcome`: each `config` key goes to the module of that name (`ApplyConfig`), unknown keys
  are ignored; then the spool is sent, oldest first; then live messages. A later `config` → `ApplyConfig` per key,
  then `ack{re}`. A module whose `ApplyConfig` fails logs the error and keeps its previous config; the ack is sent
  anyway.
- **S1-AGT-8** Modules: `Module{Name string; Start(ctx, Sender) error; ApplyConfig(json.RawMessage) error}`;
  `Sender.Live(type, data)` sends now if connected and drops otherwise, `Sender.Durable(type, data)` goes through
  the spool. Block B ships no module; the test build (tag `agenttest`) adds module `test` (S1-AGT-13).

### Commands (`internal/agent/cmd`)

- **S1-AGT-9** Registry `Register(name, Spec{Run CommandFunc; Recovery Rerun|Fail})`, `CommandFunc(ctx, args
  json.RawMessage, progress func(any)) (any, error)`. On `command`: an id already in the journal → `done` →
  resend the stored `command_result`; `started` and running → `command_ack` again; else unknown name →
  `command_result{ok:false, error.code:"unknown_command"}`; more than 4 commands running → `busy`; else journal
  `started` (fsync), `command_ack`, run with a context that ends at `timeout_s`. A journal that cannot be written (a
  full disk) → nothing runs, `command_result{ok:false, error.code:"internal"}` with the reason, sent without the spool
  (an unknown name and `busy` keep their code).
  A `CommandFunc` error of type
  `cmd.BadArgs` → code `bad_args`; another error → code `internal` with its redacted text; the context ending →
  code `timeout`.
- **S1-AGT-10** Journal `<data>/journal/<id>.json`: `{id, name, state: started|done, result}`; written with fsync;
  the newest 256 entries are kept; an old entry that cannot be removed is logged and stops no command. The result is
  written to the journal and to the spool before the journal entry becomes `done`, so a crash in between reruns nothing
  that already finished. A damaged file is renamed to `<id>.bad` with a warning and the agent starts without it.
- **S1-AGT-11** Recovery on start: every `started` entry without a result → `Rerun`: run it again; `Fail`: result
  `ok:false`, code `internal`, message `interrupted by agent restart`, also for an entry without its arguments. Either
  result goes through the spool; a write that fails at start is tried again in the background, the agent starts.
- **S1-AGT-12** Progress: at most one `command_progress` per command per 5 s; extra calls keep only the latest
  data, which is sent when the 5 s pass (or dropped when the result comes first).
- **S1-AGT-13** Test build `agenttest` (`make build-agenttest-agent`): module `test` (capability `test`, config
  section `test` echoed into a file named by the config) and commands `test.sleep {s}` (Rerun, progress every
  second), `test.once {file}` (Fail; appends one line to `file` when it starts). The release agent never
  contains them (architecture test on the tag guard).

### Spool (`internal/agent/spool`)

- **S1-AGT-14** One file per envelope in `<data>/spool/` (`<id>.json`), written temp + fsync + rename + directory
  fsync before the first send. At most 64 entries and 5 MiB: adding over either limit drops the oldest entries
  first, counts them in `spool_dropped` and logs a warning with the count. An entry is deleted only after the
  hub's `ack{re}` for its id. After each `welcome` every entry is sent, oldest first, before any live message; an
  entry stays until acked, across reconnects and restarts. A damaged file is renamed to `<id>.bad`, counted in
  `spool_dropped` and logged as a warning; one that cannot be read is skipped until the next connect. Neither holds
  back the other entries or the session. A `backup.agent_status` report holds the whole state, so a new one removes the
  queued ones of the same name: a refused old report that goes out again later must not replace it at the hub.

### Uninstall

- **S1-AGT-15** `watchet-agent uninstall` (root): `systemctl disable --now watchet-agent`, then removes
  `/etc/systemd/system/watchet-agent.service` and `watchet-agent.service.d/`, `daemon-reload`,
  `/etc/watchet-agent`, `/var/lib/watchet-agent`, `/var/cache/watchet-agent`, user and group
  `watchet-agent`, and last its own binary `/usr/local/bin/watchet-agent`. It never touches `/etc/watchet` or user `watchet`, and keeps
  the restic of S5-INS-1 in `/usr/local/lib/watchet-agent` (owner, 2026-12-16; S5-WIRE-3 needs the removed secrets
  folder too, so a plain reinstall does not turn backups on).
  Each missing item is skipped, so a second run succeeds.

## Install script (`internal/installer`)

Each release carries the rendered script, and it downloads the agent from that release (S8-INS-1, S8-INS-2).

- **S1-INS-2** POSIX `sh`, `set -eu`, passes `shellcheck -s sh` with no disabled checks. Flags `--enroll <code>`,
  `--ca-file <file>` (S1-INS-5), `--docker`, `--backup`, `--uninstall`; an unknown flag → warning, ignored;
  `--backup` → warning "not supported by this hub yet", ignored (Stage 5 adds it). Not root → exit 1. No
  `systemctl` → exit 1 "systemd required". Everything but variables and function definitions runs inside `main`,
  called on the last line, so a script cut short in a `curl … | sudo sh` pipe runs nothing.
- **S1-INS-4** Install: group and system user `watchet-agent` (no home, shell `/usr/sbin/nologin`), `--docker`
  adds it to group `docker` with the warning "members of the docker group are root-equivalent on this host";
  binary to `/usr/local/bin/watchet-agent` (0755 root, written as `.new` then `mv`); `/var/lib/watchet-agent`
  0700 owned by the user; `/etc/watchet-agent` 0750 root:watchet-agent.
- **S1-INS-5** Enrollment: the code stays in the `sh` arguments (the install command is unchanged), so a local user
  can read it from the process list until it is spent; the script spends it as its first network request, before
  any download, and it never appears in another process's arguments. Order: flags, root and systemd checks, the
  code (`wte_<43>`) and `--hub` (an origin the agent accepts: `https`, or `http` only to localhost, a loopback,
  private or Tailscale address, or a `.ts.net` name; one trailing `/` dropped) checked, `bzip2` checked when
  restic is needed, account and directories (S1-INS-4), then `POST <hub>/api/watchet/agent/enroll` with
  `Accept: text/plain` and `{code, hostname, hub_url}` sent to `curl` on stdin by the `printf` builtin, no
  redirects, 30 s, at most 8 KiB back (S1-SRV-3). `--ca-file <file>` with `--enroll`: an unreadable file → exit 1
  before any request; the request trusts it (`curl --cacert`), and after a 200 it is copied to
  `/etc/watchet-agent/ca.pem` (0644 root, `.new` then `mv`) and named in agent.env as
  `WATCHET_AGENT_CA_FILE=/etc/watchet-agent/ca.pem` (S1-AGT-2); without `--enroll` → warning, ignored. A 200 with
  a valid hub URL and `wta_<43>` token → written as `/etc/watchet-agent/agent.env` (0640 root:watchet-agent,
  `.new` then `mv`, as S1-AGT-4), then the downloads and the install continue; any failure after that, until the
  service runs, adds "The server is enrolled: run the install command again without --enroll to finish.". 403
  `enroll_invalid` → exit 1 "The enrollment code was already used or has expired. If you did not use it, rotate
  the server's token in the hub."; when the existing agent.env already names this `--hub`, instead "This server is
  already enrolled at this hub, so an earlier run probably used this code: run the install command again without
  --enroll. If no earlier run used it, rotate the server's token in the hub."; 409 `hub_url_mismatch` → exit 1
  naming the hub's URL and the `--hub` to run again with (the code is still valid); anything else → exit 1 with
  the HTTP status. Without `--enroll` and without an existing `/etc/watchet-agent/agent.env` → exit 1 "first
  install needs --enroll"; with an existing file and no `--enroll` the token is kept (upgrade), also after a run
  that enrolled and then failed.
- **S1-INS-6** Unit `watchet-agent.service`: `ExecStart=/usr/local/bin/watchet-agent run`,
  `EnvironmentFile=/etc/watchet-agent/agent.env`, `User=watchet-agent`, `Restart=always`, `RestartSec=5`,
  `ProtectSystem=strict`, `ProtectHome=read-only`, `NoNewPrivileges=yes`, `PrivateTmp=yes`,
  `ReadWritePaths=/var/lib/watchet-agent`; `daemon-reload`, `enable`, then `restart` (so a rerun runs the new
  binary). An active service prints "watchet-agent <version> is running. The server shows up online in the hub once
  it connects."; otherwise `systemctl --no-pager status` goes to stderr and the script exits 1 ("watchet-agent did not
  start").
- **S1-INS-7** `--uninstall` → `watchet-agent uninstall` when the binary exists, else the same removals in `sh`.
- **S1-INS-8** A blank line comes before "watchet-agent <version> is running.". On a terminal (standard output is one,
  `NO_COLOR` is empty and `TERM` is not `dumb`) "Installing watchet-agent <version>", the backup question and its
  hint are bold, the line "watchet-agent <version> is running. …" green, warnings, the advice to run again
  without `--enroll` and "Docker database sources need --docker." yellow, and errors red (those on standard error
  only when it is a terminal too). Otherwise the output is plain text. Tests check the plain text; colors are
  checked by hand.
