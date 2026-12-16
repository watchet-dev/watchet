# Stage 1 Block A — Verification

Test levels, harness rules and the evidence format are Stage 0's
([`../stage-0/06-verification.md`](../stage-0/06-verification.md#test-levels)). This file lists what Block A
adds.

## Harness additions

- `apptest.WithTelegram()` starts a fake Bot API (`httptest`, records every request with its JSON body, scripted
  replies per call: ok, HTTP error, 429 with `retry_after`, hang until released) and sets
  `WATCHET_TELEGRAM_API_URL` to it.
- `apptest.WithFakeNet(online bool)` replaces the netcheck dialer; `Hub.SetOnline(bool)` flips it.
- `apptest.WithTestSource()` registers the module `internal/hub/alerting/alerttest`: source `test` (resolver with
  per-id mute and channel overrides), kinds `test_down` (warning, on), `test_point` (info, point), `test_notice`
  (info, point, mandatory), and the test-only routes `POST /api/watchet/w/{ws}/t-alert/{open|resolve|notify}`
  (`Developer`) that call the engine in one `db.Write` together with a row in a test table, plus a
  `?fail_after=1` flag that returns an error after the engine call so the transaction rolls back.
- The L3 hub binary for Block A is built with tag `alerttest` (`make build-alerttest-hub`), which adds that module;
  the release build never contains it (an architecture test checks the tag guard).
- `Hub.RunJob(name)` runs a registered job once, synchronously, at the fake clock's time.

## Unit and in-process tests (L1, L2)

Each `S1-*` requirement in 01–03 has at least one test named by its ID. The tests the original stage spec asked for in
Block A are covered by these IDs.

## Acceptance scenarios

L3 unless marked; the real binary built with `alerttest`, fake Bot API on loopback, real clock.

- **S1-A1** Alert end to end. (1) Admin creates W, a developer adds a Telegram channel (default) and gets 201 with
  a masked token. (2) Test send → `{ok:true}`, the fake Bot API saw one `sendMessage` with MarkdownV2. (3)
  `t-alert/open` `test_down` warning → the fake API receives the `opened` message ≤ 10 s after the 200 (S1-1).
  (4) The same open with critical → one `escalated` message; a third open → nothing. (5) `t-alert/resolve` → one
  `resolved` message with the duration. (6) Notifications history shows four sent rows; the incident is resolved
  with `event_count` 3.
- **S1-A2** Crash during delivery (S1-2). The fake API holds the `opened` request open; the test sends SIGKILL to
  the hub once the request arrives, restarts it on the same dir, and releases nothing (the held connection is
  dropped). After restart the fake API receives that message once more within 15 s; the log row is `sent` with
  `attempts` 1 and its id unchanged; no other row was sent twice.
- **S1-A3** Outbox survives a failing channel and a restart. The fake API answers 500. Open → row retried at
  10 s; stop the hub (SIGTERM), switch the fake API to ok, resolve through a restarted hub before the next retry
  → the channel receives exactly one combined "was down … recovered" message and never a lone `opened`.
- **S1-A4** Network loss (L2, fake clock). With a channel and an open `test_down`: `SetOnline(false)`; advance
  5 min while the sender runs → no attempt counted, no row failed; `hub_health` opens once (one incident, one
  pending hub row); no workspace incident is opened by the platform. `SetOnline(true)` → pending rows go out,
  `hub_health` resolves on the next job run.
- **S1-A5** Rule handling (L2). Disable the global `test_down` rule → open records the incident, no row queued;
  a per-target override with `repeat_s` 300 and its own channel → messages only to that channel and a reminder
  after 5 min; mute through the test resolver → nothing queued; `test_notice` with no channel at all → incident
  recorded, dashboard `notices` shows it; disabling its rule → 409.
- **S1-A6** Purge (L2). W with channels, rules, incidents, deliveries, members and invites is deleted; after
  `purge_at` the hourly job removes all of them, sets `purged_ms`, writes `workspace.purged`, keeps W's audit rows;
  restoring W → 409 `purge_due`; a second run changes nothing.
- **S1-A7** Restore drops stale alerts. A self-backup taken while one row is pending, restored with the CLI on a
  stopped hub → the report prints "1 pending notification skipped"; after start nothing is sent.
- **S1-A8** Egress (L2 with injected resolver). A test module requests, through `egress.Workspace`, hosts that
  resolve to 10.0.0.5, 100.100.1.1, 169.254.169.254, `::ffff:127.0.0.1` and the hub's own address → each fails
  with `egress.ErrNotAllowed`; after the admin sets `allow_private_targets` (confirm) the private and hub
  addresses connect and loopback and metadata still fail; with `HTTP_PROXY` set the proxy sees no request.

## NFR proof

- **S1-1** A message leaves the hub ≤ 10 s after the `Open` that caused it commits: `S1-A1` step 3.
- **S1-2** `kill -9` during delivery loses no alert, at most one duplicate with the same `delivery_id`:
  `S1-A2`.
- **S1-7** No connection from workspace code to a private address unless allowed: `S1-EGR-*` and `S1-A8`.
- **S1-PERF-1** Hub idle RSS ≤ 60 MB with Block A, 3 workspaces, 10 channels, 200 open and 10 000 resolved
  incidents and 20 000 deliveries, measured with a new `tools/memtest` profile `alerting` on the reference Pi 5
  `[pi]`.
- `S1-3` to `S1-6` (agents, tokens, connection time) are proven in Block B:
  [`../stage-1b/04-verification.md`](../stage-1b/04-verification.md#nfr-proof).

## Evidence file

`docs/evidence/stage-1.md`, created in WP-01 with the Stage 0 template (Pi measurements, manual checks,
questions and deviations).

- **S1-MAN-1** A real Telegram bot and group: a channel test and one `test_down` open/resolve on the Pi hub
  arrive in the group with the expected formatting `[manual]`.

## Reviewer checklist

Stage 0's checklist items 1, 2, 4, 5, 6, 7, 11 apply as written. In addition:

1. Migration 0005 is byte-for-byte the DDL in 02-database.md (whitespace aside) and the golden schema matches.
2. `alerting` calls never start a transaction, never do network I/O, and wake the sender only from
   `AfterCommit` (read the code paths of `Open`, `Resolve`, `ResolveAll`, `Notify`).
3. Every requirement ID of 01–03 maps to a named test (`make trace`).
4. Grep for `http.Client{`, `http.DefaultClient`, `http.Get(`, `net.Dial` outside `egress`: every hit is a test.
5. The Telegram notifier never returns an error carrying the request URL; the canary test covers a bot token.
6. The matrix test table equals the matrix in 03-api.md.
7. [docs/alerting.md](../../../alerting.md) and [docs/architecture.md](../../../architecture.md) match the built
   behavior.

## Block A Definition of Done

1. Every work package is committed with its report; nothing "partial" without an owner decision in the evidence
   file.
2. `make verify` is green with trace enforcing every untagged `S1-` ID of Block A.
3. `S1-PERF-1` and `S1-MAN-1` evidenced.
4. The reviewer checklist is "yes" or each "no" has an owner decision.
5. `docs/alerting.md` describes channels, rules, delivery guarantees, `allow_private_targets` and the netcheck
   targets, and `docs/dev/alerting.md` kinds, sources, events, the engine calls and their transaction rule and how
   to add a notifier; README links them;
   `CHANGELOG.md` has an Unreleased entry; the trace link check passes.
