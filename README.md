# Watchet

Self-hosted monitoring with a small memory footprint, for a developer's own sites and servers and those of a few
clients. Website: [watchet.dev](https://watchet.dev/).

- **Sites**: uptime, status and keyword checks, TCP, ping and DNS record checks, response time and TLS certificate
  expiry.
- **Heartbeats**: cron jobs, queue workers and backup scripts ping a URL on every run; a missed or failed run
  alerts.
- **Servers**: CPU, memory, disks, temperatures, network and Docker containers, from a small agent on each Linux
  server.
- **Errors**: Sentry-compatible error tracking; the official Sentry SDKs send to it unchanged.
- **Database backups**: PostgreSQL, MySQL, MariaDB and SQLite dumps, encrypted with a password only you hold
  and kept on the hub, in your S3 bucket or on your SFTP server.
- **Maintenance windows**: planned work, once or repeating, sends no alerts and does not lower uptime.
- **Status pages and reports**: a public page with what you choose, and uptime figures as CSV or sent to a channel
  each week or month.
- **Alerts** to Telegram, Slack, Mattermost, Discord, Google Chat, Pushover, ntfy, email or a webhook, with incidents,
  rules and reminders. Each client gets a workspace of their own.

The hub `watchet` is a Go binary with SQLite and an embedded Svelte UI, shipped as one Docker image. The agent
`watchet-agent` is a Go binary that connects out to the hub. Watchet is young: see the
[releases](https://github.com/watchet-dev/watchet/releases) and the [changelog](CHANGELOG.md).

## Install

On a Linux machine with Docker and the Compose plugin, run in a terminal:

```sh
curl -fsSL https://github.com/watchet-dev/watchet/releases/latest/download/install-hub.sh | sh
```

It asks how the hub will be opened (a domain over HTTPS, or an address in a private network), starts it and
prints the first admin's password. Then add servers from the UI: each gets a one-line install command for its
agent. The [install guide](docs/install.md) covers the script, the same setup by hand, upgrades, backups and
moving the hub.

## Documentation

- [Install and operate the hub](docs/install.md)
- [Configuration](docs/configuration.md): every setting of the hub and the agent
- [Accounts and sign-in](docs/accounts.md): passwords, sessions and two-factor sign-in
- [API](docs/api.md): tokens for your scripts and [every open route](docs/api-reference.md)
- [AI assistants](docs/mcp.md): ask your hub from Claude Code, Codex and others over MCP
- [Alerting](docs/alerting.md): channels, incidents, rules, muting
- [Sites](docs/sites.md): uptime and certificate checks
- [Heartbeats](docs/heartbeats.md): cron jobs, queues and backup scripts that ping on every run
- [Maintenance windows](docs/maintenance.md): planned work without alerts
- [Status pages and reports](docs/status-pages.md): a public page, uptime as CSV and by schedule
- [Servers](docs/servers.md) and the [agent](docs/agent.md)
- [Error tracking](docs/errors.md): connect a Sentry SDK
- [Database backups](docs/backups.md): setup, retention and restore
- [Roadmap](docs/roadmap.md)

For work on Watchet itself: [CONTRIBUTING.md](CONTRIBUTING.md), the [hub internals](docs/dev/README.md) and the
[design system](DESIGN.md).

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
