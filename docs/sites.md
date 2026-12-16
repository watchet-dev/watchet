# Sites

Sites monitors HTTP and HTTPS URLs from the hub. Workspace members can read monitor status, check history and
dashboard summaries. Workspace developers can create monitors, edit them, pause or resume them, and request a
check. The backend exposes this functionality through the [Sites HTTP API](spec/impl/stage-2/03-api.md).

## Create a monitor

1. Pick an HTTP or HTTPS URL the hub can reach. The default check sends GET every 60 seconds, waits up to
   10 seconds and accepts HTTP status 200 through 399.
2. Set the expected status codes if the endpoint has a specific health response. Use a single code, a range
   such as `200-299`, or a comma-separated list such as `200,204,300-399`. Add a keyword for a case-sensitive
   body check or choose the absence of that keyword as the success condition. HEAD checks have no body.
3. Use the draft test to inspect one result before saving. Send POST to the workspace's `sites/test` endpoint
   with the same configuration. Supplying an existing `site_id` lets a draft use saved values for masked headers.
4. Configure a default Telegram channel in the workspace to receive incidents. See the
   [alerting guide](alerting.md) for routing rules and delivery.

Use the workspace's **Allow private targets** setting for a LAN service or a site on the hub's own server. A
hub administrator changes it under **Admin → Workspaces → Private targets** and confirms with a password (the
workspace limits endpoint). Each connection and redirect still goes through
the egress policy, including checks for hub and metadata addresses. Header values are encrypted in SQLite.
The API displays each saved value as `••••`. In a PATCH request, include that same marker to retain the value
for its header name. Supplying a headers object replaces the set of names.

## How checks run

With `follow_redirects` enabled, a check follows up to five redirects within the original timeout. A 303
changes the method to GET. A 301 or 302 changes POST to GET. A 307 or 308 preserves the
method and body for the same origin. The check refuses to resend a body to a different origin, drops custom
headers after crossing origins, and rejects HTTPS-to-HTTP redirects. With redirects disabled, the 3xx status
is evaluated as the final response.

The check evaluates transport errors first, then the expected status, then the keyword. Keyword matching
reads only the first 1 MiB of decoded response data. Checks without a keyword close the body unread.
Results expose normalized errors such as `timeout`, `status 503` or `keyword missing`.

## Status and history

New and resumed monitors begin at `unknown`. A successful check changes the status to `up`. A failed scheduled
check below the failure threshold gets one confirm retry after five seconds. Two consecutive counted failures
by default change the status to `down` and open a `site_down` incident. A successful check resolves it. If you
set a latency threshold, three consecutive slow successes change the status to `degraded`. Delivery for
`site_degraded` incidents is off by default. A success within the threshold returns the site to `up`.

Failed probes during a hub connectivity outage appear as checks with trigger `not_counted` and error
`hub offline`. They leave the monitor state and incidents unchanged. Pausing stops scheduled checks and
resolves open site incidents. Deleting a site removes its check history and resolves its incidents.

The uptime endpoints show fractions from 0 to 1 across hour-aligned windows, with daily bars in UTC. Known
uptime comes from status history while a counted check still covers the time interval. Each counted check
covers two times its recorded interval. Paused time and coverage gaps are excluded. A window with no known
time has a null uptime value. A daily bar is partial when known coverage is below half of its unpaused time.

Raw checks are retained for seven days by default (`retention_checks_d`). Hourly summaries and status history
default to 365 days (`retention_checks_1h_d`). The hourly job maintains rollups and retention. The 1-hour and
24-hour latency routes use raw checks. The 7-day route uses 10-minute averages, and the 30-day and 90-day routes
use hourly averages.
Reads compute at most the current hour and the two newest closed hours live. Earlier hours without rollup
rows count as unknown.

## Certificate targets

A verified HTTPS monitor links to a target for its host and port by default. Several sites with the same
workspace, host and port share the target. You can also configure a standalone target using the workspace SSL
endpoint. An automatic target is removed when its last site unlinks. Editing a site's path or query keeps its
target, incidents, and history. Changing the host or port moves the site to another target. Standalone targets
remain until a developer deletes them. Redirect destinations are not checked automatically: add them as standalone targets.

Enabled certificate targets run every 12 hours. An automatic target runs while at least one linked site is
active. The SSL check-now endpoint also works for an enabled target whose linked sites are paused. Certificate
checks verify the chain, validity dates, and hostname. They open `ssl_expiry` at the configured warning and
critical thresholds (`ssl_warn_d` and `ssl_crit_d`, defaulting to 14 and 3 days), `ssl_invalid` on a verification
failure, and `ssl_unreachable` after two consecutive connection failures for a standalone target.

HTTPS uptime checks verify the server certificate and hostname by default. The per-site `tls_skip_verify`
option permits an unverified HTTPS uptime check. It cannot be combined with certificate monitoring.

## Operating the scheduler

`WATCHET_CHECKS_CONCURRENCY` controls the shared worker pool for scheduled checks, check-now and draft tests.
The default is 8 and the valid range is 1–64. Site checks default to a quota of 20 per workspace, with a
separate quota of 20 standalone certificate targets. The hub administrator can change both in workspace limits.

The `checks` health component tracks scheduled-site progress. The metrics endpoint reports check outcomes,
dropped results, the number of in-flight checks and scheduler start drift. The owner can run the one-hour Pi
profile and seeded rollup benchmark using the commands in the [Stage 2 evidence](evidence/stage-2.md).
