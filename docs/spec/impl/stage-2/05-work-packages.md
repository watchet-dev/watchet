# Stage 2 — Work packages

Execute in order. Each package: write the listed tests first and see them fail, implement, run its check, make
one commit, report (format in [00-brief.md](00-brief.md#report-format)). After each package append its finished
prefixes to `IMPLEMENTED` in the `Makefile`, so `make trace` enforces them from then on.

---

## WP-01 Setup, migration, stores

**Creates:** `docs/evidence/stage-2.md`; `Makefile` targets `test-sites` (tag `egresstest`, joined to `verify`)
and `build-sitestest-hub`; `internal/hub/db/migrations/0007_sites.sql`; golden schema; upgrade fixture from a
Block B DB; the schema-version bump in the existing migration tests; `internal/hub/sites/store.go` with the
store functions for every new table; the `sites.headers` secrets field in `app.RegisterSecrets` and a keyed
backup and restore check.
**IDs:** S2-DB-0…7, S2-WIRE-2 (architecture test skeleton).
**Check:** `go test -race ./internal/hub/db/... ./internal/hub/sites/...`, `make lint`, `make trace PREFIX=S2-DB-`.

## WP-02 Egress additions, test seam, metrics hook

**Creates:** `egress.Allows`, `Probe`, `DialWorkspace`, `RootCAs`, the `egresstest` hook file and its `cmd/hub`
counterpart; the `S2-ARCH-1` scan; the `settings/api` `Extra` metrics hook and `app.App.Metrics`.
**IDs:** S2-EGR-1…4, S2-ARCH-1, S2-OBS-1 (the hook; the sites metrics come in WP-06).
**Tests first:** `Allows` against the Stage 1 range table; probe client does not follow redirects; insecure
variant accepts a self-signed target and the normal one refuses it; `Invalidate` retires both probe clients;
`DialWorkspace` refuses a private address; the untagged build has no `SetTestHooks`; an extra metrics writer
appears in the output.
**Check:** `go test -race ./internal/hub/egress/... ./internal/hub/settings/...`, `make test-sites`, `make lint`.

## WP-03 HTTP probe

**Creates:** `internal/hub/sites/probe` (HTTP probe, status grammar, keyword matcher, error normalization).
**IDs:** S2-PRB-1…8.
**Tests first:** the probe rows of the mapping table in 04-verification.md; latency excludes the body read;
timeout across a redirect chain; User-Agent default and override; header values masked in a debug log.
**Check:** `make test-sites`, `go test -race ./internal/hub/sites/probe/...`.

## WP-04 TLS probe and SSL evaluator

**Creates:** TLS probe in `probe`; the SSL evaluator in `sites` (pure: stored target + `TLSResult` + thresholds →
field updates and engine calls); fixture certificates generated in tests from a test CA.
**IDs:** S2-TLS-1…3, S2-SSL-0…5.
**Tests first:** valid; expiring at 14 and 3 days (warn 14, crit 3); expired; not yet valid; wrong host;
self-signed; renewal resolves; IP literal without SNI; unreachable twice for a standalone and a linked target;
offline connect not counted.
**Check:** `make test-sites`.

## WP-05 State machine, writer, alerts

**Creates:** the state machine, the `site_results` batcher and its write function, status log writes, alert
kinds and the `site` and `ssl` resolvers.
**IDs:** S2-REV-1, S2-REV-2, S2-SM-1…6, S2-WR-1…4, S2-ALR-1…4, S2-SSL-0 (wiring into the writer).
**Tests first:** transition table; property test of `S2-SM-5`; not-counted results (stale rev, paused, hub
offline); ts collision; dropped result on a full queue; deleted site skipped; resolvers' mute rules incl. a target
linked to a muted and an unmuted site.
**Check:** `go test -race ./internal/hub/sites/...`, `make trace PREFIX=S2-SM-,S2-WR-,S2-ALR-`.

## WP-06 Scheduler and runs

**Creates:** `internal/hub/sites/schedule`; check runs, confirm retry, netcheck confirm, `S2-SCH-6` key rules,
start and stop, the `checks` health component, the sites metrics, `App.Sites` and the module.
**IDs:** S2-SCH-1…8, S2-REV-3, S2-RUN-1…4, S2-HLT-1, S2-OBS-1 (sites metrics), S2-WIRE-1.
**Tests first:** fake clock: first-run spread and restart cadence, ±5 % jitter, a slow run skips its next slot,
`RunNow` joins a running key, `After` retry, 25 ms spacing with 20 due keys, `Remove` while running, stop drains
then cancels; runs: retry only after a counted scheduled failure that left the site not `down`.
**Check:** `go test -race ./internal/hub/sites/...`, `make test-sites`.

## WP-07 Write routes

**Creates:** `internal/hub/sites/api` routes 89–97 and 102–107 handlers for create, PATCH, delete, pause, resume,
SSL create, PATCH, delete; validation; header masking and merge; SSL linking; quotas; access actions; audit.
**IDs:** S2-VAL-1…7, S2-API-0, S2-API-2…4, S2-API-12…14, S2-API-16…18, S2-LNK-1…3, S2-MNT-4.
**Tests first:** each validation rule and its field error; quota at the limit; header PATCH with `••••`, a new
value, a removed name, and `••••` for an unknown name; a host or port change relinks and removes the old auto
target, a path change keeps it; cross-workspace ids → 404; audit rows on success only; canary header value;
revisions bumped by PATCH, pause and resume.
**Check:** `go test -race ./internal/hub/...`, `make test-sites`, `make trace PREFIX=S2-VAL-,S2-LNK-` (the
other IDs of this package join `IMPLEMENTED` one by one; `S2-API-` and `S2-MAT-` are complete after WP-08).

## WP-08 Read routes and actions

**Creates:** routes 89, 91, 96–101, 104, 107 read and action handlers; uptime maths; latency and sparkline
queries; dashboard keys `sites` and `ssl`.
**IDs:** S2-API-1, S2-API-5…11, S2-API-15, S2-RUN-5, S2-RUN-6, S2-UP-1…4, S2-DSH-1, S2-DSH-2, S2-MAT-1 (the
whole matrix, now that every route exists).
**Tests first:** uptime maths tables (gap longer than 2 × interval, paused span, creation inside an hour, hour
with only not-counted checks, a day under 50 % coverage); reads mixing rollup rows and live hours; latency ranges
and step; check-now joins a running scheduled check; check-now on a paused site; test draft stores nothing; rate
limits; dashboard ordering and counts.
**Check:** `go test -race ./internal/hub/...`, `make test-sites`.

## WP-09 Maintenance and lifecycle

**Creates:** the `sites` maintenance task, prune, the purge hook, the workspace status hook.
**IDs:** S2-MNT-1…3, S2-MNT-5 (`[pi]`: the seeded measurement tool, run by the owner).
**Tests first:** rollup of a closed hour equals the live computation; re-run idempotent; prune boundaries incl.
the newest status row before the cutoff kept; purge in chunks and idempotent; suspend removes keys, reactivate
adds them.
**Check:** `go test -race ./internal/hub/sites/...`.

## WP-10 Acceptance, memory, docs

**Creates:** `test/acceptance/sites_test.go` (S2-A1…A3, A6, A7), L2 scenario tests (S2-A4, A5, A8),
`tools/memtest` profile `sites`, `docs/sites.md`, README link and env row, CHANGELOG entry, evidence rows.
**IDs:** S2-A1…8, S2-3…6, S2-1 and S2-2 (`[pi]`, owner), S2-MAN-1 (`[manual]`, owner).
**Check:** `make verify`; once every Stage 2 ID passes, add `S2-` to `VERIFY_REQUIRED` and run it again.
**Done when:** the Definition of Done in [04-verification.md](04-verification.md#definition-of-done) holds except
the owner's `[pi]`/`[manual]` rows, which are listed in the final report as pending.
