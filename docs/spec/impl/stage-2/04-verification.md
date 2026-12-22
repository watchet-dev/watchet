# Stage 2 — Verification

Test levels, harness rules and the evidence format are Stage 0's
([`../stage-0/06-verification.md`](../stage-0/06-verification.md#test-levels)). This file lists what Stage 2
adds.

## Harness additions

- Build tag `egresstest` (`S2-EGR-4`). `make test` runs the packages that need it in one extra tagged run
  (`make test-sites`, using the existing `tagged_test` macro, part of `make verify`); untagged runs skip nothing
  and need no network.
- `apptest.WithSiteTargets()` (file under tag `egresstest`): turns on the loopback seam, a test CA whose root goes
  into `RootCAs()`, and static host names; returns helpers to start `httptest` targets (plain and TLS, certificate
  validity and names chosen per target) whose handler is scripted per request: status, body, delay, hang,
  redirect.
- `Hub.Sites()` exposes the scheduler's test hooks: wait until N results of a key have committed, and the drift
  samples.
- The L3 binary for Stage 2 is built with tags `egresstest,alerttest` (`make build-sitestest-hub`); the
  acceptance tests start it with `WATCHET_TEST_EGRESS_LOOPBACK=1` and the fake Bot API from Stage 1.
- `tools/memtest` profile `sites` (see `S2-1`).

## Unit and in-process tests (L1, L2)

Each `S2-*` requirement in 01–03 has at least one test named by its ID. The tests the original stage spec asked for map
to these IDs as follows; the reviewer checks the mapping (checklist item 3).

| Behavior | IDs |
|---|---|
| expected-status parser | `S2-PRB-7` |
| keyword matcher incl. the 1 MB cap (keyword across a read boundary, at byte 1 MiB − 1 and 1 MiB + 1) | `S2-PRB-4` |
| error normalization | `S2-PRB-6` |
| redirects (303 and POST 301/302 → GET, 307/308 same origin keeps body, cross-origin body fails, https → http fails, headers dropped cross-origin, 6 hops) | `S2-PRB-3` |
| state machine tables (blip, F = 1/2/10, slow → degraded, degraded → down → up, pause/resume, restart restore, not counted) | `S2-SM-1`…`6`, `S2-RUN-2`, `S2-RUN-3` |
| scheduler (spread, ±5 %, no concurrent run, check-now joins, control channel, suspended workspace, 25 ms spacing, out-of-order control) | `S2-SCH-1`…`10`, `S2-REV-3` |
| uptime maths incl. unknown gaps and partial hours; latency histograms, window percentiles, backfill, cache | `S2-UP-1`…`9` |
| SSL evaluator with fixture certs (valid, expiring 14/3 d, expired, wrong host, self-signed, renewal) | `S2-SSL-0`…`5`, `S2-TLS-1`…`3` |
| access matrix, purge | `S2-MAT-1`, `S2-MNT-3` |

## Acceptance scenarios

L3 unless marked: the real binary built for Stage 2, `httptest` targets on loopback, fake Bot API, real clock.
The hub runs with `netcheck_targets` set to a local TCP listener the test controls (never the WAN defaults).
Each scenario creates its workspace with `allow_private_targets` on (the loopback seam needs it) unless it says
otherwise, a Telegram channel and sites with `interval_s` 30.

- **S2-A1** Outage (L2, fake clock, `WithSiteTargets`; owner 2026-12-16: nothing here needs the binary). A site with defaults returns 503 on two consecutive checks → status `down`, one `site_down`
  incident, one Telegram `opened` message within the `S2-3` bound measured from the moment the target switched to
  503; the target returns
  200 → the incident resolves and the fake API receives one `resolved` message with the duration.
- **S2-A2** Blip (L2, fake clock). `fail_threshold` 2; one check hangs past the timeout and the confirm retry 5 s later gets 200 →
  no incident, no message; route 98 shows the failed scheduled check and the retry.
- **S2-A3** Keyword (L2, fake clock). Keyword `Welcome`, `contains`; the target answers 200 without it twice → `down` with reason
  `keyword missing`.
- **S2-A4** SSL (L2, fake clock, test CA). An https site whose certificate expires in 13 days → exactly one
  `ssl_expiry` warning message; the clock moves to 3 days before expiry and the target is rechecked → one
  `escalated` message; the target serves a renewed certificate (90 days) → one `resolved` message. A target with a
  wrong-host certificate → one `ssl_invalid` critical. A standalone target whose port refuses connections twice →
  `ssl_unreachable`; the same for a linked target → nothing.
- **S2-A5** Hub offline (L2, `WithFakeNet`). Sites are up; `SetOnline(false)`; targets start failing → results
  stored as not counted, no site incident; `hub_health` opens through Stage 1; `SetOnline(true)` with targets
  healthy → sites stay `up`, and the hour's rollup counts as unknown the part of the offline span later than
  2 × interval after the last counted check.
- **S2-A6** Private target (L2, fake clock). A workspace created with `allow_private_targets` off: `http://192.168.1.10/` → 400
  `not_allowed` on save; a name that `WATCHET_TEST_HOSTS` points to `127.0.0.1`, where a test target listens (the
  seam makes loopback private-class) → saved, checks fail with `egress: address not allowed` and the site goes
  `down`; the admin allows private targets (confirm) → the next check reaches the target and the site goes `up`.
- **S2-A7** Crash. Five sites checking every 30 s, two of them failing; the hub logs every completed result (after the
  connectivity confirm of `S2-RUN-3`, when it goes to the writer) at debug level as `check done` with the site id and `ts_ms` (no other field). Once every site has two completed checks, SIGKILL the hub and
  restart it on the same data dir → every completion logged at least 2 s before the kill has its `site_checks`
  row; every site's `site_state.status` equals the status its stored counted checks imply; an open `site_down`
  exists exactly for the `down` sites; checks continue within one interval.
- **S2-A8** Lifecycle (L2). Pause → open incidents resolve, no checks run; resume → status `unknown`, the next
  OK → `up`. Edit while a check is in flight (the target holds the request) → that result is stored as not
  counted. Delete → rows and links gone, the auto-created target removed and its incidents resolved. Workspace
  suspended → no check runs; reactivated → checks resume. Workspace purged → no row of it in any Stage 2 table.

## NFR proof

- **S2-1** Hub idle RSS ≤ 60 MB after 1 h with 20 sites at 60 s and 20 standalone targets at the production 12 h
  cadence, against local targets: `tools/memtest` profile `sites` on the reference Pi 5 `[pi]`
- **S2-2** In the same run, scheduler drift p99 ≤ 1 s (from `watchet_check_drift_seconds`, sampled each minute
  after a 10-minute warm-up: the 10-minute window otherwise holds the burst of creating every monitor at once;
  owner decision 2026-12-05) and no two check starts
  closer than 25 ms; the spacing is also an L2 test under `S2-SCH-4` `[pi]`
- **S2-3** A notification leaves the hub ≤ interval + 2 × timeout + 20 s after the target stops answering: the
  `S2-A1` test also carries this ID and asserts the bound.
- **S2-4** Storage within the `S2-DB-7` bounds (expected about 32 MB raw for 20 sites over 7 days and 9 MB hourly over a
  year; outbound traffic is checks and channel sends only): the `S2-DB-7` test also carries this ID.
- **S2-5** `kill -9` loses only results completed in the last 2 s (1 s batch window plus the commit) and leaves
  state and incidents consistent: the `S2-A7` test also carries this ID.
- **S2-6** Header values encrypted at rest and never in logs or responses: the `S2-DB-2` and `S2-API-17` tests also
  carry this ID.

## Evidence file

`docs/evidence/stage-2.md`, created in WP-01 with the Stage 1 template (Pi measurements, manual checks, questions
and deviations).

- **S2-MAN-1** On the Pi hub with a real Telegram group: add one public https site and one LAN site (workspace
  with private targets), stop the LAN service for 2 minutes and start it again → one down and one resolved
  message arrive with the expected formatting `[manual]`.

## Reviewer checklist

Stage 0's checklist items 1, 2, 4, 5, 6, 7, 11 apply as written. In addition:

1. Migration 0007 is byte-for-byte the DDL in 02-database.md (whitespace aside) and the golden schema matches.
2. No probe runs inside a write transaction; engine calls happen only in the result writer and the route
   transactions named in this spec (read the code paths).
3. Every row of the table above maps to a named test.
4. `S2-ARCH-1` passes and its scan list matches this spec; the `egresstest` symbols are absent from a build
   without the tag.
5. Header values: canary test covers DB, WAL, self-backup, responses, audit meta and logs.
6. The matrix test table equals the matrix in 03-api.md.
7. [docs/sites.md](../../../sites.md) matches the built behavior.

## Definition of Done

1. Every work package is committed with its report; nothing "partial" without an owner decision in the evidence
   file.
2. `make verify` is green with trace enforcing every untagged `S2-` ID (`S2-` joins `VERIFY_REQUIRED`).
3. `S2-1`, `S2-2` and `S2-MAN-1` evidenced, or listed as pending owner runs in the final report.
4. The reviewer checklist is "yes" or each "no" has an owner decision.
5. `docs/sites.md` describes sites and SSL targets, the check rules (redirects, keyword, errors), the state
   machine and confirm retry, uptime maths, alert kinds, retention and the `WATCHET_CHECKS_CONCURRENCY` setting;
   README links it; `CHANGELOG.md` has an Unreleased entry; the trace link check passes.
