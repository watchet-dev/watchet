# Stage 1 Block A — Work packages

Execute in order. Each package: write the listed tests first and see them fail, implement, run its check, make
one commit, report (format in [00-brief.md](00-brief.md#report-format)). After each package append its finished
prefixes to `IMPLEMENTED` in the `Makefile`, so `make trace` enforces them from then on.

---

## WP-01 Setup, migration, stores

**Creates:** `docs/evidence/stage-1.md`; `Makefile` target `build-alerttest-hub` (`verify` already enforces trace
only for `VERIFY_REQUIRED` = `S0-` plus `IMPLEMENTED`; add `S1-` there at the Block A Definition of Done);
`internal/hub/db/migrations/0005_alerting.sql`; golden schema; upgrade fixture from a Stage 0 DB; stores for the
new tables in their owning packages (`alerting/store.go`, `notify/store.go`, `maintenance/store.go`); settings
fields `netcheck_targets`, `retention_notifications_d` in `settings.Settings` and the settings PATCH.
**IDs:** S1-DB-1…6.
**Check:** `go test -race ./internal/hub/db/... ./internal/hub/alerting/... ./internal/hub/notify/...
./internal/hub/settings/...`, `make lint`, `make trace PREFIX=S1-DB-`.

## WP-02 Egress

**Creates:** `internal/hub/egress`, job `egress_addresses`, `App.Egress`.
**IDs:** S1-EGR-1…7, S1-WIRE-2 (the egress rule).
**Tests first:** a table of every refused range for IPv4 and IPv6 incl. mapped forms; hostname resolving to a
private address; redirect to a private address (two `httptest` servers behind an injected resolver); rebinding
(resolver answers public, then private); `AllowPrivate`; hub's own addresses; `HTTP_PROXY` ignored;
`Invalidate` closes idle connections (a counting listener).
**Check:** `go test -race ./internal/hub/egress/...`, `make lint`.

## WP-03 Netcheck

**Creates:** `internal/hub/netcheck`, health component `network`, route 77, settings validation.
**IDs:** S1-NET-1…4.
**Tests first:** fake dialer; one target up; all down for 2 min + 1 s → component fails; recovery and callbacks;
empty targets; `Confirm`; validation table.
**Check:** `go test -race ./internal/hub/netcheck/...`.

## WP-04 Alert engine

**Creates:** `internal/hub/alerting` (types, registries, seeding hook, `Open`/`Resolve`/`ResolveAll`/`Notify`,
routing, mute, recovery, reminders job, `hub_health` job and direct-send fallback with a `Notifier` lookup
interface so the package needs no `notify` import), `alerttest` module (tag-free package used by tests; the
binary includes it only with tag `alerttest`).
**IDs:** S1-ENG-1…18, S1-WIRE-1 (alerting part).
**Tests first:** the engine behaviors (dedupe, escalation, resolve to the channels
that got `opened`, combined message for a pending `opened`, rule match order, mute, re-notify, `Notify`, restart,
seeding idempotent and never re-enabling, mandatory kinds); a fake feature that writes its row and calls `Open`
in one transaction, failing before commit (neither exists) and after (both exist), for a state and a point alert.
**Check:** `go test -race ./internal/hub/alerting/...`, `make trace PREFIX=S1-ENG-`.

## WP-05 Delivery and Telegram

**Creates:** `internal/hub/notify` (sender, registry, test send), `notify/telegram` with golden files under
`testdata/`, `WATCHET_TELEGRAM_API_URL` in config and the env table, `apptest.WithTelegram`, `WithFakeNet`.
**IDs:** S1-OUT-1…9, S1-TG-1…4.
**Tests first:** outbox resumed after restart (insert pending rows, start the sender); order per incident and
channel; parallel channels; retry schedule 10/60/300 s and final failure with channel status; rate limit and
summary; pause while offline without counting; `channel_unavailable`; skipped row not overwritten by a late
success; golden payloads for every event incl. escaping and truncation; 401 and 429 handling; an error from a
failing dial contains no bot token.
**Check:** `go test -race ./internal/hub/notify/...`.

## WP-06 Maintenance and hub health

**Creates:** `internal/hub/maintenance` (registries, hourly, daily and weekly jobs, platform prune task, purge,
health components, restore hook).
**IDs:** S1-MNT-1…6.
**Tests first:** watermark catch-up after a 5 h gap; first run handles only the previous hour; prune never at or
after the watermark and in chunks; open incidents and pending rows never pruned; purge hooks in order, failure
retried next run, idempotent; health components with the fake clock; restore hook count.
**Check:** `go test -race ./internal/hub/maintenance/...`.

## WP-07 Quotas and limits

**Creates:** `internal/hub/quota`, routes 75–76, action rate limit `channels.test`.
**IDs:** S1-QTA-1…4, S1-API-8.
**Tests first:** create at the limit → 409 `quota_exceeded`; admin raises it with confirm → create works; lowered
limit keeps rows; unknown column → `validation`; rate limit 429 with `Retry-After`; `Invalidate` called after an
`allow_private_targets` change.
**Check:** `go test -race ./internal/hub/quota/...`.

## WP-08 Routes, audit, matrix

**Creates:** routes 44–74 in `alerting/api` and `notify/api`, access actions, audit entries, matrix rows.
**IDs:** S1-API-1…7, S1-API-9, S1-API-10, S1-MAT-1, S1-MAT-2.
**Tests first:** each route's contract (writable fields, masking per role, config merge on PATCH, rule
create/PATCH/DELETE errors, filters and paging); cross-workspace ids → 404; audit rows on success only; matrix.
**Check:** `go test -race ./internal/hub/...`, `make trace PREFIX=S1-API-,S1-MAT-`.

## WP-09 Dashboard

**Creates:** `internal/hub/dashboard`, route 59 (workspace only; there is no hub variant).
**IDs:** S1-DSH-1…5.
**Tests first:** ordering of problems; `recent` limit; a failing and a slow provider → `null` and 200; reserved and
duplicate keys; `notices`; `workspace` limits.
**Check:** `go test -race ./internal/hub/dashboard/...`.

## WP-10 Acceptance, memory, docs

**Creates:** `test/acceptance/alerting_test.go` (S1-A1…A3, A7), L2 scenario tests (S1-A4…A6, A8), `tools/memtest`
profile `alerting` with its seed, `docs/alerting.md`, README link, CHANGELOG entry, evidence rows.
**IDs:** S1-A1…8, S1-1, S1-2, S1-7, S1-PERF-1 (`[pi]`, run by the owner), S1-MAN-1 (`[manual]`, owner).
**Check:** `make verify`; once every Block A ID passes, add `S1-` to `VERIFY_REQUIRED` (Block B IDs, when they exist,
are then listed by prefix instead) and run it again.
**Done when:** the Block A Definition of Done in [04-verification.md](04-verification.md#block-a-definition-of-done)
holds except the owner's `[pi]`/`[manual]` rows, which are listed in the final report as pending.
