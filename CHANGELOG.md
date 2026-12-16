# Changelog

## Unreleased
- Connect a Telegram chat or group to alerts without a bot of your own: the hub admin sets the hub's bot token in
  Admin → Settings, and anyone who manages channels opens a link to the bot and presses Start. Each hub needs a
  bot of its own; a conflict shows in Admin → Settings and System. See [Telegram channels](docs/alerting.md).
- Every notification channel has a language (English or Russian) and a time zone, by default those of the person
  who adds it. Alert messages are shorter, say what happened, why and since when in that language and zone, and
  the test notification, the summary of collapsed alerts and known delivery errors are translated too.
- A chat that blocked the bot or removed it from the group fails the delivery at once instead of retrying.
- A short Docker hiccup no longer shows every container of a server as down: the agent waits 4 s for the container
  list instead of 2 s, and the hub counts running containers as down only once Docker has been unavailable for the
  `container_down` delay.
- A failed backup maintenance or check alert now says why, and the repository card shows the agent's error and the
  end of the restic log. A developer can resolve these alerts by hand, after entering their password, when the
  server will not run maintenance again.

## v0.1.1
- Security fixes:
  - Login and confirmation attempts are reserved before the password hash runs and charged once it has run, so
    parallel wrong passwords, or a client that disconnects mid-hash, no longer get past the rate limit.
  - A restricted workspace can no longer reach private IPv4 hosts through an IPv4 address embedded in IPv6
    (NAT64, 6to4, Teredo, IPv4-compatible).
  - The agent installer spends the enrollment code before it downloads anything, so another local user can no
    longer read the code from the process list and enroll first. The hub refuses a code sent from another origin
    before spending it, and the script runs only once it is fully downloaded.
  - `backup setup` for SQLite pins its permission changes to the file it checked, so a symlink swapped in or a
    hard link to an outside file is refused. It quotes values taken from dotenv files, joins the agent only to
    allowed groups (others need their name typed), and refuses privileged groups instead of every system group,
    so `www-data` works again.
  - Error ingest bounds JSON normalization and how long a slow request may hold an ingest slot. Values of
    notification channels are masked only in that channel's errors, no longer in every log, audit row and
    response of the hub.
  - One agent can no longer store samples more often than its interval or an unbounded number of mounts.
- Fix a healthy server shown offline after its clock stepped back, and one metrics sample lost on most agent
  restarts.
- Write the pre-migration snapshot atomically: a crash while writing it no longer leaves a partial file that the
  next start takes as the rollback point.
- Keep backup runs of open slots when old runs are pruned, so a slot is not claimed twice and no false
  missed-backup alert opens.
- The agent installer accepts every machine URL the hub issues, tells you to rerun it without `--enroll` when a
  step after enrollment fails, and uses `--ca-file` for enrollment and restic too, not only the WebSocket link.
  It prints one line once the agent runs, instead of the systemd status; a service that does not start shows
  the status and fails the install.
- Uninstall keeps restic on the host and removes the backup secrets; backups are on only after `--backup`, so a
  plain reinstall does not turn them back on. An agent that cannot read its secrets folder runs without backups
  instead of exiting.
- Disabling a workspace owner from the CLI now sends the owner-changed notice, and editing a site's path no
  longer recreates its certificate check.

## v0.1.0
- Publish releases from version tags: the agents, their install script and `SHA256SUMS` as a GitHub release, the
  hub image as `ghcr.io/watchet-dev/watchet-hub`. The hub no longer embeds or serves agents: its install command
  downloads the script of the hub's release from GitHub, and remote agent updates are on for hubs built from a tag.
- Ship the license texts of everything the release contains: the hub serves them at `/licenses.txt`, and
  `watchet-agent licenses` prints those of the agent.
- Page long lists 15 items at a time (containers, disks, servers, sites, certificates, incidents, commands,
  checks, rules, members, invites, sessions and the admin lists). Fix the server Settings tab crashing on open.
  `backup setup` now stops early with the installer command when restic is missing, prints numbered
  ready-to-paste commands with the container's database when it lacks database admin access, and no longer mistakes MySQL for MariaDB.
- Add a workspace Incidents page with state and source filters. Acknowledge incidents there and on site and
  server pages, see an agent's command history and request `agent.info`
  from the server page, and see the hub's internet check and backup storage in Admin → System.
- Add a **Private targets** switch to Admin → Workspaces, so an admin can let a workspace check LAN services
  and sites on the hub's own server without calling the API.
- Fix site checks timing out forever on a host whose HTTP/2 connection went silent: outbound clients now
  ping idle HTTP/2 connections and drop the ones that do not answer.
- Add agent-side encrypted database backups with restic, workspace schedules, retention, archive and
  point-in-time read tokens. See the [database backup guide](docs/backups.md).
- Receive Sentry-compatible Laravel and browser errors, group reports into workspace issues, and alert on new
  issues and regressions. See [Connect a Sentry SDK](docs/errors.md).

- Collect host and Docker metrics from Linux agents, serve live and historical workspace views, and alert on
  offline servers, resource thresholds, and stopped containers. See the [server metrics guide](docs/servers.md).

- Add workspace HTTP monitors with status and keyword checks, confirm retries, uptime and latency history,
  Telegram incident delivery, and TLS certificate monitoring. See the [Sites guide](docs/sites.md).

- Add workspace server identities, one-time agent enrollment, token rotation, and a WebSocket link with
  durable command results. Add command history, the `agent.info` debug endpoint, a systemd installer and
  the [agent guide](docs/agent.md).

- Add alerting: incidents with dedupe, escalation and recovery, rules per kind and per target, Telegram
  channels with an at-least-once outbox, notification history, hub health alerts and a workspace dashboard
  summary. See [docs/alerting.md](docs/alerting.md).
- Guard outbound requests from workspace features against private, metadata and hub addresses; add per-workspace
  limits and `allow_private_targets`.
- Check the hub's network connectivity and pause delivery while offline (`netcheck_targets`).
- Prune old incidents, notifications and audit rows hourly, and purge deleted workspaces when their purge date
  passes.

- Replace first-run setup with `watchet user create-admin` (`make prod-admin`).
- Run the hub with Docker Compose; drop the systemd unit and the Caddy deployment.
- Run two hubs side by side: `make prod` from the last commit of `main`, `make dev` from the folder as it is.
  The local hub without Docker is now `make run`.
- Accept plain `http` origins on private and Tailscale addresses.

## v0.1.0-alpha

- Add the Stage 0 hub with SQLite storage, first-run setup, cookie sessions, workspaces and an audit log.
- Add hub settings, health checks, scheduled self-backups and administration commands.
- Package the hub for Linux amd64 and arm64 with embedded, version-matched Linux agents.
- Add systemd and Compose with Caddy deployment examples.
