# Watchet

Self-hosted monitoring with a small memory footprint: site uptime and SSL, server metrics, error tracking
(Sentry-compatible ingest) and database backups.

- Hub `watchet`: Go (own HTTP API on the standard library), SQLite (WAL), embedded Svelte 5 SPA.
- Agent `watchet-agent`: Go, one per server, connects to the hub over WSS.

Watchet is in development. The [architecture](docs/architecture.md) describes the product and its rules; the
[implementation specs](docs/spec/impl/README.md) hold the requirements of every stage.

## Install

The hub runs in Docker from the image of a release, `ghcr.io/watchet-dev/watchet-hub:<version>`, behind Caddy
for HTTPS. Servers get their agent from the same GitHub release. The guide covers the compose file, the first
admin, everyday commands, backup, upgrades, moving the hub and, for contributors, the two hubs a checkout runs
(`make prod`, `make dev`). [Installation and operations](docs/install.md)

Alerts, notification channels and delivery guarantees: [Alerting](docs/alerting.md).

For HTTP monitors, SSL certificate checks, history, and private targets, see the [Sites guide](docs/sites.md).

Agent installation, enrollment and the WebSocket protocol are covered in the [agent guide](docs/agent.md).
For host and Docker metrics, server status, history, and thresholds, see the [server metrics guide](docs/servers.md).

For Laravel and browser error reporting, see [Connect a Sentry SDK](docs/errors.md).

For database backup setup, retention and restore, see the [database backup guide](docs/backups.md).

The dark-only design system for the SPA and the website: [DESIGN.md](DESIGN.md), with the
[app](docs/design/app.md) layer.

`make run` starts a hub without Docker for quick checks. `make build-all` builds the hub for Linux and macOS;
`make agents` builds the release agents, their install script and `SHA256SUMS` into `dist/release/`.

## Hub configuration

Flags override environment variables. The two origins then fall back to saved settings. Origins are
`http(s)://host[:port]`. Use HTTPS for public addresses. HTTP is allowed for localhost, private and Tailscale
addresses, `*.ts.net` names, or in development mode.

| Environment | Flag | Default or behavior |
| --- | --- | --- |
| `WATCHET_HTTP` | `--http` | `127.0.0.1:8090`, Docker `0.0.0.0:8090` |
| `WATCHET_DATA_DIR` | `--dir` | `wt_data` in the working directory, Docker `/data` |
| `WATCHET_PUBLIC_URL` | `--public-url` | Saved UI origin |
| `WATCHET_MACHINE_URL` | `--machine-url` | Saved machine origin, then the UI origin |
| `WATCHET_ENCRYPTION_KEY` | | 64 hex characters, or use the key file |
| `WATCHET_ENCRYPTION_KEYS_OLD` | | Comma-separated previous keys, empty by default |
| `WATCHET_LOG_LEVEL` | `--log-level` | `info`, also accepts `debug`, `warn`, `error` |
| `WATCHET_LOG_FORMAT` | `--log-format` | `text` or `json` |
| `WATCHET_TRUSTED_PROXIES` | | `127.0.0.1/32,::1/128`, or a comma-separated IP/CIDR list or `none` |
| `WATCHET_DEV` | `--dev` | `false` |
| `WATCHET_METRICS_TOKEN` | | At least 32 printable, non-space ASCII characters. Unset disables metrics. |
| `WATCHET_HEARTBEAT_URL` | | External HTTPS heartbeat URL. Unset disables pings. |
| `WATCHET_MIN_FREE_MB` | | `512` MiB |
| `WATCHET_TELEGRAM_API_URL` | | Telegram Bot API base URL. Default `https://api.telegram.org`; HTTPS, or HTTP on a loopback host. |
| `WATCHET_CHECKS_CONCURRENCY` | | `8` shared workers for site checks. Accepts integers from 1 to 64. |
| `GOMEMLIMIT` | | `80MiB` |
| `GOGC` | | `50` |

## Backend extension points

- Append an app module in [the registry](internal/hub/app/registry.go). Modules register routes, hooks, health
  checks and jobs before start. Shutdown is in reverse registration order.
- Keep SQL in stores. Use `db.Write` for normal writes and `db.WriteLow` for low-priority ingestion.
  Run post-commit work through `Tx.AfterCommit`. Use the batcher for time-series writes.
- Use the shared clock and rate limiter. Register scheduled work in the job runner and component checks in the
  health registry.
- Register every route with a policy. Use `RegisterMachineAuth` for a machine credential and `RegisterAction`
  for access actions. Check access and call the audit writer in the same transaction as a user write.
- Extend workspace lifecycle through `OnCreate`, `OnStatusChange`, `OnMemberChange` and `RegisterCounter`.
  Register restore work with `selfbackup.OnRestore`.
- Register encrypted fields with `secrets.RegisterField`. Add settings as typed, namespaced migration columns.

See the [Stage 0 implementation spec](docs/spec/impl/stage-0/00-brief.md) for binding interfaces and checks.

## Contributing and security

See [CONTRIBUTING.md](CONTRIBUTING.md) and the [Code of Conduct](CODE_OF_CONDUCT.md). Report vulnerabilities
privately, as [SECURITY.md](SECURITY.md) describes.

## License

Copyright (c) 2026 The Watchet authors.

- The hub, the web UI and the design system: [GNU AGPL-3.0 only](LICENSE).
- The agent (`watchet-agent`) and the packages it is built from: [MIT](cmd/agent/LICENSE). These are the folders
  `cmd/agent`, `internal/agent`, `internal/proto`, `internal/clock`, `internal/redact` and `internal/version`,
  each with its own `LICENSE` file.

Fonts and icons keep their own licenses: [CREDITS.md](CREDITS.md). A hub serves the licenses of everything it
contains at `/licenses.txt`; `watchet-agent licenses` prints those of the agent. Under section 7(e) of the
AGPL-3.0, the licenses grant no rights to the Watchet name, logo or wordmark.
