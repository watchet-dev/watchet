# Roadmap

Features planned for Watchet, in order of priority. Nothing here is scheduled, and each item is specified before it
is built. Items that already have a design point to the "Later" section of their stage brief. Work the existing
features still need is in [todo.md](todo.md).

## Next

1. **Dumps in external storage.** First S3-compatible storage (AWS, Backblaze B2, Wasabi, Cloudflare R2, Hetzner,
   MinIO and others, and Google Cloud Storage through its S3-compatible mode): a hub bucket, or the client's own
   bucket as an off-site copy ([design](spec/impl/stage-5/00-brief.md#later)). Then SFTP (a storage box, a NAS,
   another server), where too only the hub holds the credentials. With it, an alert when a dump shrinks sharply
   against the previous ones, which catches the empty dump of a broken database.
2. **Webhook, ntfy and email channels.** The `Notifier` interface already accepts them
   ([design](spec/impl/stage-1/00-brief.md#later)). Email goes through SMTP settings the hub admin sets in the
   admin panel; without them an email channel cannot be added, as a channel through the hub's Telegram bot cannot
   without the bot. Emails sent are limited per workspace, set by the admin in the limits dialog with the other
   workspace limits, and per hub.
3. **Chat and push channels.** Slack (Mattermost takes the same format), Discord, Google Chat and Pushover. Each
   takes one HTTP request in its own message format; whether a shared library is worth a dependency is decided in
   the spec. Then "Acknowledge" and "Mute" buttons in Telegram alerts, so an alert can be handled from a phone.
4. **Groups and bulk actions.** Groups (folders) for sites, servers and heartbeat monitors, for example by project
   or client, so a long list can be collapsed or narrowed to one group, and bulk actions on these lists. Sites
   already carry up to ten tags, shown as chips, with no filter on them; whether groups are their own object or
   built on tags is decided before the spec.
5. **TOTP two-factor sign-in.** Optional for every account, hub admins included; a workspace owner can require it
   from the workspace's members (off by default). One secret per user, shown as a QR code and as text, sealed with
   the hub key; ten one-time recovery codes, stored hashed. Sign-in asks for the code after the password, under
   the same throttling, and refuses a code used before. Turning it on or off ends the user's other sessions.
   Dangerous actions keep the password confirmation; only the most dangerous ones also ask for the code. A lost
   phone: a recovery code, then a reset by a hub admin in the admin panel, or for an admin by the hub CLI. The QR
   code needs a small library, chosen in the spec.
6. **Public status pages and SLA reports.** A page per workspace with site status, uptime history and incidents.
   Uptime percentage per site over a period with CSV export, something to hand a client, also sent to a channel
   on a schedule.
7. **Scheduled maintenance windows.** A planned window, once or repeating daily, weekly or monthly, in a time zone
   set on the window (the user's by default), covering the whole workspace or chosen sites, servers, heartbeat
   monitors and groups. During it checks run and incidents open as usual but send nothing; one still open when
   the window ends alerts then. Downtime inside a window does not count against uptime: it has its own color on
   the uptime bars and its own line in SLA reports, and status pages announce upcoming windows. "Start now for N
   minutes" and "End now" cover unplanned work; later a deploy script opens one through the public API. Today
   there is only a manual mute per object, which counts downtime as usual.
8. **DNS record check.** Resolve a name and compare the answer with the expected records.
9. **Temperatures.** The agent reads `/sys/class/hwmon` (CPU, disks, fans); a chart and a threshold alert. Useful
   on a Raspberry Pi, which throttles when hot.
10. **`error_spike` alert.** An alert when an issue's hourly count jumps
    ([design](spec/impl/stage-4/00-brief.md#later)).
11. **Issue filter by release.** `GET /issues` takes project, status, level, environment and a search; add the
    release, which events already store. The DSN dialog shows how to set `release` in the SDK, since an app that
    sends none leaves the filter nothing to match.
12. **Per-target SSL threshold.** Warning days set per certificate instead of per workspace.
13. **JSON and API assertions.** The HTTP check extended with JSONPath, header and body conditions.
14. **Setup wizard.** First-run steps "Notification channel" and "First site" after the first admin signs in;
    today the overview checklist stands in.
15. **Per-container history.** CPU and memory history per Docker container
    ([design](spec/impl/stage-3/00-brief.md#later)). Off by default: a per-server setting next to Docker
    monitoring, also offered when a server is added. The agent already sends these values, so turning it on needs
    no reinstall.
16. **Docker install of the agent.** `docker run` with `/proc` and `/sys` read-only and `--pid=host`, as the
    secondary way ([design](spec/impl/stage-3/00-brief.md#later)).
17. **Hub-wide ingest counters in the UI.** Accepted, dropped, rate-limited and rejected events; today only on the
    Prometheus endpoint.
18. **Error project cards: 24 h sparkline and last event.** Needs a per-project histogram route and a last-event
    field.
19. **"browser" in the issue tag distribution.** Events store the browser context, but the tag distribution does
    not show it.
20. **Backup maintenance settings in the UI.** The maintenance schedule (Sundays at 04:00 UTC) and the share of a
    repository each check reads (5%) are fixed in the hub; the storage reserve is `WATCHET_BACKUP_MIN_FREE_GB`.
21. **Checks from agents.** Agents run outbound checks behind the same egress guard as the hub:
    - *Second opinion.* Before a site goes down, a checkpoint in another network rechecks it, so a problem on the
      hub's own route does not page anyone. Hub checkpoints are servers the hub admin marks, each serving every
      workspace or chosen ones. A checkpoint sees the address and request headers of every site it checks, so
      only servers of workspaces the admin owns can be hub checkpoints, and a workspace uses them only once it
      turns on a setting that is off by default. Otherwise a workspace uses the servers its managers marked
      themselves, skipping a server with the site's own IP. With several checkpoints the site goes down only when
      none reaches it; when only some fail, it gets a warning and no incident. Without a checkpoint the check works
      as today.
    - *Checks from inside a private network.* The agent runs HTTP or TCP checks against services the hub cannot
      reach (internal admin panels, VPN-only or Docker-network services) and reports the result.
22. **Public API with tokens.** The UI API opened to scripts, with per-user tokens and documentation.

## When needed

Built once there is a reason for them.

- **More tested SDKs.** The DSN dialog has Node.js, Python and Go snippets; fixtures and live checks exist only for
  Laravel and the browser. Once users outside PHP appear.
- **DSN in the envelope header** for SDK tunnels ([design](spec/impl/stage-4/00-brief.md#later)). Once someone
  asks for tunnels.
- **zstd for stored events.** Measure first how much space events take on a busy hub. New events are compressed
  and old ones age out with retention, so no migration rewrites them.
- **Live updates over SSE** instead of polling.

## Much later

- **More backup storage.** An append-only restic REST server, Azure Blob, and a long-term archive copy in cold
  storage (Glacier, Deep Archive); cold storage suits only such copies, since restic reads its repository on
  every backup, check and restore.
- **Config import and export.** Move a hub's setup to another hub, or import it from Uptime Kuma. Needs the public
  API.
- **Deploy markers.** Deploys recorded on site and error timelines, to see whether a deploy broke something; pairs
  with the release filter. Needs the public API.
- **Push notifications through a PWA.** Web push to a phone from the installed web app, instead of a native app.
  Needs HTTPS on the hub and a service worker.
- **MCP server.** Lets AI assistants query Watchet and act on it: "which sites were down this week", "mute
  server X for an hour". Needs the public API.
- **SQLite backups for release-based deploys.** Deployer, Capistrano and Envoyer keep the SQLite database in
  `shared/` next to the `current` symlink, outside the project that backup setup now requires it to be in, so
  setup skips it. Supporting it means widening that check safely; not a priority, it adds complexity and risk.

## Not planned

A Prometheus export of the monitored data, S.M.A.R.T., per-process metrics, database and protocol monitors,
MongoDB backups, SMS and phone calls, Microsoft Teams, Matrix and Gotify channels, OIDC/SSO, on-call schedules,
anomaly detection, GPU metrics, logs, browser checks, APM, session crash counts, a native mobile app, agents for
macOS, Windows and FreeBSD, an AI assistant. See also the [non-goals](architecture.md#non-goals).
