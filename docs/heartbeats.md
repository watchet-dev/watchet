# Heartbeats

A heartbeat watches a job that runs on its own: a cron job, a queue worker, a backup script. The job calls the
heartbeat's ping URL on every run. When a ping does not come in time, or the job reports a failure, the
heartbeat goes down and opens an incident; the next successful ping resolves it. The requirements are in the
[Stage 10 spec](spec/impl/stage-10/00-heartbeats.md).

Every workspace member sees the **Heartbeats** section. Creating, editing, pausing, muting and deleting
heartbeats, seeing their ping URLs and regenerating them need the `heartbeats.manage` permission, which a
workspace owner grants like the other keys.

## Create a heartbeat

1. Open **Heartbeats** and choose **Add heartbeat**.
2. Name it after the job, for example "Nightly database backup".
3. Pick the schedule:
   - **Every** a period, from one minute to 31 days. The next ping is due one period after the last successful
     one.
   - **Cron** a five-field expression (minute, hour, day of month, month, day of week) in a time zone. The form
     lists the next three runs. The next ping is due at the first occurrence after the last successful one. A run
     that starts up to a minute early, because the job's clock is ahead, counts for its occurrence. When an autumn
     clock change repeats an hour, a job with a fixed hour is expected once in it, as cron daemons run it.
4. Set the grace: how late a ping may be before the heartbeat goes down, also one minute to 31 days. Give it
   the job's usual run time plus some slack.
5. Save. The heartbeat's page shows its ping URL with copy buttons.

A new heartbeat waits for its first ping and checks nothing until then, so it never alerts before the job is
set up. The workspace holds at most 20 heartbeats unless a hub admin raises the limit under
**Admin → Workspaces**.

## Ping URLs

The ping URL is `<machine URL>/ping/<token>`, on the origin agents use (`WATCHET_MACHINE_URL`, or the public URL
when none is set). Each URL accepts GET, POST and HEAD and needs no sign-in:

| URL | Reports |
|---|---|
| `/ping/<token>` | the run succeeded |
| `/ping/<token>/start` | a run started; the next success or failure measures its duration |
| `/ping/<token>/fail` | the run failed; the heartbeat goes down at once |

An accepted ping answers `200 OK`. An unknown token, a deleted heartbeat and a suspended workspace all answer
`404`, so a URL tells nothing to someone who guesses it. The body of a success or a failure (up to 64 KiB) is
kept as a 500-byte excerpt, shown in the ping log and, for a failure, in the incident: send the end of the
job's output there.

Treat the URL as a secret. **Regenerate URL** on the heartbeat's page, confirmed with your password, makes a new
one; the old one stops working at once.

### Run ids and retries

Add `?rid=<id>` (1–64 letters, digits, `.`, `_` or `-`) to tell runs apart. A ping whose kind and run id the
heartbeat already has changes nothing, so `curl --retry` and similar retries never count twice. Without a run
id, a ping of the same kind within 15 seconds of the previous one is taken as a retry.

Each client IP may send 600 pings a minute and each URL 60 a minute; past that the hub answers `429` with
`Retry-After`.

## Examples

### Laravel scheduler

Laravel's scheduled tasks can ping a URL before and after they run (Guzzle ships with Laravel):

```php
use Illuminate\Support\Facades\Schedule;

$ping = 'https://watchet.example.com/ping/abcdefghijklmnopqrstuvwxyz234567';

Schedule::command('backup:run')
    ->dailyAt('03:00')
    ->pingBefore("$ping/start")
    ->pingOnSuccess($ping)
    ->pingOnFailure("$ping/fail");
```

`->thenPing($ping)` pings after every run whether it succeeded or not; use it only when the job reports its own
failures some other way.

### Crontab

```cron
0 3 * * * /usr/local/bin/nightly-job && curl -fsS -m 10 --retry 5 -o /dev/null https://watchet.example.com/ping/abcdefghijklmnopqrstuvwxyz234567
```

`-fsS` keeps curl quiet but prints errors, `-m 10` stops a hung request, `--retry 5` rides out a short outage.

### Backup script

```sh
#!/bin/sh
url=https://watchet.example.com/ping/abcdefghijklmnopqrstuvwxyz234567
rid=$(date +%s)
report() { curl -fsS -m 10 --retry 5 -o /dev/null "$@"; }

report "$url/start?rid=$rid"
if out=$(/usr/local/bin/backup 2>&1); then
    report "$url?rid=$rid"
else
    printf '%s\n' "$out" | tail -c 500 | report --data-binary @- "$url/fail?rid=$rid"
fi
```

## When a heartbeat goes down

| Reason in the incident | Cause |
|---|---|
| `missed: no ping by YYYY-MM-DD HH:MM UTC` | no success by that due time plus the grace |
| `run did not finish` | a run sent `/start` and no success or failure came within the grace |
| `failure reported` | the job called `/fail`, followed by the body excerpt when it sent one |

The incident's alert kind is `heartbeat_down` (critical, on by default) and follows the workspace's alert rules
like a site's ([alerting guide](alerting.md)). A failure while the heartbeat is already down updates the open
incident instead of opening a second one. Notifications word these reasons in the recipient's language
(English or Russian) and show the due time in their time zone.

When the hub restarts, every heartbeat gets its grace again, at most one hour, before a missed deadline counts, so
a job that pinged while the hub was down has time to ping once more.

## Pause, mute and delete

- **Pause** resolves the open incident and stops all checks. Pings are still recorded. **Resume** starts the
  schedule again from that moment.
- **Mute** keeps checking and recording incidents but sends no notifications until the chosen time.
- **Delete** stops the URL, deletes the history and resolves the open incidents.

A suspended workspace drops its pings; when it is active again, every heartbeat starts its schedule anew.

## Groups

Heartbeats go into the workspace's groups, shared with sites, certificates and servers: the **Group** field of the
heartbeat's form sets one. The list then shows a section per group and a **Group** filter, as described in
[Groups and bulk actions](sites.md#groups-and-bulk-actions). With `heartbeats.manage`, checkboxes select
heartbeats for the bar at the bottom, which moves, pauses, resumes, mutes, unmutes or deletes them all at once.

## History

The ping log keeps pings for `retention_checks_d` days, at most the newest 10 000 of each heartbeat, and status
changes for `retention_checks_1h_d` days (Admin → Settings). When the hub's disk is nearly full, new pings replace
the oldest ones instead of adding to the log. Uptime is the share of time a heartbeat was up while it was up or down
over the last 24 hours, 7 and 30 days; time waiting for a first ping, paused, or down inside a
[maintenance window](maintenance.md) does not count.

## Proxy

When the machine URL has a host of its own behind a reverse proxy, pass `/ping/*` to the hub there, as
`test/proxy/Caddyfile.split` does.
