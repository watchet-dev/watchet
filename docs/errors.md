# Error tracking

The hub receives errors from applications through the Sentry protocol, so the official Sentry SDKs send to it
unchanged. It groups reports into issues, keeps recent events with their stack traces and alerts on new issues
and regressions. Laravel and browser JavaScript are tested; the DSN dialog also has snippets for Node.js, Python
and Go.

Everyone in the workspace can read issues and events. Creating and configuring projects needs the permission
"Manage error projects"; resolving, ignoring and deleting issues needs "Resolve, ignore and delete issues".

## Connect an application

1. On **Errors**, press **New project**, enter a name and pick the platform.
2. Press **Show DSN** and copy the DSN with the snippet for your platform. A DSN looks like
   `https://PUBLIC_KEY@watchet.example.com/PROJECT_NUMBER` and uses the hub's machine URL.
3. Configure the SDK:
   - **Laravel**: install `sentry/sentry-laravel` 4.x and set `SENTRY_LARAVEL_DSN` in the app's environment.
   - **Browser JavaScript**: call `Sentry.init({ dsn: "…" })`, and list the app's origins in the project's
     **Allowed origins**.
   - To see which release an error came from, set the SDK's `release` option, or `SENTRY_RELEASE` in Laravel. The
     dialog shows how for each SDK; let the build or deploy fill in the version.
4. Press **Send test event**, or trigger an unhandled exception in the app, and open the issue.

The DSN dialog shows no DSN while the hub has no machine URL, or when the machine URL is an IPv6 address, which
Sentry SDKs cannot parse: use a host name or an IPv4 address ([Configuration](configuration.md#addresses)).
An app served over HTTPS needs a hub on HTTPS.

**Allowed origins**, one per line, limits which web pages can send: up to 20 origins such as
`https://app.example.com`. An empty list accepts any origin; server SDKs send no origin at all.

The project's **Settings** tab holds everything else: the **Paused** switch (the hub drops every event while it
is on), intake and storage limits, privacy, alerts, and in the **Danger zone** **Rotate key** (the old DSN stops
working at once) and **Delete project**.

## Issues

An issue is one kind of error: reports are grouped by exception type and stack frames, or by the message when
there is no exception. Deploy paths, bundle hashes and line numbers can change without creating a new issue. An
SDK can set its own `fingerprint` to group differently.

The message also counts when the frames do not say where the error comes from: a PHP error with no frame of your own
code, minified JavaScript functions with names of one or two letters, script files named only by a hash, and scripts
inside a page, whose address is left out. Numbers, IDs, paths and SQL queries in that message are ignored.

On the **Errors** page, **By project** shows how busy each project is: its open issues, the events received in the
last 24 hours as a small chart with their number, when the last event came, and the events stored. The chart
counts whole clock hours, the current one included, and has its own scale in every row, so compare projects by the
number. "No events yet" means that the project has never received one, or that all its issues were gone before the
hub was upgraded to the version with this chart.

Below, the page lists issues across projects; filter by status (Unresolved, Resolved, Ignored), project,
level, environment and release, or search. The **All releases** menu lists the releases the errors came from, the newest
first, with a search. The hub keeps the last 1000 releases of a project within its retention and the last 100 of an
issue; for issues from before the upgrade to the version with this filter it knows the first and last release and those
of the stored events. An issue's page shows its events with the stack trace, request, user, browser,
tags and breadcrumbs, the tag distribution and a chart of events over 24 hours, 7 or 30 days.

- **Resolve now**: the next event reopens the issue as a regression.
- **Resolve in next release**: the issue stays resolved for events without a release and from every release the
  project had already sent errors from, so an older one that still runs somewhere does not reopen it. It reopens on an
  event from a release first seen after that.
- **Ignore**: until you change it, for 1 or 24 hours, for the next 100 events, or a custom time or count.
- **Delete issue**: deletes its events and counts; the project's 24-hour chart and last event stay. If the error
  happens again, it comes back as a new issue.

Select issues in a list to resolve, ignore, reopen or delete them together. When someone fills a project with junk
issues through a public DSN, delete them this way: every deleted issue frees a place under the project's issue limit.
A project at its limit also makes room by itself, see [Limits](#limits).

## Alerts

A new issue and a regression each send a notice to the workspace channels ("New error" and "Error came back").
In the project's **Alerts** settings choose the lowest level that alerts (`error` by default) and, optionally,
the environments that alert. An issue first seen below that level or in another environment alerts once its
first event passes both, for example when an error from staging reaches production. A project sends at most 20
alerts in ten minutes, then one summary and nothing more until the ten minutes are over. Alerts leave out the
error text unless **Error text in alerts** is on.

**Alert on spikes**, off by default, sends "Spike of an error" when one issue gets at least 50 events in an hour and 10
times its hourly average of the 24 hours before. The hub checks every 5 minutes, counting events it did not store too.
The alert resolves when the count falls below that or the issue is resolved, ignored or deleted. An issue sends at most
one such alert in 6 hours, and a project has at most 20 of them open. The level and environments above apply to the issue
as a whole. To turn spikes on for every project, use the **Error spike** rule in **Notifications → Rules**.

Mute a project from the **Mute** menu on its page; see
[Alerting](alerting.md) for channels and rules.

## Privacy

The hub drops cookies, request bodies and every request header except User-Agent, Referer and Content-Type.
In the project's **Privacy** settings:

- **Scrub sensitive data** (on by default) removes query strings from addresses and replaces values under sensitive
  keys, card numbers and bearer tokens with `[Filtered]`. In database errors it hides an SQL statement from its first
  `VALUES`, `SET` or `WHERE` on, and the values of a duplicate or refused row. Email addresses in texts become `<email>`
  unless **Keep user email** is on;
- **User IP address**: shorten (default: IPv4 to /24, IPv6 to /48), keep full or drop;
- **Keep user email** and **Keep extra data**: off by default.

User counts use hashes that are only valid inside the project. Each privacy change is listed under
**Privacy changes**.

## Limits

| What | Default | Settable |
| --- | --- | --- |
| Events per minute per project | 60, bursts up to twice that | 1–600 |
| Events per minute for the whole hub | 600 | no |
| Requests per minute per project, page views reported by browser SDKs included | ten times its events, bursts up to twice that | no |
| Keep events, days | 30 | 1–90 |
| Storage budget per project | 200 MiB | 10–1024 MiB; 1 GiB for the whole hub |
| Most issues per project, in any status | 1000 | 10–10,000 |
| Stored events per issue | the 50 newest, at most 100 an hour | no |
| Error projects per workspace | 5 | by a hub admin |

- A request without an event costs nothing up to 256 KiB decompressed, above it as much as one event.
- Over the rate, the hub answers 429 with `Retry-After`, and SDKs slow down. Events over the per-issue hour still
  count in the issue but are not stored.
- At a full storage budget, new events replace the oldest stored events of their project; issues and their counts
  stay. When the whole hub is full, each project replaces its own oldest events, and an event of a project without
  older ones is counted but not stored. The **Storage** card says when either budget is full.
- At the issue limit, a new kind of error replaces the resolved issue that was seen the longest ago, or, when none is
  resolved, the ignored one. The replaced issue is deleted with its events; if its error happens again, it comes back
  as a new issue with an alert. Open issues are never deleted for this.
- When all issues are open, new kinds of errors go into one shared "Too many issues" issue until issues are resolved,
  ignored, deleted or expire. They send no alerts of their own then; one notice a day says that the limit is reached.
- A request may be up to 1 MiB, 5 MiB decompressed, with gzip or deflate; anything larger gets 413, another
  encoding 415. An envelope holds at most 100 items and 10 events, 1 MiB each; the rest are dropped. A stored
  event is trimmed to 64 KiB.
- A project processes one request at a time and the hub four, each once it has arrived completely, so a slow sender
  does not hold up the others. A project may have 17 requests in work, two of them over 64 KiB compressed. A request
  over these limits, or one that cannot start within two seconds, gets 429 with `Retry-After: 5`.
- The same event ID is accepted once within 24 hours.
- The **Storage** card of a project shows its events, issues and the events it dropped, by reason. "Invalid" also
  counts requests in an encoding the hub does not take.
- The Python SDK compresses with Brotli when the `brotli` package is installed, perhaps by another package, and the hub
  does not take it. Turn gzip on as in the DSN dialog: `_experiments={"transport_compression_algo": "gzip"}`.

Events older than the retention are deleted hourly; an issue keeps its counts after its events expire, and
a project keeps the time of its last event. Deleting a project stops intake at once and removes its data in the
background.

## Supported envelope items

The hub stores `event` items from envelopes and single events sent to the legacy store endpoint. It accepts and
discards security reports. Sessions, transactions, spans, profiles, replays, attachments and feedback are
skipped: Watchet tracks errors, not performance.

Fixtures and live-check steps for the tested SDKs: [test/sdk](../test/sdk/README.md).
