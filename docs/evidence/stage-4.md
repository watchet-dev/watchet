# Stage 4 evidence

## Pi measurements

| ID | Command | Hardware | Result | Date | Commit |
| --- | --- | --- | --- | --- | --- |
| S4-1 | See Pi commands below, `-profile errors`. | Pi 5 | Passed in 1862 s. Steady 30 min: 500 requests, all 200, p95 27.8 ms, no request failures. Burst 1 min: 1199 × 200 and 1801 × 429, p95 18.3 ms, no request failures. Peak RSS 35.1 MB, data growth 7.3 MB. The prod hub ran on the same Pi. | 2026-12-07 | 09bdcc2 |
| S4-7 | See Pi commands below, `-profile combined`, then repeat with `-phase max`. | Pi 5 | Default phase passed: ingest 1666 × 200, p95 32.5 ms, no request failures; peak RSS 34.3 MB; worst per-minute mean write 18 ms; writer queue 9; live ack p99 5.17 s; check drift p99 23 ms; no `busy` replies; no false incidents. Earlier runs failed only on drift (1.68–1.95 s default, 5.88 s maximum): new SSL targets ran their immediate first checks in a queue, and the first measured drift window reached back to the creation burst. Fixed in 90f738e (owner decision: immediate first runs are not drift samples, monitors are created before the phase). Maximum phase pending an overnight owner run. | 2026-12-07 | 90f738e |
| S4-REL-1 | `make acceptance-stage4 RACE=0` | Pi 5 | Passed in 83 s; rerun passed in 78 s after the browser fixture recapture. | 2026-12-07 | a20bbbd, 0e8adb3 |

### Pi commands

Point `WATCHET_PROFILE_SSD_DIR` at a writable directory on the SSD. The harness retains the profile data
directory and starts its own container with the production memory limit. A combined phase waits for the
next :50 and then runs for an hour, so one run takes up to about two hours; the timeouts leave room for that.

```sh
WATCHET_PROFILE_SSD_DIR=/path/on/ssd make memtest RACE=0 MEMTEST_FLAGS='-run ^TestS4_1_ -timeout 90m -args -profile errors'
WATCHET_PROFILE_SSD_DIR=/path/on/ssd make memtest RACE=0 MEMTEST_FLAGS='-run ^TestS3_8_ -timeout 240m -args -profile combined -phase default'
WATCHET_PROFILE_SSD_DIR=/path/on/ssd make memtest RACE=0 MEMTEST_FLAGS='-run ^TestS3_8_ -timeout 240m -args -profile combined -phase max'
```

## Manual checks

| ID | Steps | Result | Date | Commit |
| --- | --- | --- | --- | --- |
| S4-MAN-1 | Follow the Laravel commands and checks below. | Partly passed. `/boom` and `/private` grouped into one issue with a 29-frame stack, top frame `public/index.php:17`. The `/private` event had no cookie, authorization, password or e-mail value and its IP was truncated to `127.0.0.0`. The Telegram message was not checked: no Telegram channel was configured, on the owner's word. | 2026-12-07 | a20bbbd |
| S4-MAN-2 | Follow the browser command and checks below. | Passed in Chrome 158 on macOS. With the page origin in `allowed_origins`, the three buttons created three issues, envelopes got HTTP 200 and the console had no CORS errors. A second project allowing only another origin answered HTTP 403 and recorded no issues and no drops. | 2026-12-07 | a20bbbd |
| S4-API-17 | Run Vitest via make webcheck. In English and Russian, on a desktop width and at 390 px: a project with events shows its sparkline, the number of events in 24 hours and the last event; one with only older events a flat line, 0 and the last event; one without events "No events yet"; many projects line up. | pending | | |

### Live SDK commands

Use separate error projects on the test dev hub served over HTTPS through the shipped
[Caddy config](../../test/proxy/Caddyfile). For Laravel, configure a real Telegram channel and export
`SENTRY_LARAVEL_DSN` with the project's HTTPS DSN in the shell that runs Compose.

```sh
docker compose -f test/sdk/laravel/compose.yaml run --rm --user "$(id -u):$(id -g)" composer install --no-interaction
docker compose -f test/sdk/laravel/compose.yaml run --rm --user "$(id -u):$(id -g)" php
```

Run the requests from a second terminal.

```sh
curl -H 'Accept: application/json' http://127.0.0.1:8087/boom
curl -H 'Accept: application/json' -H 'Cookie: fixture_cookie=synthetic-cookie' \
  -H 'Authorization: Bearer synthetic-authorization' --data 'password=synthetic-password' \
  http://127.0.0.1:8087/private
```

For S4-MAN-1, check the `/boom` stack on route 129 and confirm one Telegram message. Inspect the
`/private` event on route 129 for absence of its cookie, authorization, password and e-mail values.

```sh
go run ./tools/sentrycapture -name browser-live -out /tmp/watchet-browser-live
```

For S4-MAN-2, serve the page from `http://127.0.0.1:8086/` on the desktop running the browser and
append `?dsn=` followed by the URL-encoded HTTPS DSN. Click all three buttons. Check that each creates
its issue and that the browser console has no CORS errors. Set the project's `allowed_origins` to a
different origin, repeat the clicks and check HTTP 403 and unchanged issue event counts.

The 2026-12-07 live checks deviated from these steps. The test hub ran from the branch binary as a separate
process over plain HTTP on a private address, without Caddy and HTTPS. The browser page was served from
the Pi, and a second project with a different `allowed_origins` entry replaced the switch of the first one.

## Automated checks

| IDs | Check | Result |
| --- | --- | --- |
| S4-DB-0, S4-DB-1, S4-DB-2, S4-DB-3, S4-DB-4, S4-DB-6 | `go test ./internal/hub/db/... ./internal/hub/errtrack/... ./internal/archtest ./internal/hub/cli ./internal/hub/selfbackup` | Migration tests first failed at schema version 8 and the missing tables. Store tests first failed to compile without the store. Ownership and CLI tests first failed on the missing rule and encrypted field, respectively. All targeted tests passed after the CLI fixture was corrected and rerun. |
| WP-01 | `make lint RACE=0` | Passed. |
| WP-01 | `make trace RACE=0` | All six WP-01 IDs passed. The full trace failed because this worktree lacked the tagged acceptance and storage results from earlier stages. |
| WP-02 | `go test ./internal/hub/httpx/... ./tools/sentrycapture/...` | The new tests first failed to compile against the missing router options and capture handler. The router and capture suites passed. |
| WP-02 | `make lint RACE=0` | Passed after restricting writes to the capture output directory. |
| WP-02 | `make trace RACE=0` | S4-HTTP-1 and S4-HTTP-2 passed. The earlier tagged results are still absent. |
| WP-03 | `go test ./internal/hub/errtrack/... ./internal/hub/httpx/...` | Passed. Ingest tests first failed to compile without the service. |
| WP-03 | `make trace RACE=0` | The ten WP-03 IDs passed. The earlier tagged results are still absent. |
| WP-04 | `go test ./internal/hub/errtrack/...` | Passed. The parser and adapter tests first failed to compile against the missing functions. All eight fixtures parsed and both oversized framing modes met the allocation limit. |
| WP-04 | `make trace RACE=0` | All nine WP-04 IDs passed. The earlier tagged results are still absent. |
| WP-05 | `go test ./internal/hub/errtrack/...` | Passed. Normalization and scrub tests first failed on the missing implementation. The fixture test then failed on missing goldens. All eight normalized goldens matched after the deterministic PHP ID substitution. |
| WP-05 | `make trace RACE=0` | All fifteen WP-05 IDs passed. The earlier tagged results are still absent. |
| WP-06 | `go test ./internal/hub/errtrack/...` | Passed. Grouping tests first failed on the missing functions. The replay tests then failed on missing fingerprint files. All eight fingerprints and the deployment path, line, type, and bundle variants passed. |
| WP-06 | `make trace RACE=0` | S4-GRP-1 through S4-GRP-4 passed. The earlier tagged results are still absent. |
| WP-07 | `go test ./internal/hub/errtrack/...` | Passed. New tests first failed on missing preparation and transaction functions. Disk low, writer queue capacity and deadline, dedupe, privacy recheck, lifecycle, caps, and trim passed. The extra event without a token was dropped while the first committed. |
| WP-07 | `make trace RACE=0` | The sixteen completed WP-07 IDs passed. Earlier tagged results are still absent. |
| WP-08 | `go test ./internal/hub/errtrack/... ./internal/hub/alerting/...` | Passed. Alert tests first failed on the missing registry and reason function. The outbound privacy test also caught an IP fragment when a card number followed an address. Storage and outbound scrubbing now preserve address boundaries for masking. |
| WP-08 | `make trace RACE=0` | All six alert IDs passed. Earlier tagged results are still absent. |
| WP-09 | `go test ./internal/hub/errtrack/...` | Passed. Retention tests first failed to compile without the maintenance entry points. Chunk budgets, interrupted and restored runs, and the retained ledger count passed. |
| WP-09 | `make trace RACE=0` | S4-DB-5 and all five maintenance IDs passed. Earlier tagged results are still absent. |
| WP-10 | `go test ./internal/hub/... ./internal/archtest` | The project, issue and validation tests first got 404 for unregistered routes. The architecture test first found no violations in its invalid fixture. The hub run passed the access matrix and new paths. Its settings metrics test caught the missing status allowlist, which passed on recheck together with the session API suite. |
| WP-10 | `make trace RACE=0` | All 24 session API, validation, matrix, metrics, dashboard and wiring IDs passed. Earlier tagged results are still absent. |
| S4-NRM-3, S4-ISS-2 | Targeted parser, normalization and fixture tests | Passed. Before the fix the byte-for-byte Laravel resend left two stored events and counted two. A separate test confirmed that an invalid first item ID can use the valid envelope ID. |
| WP-11, S4-A3 | `go test -count=1 ./internal/hub/errtrack -run '^TestS4_A3_'` | Passed. The L2 scenario checked 500 receipts, the hourly reset, the issue cap and fallback alert, and exact storage accounting. |
| WP-11, S4-A1, S4-A2, S4-A4–S4-A7, S4-4, S4-5 | `make acceptance-stage4 RACE=0` | Passed on the arm64 host in 78.506 s. The owner release row remains pending. |
| WP-11 harness | `go test -count=1 ./test/errtracktest` and `go test -tags memtest -run '^TestCombinedCountersAcrossRestart$' ./tools/memtest` | Passed. The fixture test first decoded a legacy RFC 3339 timestamp into the generator's numeric field. It now checks the replay ID without narrowing the fixture timestamp format. |
| WP-11 coverage gate | `sh tools/coverage.sh dist/coverage.out` and `go test ./internal/archtest -run '^TestS0_CI_3_CoverageGate$' -count=1` | Passed. Measured errtrack coverage was 89.51% against 70%. The synthetic gate test first failed because its fixture omitted the newly gated package. |
| WP-11 Stage 4 trace | `make trace RACE=0 VERIFYING=1 PREFIX=S4-` | Passed every untagged Stage 4 ID and the documentation link check. Five Stage 4 owner items report pending. |
| S4-A5 final fixture | `go test -json -count=1 -tags itest ./test/acceptance -run ^TestS4_A5_` | Passed with the near-1-MiB compressed request that exceeds 5 MiB decoded. The fixture workspace kept all 60 healthy events and exercised HTTP 200, 400, 413 and 429. |
| Host verification | `make -k lint test test-storage test-hostproc acceptance-stage3 acceptance-stage4 itest memtest fuzz size test-agents RACE=0 VERIFYING=1 FUZZTIME=5s` and `make -o test-sites test RACE=0 VERIFYING=1` | All authorized targets passed after the Go test and coverage rerun. Coverage was 86.26% overall and 89.51% for errtrack. Owner profiles were skipped as intended. |
| Final trace | `make trace RACE=0 VERIFYING=1` and `make trace RACE=0 VERIFYING=1 PREFIX=S4-` | All 107 automated Stage 4 IDs passed. The full trace reports S0-A14, S0-DEP-1, S0-DEP-2 and S1-A15 uncovered pending the owner-only Docker suites. The Docker-free split-origin route check passed. |

### Owner-only verification steps

`make verify RACE=0` includes the proxy and installer tests, which build test Docker images and remove
test volumes. Run these steps from the assigned worktree to complete the host verification evidence.

```sh
make proxytest installtest RACE=0 VERIFYING=1
make trace RACE=0 VERIFYING=1
```

## Questions and deviations

- The CI acceptance command includes Stage 4. The owner’s existing manual-only CI trigger still applies.
- The independent reviewer checklist remains pending. The implementation pass confirmed that migration 0009 matches the spec DDL apart from whitespace, the access matrix covers the new routes, and the stage adds no Go module.

- The ARM64 host runs Stage 4 checks with `RACE=0` and without `-race`. Race coverage remains an amd64 CI check.
- WP-02 browser captures use the pinned browser SDK's fetch transport under Node because the Pi has no browser engine. To capture them in a real browser, follow the Browser section of [the SDK fixture README](../../test/sdk/README.md#browser). It gives the receiver commands, page URL, output directory, and button for each case. The generated browser-engine captures are pending owner review.
- The Stage 0 RawBody and CORS convention text is already in the spec at the branch base. It required no change in WP-02.
- S4-ING-7 puts the compressed `Content-Length` check before project lookup, so an early 413 has no authenticated project for S4-STO-6. It increments the global rejection metric. The project size counter covers 413 responses after auth. Apply the same distinction when reporting project drop counts. S4-STO-5 defines no project counter for forbidden origins; unsupported encodings count as invalid since 2026-12-31. Refused origins also increment the global rejection metric.
- WP-04 tests S4-ING-9 at event dispatch. The kept event reaches the processing callback and the second event increments the rate-drop count. Persistence of the first event requires the WP-07 transaction.
- Resolved 2026-12-07 in the owner’s S4-NRM-3 update. The first event item uses the valid envelope ID when its own ID is missing or invalid. A byte-for-byte Laravel resend now leaves one event row and `event_count` 1 (S4-ISS-2). The PHP fixture goldens use the captured envelope IDs.
- S4-NRM-8 describes the minimal form as always below 16 KiB. Maximum-sized scalar and exception strings with JSON-escaped control characters produced 34,217 bytes. This meets the 64 KiB stored JSON cap. Propose documenting 64 KiB as the bound for both forms.
- The first Laravel privacy fixture included the synthetic user's email literally in a captured source line. The fixture app now takes that string from config and the private request was recaptured. This keeps the privacy check focused on the SDK user field.
- WP-07 verifies write-time bounds. S4-DB-5's delayed-run test also needs ledger and hourly count pruning, so its trace requirement is deferred to WP-09.
- The Stage 1 alert engine passes only a globally unique source ID to `MutedUntil`. The error resolver reads only the mute timestamp by that ID. `Exists` and the session stores require the workspace and project pair.
- The delayed ledger test seeds 936,600 rows with the same receipt-time distribution as 600 events per minute across 26 hours. It verifies the 864,600 retained rows without replaying 936,600 HTTP requests. The Pi profile covers sustained ingest separately.
- S4-A6 calls the Stage 0 Go runner from an admin-only endpoint in the existing `alerttest` module. The production API has no run-now job route. The test makes its deleted fixture workspace due while the fixture hub is stopped, so it can verify the normal purge job without waiting seven days.
- The A3 storage budget scenario uses rows sized to fill the budget. It exercises byte accounting and refusal through ingest with a verified fixture sum.
- The combined profile measures ingest over the Stage 3 measured window and excludes the scheduled hub restart and its existing recovery window. It records response status counts and request failures in addition to p95.
- The ingest budgets backlog item is marked settled in the TODO list. The task marks the specifications read-only, so the backlog specification keeps its original text. Propose syncing that entry in the next specification edit.
- Owner, 2026-12-20: integers past 2^53 in an event's extra or breadcrumb data keep their digits in the event
  detail (S4-NRM-1). The SPA reads them through JSON.parse source text (Chrome 114, Firefox 135, Safari 18.4);
  older browsers still show them rounded.
