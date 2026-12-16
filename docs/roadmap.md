# Roadmap

Features planned for Watchet, the most useful for the least work first. Nothing here is scheduled, and each item
is specified before it is built. Items that already have a design point to the "Later" section of their stage
brief. Work the existing features still need is in [todo.md](todo.md).

## Next

1. **Heartbeat and cron monitors.** A job calls a Watchet URL on each run; a missed call opens an incident. Reuses
   the site state machine. Covers cron jobs, queues and external backup scripts.
2. **Webhook, ntfy and email channels.** The `Notifier` interface already accepts them
   ([design](spec/impl/stage-1/00-brief.md#later)).
3. **TCP port check.** Connect to `host:port`, for databases, SMTP, SSH.
4. **Chat and push channels.** Discord, Slack, Teams, Pushover, Gotify, Matrix, ideally through one shared library.
5. **Domain expiry through RDAP.** One lookup a day per domain, an alert before the registration lapses
   ([design](spec/impl/stage-2/00-brief.md#later)).
6. **TOTP two-factor sign-in.** Mandatory for hub admins once built.
7. **Issue filter by release.** `GET /issues` takes project, status, level, environment and a search; add the
   release.
8. **Second-opinion confirmation.** Before a site goes down, recheck it from one of the agents, so a network blip
   at the hub does not page anyone.
9. **Public status pages.** A page per workspace with site status, uptime history and incidents.
10. **Per-container history.** CPU, memory and network history per Docker container
    ([design](spec/impl/stage-3/00-brief.md#later)).
11. **Dumps in S3-compatible storage.** A hub bucket, or the client's own bucket as an off-site copy
    ([design](spec/impl/stage-5/00-brief.md#later)).
12. **Scheduled maintenance windows.** A planned, optionally repeating window when checks run but no alerts fire
    and uptime does not count downtime. Today there is only a manual mute per object.
13. **Monthly SLA and uptime reports.** Uptime percentage per site over a period, CSV export, something to hand a
    client.
14. **Ping (ICMP).** Reachability of devices without a web server (router, NAS, VPN gateway); tells a dead app
    from a dead host. Needs `CAP_NET_RAW`.
15. **DNS record check.** Resolve a name and compare the answer with the expected records.
16. **JSON and API assertions.** The HTTP check extended with JSONPath, header and body conditions.
17. **Public API with tokens.** The UI API opened to scripts, with per-user tokens and documentation.
18. **Temperatures.** The agent reads `/sys/class/hwmon` (CPU, disks, fans); a chart and a threshold alert. Useful
    on a Raspberry Pi, which throttles when hot.
19. **Setup wizard.** First-run steps "Notification channel" and "First site" after the first admin signs in;
    today the overview checklist stands in.
20. **`error_spike` alert.** An alert when an issue's hourly count jumps
    ([design](spec/impl/stage-4/00-brief.md#later)).
21. **Error project cards: 24 h sparkline and last event.** Needs a per-project histogram route and a last-event
    field.
22. **Docker install of the agent.** `docker run` with `/proc` and `/sys` read-only and `--pid=host`, as the
    secondary way ([design](spec/impl/stage-3/00-brief.md#later)).
23. **Bulk actions on the sites list.**
24. **More tested SDKs.** The DSN dialog has Node.js, Python and Go snippets; fixtures and live checks exist only
    for Laravel and the browser.
25. **Hub-wide ingest counters in the UI.** Accepted, dropped, rate-limited and rejected events; today only on the
    Prometheus endpoint.
26. **Per-target SSL threshold.** Warning days set per certificate instead of per workspace.
27. **Checks from inside a private network.** The agent runs HTTP or TCP checks against services the hub cannot
    reach (internal admin panels, VPN-only or Docker-network services) and reports the result.
28. **Session crash counts** per project and release ([design](spec/impl/stage-4/00-brief.md#later)).
29. **"browser" in the issue tag distribution.** Events store the browser context, but the tag distribution does
    not show it.
30. **Backup maintenance settings in the UI.** The maintenance schedule (Sundays at 04:00) and the share of a
    repository each check reads (5%) are fixed in the hub; the storage reserve is `WATCHET_BACKUP_MIN_FREE_GB`.
31. **DSN in the envelope header** for SDK tunnels ([design](spec/impl/stage-4/00-brief.md#later)).
32. **zstd for stored events.**
33. **Live updates over SSE** instead of polling.

## Much later

- **Push notifications through a PWA.** Web push to a phone from the installed web app, instead of a native app.
  Needs HTTPS on the hub and a service worker.
- **MCP server.** Lets AI assistants query Watchet and act on it: "which sites were down this week", "mute
  server X for an hour". Needs the public API.
- **SQLite backups for release-based deploys.** Deployer, Capistrano and Envoyer keep the SQLite database in
  `shared/` next to the `current` symlink, outside the project that backup setup now requires it to be in, so
  setup skips it. Supporting it means widening that check safely; not a priority, it adds complexity and risk.

## Not planned

A Prometheus export of the monitored data, S.M.A.R.T., per-process metrics, database and protocol monitors,
MongoDB backups, SMS and phone calls, OIDC/SSO, on-call schedules, anomaly detection, GPU metrics, logs, browser
checks, APM, a native mobile app, agents for macOS, Windows and FreeBSD, an AI assistant. See also the
[non-goals](architecture.md#non-goals).
