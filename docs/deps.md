# Go dependencies

| Module | Reason |
| --- | --- |
| `modernc.org/sqlite` | CGO-free SQLite driver used by the hub DB layer. |
| `github.com/oklog/ulid/v2` | Time-sortable IDs with monotonic cryptographic entropy. |
| `github.com/pressly/goose/v3` | Forward-only transactional migrations through the SQLite Provider API. |
| `github.com/robfig/cron/v3` | Five-field cron parser for hub job schedules. |
| `github.com/coder/websocket` | Agent link WebSocket transport in hub gateway and agent conn. |
| `golang.org/x/crypto` | Argon2id password hashing in the hub auth service. |
| `golang.org/x/net` | `dns/dnsmessage`, the DNS message parser of Go's own resolver, for DNS record checks: `net.Resolver` gives no CAA and only the end of a CNAME chain. |
| `github.com/modelcontextprotocol/go-sdk` | The protocol of the MCP server (`internal/hub/mcpserver`): several revisions of it are in use at once. Adds about 2 MB to the hub and 5 MB of memory. |
| `golang.org/x/vuln` | Pinned govulncheck for reachable dependency vulnerabilities (`make lint`). |
| `golang.org/x/tools` | Pinned deadcode for unreachable functions (`make lint`). |

The formatter runs through the pinned golangci-lint binary.

| Release binary | Version | License | Reason |
| --- | --- | --- | --- |
| restic | 0.20.0 | BSD-2-Clause | Encrypts and transfers database dumps on the agent. |
