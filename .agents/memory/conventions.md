# Conventions

- A test of a spec criterion carries its ID in the name, underscores for dashes: `TestS2_A7_S2_5_ResultsSurviveCrash`.
  `tools/trace` matches tests to IDs; owner runs and manual checks are tagged in the spec.
- Fake-clock scenario tests: advance the clock in small steps and leave real time between them. The gateway closes
  a link whose pong misses a 10-second fake-clock timer, and a Stage 3 scenario failed under full-suite load when
  its step helper gave 1 ms of real time per fake second (2026-12-06). A fixed pause
  is not enough on a loaded CI runner, and neither is a larger fake-clock budget: a test agent whose link was closed
  does not reconnect. The step in `internal/hub/hostmetrics` waits for the hub's queued writes (2026-12-22).
- Under -race a request can reach the hub after the last fake-clock step and then wait on a fake-clock timer, such
  as the DB batcher's 5 s flush. A wait for its result first waits on the stopped clock, then moves it at real-time
  pace (`settle` in `internal/hub/hostmetrics`): a clock run ten times faster fired the hub's jobs and deadlines
  faster than the writes kept up, and the replay scenario never caught up on CI (2026-12-17). A network wait in hub
  code is bounded in real time (the sites `confirmation`, socket deadlines): its 4 s budget on a fast fake clock ran
  out before the netcheck answered and stored failed checks as `hub offline` (2026-12-17).
- The hourly maintenance job fails with pending metric minutes in the first minute and a half of each hour. The
  acceptance hub runs on the real clock, so a test that runs the job first waits for `metrics_state.minute_done`
  (`awaitHourlyMetrics` in `test/acceptance`); a run at 15:00:45 got HTTP 500 on CI (2026-12-17). In `apptest` the
  fake clock starts at 2026-01-01 00:00 UTC and `AwaitHourlyMetrics` moves it to 00:02: anything due within two
  minutes expires on the way, which S10-RET-1 counted only when the deadline job won the race (2026-12-17).
- Real-time waits in tests (context deadlines, polling loops) are hang guards, not speed limits: size them for
  -race on CI, where one SQLite write takes about 0.1 s (30 to 60 s). Fake-clock wait budgets also leave room for
  periodic checks that miss ticks under -race. Three 2 to 5 s guards and the S3-A7 fake-clock budget failed the
  first CI runs (2026-12-16).
- In `apptest`, a fake-clock advance past a job's next run lets the scheduler start that job in the background,
  racing the test's `RunJob`: a `SetFail` hook installed after the advance missed the scheduler's run, which then
  committed what the test expected to be stopped (S14-TGT-5, full-suite load, 2026-12-21). Install hooks before
  the advance and retry `RunJob` past `jobs.ErrRunning`, or make a row due in SQL without moving the clock.
- Under a fast fake clock a notification send can hit its timeout and be retried: count deliveries
  (`apptest.Hub.Delivered`) or distinct texts (`Telegram.Messages`), never Bot API requests (2026-12-16).
- A fake-clock deadline reaches real-time code as a date in the past: `context.WithTimeout` around a request and
  `net.Dialer` read it as real time and fail at once. A domain lookup test needed a fake clock started at the real
  time (2026-12-16); the SMTP session dials with `context.WithoutCancel` plus a cancel on the caller's context and
  bounds its socket with `clock.Real()` (2026-12-21).
- Collect registry answers for fixtures once, not in loops: whois.tcinet.ru (.ru) answered empty after a few
  queries in a row from the Pi and then refused it for hours (2026-12-16). Fixtures keep a registry's format with
  reserved names, never its real answer (owner, 2026-12-16): `internal/hub/sites/domain/testdata/whois/`.
- SPA: response types per area in `web/src/lib/api/types/<area>.ts`, typed exactly as that stage's `03-api.md`;
  data the API does not provide is left out, never faked; observers see no write actions (`auth.role(slug)`); every
  screen has loading, empty and error (with Retry) states.
- The shadcn-svelte CLI can hang on its prompts; when it does, write the component by hand on bits-ui in
  `web/src/lib/components/ui/<name>/` (2026-12, parallel SPA work).
- A dialog or sheet with form fields asks before it drops unsaved input (docs/design/app.md "Dialogs"): it passes
  `dirty` (`changed(baseline, fields)` from `common/unsaved.ts`, without password and code fields) to `Modal` or
  `Sheet`, and its Cancel calls the `close` their `footer` snippet receives; `open = false` skips the question and
  is only for a successful submit. One built on `ui/dialog` or `ui/sheet` directly wires `CloseGuard` and
  `CloseConfirm` itself (`sites/SiteSheet.svelte`) (owner, 2026-12-21: every form, not only the backup storage one).
- Agent: build information (`internal/version`) is read only in `cmd/agent` and passed into packages as a value
  (the hub still reads it in several packages); agent packages may import shared leaf contracts such as
  `internal/agent/release`, each allowed explicitly in the architecture test.
  A change to an architecture rule goes to the owner first (owner, 2026-12-15, after `backup/setup` read the
  version itself and S5-WIRE-2 was widened without asking).
- A new migration also changes `internal/hub/db/testdata/schema.sql` (the golden schema; no flag regenerates it,
  dump `sqlite_master` from a migrated test database). Tests read the last version instead of pinning it:
  `latestMigration(t)` in `internal/hub/db` and `test/acceptance`, the database's own version in the self-backup
  manifest test; fixture migrations take the numbers after the last released one (`failingSource`). Pinned numbers
  broke twice on 2026-12-16, when parallel branches added 0013, 0014 and 0015, and again at the v0.2.0 release,
  when `released.sha256` took 0014 and 0015 from the fixture (2026-12-17).
- A migration that rebuilds a table with `ON DELETE CASCADE` children runs `-- +goose NO TRANSACTION` and sets
  `PRAGMA foreign_keys = OFF` before its own `BEGIN IMMEDIATE … COMMIT` (`0016_site_types.sql`): inside goose's
  transaction the pragma is ignored and `DROP TABLE` deletes every child row, and `legacy_alter_table` does not
  prevent it. An upgrade test with child rows caught the first attempt (2026-12-16).
  It also writes its own version row as the last statement before `COMMIT` (S0-MIG-7): a kill before Goose's row left
  0020 and 0021 unable to run again (2026-12-22).
- Egress and probe tests that need a public address use well-known resolver addresses (`1.1.1.1`, `9.9.9.9`,
  `2606:4700:4700::1111`): documentation ranges such as `192.0.2.0/24` and `2001:db8::/32` are refused without
  private targets since S11-EGR-1, which broke the first egress test run (2026-12-16).
- Confirm actions that also need an authenticator code are marked twice: `Code: true` on the hub's actions
  (`internal/hub/access/actions.go`, and the backup actions in `internal/hub/backups/api/routes.go`) and
  `CODE_ACTIONS` in `web/src/lib/components/common/twofactor.ts`, which decides whether a dialog shows the code
  field. Change both together (S18-CNF-1).
- A query over another package's tables stays in the owning package and is handed over as a function: the group
  counts are functions in sites, servers and heartbeats (`SiteGroupCounts`, `GroupCounts`), registered with
  `groups.Service.RegisterCount` in the app registry. The architecture test S2-DB-4 refused sites SQL placed in
  `internal/hub/groups` (2026-12-21).
- A `PATCH` is decoded over a copy of the stored struct, and `json.Unmarshal` writes a list into the slice the copy
  shares with the original: clone the slice first when the code compares old and new. `dns_records` compared equal to
  itself and a new expected record was not checked at once (2026-12-23).
- A new table goes into the list of `internal/hub/app/tables_test.go` with its owner package, and with a reason if its
  rows outlive a purged workspace. A branch cut before the list existed passes its own CI and breaks `main`
  (2026-12-31).
- A new create route takes `rid` (`httpx.TakeRID` or a `RID` field) and looks the object up after the permission check
  and before the quota (S0-HTTP-20); its form sends `requestIds()`.
- A statement that reads a growing table whole fails `internal/archtest` (S0-DB-22): use an index, or list it there with
  a reason. Data that may be dropped on a low disk is written with `db.WriteGrowth`, everything else with `Write` or
  `WriteLow`.
- A job that works through objects uses `jobs.Each` (S0-JOB-7). A job whose failures are told in another way, or come
  from a workspace's own storage, sets `jobs.Job.OwnAlert` (S0-JOB-8). A notifier that sent the message but has
  something to say returns `*notify.Note`: the delivery stays sent, with that text.
- Two rows created in one millisecond of a fake clock have IDs in random order when a parallel test draws an ID between
  them (the ULID entropy is shared): a test orders by `rowid`. It broke a certificate test in CI once (2026-12-31).
- Branches with migrations merge in the order of their numbers, or `main` is not deployed until all are in: goose
  refuses a lower number on a database that has a higher one, and a hub from an earlier build of `main` does not start
  (2026-12-31).
