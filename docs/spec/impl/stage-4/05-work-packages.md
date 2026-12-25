# Stage 4: Work packages

Execute in order. Each package: write the listed tests first and see them fail, implement, run its check, make
one commit, report (format in [00-brief.md](00-brief.md#report-format)). After each package append the IDs it
finished to `IMPLEMENTED` in the `Makefile` one by one (not prefixes: several areas span packages), so `make trace`
enforces them from then on.

---

## WP-01 Setup, migration, stores

**Creates:** `docs/evidence/stage-4.md`; `Makefile` target `acceptance-stage4`;
`internal/hub/db/migrations/0009_errors.sql`; golden schema; upgrade fixture from a Stage 3 DB; the schema-version
bump in the existing migration tests; `internal/hub/errtrack/store.go` with the store functions for every new
table; `errtrack.RegisterSecrets` called from `app.RegisterSecrets` and the `error_projects` quota column.
**IDs:** S4-DB-0…4, S4-DB-6.
**Tests first:** upgrade fixture; one test per constraint; cross-workspace store reads; the architecture test for
table writers; a sealed `user_hash_key` opens only with its row id; the key CLI's status and rotation with an
error project present.
**Check:** `go test -race ./internal/hub/db/... ./internal/hub/errtrack/...`, `make lint`, `make trace`.

## WP-02 Router additions and fixtures

**Creates:** `httpx.RawBody()`, `httpx.CORS()` and the matching text in the Stage 0 API conventions
(`impl/stage-0/03-api.md`); `tools/sentrycapture`; `test/sdk/laravel/`, `test/sdk/browser/` and their README; the
captured fixtures with their README (`expected.json` and `fingerprint.txt` are filled in WP-05 and WP-06, once the
normalizer and the grouping exist; until then the fixtures hold only `request.json` and `body.bin`). **IDs:** S4-HTTP-1,
S4-HTTP-2. **Tests first:** the cases of `S4-HTTP-1` and `S4-HTTP-2`; the capture tool saves a request with the key
replaced; every existing router test unchanged and green. **Check:** `go test -race ./internal/hub/httpx/...
./tools/sentrycapture/...`, `make lint`, `make trace`. **Note:** running the SDK apps pulls the official `php`,
`composer` images; if the pull or a build needs the owner (heavy commands rule), give the exact command and continue
with the next package while waiting.

## WP-03 Ingest routes

**Creates:** routes 113–115 with their options, the machine authenticator `sentry` (key parsing, project lookup,
paused, origin, slots, buckets), the handler's decoding and limits, the responses, the in-memory drop counters and
the `errors_drop_flush` job; a stub processing step that parses nothing yet.
**IDs:** S4-ING-1…8, S4-STO-6, S4-API-1.
**Tests first (fake clock):** each auth source and their precedence; a key in two sources; scheme case; quoted
values; 401 and each 403 case with identical bodies; `{pid}` with a leading zero, 11 digits, letters; paused →
429; origin rules with default ports and `null`; the second request of one project waits and is served, the 17th
waiting gets 429, a wait over 2 s gets 429, a request of another project is served meanwhile; bucket refill and
`Retry-After` rounding; a bucket rebuilt after a rate change; each encoding, `br` and a list → 415; 5 MiB + 1
decoded → 413 and nothing written; early 413 on `Content-Length`; refusals counted in memory and flushed once per
minute.
**Check:** `go test -race ./internal/hub/errtrack/... ./internal/hub/httpx/...`, `make trace`.

## WP-04 Envelope parser

**Creates:** the streaming parser, the item dispatch, the store and security adapters, the per-event token charge.
**IDs:** S4-ENV-1…7, S4-ING-9, S4-2.
**Tests first:** header cases (empty body, not JSON, over 64 KiB); items with and without `length`; multi-item;
empty lines; a byte other than `\n` after a payload; truncated payload → 400; bad item header stops parsing; an
invalid event payload among good ones; 1 MiB + 1 payload with and without `length`; item 101 and event item 11;
every listed type and an unknown one skipped; the `TotalAlloc` bound of `S4-2`; the tail cases of `S4-ENV-7`
(oversized tail, truncated gzip, a chunked body over 1 MiB → 413); the second event item without a token is
dropped while the first is stored and the answer is 200; route 114 with a valid and an invalid body; route 115 reads no
body; each captured fixture parses.
**Check:** `go test -race ./internal/hub/errtrack/...`, `make trace`.

## WP-05 Normalizer and scrubber

**Creates:** the normalized event type, the normalizer, the scrubber with the user hash, title and culprit, the
size trimming and gzip; `expected.json` for every fixture.
**IDs:** S4-NRM-1…8, S4-SCR-1…7.
**Tests first:** each field rule at and over its limit; invalid UTF-8; tags as map and as pairs; legacy and list
exception forms; 6 chained exceptions; 60 frames; timestamps (string, number, missing, too old, ahead);
`event_id` forms; message sources; the worst-case event trimmed under 64 KiB in the listed order; each sensitive
key at depth; Luhn-valid and Luhn-invalid numbers, with spaces and dashes; `Bearer`; URL queries; never-stored
headers and request fields; each `ip_mode` with IPv4 and IPv6 and `{{auto}}`; `keep_email`; `scrub_enabled` off;
the hash is the same for one user across events and differs across projects; the golden `expected.json` of every
fixture.
**Check:** `go test -race ./internal/hub/errtrack/...`, `make trace`.

## WP-06 Grouping

**Creates:** frame and message normalization, components, the fingerprint; `fingerprint.txt` for every fixture.
**IDs:** S4-GRP-1…4 (S4-GRP-5…8 came later, 2026-12-25).
**Tests first:** each frame rule (URL, `webpack://`, `app:///`, `releases/…`, the roots, `@version`, the bundle
hash cases including `app-settings.js`, Windows separators); each function rule; each message rule in order; a
custom fingerprint with and without `{{ default }}`; no in-app frames; no frames; message only; nothing; the
derived variants of `S4-GRP-4`.
**Check:** `go test -race ./internal/hub/errtrack/...`, `make trace`.

## WP-07 Issue transaction

**Creates:** the envelope transaction: project re-check, dedupe, issue upsert with the fallback issue, lifecycle,
aggregates, flood guard, budgets, insert and trim, drop counters; the processing step of WP-03 wired to it.
**IDs:** S4-ING-10, S4-ING-11, S4-ISS-1…7 (S4-ISS-9 came later, 2026-12-25), S4-STO-1…5, S4-STO-7, S4-DB-5, S4-3.
**Tests first (fake clock):** a busy and a disk-low writer and a write timing out in the queue → 429 with their
`Retry-After`; a privacy PATCH between normalization and the transaction (`S4-ISS-7`); caps lowered below usage
(`S4-STO-7`); the fallback issue not counted toward `max_issues`, and a deleted ordinary issue freeing its place; rotation and pause
between the authenticator and the transaction; a duplicate in the
ledger and one only in `error_events`; the same event id in two projects; the fallback issue at the cap and over
it; each resolved rule (late, release kept, no release, other release, plain); ignore by time and by count;
aggregates including level order, ten environments, the user cap; the 100th and 101st event of an hour; the
project and the hub-wide budget; never more than 50 events after a commit and `stored_bytes` equal to the sum of
sizes after random sequences; the side-table bounds of `S4-DB-5`.
**Check:** `go test -race ./internal/hub/errtrack/...`, `make trace`.

## WP-08 Alerts

**Creates:** the source and its resolver, the two kinds, the filters, the emission, the digest guard, the
`Reason` format.
**IDs:** S4-ALR-1…7.
**Tests first:** level and environment filters; a filtered event does not count toward the digest; the 20th, 21st
(summary) and 22nd emission of a window, and a new window after 10 minutes; mixed kinds with one kind disabled for
the project and a muted project (not counted); severity for `fatal`; `Reason` with and
without culprit, environment, release, and with `alert_include_message`; the outbound filter on an e-mail, an IP
and a card number in each part; a canary in the exception value never
reaches `Reason` with the default; a rule override disabling `error_new_issue` for one project; mute through
`muted_until_ms`; a suspended workspace records nothing (engine gate); several alerts from one envelope.
**Check:** `go test -race ./internal/hub/errtrack/... ./internal/hub/alerting/...`, `make trace`.

## WP-09 Retention, delete, purge

**Creates:** the `errors` maintenance task, project soft delete, issue delete, the purge hook.
**IDs:** S4-MNT-1…5.
**Tests first (fake clock):** each prune step with chunk boundaries and `stored_bytes` kept exact; an event received now with an SDK
timestamp 40 days old keeps its issue through the next run; issue batches by
cascaded rows; a run that fails half way resumes; ledger rows older than 24 h; a deleted project is refused at once
and removed by the next run; issue delete with its rows and `stored_bytes`; purge of a workspace with two projects
leaves no row and is idempotent; a restore mid-run.
**Check:** `go test -race ./internal/hub/errtrack/...`, `make trace`.

## WP-10 Session routes, test event, dashboard, metrics, wiring

**Creates:** `internal/hub/errtrack/api` routes 116–130, validation, access actions, audit rows, the test-event
rate limit, the test event, the dashboard key, the self metrics, the access matrix rows, `App.Errors` and the
module.
**IDs:** S4-API-2…13, S4-VAL-1…5, S4-MAT-1, S4-TST-1, S4-DSH-1, S4-OBS-1, S4-WIRE-1, S4-WIRE-2, S4-6.
**Tests first:** each validation rule and its 400; quota at the limit; `int_id` after a deleted project and after a
restore; DSN with a host name, an IPv4 address and port, an IPv6 literal (null) and no machine URL; rotation then the old key; PATCH audit with
privacy `{from, to}`; issue list filters, `q` with `%` and `_`, paging; event detail across projects and issues;
histogram buckets at an hour edge; bulk with an unknown id; test event creates, then regresses a resolved issue,
and refuses a paused project; dashboard ordering and the 24 h sums; each metric status; the dependency
architecture test.
**Check:** `go test -race ./internal/hub/...`, `make trace`.

## WP-11 Acceptance, profiles, docs

**Creates:** `test/acceptance/errors_test.go` (S4-A1, A2, A4–A7, S4-5) behind `make acceptance-stage4`, wired
into `make verify` and the CI acceptance job, the L2
scenario S4-A3, `errtracktest.Client`, `tools/memtest` profile `errors` and the ingest load of `combined`,
`docs/errors.md`, the README link, the CHANGELOG entry, evidence rows.
**IDs:** S4-A1…7, S4-4, S4-5, S4-1, S4-7, S4-REL-1 (`[pi]`, owner), S4-MAN-1, S4-MAN-2 (`[manual]`).
**Check:** `make verify`; once every Stage 4 ID passes, add `S4-` to `VERIFY_REQUIRED` and run it again.
**Done when:** the Definition of Done in [04-verification.md](04-verification.md#definition-of-done) holds except
the owner's `[pi]`/`[manual]` rows, which are listed in the final report as pending.
