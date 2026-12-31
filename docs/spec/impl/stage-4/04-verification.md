# Stage 4: Verification

Test levels, harness rules and the evidence format are Stage 0's
([`../stage-0/06-verification.md`](../stage-0/06-verification.md#test-levels)). This file lists what Stage 4
adds.

## Fixtures and harness additions

- **Capture tool.** `tools/sentrycapture` (Go, standard library): a loopback HTTP server that answers routes 113 and
  114 with 200 `{"id":…}` and `OPTIONS` with the CORS headers of `S4-HTTP-2`, serves a static directory, and saves
  each ingest request as `<name>/request.json` (method, path, query and the headers `Content-Type`,
  `Content-Encoding`, `X-Sentry-Auth`, `User-Agent`, `Origin`, with the key replaced by `<key>`) and
  `<name>/body.bin` (the body as received).
- **SDK test apps** in `test/sdk/` with a README that says how to run them against the capture tool and against a
  hub:
  - `test/sdk/laravel/`: a minimal Laravel app with `sentry/sentry-laravel` 4.x (versions pinned in
    `composer.lock`, no `vendor/` committed), run with the official `php` and `composer` images through
    `docker compose`. Routes: `/boom` (an unhandled `RuntimeException` from a controller), `/boom-chained` (an
    exception with a previous one), `/message` (`captureMessage`), `/private` (an exception while the request
    carries a `Cookie`, an `Authorization` header and a `password` form field, with user id, e-mail and IP set).
  - `test/sdk/browser/index.html`: `@sentry/browser` loaded from the Sentry CDN bundle at a pinned version with its
    SRI hash, the DSN from the page's query string, buttons for a thrown `TypeError`, an unhandled promise
    rejection and `captureMessage`; served by the capture tool so the page has its own origin.
- **Captured fixtures** in `internal/hub/errtrack/testdata/sentry/<sdk>-<case>/`: `request.json`, `body.bin`,
  `expected.json` (the normalized event, `S4-NRM-*`) and `fingerprint.txt`; at least `laravel-boom`,
  `laravel-chained`, `laravel-message`, `laravel-private`, `browser-typeerror`, `browser-rejection`,
  `browser-message`, plus `store-legacy` (one event JSON for route 114, hand-written from the Sentry protocol
  documentation). `testdata/sentry/README.md` names each SDK and version, the capture date and the commands. The
  gzip, deflate and identity variants are produced by the tests from the decoded body, not stored. Grouping
  variants (another deploy path, shifted line numbers, another bundle hash) are derived by the tests from the
  captures (`S4-GRP-4`). Captures come from the synthetic apps on loopback and hold no real host, user or address
  (reviewer item 6).
- **Ingest client.** `errtracktest.Client` sends envelopes to a hub (in-process or L3) with a chosen key source,
  encoding, `Origin` and concurrency; it builds envelopes from fixtures or from a generator (fingerprint,
  release, environment, level, size, user) and records status, `Retry-After` and latency per request.
- **L3 hub.** The `alerttest` build of Stage 1 with its fake Bot API; Stage 4 adds no hub build tag.
- `tools/memtest` profile `errors` (`S4-1`) and the ingest load of the `combined` profile (`S4-7`).

## Unit and in-process tests (L1, L2)

Each `S4-*` requirement in 01–03 has at least one test named by its ID. The tests the original stage spec asked for map
to these IDs as follows; the reviewer checks the mapping (checklist item 3).

| Behavior | IDs |
|---|---|
| access per role and workspace; `int_id` never reused; suspended workspace → 403 | `S4-MAT-1`, `S4-API-4`, `S4-ING-2` |
| fixtures with golden normalized JSON and fingerprints, in each encoding | `S4-GRP-4`, `S4-NRM-*`, `S4-ING-8` |
| auth header/query precedence, 401/403 cases | `S4-ING-1`, `S4-ING-2` |
| encodings and zip bomb → 413 | `S4-ING-8`, `S4-A7` |
| envelope with and without `length`, multi-item, unknown types, truncated, bad item among good | `S4-ENV-1`…`6` |
| normalization limits and trimming | `S4-NRM-1`…`8` |
| scrubbing (keys, Luhn, bearer, IP modes) | `S4-SCR-1`…`7` |
| frame and message normalization; same error from other paths/lines → same hash; other type → other hash | `S4-GRP-1`…`4` |
| framework errors, bundle names, minified functions and inline scripts: one error one issue, two errors two issues | `S4-GRP-5`…`8` |
| lifecycle incl. resolved-in-release and ignore-until | `S4-ISS-3`…`6`, `S4-VAL-4` |
| a full project deletes its oldest closed issue for a new one | `S4-ISS-9` |
| flood guard; trim to 50 inside the insert transaction | `S4-STO-1`, `S4-STO-3` |
| retention batches | `S4-MNT-1` |
| spike formula, throttle | not built (change list #3, #10); digest guard `S4-ALR-4` |
| alert `Reason` without the exception value unless `alert_include_message` | `S4-ALR-5` |
| the same SDK event id in two projects stays two events | `S4-ISS-2`, `S4-API-10` |
| slow senders do not hold up their project, one envelope of a project is processed at a time while another project still ingests, memory of arriving bodies is bounded | `S4-ING-5`, `S4-A5` |

## Acceptance scenarios

L3 unless marked: the real hub binary (`alerttest` build, fake Bot API) on loopback, real clock. Each scenario uses
a workspace with a Telegram channel and projects created through route 117; the machine URL is the hub's loopback
URL.

- **S4-A1** SDK fixtures. Replaying `laravel-boom` (gzip, `X-Sentry-Auth`) → 200 with the envelope's `event_id`;
  route 123 lists one unresolved issue with the expected title and culprit; route 129 returns the frames of
  `expected.json`; the fake Bot API received one new-issue message. 50 more replays with new event ids →
  `event_count` 51, 50 events stored, no further message. Replaying `browser-typeerror` to a second project (key
  in the query, `Content-Type: text/plain`, `Origin` set) → its own issue and message; `store-legacy` through
  route 114 → an issue.
- **S4-A2** Regression. Resolve the `S4-A1` issue (route 125) → one more event → `unresolved`, `regression_count`
  1, one regression message. Resolve with `in_next_release` while `last_release` is `r1`: an event of `r1` and an
  event without a release keep it resolved with no message; an event of `r2` regresses it with one message. An
  event whose timestamp is 2 h old and before `resolved_ms` keeps a resolved issue resolved.
- **S4-A3** Flood and caps (L2, in-process hub on the fake clock, rate limits raised to 600). 500 events of one
  issue within one hour → `event_count` 500, at most 100 event rows were inserted (`dropped_flood` ≥ 400), 50
  stored after every commit; in the next hour events are stored again. `max_issues` 10 and 11 fingerprints → 10
  issues plus `Too many issues` holding the 11th, one new-issue message for each of the 11 groups. A project at its
  storage budget stores new events in place of its oldest ones, and `stored_bytes` equals the sum of its event
  sizes, within the budget.
- **S4-A4** Privacy canary. `laravel-private` and a generated event carrying canary values in a `password` extra
  key, a breadcrumb `token`, a Luhn-valid card number in the message, `Cookie`, `Authorization: Bearer …`,
  `request.data`, an e-mail and a full IP, plus an e-mail and an IP canary in the exception type, the
  `transaction` (with no in-app frame, so it becomes the culprit), the environment and the release, with
  `alert_include_message` off → no canary appears in any incident row or fake Bot API message, and none of the
  first group appears in any row of any table (event `data` decompressed), in the hub's log output, in any fake Bot API message or in the audit log; the
  stored IP is truncated to /24. Carries `S4-4`.
- **S4-A5** Abuse (public ingest budgets). Project A gets, for 15 s, 8 concurrent clients with A's valid key sending a mix
  of new fingerprints, 1 MiB bodies, gzip bombs (1 MiB inflating past 5 MiB) and malformed envelopes; project B in
  another workspace sends one valid event per second. → Every B request is answered 200 within 2 s and every B
  event is stored; A gets only 200, 400, 413 and 429; A holds at most `max_issues` + 1 issues; `/api/watchet/health`
  answers 200 throughout; `db_write_queue` sampled every second stays ≤ 50. Refusals of A that write nothing
  (rate, slots, 400, 413) reach the database only through `errors_drop_flush`, at most once per minute
  (`S4-STO-6`); item drops inside A's accepted envelopes are counted in their own transactions (`S4-STO-4`),
  checked by their own test.
- **S4-A6** Lifecycle. Rotate the key → the old key gets 403 at once, the new key 200. `paused` → 429; unpaused →
  200. Workspace suspended → 403; reactivated → 200. Project delete → ingest 403, routes 118 and 124 → 404, the
  project leaves route 116 and the quota count; after `maintenance_hourly` is run (Stage 0 run-now), no row of the
  project is left in any `error_*` table. Workspace purge → no `error_*` row of the workspace is left.
- **S4-A7** Transport. Preflight `OPTIONS` with `Origin` and `Access-Control-Request-Headers: content-type,
  x-sentry-auth` → 204 with the `S4-HTTP-2` headers; with `allowed_origins` set, a foreign `Origin` → 403 that still
  carries the CORS headers, a listed one → 200. The same fixture as gzip, deflate and identity gives the same
  stored event; `br` → 415; a gzip bomb → 413 and nothing stored; a `Content-Length` over 1 MiB → 413 before the
  body is read.

## NFR proof

- **S4-1** `tools/memtest` profile `errors` on the reference Pi 5 with the production container limits: (a) 1000
  events per hour from the fixture mix over 5 projects for 30 minutes → ingest latency p95 ≤ 50 ms measured by the
  client, request start to response end; (b) then 50 events per second for 60 s over 5 projects with
  `rate_limit_per_min` 600 → only 200 and 429 answers. Hub RSS (max sample) and the data dir growth are recorded
  `[pi]`.
- **S4-2** Streaming: a 5 MiB envelope of items each over 1 MiB, with and without `length`, is parsed while the
  test's `runtime.MemStats.TotalAlloc` grows by less than 2 MiB, and every item is dropped as `too_large`; the
  reviewer checks that no code path reads a body or a payload with `io.ReadAll` or an unbounded buffer (checklist
  item 2).
- **S4-3** Storage bound: the `S4-DB-5` and `S4-STO-2` tests also carry this ID; per project at most
  `storage_budget_mb` of event data plus the side tables bounded by `S4-DB-5`, hub-wide at most 1 GiB of event
  data.
- **S4-4** Scrubbing on by default and no raw payload in any log: `S4-A4` carries this ID.
- **S4-5** SIGTERM drains in-flight ingest within the Stage 0 request window of 5 s (`S4-WIRE-1`): an L3 test sends
  an envelope whose body arrives over 2 s and sends SIGTERM 1 s in → the request gets 200, the event is stored, and
  the process exits within 10 s of the signal; a second envelope whose body would take 8 s is cut at the window,
  nothing of it is stored, and the process still exits within 10 s.
- **S4-6** `watchet_ingest_events_total` counts each status as defined in `S4-OBS-1` (test drives each case); no
  module is added to `go.mod` (reviewer item 9).
- **S4-7** Combined Pi load profile: the `combined` profile of `S3-8` gains an ingest load: in the
  default phase 2 error projects at 1000 events per hour each from the fixture mix; in the maximum phase 5 projects
  at their default rate limit (60 per minute each). Every `S3-8` gate holds with the same limits; the false-incident
  gate also allows the `error_new_issue` incidents of the profile's error projects. Plus ingest p95 ≤
  50 ms and no 5xx answer to ingest, on the reference Pi 5 `[pi]`.

## Evidence file

`docs/evidence/stage-4.md`, created in WP-01 with the Stage 3 template (Pi measurements, manual checks, automated
checks, questions and deviations).

- **S4-REL-1** Release acceptance: `make acceptance-stage4` (the L3 scenarios `S4-A1`, `S4-A2`, `S4-A4`…`S4-A7`
  against the arm64 build) passes on the reference Pi 5; command, commit, duration and result in the evidence file
  `[pi]`. `make verify` and CI run the same tests in `itest` (on amd64 in CI) for every change, so their results
  feed the trace (owner, 2026-12-16: the separate run repeated them).
- **S4-MAN-1** Laravel live: the `test/sdk/laravel` app with the DSN of a project on the dev hub, reached over
  HTTPS through the shipped Caddy proxy config (`test/proxy/Caddyfile`) → `/boom` gives an issue with its stack
  trace on route 129 and one Telegram message in a real group; `/private` stores none of its cookie,
  authorization, password or e-mail values `[manual]`.
- **S4-MAN-2** Browser live: `test/sdk/browser/index.html` opened in a desktop browser from an origin other than the
  hub's, the DSN pointing at the hub over HTTPS → each button gives its issue, the browser console shows no CORS
  error, and with `allowed_origins` set to another origin the events are refused `[manual]`.

## Reviewer checklist

Stage 0's checklist items 1, 2, 4, 5, 6, 7, 11 apply as written. In addition:

1. Migration 0009 is byte-for-byte the DDL in 02-database.md (whitespace aside) and the golden schema matches.
2. Bodies and payloads are read only through size-limited readers; no `io.ReadAll` or unbounded buffer on the
   ingest path; at most one item payload is held before normalization.
3. Every row of the table above maps to a named test.
4. No log line, error, metric label or audit meta on the ingest path carries event content (read every log call in
   `errtrack`).
5. One `db.WriteGrowth` per envelope; no network I/O inside it; engine calls happen only inside it and in the test
   event's transaction.
6. Fixture captures hold no host name, user name or address beyond loopback and the synthetic apps' values.
7. `RawBody` and `CORS` change no existing route: the Stage 0 router tests pass unchanged, and `CORS` cannot be
   combined with a non-machine policy.
8. The matrix test table equals the matrix in 03-api.md.
9. `go.mod` gains no module.
10. [docs/errors.md](../../../errors.md) matches the built behavior, and the Stage 0 conventions still hold.

## Definition of Done

1. Every work package is committed with its report; nothing "partial" without an owner decision in the evidence
   file.
2. `make verify` is green with trace enforcing every untagged `S4-` ID (`S4-` joins `VERIFY_REQUIRED`).
3. Hand-over by the implementer: every `[pi]` and `[manual]` ID (`S4-1`, `S4-7`, `S4-REL-1`, `S4-MAN-1`,
   `S4-MAN-2`) is evidenced or listed as a pending owner run in the final report. Release acceptance needs
   all of them evidenced (`make verify RELEASE=1`).
4. The reviewer checklist is "yes" or each "no" has an owner decision.
5. `docs/errors.md` ("Connect a Sentry SDK") describes the DSN, the Laravel and browser JS setup, the supported
   item types, every limit and what happens over it, scrubbing and the privacy settings, grouping and how to
   override it with `fingerprint`, issue statuses, alerts and the digest, retention, and that a browser SDK on an
   HTTPS site needs the hub over HTTPS; README links it; `CHANGELOG.md` has an Unreleased entry; the trace link
   check and `docs-check.sh` pass.
