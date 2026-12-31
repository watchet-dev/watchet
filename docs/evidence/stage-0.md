# Stage 0 evidence

## Pi measurements

| ID | Command | Hardware, OS, disk | Result | Date | Commit |
| --- | --- | --- | --- | --- | --- |
| S0-PERF-1 | `make memtest RACE=0 MEMTEST_FLAGS=-run=TestS0_1 TMPDIR="$HOME/.cache/watchet-tmp"` | Pi 5, arm64, data path on SSD | Pass: idle RSS 16.6 MB (≤ 60 MB), peak during 10 parallel sign-ins 58.1 MB (≤ 100 MB) | 2026-11-24 | `a58fb50` |
| S0-3 | `make itest RACE=0 ITEST_FLAGS=-run=FirstRun TMPDIR="$HOME/.cache/watchet-tmp"` | Pi 5, arm64, data path on SSD | Pass: first run to health 200 in 176 ms (≤ 3 s), existing DB in 114 ms (≤ 2 s) | 2026-11-24 | `a58fb50` |
| S0-7 | `make build`, then `TMPDIR="$HOME/.cache/watchet-tmp" go test -v -count=1 -tags=itest,pimeasure ./test/acceptance -run '^TestPiSignInP95$'` | Pi 5, arm64, data path on SSD | Pass: sign-in p95 103 ms over 100 sequential sign-ins (≤ 500 ms) | 2026-11-24 | `a58fb50` |
| S0-AUTH-21 | `go test -v -count=1 -tags=pimeasure ./internal/hub/auth -run '^TestPiArgon2Median$'` | Pi 5, arm64 | Pass: argon2id `m=19456` KiB, `t=2`, `p=1` (final constants), median 69.0 ms of 20 (≤ 250 ms) | 2026-11-24 | `a58fb50` |
| S0-AUTH-22 | `make build`, then `TMPDIR="$HOME/.cache/watchet-tmp" go test -v -count=1 -tags=itest,pimeasure ./test/acceptance -run '^TestPiAuthTiming$'` | Pi 5, arm64, data path on SSD | Pass: median known email 75.5 ms, unknown email 78.5 ms (+4 %, within ±20 %) | 2026-11-24 | `a58fb50` |

Measured on a Raspberry Pi 5 Model B Rev 1.1, Debian 13 (trixie) arm64, kernel 6.18.50, data path on the USB SSD
(`/dev/sda2`, ext4); raw output kept by the owner (`~/watchet-pi-measure.log`).

Run the Pi rows from the checkout with `mkdir -p "$HOME/.cache/watchet-tmp"` and confirm the directory is
on SSD with `findmnt -T "$HOME/.cache/watchet-tmp"`. Record `date -I`, `git rev-parse HEAD`, hardware,
OS and the raw test output alongside each result.

## Manual checks

Since 2026-11-25 the install path is Docker (`docs/install.md`); the checks of the systemd exposure score were
removed with the systemd unit, and the release `v0.1.0-alpha` and its tag were deleted. Since Stage 8 the guide
installs the image of a published release.

| ID | Steps | Result | Date | Commit |
| --- | --- | --- | --- | --- |
| S0-DEP-6 | After the first release, on a fresh host with a domain follow [Start the hub](../install.md#start-the-hub): `compose.yaml` and `Caddyfile` as written, `docker compose up -d`, the admin command; sign in from another machine, open settings, then `backup create --out /data/install-create.tar.gz`, `backup list` and `backup download NAME --out /data/install-download.tar.gz` through `docker compose exec watchet /watchet`. | Pending owner install | | |
| S0-KEY-13 | On the same install follow [Rotate the encryption key](../install.md#rotate-the-encryption-key). | Pending owner rotation drill | | |
| S0-NAV-4 | Drag Sites past the last group and to "Hidden", Settings to the top, Overview far below "Hidden"; reload the page. | Pass: Sites stays last in the first group and Settings first in the last one; Overview stops above "Hidden", lands last in its group and has no eye and no "Hide"; the order is the same after a reload. A section unknown to the stored order is covered by the unit tests only. | 2026-12-24 | `e16732a` |
| S0-NAV-5 | In the customizing mode drag rows with the mouse and, at 390x844, by touch; use the arrow keys, the eye, Reset with its undo, Done and Esc; press a row without moving it; refuse the save; start from the collapsed sidebar; repeat in Russian and at 1280x640. | Pass: every step. Esc during a drag and a press without a move save nothing; a swipe outside the handle does not reorder; the focus stays on the handle; two hides within 100 ms are both saved; a refused save puts the menu back and shows only the error; Reset and Done stay in sight on the low screen; a half-typed name on the account page survives a menu change. Each change was checked on the build that made it, the last ones on this commit. | 2026-12-24 | `e16732a` |
| S0-NAV-6 | Hide Sites, which has a failing check, and look at "More" closed, open, collapsed to icons and on the page of the hidden section; right-click sections in the menu, under "More" and Overview; go through the menu with Tab. | Pass: the closed "More" carries the count 1 and the open one leaves it to Sites; it opens by itself on the page of Sites and is marked when closed there; "Hide" shows a message whose "Undo" returns the section to its place, a hidden one has "Show in the menu"; every section and "More" are reached with Tab. | 2026-12-24 | `e16732a` |
| S0-APP-1 | Block `/me`, create a workspace, then reload the tab; unblock it. | Pass: a 503 for `/me` keeps the user signed in; a new tab shows the error with Retry, and Retry opens the page. | 2026-12-31 | `8e20a8a0` |
| S0-APP-2 | Block the sign-out request and press "Sign out"; unblock it and press again. | Pass, in English and Russian: a message says the person is still signed in and the page works on; the second press opens `/login` without `next`. | 2026-12-31 | `8e20a8a0` |
| S0-APP-3 | Answer a poll and the save of a form with 200 and an HTML page. | Pass: the old rows stay with an error above them; the form stays open with its input and shows the error. | 2026-12-31 | `8e20a8a0` |
| S0-APP-4 | Unit tests: two answers in reverse order for a polled view and for a list. | Pass: the unit tests of the polling, the lists and the session. In the browser neither "Testing" nor the result of one site shows in the form of the next one. | 2026-12-31 | `8e20a8a0` |
| S0-APP-5 | Leave "Incidents, open" on screen while an incident opens and another resolves; change the filter with the request blocked. | Pass, in English and Russian: with more than one page on screen a resolved incident goes within 15 s and the rest stay; the old rows are dimmed until a slow answer; a blocked one leaves an error and no rows, and Retry reads them. | 2026-12-31 | `8e20a8a0` |
| S0-APP-6 | With an account zone other than the one of the browser: mute a site until a time, apply a custom range, get a restore token "as of" a time. | Pass: with the browser in New York and the account in Tokyo every time is read and shown in Tokyo time, saving an untouched mute keeps it to the millisecond, and a cleared hour is refused under the field with nothing sent. The error and the zone line were read in Russian too. | 2026-12-31 | `8e20a8a0` |
| S0-APP-7 | Fill in an invite while `/me` reloads; type a name in Account and switch the language; change a server in a second tab while its settings are open. | Pass: the typed email and name stay; the tags of the server follow the change, the typed name stays, and Save sends only the name. | 2026-12-31 | `8e20a8a0` |
| S0-APP-8 | Answer the summary with `servers: null`, then with all parts null; block the request for the groups. | Pass, in English and Russian: the unread parts are named and no first steps show; an empty workspace shows them; the groups dialog shows the error. | 2026-12-31 | `8e20a8a0` |
| S0-APP-9 | Make an invite, a webhook channel and new recovery codes; press Escape and click beside the dialog. | Pass: the invite link, the webhook secret, the install command, the restore token and the recovery codes stay on screen; there is no close button in the corner and the one at the bottom closes the dialog. | 2026-12-31 | `8e20a8a0` |
| S0-APP-10 | Block the save and switch a channel, an alert rule and a backup job. | Pass, in English and Russian: each switch returns to where it was and a message shows. | 2026-12-31 | `8e20a8a0` |
| S0-AUD-4 | Open the audit log of a workspace and of the hub, in English and in Russian. | Pass: actions and details in words in both languages, no JSON. The Target column keeps its types and IDs. | 2026-12-31 | `8e20a8a0` |

## Questions and deviations

| # | Item (ID) | Found | Proposal | Owner decision |
| --- | --- | --- | --- | --- |
| 1 | S0-CLK-2 | Go time.Now returns a local time with a monotonic reading. UTC conversion removes that reading. The public API cannot produce both properties on a non-UTC host. | Keep monotonic readings for the real clock and normalize to UTC at storage and display boundaries, or require UTC and drop the monotonic reading. | Keep the monotonic reading: `time.Local = time.UTC` in `cmd/`, `Real().Now()` = `time.Now()` (spec S0-CLK-2 amended). |
| 2 | S0-DB-3, S0-DB-5 | The binding callback type is func(*Tx) error, yet the nested-write and cancellation rules require the callback to receive a derived context. A nested caller using the original context is indistinguishable from another goroutine using the same context. | Pass the derived context as a callback parameter, or add a Tx.Context accessor and require nested work to use it. | Add `Tx.Context()`; nested detection and cancellation use it (S0-DB-3, S0-DB-5 and the API amended). |
| 3 | S0-MIG-3, S0-RUN-3 | Goose commits each successful migration before applying the next. Requiring a byte-identical DB after any startup migration failure conflicts with retaining those successful migrations when a later one fails. | Keep per-migration commits and narrow startup atomicity for the migration step, or require the whole upgrade to roll back and revise the migration contract. | Keep per-migration commits; S0-RUN-3 excludes a failing migration, which follows S0-MIG-2/3 (amended). |
| 4 | S0-STORE-3, S0-INV-4 | Join receives only a token. The workspace-scoped invite store requires a workspace ID and therefore cannot resolve the join target from the request. | Allow a separate token-hash scope lookup that returns only the invite and workspace IDs, then load and change the invite through the scoped store. | Allow a global lookup by secret hash returning ids only, then scoped functions (S0-STORE-3 amended). |
| 5 | S0-RUN-3, S0-MIG-2 | Snapshot retention can fail after migrations have committed. This is a startup error from the migration step, but the DB has changed and no migration actually failed. | Define post-commit snapshot retention errors as warnings with a retry, or explicitly include them in the migration-step exception. | Cleanup failure = warn + retry on next start (S0-MIG-2 amended). |
| 6 | S0-HLT-1, S0-HTTP-8 | An unhealthy response must be a 503 health snapshot, while the general rule requires an error envelope on every API 503 and lists no health exception. | Add a health exception to the general error-envelope rule and retain the route-specific health response. | Health 503 keeps the snapshot body; listed as an exception in S0-HTTP-8. |
| 7 | S0-LOG-3 | HTTP cannot replace the status or body after a handler has committed a response. The panic rule requires HTTP 500 even on streaming routes. | Require 500 before the response is committed and log and abort the stream if a panic happens afterward. | 500 envelope before headers are written; after that abort the connection (S0-LOG-3 amended). |
| 8 | WP-09 harness self-test | WP-09 requires the harness self-test to use setup, login and confirm before the production routes are created in WP-10. | Land the TLS harness, restart and test-module support in WP-09, then finish the route-dependent harness methods and self-test alongside WP-10. | Accepted as done (ordering only). |
| 9 | S0-AUTH-10, S0-AUTH-13, S0-AUTH-14 | WP-10 asks for each limiter and revocation path, and the CSRF requirement includes invite accept. The invite, user management, CLI and download routes are created after WP-10. | Keep the WP-10 proof for setup and account routes. Add invite and user coverage in WP-11, CLI revocation coverage in WP-13, and the download limit proof when that route exists. | Accepted: invite/user paths in WP-11, CLI revocation in WP-13, download limit with WP-14's route. |
| 10 | S0-AUD-1, S0-AUD-2 | Shared JSON types require ULID IDs for AuditEntry; migration 0004 gives audit entries integer primary keys and the route does not define a public ID mapping. | Specify audit IDs as integer exceptions to the shared JSON rule, keeping the existing schema and keyset ordering. | Integer audit ids accepted (shared JSON types amended). |
| 11 | S0-WS-4, S0-WS-6 | For suspend, resume or delete of a deleted workspace, S0-WS-4 specifies invalid_state while S0-WS-6 specifies workspace_deleted. | Give the deleted-workspace refusal explicit precedence for non-restore mutations. | `workspace_deleted` takes precedence for non-restore transitions (S0-WS-4 amended). |
| 12 | S0-HTTP-2, S0-MAT-1, S0-MAT-5 | WP-11 requires the matrix to execute every production route and every confirmation path, including routes first registered by WP-12 through WP-14; the audit rows also depend on question 10. | Add available production routes and both probes now; complete the proof against the combined registry once all listed routes are present. | Complete the matrix in WP-15 against the merged route set. |
| 13 | S0-BAK-8, S0-BAK-9 | Restoring migration 1–3 before pending migrations run cannot write the required hub.restored row because migration 4 creates audit_log. | Require migration 4 as the restore floor, or authorize the audit migration before the restore transition. Restore refuses a pre-audit snapshot before swapping. | Restore floor = migration 4 (S0-BAK-7 amended). |
| 14 | S0-BAK-8 | Adding 10 000 may reuse issued identifiers if a restored counter is far behind, or when a clean directory has no high-water marks. | Provide authoritative counter high-water marks for recovery and specify an advance above both marks. Restore refuses unsafe or unverifiable counter-bearing snapshots. | No refusal: max(restored + 10 000, replaced + 1); clean dir relies on the 10 000 gap, documented (S0-BAK-8 amended). |
| 15 | S0-BAK-1, S0-BAK-5, S0-BAK-10, S0-HTTP-19 | SQLite cannot atomically commit an audit row and publish a filesystem archive or export. A rename or directory sync can fail after the audit commits. | Use audit-before-publication and define recovery semantics for committed audit rows whose archive was not published, or specify a cross-resource recovery protocol. | Archive fsynced under temp name before the audit tx, rename after commit; rename failure → error, audit row stays (S0-BAK-1 amended). |
| 16 | S0-BAK-8 | The package-level Restore API receives no service or module registry, while restore hooks are registered on an app-scoped service and the server must be stopped. | Define a CLI restore registration phase. The service restore method exercises ordered hooks. Stage 0 CLI invokes the built-in transition. | `App.RestoreHooks()` runs Register without Start; `Restore` takes the hooks (API amended). |
| 17 | S0-DEP-2 | The local Docker daemon reports `MemoryLimit=false` and the kernel omits the memory controller. Docker accepts the Compose setting but reports `HostConfig.Memory=0`. | Retain the 200 MiB assertion and rerun it on a Docker host with the memory controller enabled. | Environment only (Pi OS has no memory cgroup); proven in CI. |
| 18 | S0-CFG-1, S0-3 | The existing-database startup with a relative data directory failed with `invalid uri authority: dist`. An absolute path passed. The host identifies as Pi 5, so its timings cannot satisfy the Pi 4 requirement. | Normalize the database path in read-only inspection and add a relative-path restart regression. Measure the cold-start limits on the required Pi 4. | Bug: fix in the WP-15 run. |
| 19 | S0-BAK-1, S0-BAK-10 | A portable rename can overwrite a destination created concurrently, violating the refusal without force. Go has no portable exclusive rename operation, and the OS-specific wrapper module is outside the allowed direct dependencies. | Keep atomic exclusive publication with a same-directory hard link without force, or approve per-platform exclusive rename wrappers. Force and internal archives use rename. | Pending. |
| 20 | S0-BAK-8 | For a counter near the signed SQLite INTEGER limit, the mandated offset or increment is unrepresentable. | Define a counter exhaustion contract or provide a wider representation. The strict schema rejects the overflow and the staged database is discarded. | Pending. |
| 21 | S0-MAT-3 | The blanket deleted-workspace admin result conflicts with the explicit T1/T2 policies for an admin who is not a member. | Apply the deleted-workspace read and write results to routes whose policy grants admin access. T1/T2 continue to deny this actor. | Pending. |

## Work package checks

### WP-01

- Test-first run failed on missing trace and architecture implementations. Planted source violations then failed every architecture check after implementation. The output identified time.Now, database/sql, math/rand, os.Getenv, fmt.Println, http.HandleFunc and ServeMux.HandleFunc, an http.Client literal, InsecureSkipVerify, redact.Allow, and the agent's database/sql dependency. All fixtures were removed.
- Build and lint passed. The Go 1.27.4 race runtime on the Pi aborted before tests with `ThreadSanitizer: unsupported VMA range` and `Found 39 - Supported 48`. The kernel is configured with CONFIG_ARM64_VA_BITS_39. CI retains race instrumentation.
- The same suite without race instrumentation passed, with 100% internal coverage. Default and WP-01-prefix trace passed on those results. Default trace prints pending automated requirements from later packages as uncovered. Explicit prefixes and verification enforce test coverage for all selected requirements.

### WP-02

- Tests for the fake clock, buckets and redaction failed before implementation on missing APIs. The race runtime failed at startup as in WP-01. The fake clock implements UTC, and the Real constructor is held for the S0-CLK-2 decision.
- The limiter represents fractional tokens as integer refill credit. This provides exact retry durations and the specified floor on Charge without introducing a dependency.
- Lint and the non-race suite passed, including 93.14% redaction coverage. Trace passed for the completed requirements.

### WP-03

- Test-first compilation failed on missing DB, transaction and batcher APIs. Open, writer queues, transaction hooks, read pool, disk/WAL checks, snapshots, batcher and IDs are implemented. Cancellation is enforced by the transaction context and tested; the marked callback context for reliable nested detection is pending the API decision above.
- Lint and the non-race suite passed. Trace reports the implemented DB IDs and the store ID generator as passed and the read deadline as review. Race execution remains blocked by the Pi kernel virtual address range.

### WP-04

- The migration tests initially failed on missing migration entry points. Store tests initially failed on missing store packages. The four embedded migrations are copied verbatim from the spec. The golden includes the Goose metadata table and all application schema statements.
- Existing database versions are checked through a read-only connection before any writer pragmas. Snapshot retention matches pre-migration filenames and preserves pre-restore files. The failing-migration test starts from an existing schema and verifies the snapshot, failed filename and rollback of the failed transaction.
- All four migration files matched the specification byte for byte. The DB suite passed 30 shuffled runs without race instrumentation. Final coverage passed at 90.06% overall, 88.89% auth, 100% access and 93.14% redaction. The gate merges coverage for the same source block across test packages.
- `make lint test trace` passed lint, then failed at test startup on the 39-bit VMA mismatch. The separate WP-04 race command failed for the same reason. Default trace and the explicit migration/store ID selection passed with the non-race results. The docs check and a five-second redaction fuzz run passed.

### Settled questions and local checks

- The UTC real clock, marked transaction context and invite scope lookup were tested against the missing APIs first. The migration fixture now applies one successful migration before the injected failure and verifies that its version survives.
- The Pi uses `RACE=0` for local tests. Default test instrumentation remains enabled.

### WP-05

- The keyring and envelope tests failed first on missing APIs. The keyring uses app-scoped field registration; field names are validated SQL identifiers before they are used to count missing keys.
- The secrets tests and both ten-second fuzz targets passed. The full tests passed with 87.10% secrets coverage. The key trace passed for the WP's unit IDs.

### WP-06

- Config, module lifecycle, jobs and health tests failed first on missing packages and APIs. The hub uses a read-only preflight for an existing key check, stored origins and foreign keys before opening SQLite for writes.
- The router registration scaffold is present here because the binding Module API takes a router and the health module registers its route. The route, job, health and secrets registries freeze before any module starts. Hook-owning services arrive in their work packages.
- The targeted suites and required trace IDs passed. End-to-end startup and shutdown acceptance remains assigned to WP-15. The post-commit retention question above leaves that edge of startup unspecified.
- A blocked-module test reproduced shutdown exceeding the deadline and passed after the shutdown guard. A Pi loopback smoke test verified health, data-dir locking, SIGTERM and WAL cleanup, key file mode, and byte-identical DB preservation with a wrong key.

### WP-07

- The router, decode and paging tests failed first on the missing APIs. A follow-up header test reproduced a handler overriding security headers before the fix.
- Router callbacks supply the session principal, machine authenticator and workspace resolution. Test consumers exercise both credential paths and workspace visibility. Production session and machine authenticators arrive in their assigned work packages.
- The health 503 keeps the health snapshot. Every router-generated API error follows the common envelope, with bodyless foreign-host and HEAD responses. Panics before a response is committed return HTTP 500. The two conflicting edge cases are recorded above.
- All four HTTP fuzz targets and the origin fuzz target passed at five seconds per target. The loopback smoke test returned 421 for a foreign Host.
- Final lint, tests and trace passed with `RACE=0`, including each package's selected trace IDs. Statement coverage was 84.00% overall, 87.10% for secrets and 90.82% for HTTP. The project docs check passed.

### WP-08

- The auth tests first failed to compile against the missing services. The package tests then passed for PHC encoding and upgrade rollback, the two-slot limiter, dummy verification, sessions, cookie modes, activity touches, and confirm token binding and consumption.
- `go test ./internal/hub/auth/...` and `make lint RACE=0` passed. The WP-08 automated IDs passed in trace. Local race execution remains unavailable on the Pi's 39-bit virtual address space.

### WP-09

- The access and harness tests first failed to compile against the missing services. The subsequent tests proved transactional policy rechecks, rollback after audit insertion, confirmation burn on rollback, typed audit metadata and metrics authentication.
- The TLS harness starts the same app modules as the production server, captures logs and restarts against the same database and fake clock. Its setup, sign-in and confirm proof depends on WP-10 routes (question 8).
- The access and harness suites and the lint target passed. Harness tests ran with access to loopback sockets.

### WP-10

- The setup, account and route-dependent harness tests first failed to compile against the missing APIs. Setup then passed concurrency and audit-failure rollback tests. The account suite proved browser session revocation, cross-origin rejection and the login and confirmation limits. The injected hasher test proved the per-IP and per-pair refusals happen before hashing, and right-password login resets only the pair.
- Setup logging follows the configured output format and emits the initial instructions and expiry warning at restrictive log thresholds. A regression test reproduced setup instructions being filtered out at the error threshold. A separate regression reproduced an escaped fixture metric credential in audit JSON. Both passed after the fixes.
- The WP-09 harness now completes setup, signs in, fetches and uses a confirm token, advances the fake clock, verifies the session and database survive restart, and verifies confirmation tokens do not. The default fixture workspace is named `w` and uses the slug `ws` to meet the slug length rule. Registry methods are scoped to the app's access service so independently started hubs do not share registrations.
- Full tests use `RACE=0` on the Pi. Coverage of future invite, user administration, CLI and download paths is tracked in question 9.
- `make lint test trace RACE=0`, the three WP trace selections, the setup code fuzz smoke, and the project docs check passed. Statement coverage was 86.98% overall, 91.17% for auth, and 85.08% for access.

### WP-11

- The first workspace, membership, invite, join and user route tests failed on 404 responses before route registration. The hook and concurrent-accept/revocation cases were added after that run.
- The implemented routes use scoped store queries and transaction-time policy checks. The route proofs include single-use links, rollback on hook failure, user session revocation, and concurrent invite acceptance and administrator revocation.
- Audit reads depend on question 10. The disputed deleted-workspace lifecycle requests are refused before mutation and currently follow the transition's invalid-state path. The full matrix depends on question 12. The membership route inventory and both test-only policies are exercised.
- The workspace hook context uses one contextcheck suppression because the checker cannot trace the derived request context through Tx.Context; using it preserves nested-write detection.

### WP-12

- The settings and metrics tests initially returned 404, the GC test found no registered job, and the heartbeat tests could not build before its package existed.
- The settings tests prove merged validation, locked and confirmed URL changes, change-only audit metadata and re-scheduling through a test job. WP-13 supplies the production backup job.
- System and metrics output are covered with a fixture credential and heartbeat path. The metrics token and setup code both use constant-time comparison. Session cleanup tests set a zero free-space reserve so the host's temporary filesystem size does not affect expiration assertions.
- Lint and the full instrumented-coverage suite passed with RACE=0. All WP-12 automated IDs passed their explicit trace selection.

### WP-13

- The initial self-backup and CLI tests failed to compile against the missing packages. Separate regression tests reproduced same-second archive retention discarding the newest backup and restore moving the counter behind a known issued value.
- Tests exercised concurrent database writes during snapshotting, archive structure and checksum, retention, disk and lock refusal, archive entry and size validation, wrong keys, session and invite invalidation, ordered restore hooks, counter advancement, preservation of the previous database and live CLI revocation. The settings schedule test now uses the production backup job.
- Backup and export publication follows a committed audit row. Restore refuses archive schemas below migration 4 and counter-bearing snapshots without safely recoverable high-water marks. Questions 13–16 record the unresolved contracts.
- Restore uses one contextcheck suppression because the transaction-derived context is required for the restore hooks and the analyzer does not follow Tx.Context.
- The hub suite, 10-second restore fuzz run, final lint/test/default trace, explicit WP-13 trace and project docs check passed with RACE=0. System statement coverage was 84.19%, and each package met its gate. The explicit WP-11 trace still flags the three audit requirements and the five complete-matrix requirements.
### WP-14

- The SPA and both download suites failed first on missing handler entry points. The size suite failed first on missing build artifacts. The existing version-only agent stub and SPA embed contract met their tests without changes.
- The SPA and default download suites passed without race instrumentation. The tagged download suite checked all three Linux architectures, lengths, checksums, HEAD responses, the write deadline and concurrency rejection. CI runs the tagged suite with the race detector.
- `make build-all size` passed. The build produced agent-tagged Linux amd64/arm64 and Darwin arm64 hubs, plus the host hub without agents for the size gate. `FuzzSPAPath` passed its five-second smoke run.

### WP-16

- The proxy configuration, runtime and auth tests failed first on the absent deployment files. The unit directive check and split Caddy route check passed after implementation.
- The runnable Compose smoke checks passed over TLS with Caddy's internal CA. Docker inspect confirmed UID 65532, the configured healthcheck command, the read-only root, tmpfs, dropped capabilities, no new privileges, named data volume, no published hub port and the trusted Caddy address. Through Caddy, the UI shell and hub health returned 200, the split machine host returned the checksum-matching arm64 agent, and Caddy returned 404 for the UI root and account API on that host.
- The 200 MiB Docker memory assertion remains enabled in the full suite. The local host has no memory controller, as recorded in question 17.
- `goreleaser release --snapshot --clean` produced two hub and three agent archives, five SPDX SBOMs, `SHA256SUMS`, a snapshot-only Cosign bundle and the two local Docker platform images. All ten checksum entries passed. The arm64 snapshot image printed its stamped version. Snapshots sign with an ephemeral key. Tag builds use GitHub OIDC for keyless signing. The separate source Dockerfile build passed for linux/amd64 and linux/arm64.
- `systemd-analyze security --offline=yes deploy/watchet.service` reported exposure 1.8. The installed-unit check remains pending.
- Supplemental cold-start smoke on 2026-11-24, commit `a1ceca3`, Pi 5 Model B Rev 1.1, Debian 13 arm64, USB SSD: `dist/watchet serve --dir <absolute SSD directory> --http 127.0.0.1:18931`, polling HTTP health every 10 ms, reached 200 in 87 ms on first run and 33 ms on restart. The owner run on the amended Pi 5 target is pending.
- `make lint test RACE=0` passed with 83.96% internal statement coverage. Default trace, tagged proxy lint and the project docs check passed.
- Pending merge with WP-08…13: `S0-A14` real setup/login cookies, cross-origin POST rejection, audited client IP and IP-based throttling, authenticated split-origin UI access, Docker healthy state from the `healthcheck` CLI, install-guide CLI exercises, and the authentication-dependent Pi measurements. `make verify` also needs WP-15 acceptance tests and the combined build-tag test results.
- Pending on the target systems: binary/systemd and Compose/Caddy fresh installs, installed-unit security analysis, key rotation rehearsal, real tag and private arm64 image verification, Pi 5 timings and memory profiles.

### Settled questions 10–18 follow-up

- Regression tests first reproduced the relative-path SQLite authority error, invalid-state precedence, refusal of a recoverable counter and auditing before a CLI export could be staged. The restore registration test first failed to compile against the missing API.
- SQLite audit row IDs already use int64. The audit JSON routes use integer IDs in the access-matrix change. Migration 4 was already the enforced restore floor. The deployment memory check belongs to the proxy follow-up.
- Backup creation stages the local archive and CLI export before the audit transaction. Publication follows commit. See question 19 for exclusive export publication.

### WP-11 merged access matrix

- Audit view tests first returned 404 for unregistered audit routes. The merged matrix also exposed an expired socket write deadline on the untagged download route. The streaming deadline now applies only in the build that streams agents.
- The matrix checks registration in both directions, exercises all catalogued routes and both probes, and checks every confirmation action through HTTP. Deleted workspace probe expectations retain the explicit membership policy pending question 21.

### WP-15

- The first tests found missing tagged artifacts and a pre-Stage-0 binary without setup. The canary suite also rejected a deliberately broken build that logged a synthetic setup password under a body field.
- Acceptance runs the real hub, agent-tagged build and failing-migration build. The socket sampler stops before process teardown so descriptor permissions on an exiting process cannot affect detection.
- All 11 fuzz targets passed at five seconds per target. The local instrumented memory profiles ran with RACE=0. Owner-only Pi and manual proof remains pending in the tables above.

### WP-16 merged deployment checks

- The pre-fix proxy runtime test reproduced a zero-byte container memory limit on this Pi. The Docker daemon reports `MemoryLimit=false`. Only the standalone 200 MiB assertion is skipped in that environment. CI retains the assertion on a Docker host with memory cgroups.
- Single and split origins test real setup and sign-in cookies, cross-origin refusal, Caddy's audited client IP, the shared throttling key across spoofed headers, and authenticated UI access. Docker health must report healthy and record a successful CLI exit.
- The split-origin config test uses the complete app registry. Verification gathers tagged results before strict traceability checks.

### Security review follow-up (owner, 2026-12-20)

- A review with proof tests found three sign-in throttling gaps: abandoned attempts in the `login_email` delay held
  the 32 slots for free, successful hashes were never counted, and IPv6 /64 keys let one /56 or /48 multiply
  `login_ip`. S0-AUTH-24…26 close them; `VerifyCurrent` now settles after the caller's write (S0-AUTH-23).
- Limit sizes: `hash_ip` and `hash_user` 60 hashes / 15 min, `login_net` 100 failures / 15 min per /48. Sign-in
  gets no per-account hash budget, since anyone could spend it and lock the account.
- IPv6 stays: the operator's DNS and proxy decide whether clients arrive over IPv6, the hub only throttles it
  correctly; no setting.
- Residual risk, accepted: keeping one email under a sustained lock-out after S0-AUTH-24 takes about 2,900 IPv4
  addresses or about 150 IPv6 /48s every 15 minutes. Anyone who shares the owner's /48 (a mobile carrier, a
  hosting provider, a VPN exit) can get sign-ins from that /48 refused with 100 failures per 15 minutes, as anyone
  behind a shared IPv4 address can with `login_ip`; other networks are not affected.
- `/api/watchet/health` shows the version and failure details only to a signed-in hub admin (S0-HLT-1).
- The errtrack per-project slot taken before a slow body is read (S4-ING-5) stays as specified.
