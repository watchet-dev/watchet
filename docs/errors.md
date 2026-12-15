# Connect a Sentry SDK

Create an error project in the workspace and use its DSN from the project response. Workspace developers can
create, change, pause and delete projects. Workspace members can read projects, issues, event details and
histograms. The workspace API is documented in the [error tracking API catalog](spec/impl/stage-4/03-api.md).

A DSN has the form `https://PUBLIC_KEY@errors.example/PROJECT_NUMBER`. The effective machine URL supplies the
scheme, host and optional port. Configure a hostname or an IPv4 address to use a Sentry SDK. The SDK DSN parsers
reject IPv6 literals, so Watchet returns a null DSN for such a machine URL or if it has no valid origin. SDKs in
an HTTPS page need an HTTPS hub. [Hub address settings](install.md)

## Laravel and browser JavaScript

- Install `sentry/sentry-laravel` 4.x and set `SENTRY_LARAVEL_DSN` to the project DSN in Laravel's environment.
  With the Laravel integration configured, trigger an unhandled exception. Open the issue and its event detail
  to see the normalized stack. [Laravel fixture and live-check steps](../test/sdk/README.md#laravel)
- Initialize the browser SDK with `Sentry.init({ dsn: "https://PUBLIC_KEY@errors.example/PROJECT_NUMBER" })`.
  Set the project's `allowed_origins` to the browser app origins that can post. An empty list allows any origin
  and server SDKs generally omit the Origin header. Origins use HTTP(S), a host and optional port. Use at most
  20 distinct origins, each up to 255 bytes. Watchet lowercases them and removes default ports.
  [Browser fixture and live-check steps](../test/sdk/README.md#browser)

The browser and Laravel SDKs post `event` envelope items. The legacy store endpoint accepts a single JSON event.
The security endpoint acknowledges authenticated requests and discards report bodies. Session, transaction,
span, profile, replay, attachment, feedback and other item types are skipped. Rotate the public key if a sender
should lose access, then replace the DSN in the applications that should keep sending. Pausing a project refuses
new ingest and keeps its history. Developers can send a synthetic error through the test-event route up to
10 times per minute per user.

## Ingest and storage limits

| Limit | What happens at the limit |
| --- | --- |
| 1 MiB HTTP body, 5 MiB after decoding | The entire request receives HTTP 413. Supported encodings are identity, gzip and deflate. Other encodings receive HTTP 415. A broken stream receives HTTP 400. |
| 64 KiB per header line, 1 MiB per item, 100 items and 10 events per envelope | An invalid envelope header receives HTTP 400. An invalid item header stops dispatch. Oversized or invalid event items and events after the tenth are dropped. Watchet verifies the entire transport before recording any accepted event. |
| One active request and 16 waiters per project, four active requests hub-wide | Slots wait up to two seconds each. A full queue or expired wait receives HTTP 429 with `Retry-After: 5`. The body has a ten-second read window after admission. |
| 60 events per minute per project by default, configurable from 1 to 600 | The burst is twice the configured rate. The hub shares 600 events per minute with a burst of 600. A request without a token receives HTTP 429 with `Retry-After`. An extra event without a token is dropped from its envelope. |
| 64 KiB normalized JSON per stored event | Watchet trims context before compression and stores a minimal event when further trimming is necessary. [Field and trimming limits](spec/impl/stage-4/01-design.md#normalization-errtrack) |
| 50 newest events per issue and 100 stored per issue per receipt hour | Later events in that hour still update issue counts and histograms. Storage resumes in the next hour. |
| 1000 ordinary issues per project by default, configurable from 10 to 10,000 | New groups above the cap share a **Too many issues** issue. Existing groups continue to receive events. |
| 200 MiB stored event data per project by default, configurable from 10 to 1024 MiB, and 1 GiB hub-wide | New events still update issue counts when they would exceed a budget. Lowering an issue or storage cap keeps existing records. Disk-low and writer-backlog refusals receive HTTP 429. |
| Five live projects per workspace by default | A workspace at quota gets HTTP 409 when creating a project. Deleting a project frees its quota and immediately disables its DSN. |

Valid events are deduplicated by the event ID within the project. The receipt ledger keeps IDs for 24 hours.
Issue aggregates retain up to ten environments and 1000 distinct users. Issue and event lists use cursor paging
with up to 200 items per page. An issue histogram has one-hour buckets and covers 1 to 720 hours.

## Privacy, grouping and alerts

The default scrubber filters values under sensitive keys, Luhn-valid card numbers, bearer tokens and URL queries
and fragments. Watchet drops cookies, HTTP bodies and most request headers on every project. It keeps only
User-Agent, Referer and Content-Type. By default it removes user email, truncates user IP addresses to IPv4 /24
or IPv6 /48, and omits `extra`. Project settings control whether to keep email or extra fields and whether to
truncate, keep or drop IPs. User counts use hashes scoped to the project. The scrub toggle controls sensitive
keys and strings. Request filtering and the email and IP settings still apply when scrubbing is off.

Watchet groups reports by exception type and normalized frames, or by the message template when there is no
exception. Deployment paths, bundle hashes and frame line numbers can vary without creating a new group. Send a
`fingerprint` array of up to ten components to override grouping. A component of `{{ default }}` inserts the
normal grouping components.

New issues are unresolved. Resolving an issue lets the next current event reopen it as a regression. For
**Resolve in next release**, the issue stays resolved for the same release or an event without a release. A late
event from before resolution also leaves it resolved. Ignored issues can stay ignored indefinitely, or return
to unresolved after an elapsed time or a count of new events.

New issues and regressions can send point alerts through the workspace channels. The default threshold is
`error`. Configure a level, up to ten alert environments of 1–64 bytes, a mute time or an alert rule override
for the project. Alerts omit message and exception values by default and mask sensitive contact values in the
reason. A project can send 20 eligible alerts in a fixed ten-minute window, then one summary. More eligible
alerts in that window send no additional messages. [Alert rules and Telegram delivery](alerting.md)

## Retention and deletion

Projects retain events for 30 days by default. Select 1 to 90 days. The hourly job uses hub receipt time and
prunes expired events, old histogram buckets and issues past retention. Issues can keep their aggregate counts
after original events expire. Deleting an issue also clears its stored events and counts. A later matching event
can open a new issue. Deleting a project hides its issues and disables ingest immediately. The hourly job
purges its stored rows in batches, and workspace purge removes its remaining projects.
