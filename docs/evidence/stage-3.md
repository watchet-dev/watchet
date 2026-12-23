# Stage 3 evidence

## Pi measurements

| ID | Command | Hardware | Result | Date | Commit |
| --- | --- | --- | --- | --- | --- |
| S3-1 | `tools/memtest` profile `agent-metrics` | Pi 5 | Pending owner run. Profile commands are below. | | |
| S3-2 | `tools/memtest` profile `agent-metrics` | Pi 5 | Pending owner run. Profile commands are below. | | |
| S3-4 | Seed a full-retention database and make 20 calls to route 111 with `res=auto` for a 24-hour chart | Pi 5 | Pending owner run. Seeder and measurement commands are below. | | |
| S3-7 | `tools/memtest` profile `servers` | Pi 5 | Pending owner run. Profile commands are below. | | |
| S3-8 | `tools/memtest -profile combined` | Pi 5 | Default phase passed with the Stage 4 error load added (`S4-7`): peak RSS 34.3 MB, worst per-minute mean write 18 ms, writer queue 9, live ack p99 5.17 s, check drift p99 23 ms, no `busy` replies, peak WAL 4.3 MB, no false incidents. Maximum phase pending an overnight owner run. | 2026-12-07 | 90f738e |
| S3-MNT-6 | `tools/memtest -profile combined -phase max` | Pi 5 | Pending owner run. The maximum phase measures the hourly task against the 60-second gate. The default phase's :05 run took 0.07 s with result `ok` (gate 30 s). | | |
| S3-REL-1 | `make acceptance-stage3` | Pi 5 | Pending owner release run. Automated subprocess results are recorded below. | | |

## Manual checks

| ID | Steps | Result | Date | Commit |
| --- | --- | --- | --- | --- |
| S3-MAN-1 | Rerun the Pi agent install command with `--docker`, enable `docker_enabled` via route 81, compare route 110 with `df -x tmpfs -x devtmpfs -x overlay` (exclude `/boot/firmware`), `docker ps`, and `top`, and run `make test-hostproc`. | Pending owner run. | | |
| S3-MAN-2 | Stop one running container and check for one Telegram `container_down` after about two minutes. Start the container and check for one `resolved`. Bring down another Compose project and check for no message. | Pending owner run. | | |

## Automated checks

| IDs | Check | Result |
| --- | --- | --- |
| S3-DB-0, S3-DB-1, S3-DB-3, S3-DB-4 | `go test ./internal/hub/db/... ./internal/archtest ./internal/hub/selfbackup` after `make agents` | Passed. Before migration 0008 and the ownership scan, the new tests failed on schema version 7, missing tables and columns, and undetected writes. |
| S3-DB-0, S3-DB-1, S3-DB-3, S3-DB-4 | `go test ./tools/trace` and `make trace RACE=0` | Passed. The inline-tag tests first failed with `uncovered`. All nine Stage 3 owner runs report `pending`. |
| S3-DB-2 | `go test ./internal/hub/db/... ./internal/hub/hostmetrics/...` | Passed. Scoped store tests first failed because the store was missing. |
| S3-DB-5 | `make test-storage RACE=0` | Passed. No separate failing run of the tagged storage test was recorded. Raw and minute tables used 51,773,440 bytes (80 MB limit), and hourly tables used 33,062,912 bytes (50 MB limit). Page counts were 3,462 raw, 4,592 host minute, 4,586 disk minute, 3,991 host hour, and 4,081 disk hour. |
| S3-GW-1…3, S3-SRV-1…3, S3-AMD-1…2, S3-ENG-1 | Gateway, agent, alerting, and server package suites, `make lint`, and `make trace RACE=0` | Passed. The four new test files first failed to compile against the missing Stage 3 APIs. The gateway tests use the existing wire fixture and fake clock. |
| S3-COL-1…9, S3-ARCH-1 | Agent and architecture tests, `make test-hostproc RACE=0`, `make lint`, and `make trace RACE=0` | Passed. Collector tests first failed against the missing readers, and the scan first failed to report the prohibited calls. The real-host test passed on the Pi. Both amd64 and armv7 Linux tests cross-compiled. |
| S3-DOC-1…5 | `go test ./internal/agent/docker/...`, `make lint`, and `make trace RACE=0` | Passed. The socket and cgroup fixture tests first failed against the missing client. |
| S3-AGM-1…8 | Agent and architecture tests, the `agenttest` build, `make lint`, and `make trace RACE=0` | Passed. The new sampler and buffer test files first failed to compile against the missing module. The Unix dial rule first rejected the fixture and now distinguishes Unix from TCP and dynamic networks. |
| WP-06 | Hub, agent and architecture suites, `make lint`, and `make trace RACE=0` | Passed. The config, admission, liveness, validation, disk merge, batcher and in-process link tests first failed against missing functions. Integer-wire tests reject fractional counts. |
| WP-07 | Host metrics tests, `make test-storage RACE=0`, `make lint`, and `make trace RACE=0` | Passed. Rollup and maintenance suites first failed against missing functions. Query plans use the primary-key range on the full-retention fixture. The real backup and restore resumed the production minute loop. |
| WP-08 | Host metrics and architecture tests, targeted GolangCI-Lint, and `make trace RACE=0` | Passed. The status suite first failed against the missing checker and rotation hooks. A delayed callback test confirms a purge cannot resurrect a removed observation. |
| WP-09 | Host metrics, alerting, gateway, and architecture tests, targeted GolangCI-Lint, and `make trace RACE=0` | Passed. Evaluation and incident-accessor tests first failed against missing APIs. The scoped accessor excludes resolved incidents and incidents of other sources and workspaces. |
| WP-10 | Hub route, access matrix, health/metrics and architecture tests, `make acceptance-stage3 RACE=0`, `make test-storage RACE=0`, and `make trace RACE=0` | Passed. Read tests first failed against missing APIs, and the import scan first missed the forbidden dependencies. The SIGTERM test flushed exactly one queued live sample. No separate failing run of that subprocess test was recorded. Chart range scans used the primary key on the full-retention fixture. |
| WP-11 | Shuffled in-process scenarios with coverage, `make acceptance-stage3 RACE=0`, the profile accounting test, and Stage 3 trace | Passed. Acceptance tests first failed against the missing fixture code. The subprocess suite finished in 137.627 s, and the first ack was observed at 6.021 s. The in-process replay stored 4,320 samples in 3m40s of fake time, with 220 live acks at 5 s p99 and maximum. Trace checked 117 untagged IDs. The owner profile runs remain pending. |
| WP-11 timing regressions | Shuffled coverage runs of `TestS3_AMD_1_S3_AMD_2_RequestAndWaitOnline`, `TestHarnessTLSHealthAndRestart` and the S3-A4, S3-A6, and S3-A7 scenarios | Passed. The request test ran 75 times and the restart and scenario tests ran five times each. |
| WP-11 final gate | `make verify RACE=0` with `S3-` in `VERIFY_REQUIRED` | Passed. Trace reported 117 Stage 3 IDs passed and nine owner runs pending. |
| Follow-up fixes | New tests for a full disk at the 2^50 byte limit, a size-limited live message, an ack handled after its session ended, and a network drop while the offline write waits; `make verify RACE=0` | Passed. Each new test first failed on the earlier code. A full-suite run exposed a ping timeout in the S3-A4 scenario: the step helper gave fake agents 1 ms of real time per fake second against the gateway's 10-second pong timer, and now gives 5 ms. |
| Code review follow-ups (S3-ROL-3, S3-API-2, S3-A3) | Host metrics, agent and lint checks, `TestS3_A3_DiskHysteresis`, and `make test-storage RACE=0`; the full `make verify` runs before landing | Passed. The minute job counts raw rows in growing windows and stops after 20,000; the new test counts one minute of 24,000 rows and leaves the 59th minute uncounted. Sparklines read ownership and minute rows in one query each and keep the 404 for any unknown id. S3-A3 now checks that the incident stays open after the first 84% sample. |
| WP-05 checkpoint | `make verify RACE=0` | Passed the earlier stages and all Stage 3 IDs through WP-05. |
| Partial WP-01 before the owner decisions | `make verify RACE=0` | Passed the existing stage gates and the four Stage 3 IDs complete at that point. |

## Questions and deviations

- **WP-01 disk hour store (S3-DB-2, S3-ING-1, S3-ING-4, S3-ROL-2).** With the original limit of 2^53 bytes per sample, an exact hourly sum of 32,425,917,317,067,571,200 exceeded SQLite's signed `INTEGER` maximum. The SQLite driver returned `SQL logic error: integer overflow (1)` in an in-memory reproduction. The owner resolved this in spec commit `a397a04` by capping each disk byte field at 2^50; migration 0008 is unchanged.
- **Restore test (S3-DB-6).** The owner moved the restore test to WP-07 in spec commit `a397a04`, so it can exercise the production minute loop.
- **WP-01 schema version (S3-DB-0).** Advance the expected version in the Stage 1 and Stage 2 upgrade tests and backup manifest test as well. Move the synthetic success and failure migrations to versions 9 and 10, so that both still run after the real migrations.
- **WP-01 trace tags.** Recognize code-formatted tags followed by a period or semicolon and more prose in the same requirement. Stage 3 uses this form for four owner runs (S3-4, S3-7, S3-8, S3-REL-1). The release check still requires a dated result and commit.
- **CI trace inputs.** The CI test job builds the generated agent assets and collects the existing integration and memory test results needed by its trace gate. Storage remains a separate tagged run required by local trace and verify, with `REQUIRE_STORAGE=0` for CI.
- **WP-02 Stage 1 spec text.** The Stage 3 spec branch already added the E1–E6 descriptions to Stage 1, so WP-02 required no additional spec edits.
- **WP-03 amd64 fixture.** With no amd64 Debian host available, the owner approved a synthetic fixture built from the kernel formats. The Pi 5 fixture is a sanitized capture, including per-container CPU counters. The Pi cgroups expose no per-container memory counters. The amd64 fixture covers memory counters, and real amd64 collector coverage comes from the CI `hostproc` run.
- **WP-03 stacked mounts.** Multiple devices can appear under the same mount point in `mountinfo`. The collector calls `statfs` once for that path so the sample also meets ingest's unique mount requirement.
- **WP-04 socket permissions.** The Unix socket fixture uses mode 0600 for successful access by its owner. The permission-error case uses mode 000, which produces a real permission error for the test runner's unprivileged user without requiring a second account.
- **WP-04 display names.** If two Docker names become identical at the 128-byte limit, the observation keeps the first in selection order and marks the list truncated. This preserves the unique-name protocol and prevents the absent name from being treated as removed.
- **WP-05 Docker outbound check.** The existing Stage 0 scan rejected the Docker Unix dial. The scan now recognizes only an inline empty `net.Dialer` with literal network `"unix"` in the Docker client file. TCP, variable network values and the existing outbound restrictions still fail the scan.
- **WP-05 session boundary.** The metrics module pins each request to its sampled session sequence through the request context. The connection rejects that request if a reconnect overtook it between `WaitOnline` and `Request`. The public sender signatures and other modules keep their existing behavior.
- **WP-06 integer wire fields (S3-ING-1, S3-ING-5, S3-ROL-4).** Before the clarification, validation explicitly required an integer timestamp and otherwise specified numeric ranges that admitted e.g. `mem.used: 1.5` with `mem.total: 4` or `disks[0].used: 1.5`, `avail: 2`, `total: 4`. A reproduction using the repository SQLite driver and migration 0008 returned error 3091 for `metrics_raw.mem_used` and `disk_metrics_1m.used_sum`. Rounding would change the raw observations and disk sums. The owner resolved this in spec commit `49c87bd` by requiring JSON integers for byte counts (including container memory) and uptime seconds. Rates, CPU, load and inode percentages may remain fractional.
- **WP-06 default configuration in the gateway fixture.** The existing config test now checks the same registration order and pushed values after the built-in `metrics` section.
- **WP-06 offline kind registration.** Registration of `server_offline` moved from WP-08 to WP-06 because the existing alert engine rejects a resolve for an unregistered kind. The checker, rotation, and workspace lifecycle stay with WP-08.
- **WP-07 minute range (S3-ROL-3).** A single minute can exceed 20,000 rows under the allowed server quotas and ingest rate. The owner resolved this in spec commit `e448011` by allowing one whole dense minute and applying the cap to additional minutes.
- **WP-08 commit ordering.** The writer serializes transactions, and their callers run the commit callbacks. Live publications carry their transaction order so a later rotation or purge can discard an older publication even when its callback runs first.
- **WP-09 incident recovery (S3-THR-3, S3-CTR-5).** Stage 1 restricts SQL against `incidents` to its owner packages, and the existing dashboard read omits detail IDs. The owner approved a scoped, read-only alerting accessor over the existing source query in spec commit `727d308`.
- **WP-09 manual hourly fixtures.** Earlier alerting and command tests invoked hourly maintenance before the last minute of the previous hour was eligible. These fixtures now advance the fake clock to eligibility and wait for the real minute job before invoking hourly maintenance. The rollup still defers incomplete hours.
- **Local verification.** The prescribed race invocation stopped before tests with `ThreadSanitizer: unsupported VMA range` and `Found 39 - Supported 48`. The owner confirmed `RACE=0` for this Pi and race tests on amd64 CI.
- **WP-10 maintenance results.** The existing hourly runner calls prune with the preceding watermark after a rollup failure when one is available. The host metrics task skips that invocation and records the failed rollup or minutes-pending deferral as the result. Other maintenance tasks keep their existing runner behavior.
- **WP-10 gap markers.** The work-package summary asks for gaps at the edges. S3-API-6 specifies a null point only between two persisted points. The test covers an interior marker and confirms that the range edges add no points.
- **WP-10 persisted series.** The earlier stage summary mentions computing a tail at read time. S3-API-10 explicitly requires persisted rows only, which the route and lag tests follow.
- **WP-10 verification fixtures.** The earlier metrics scrape test now accepts and checks the Stage 3 fixed label sets, and the shared gateway test client supports plain loopback HTTP for the subprocess shutdown test.

## S3-4 chart benchmark

Create a disposable hub workspace, retain an authenticated member cookie jar for it, and stop the hub. Use its data directory and workspace ID with the seeder, which prints the ten server IDs. Restart the hub to run the twenty requests.

```sh
go run -tags seedmetrics ./tools/seedmetrics --data-dir "$DATA_DIR" --workspace "$WORKSPACE_ID"
to_ms=$(($(date +%s) * 1000))
from_ms=$((to_ms - 86400000))
url="$HUB_URL/api/watchet/w/$WORKSPACE_SLUG/servers/seedmetrics000000000000000/metrics?from=$from_ms&to=$to_ms&res=auto"
for call in $(seq 20); do
    curl --fail --silent --show-error --cookie "$COOKIE_JAR" --output /dev/null --write-out '%{time_total}\n' "$url" || exit 1
done > s3-chart-seconds.txt
sort -n s3-chart-seconds.txt | awk 'NR == 19 { printf "p95 %.1f ms\n", $1 * 1000 }'
```

The 19th ordered observation is the nearest-rank p95. Record it against the 200 ms limit in the Pi measurements table.

## Stage 3 owner profile commands

Run these on the Pi 5. For the combined profile, set `WATCHET_PROFILE_SSD_DIR` to an absolute writable
directory on the SSD. The runner creates a new data directory there and keeps it for inspection. It runs the
tagged hub with the production 200 MiB limit and read-only root. Docker host networking connects the container
to the local site, SSL, fake Telegram, and agent fixtures. Combined runs wait for the next UTC minute :50,
then run for one hour including a ten-minute warm-up.

```sh
make memtest RACE=0 MEMTEST_FLAGS='-run ^TestS3_1_ -timeout 20m -args -profile agent-metrics'
make memtest RACE=0 MEMTEST_FLAGS='-run ^TestS3_7_ -timeout 20m -args -profile servers'
WATCHET_PROFILE_SSD_DIR=/path/on/ssd make memtest RACE=0 MEMTEST_FLAGS='-run ^TestS3_8_ -timeout 140m -args -profile combined'
WATCHET_PROFILE_SSD_DIR=/path/on/ssd make memtest RACE=0 MEMTEST_FLAGS='-run ^TestS3_8_ -timeout 140m -args -profile combined -phase max'
make acceptance-stage3 RACE=0
```

Record the command, hardware, commit, date, and measured results in the Pi table. For a missed
gate, record the measured value, cause, and options.

## WP-11 questions and deviations

- **Test fixtures.** `test/hostmetricstest` is a Go helper package shared by acceptance, hub scenario, and
  memory-profile tests. The subprocess hub builds with the existing `alerttest` tag, and its dependency list
  excludes the helper package.
- **Unprivileged CLI fixture.** The release enrollment command requires root and the `watchet-agent` group.
  A test-build-only switch lets the existing enrollment implementation write into the fixture directory using
  the test runner's UID and GID. This tests the CLI in unprivileged CI with the release ownership checks intact.
- **Crash fixture.** The in-process test snapshots the database and WAL at a writer boundary before closing the
  old app. It starts a fresh app on that exact pre-shutdown image and verifies committed rows before replay.
- **Fake-clock deadlines.** The scenarios synchronize gateway receipt before advancing to each batch deadline,
  then allow the real SQLite writer to finish at that logical time. The crash test releases one minute-loop tick
  without advancing past the writer deadline.
- **Workspace purge fixture.** The test makes the deleted fixture workspace immediately due, then runs the
  production hourly job. The earlier workspace tests continue to cover the normal seven-day deadline.
- **Maximum profile enrollment.** Fake agents enroll as distinct fixture clients through the trusted loopback
  proxy path, allowing the real per-IP enrollment limit to stay active.
- **Request cancellation during link retirement.** If the link retires as the caller cancels and no reply is
  available, `Request` returns the caller's context error. The full test run exposed the race between the two
  completion signals.
- **Restart clock.** Fixture restarts preserve fake time and advance it only by the explicitly requested
  downtime. The shutdown clock pump remains available in fixture cleanup. Under full-suite load, shutdown
  could otherwise advance the clock during an ordinary restart.

## Temperatures (S3-MSG-5, S3-COL-10…11, S3-ING-12, S3-ROL-7, S3-LAT-3, S3-THR-8, S3-ALR-4, S3-DB-7, S3-API-11)

Owner decisions of 2026-12-23:

- One line per device: the CPU with its hottest sensor, each disk by name, other board chips by chip name.
- No fan speeds in this change; they stay in the roadmap as an item of their own.
- Two alerts, on by default: the CPU over 80 °C and a disk over 70 °C, both for five minutes. Other chips are only in
  the chart.
- The servers list shows a temperature only while it is over the threshold. The server page also shows the current CPU
  temperature.

Implementation choices:

- NVMe disks use the composite reading (`temp1`). `Tctl` is skipped when the chip also reports `Tdie`, because it
  carries a fixed offset on some CPUs.
- Chips with the same name are one line with the hottest reading.
- Values are stored as integer thousandths of a degree, so merging samples in any order gives the same sums.
- There is no raw tier: the one-hour chart uses minutes and is two to three minutes behind.
- The chart shows five lines at first, as many as the palette has colors, and the legend turns the others on. It starts
  where the other charts of the page start.

| Check | Result |
| --- | --- |
| Agent, host metrics, database, access, architecture, dashboard, self-backup and alert text tests, shuffled | Passed. The agent tests first failed to compile without the reader, and the test of the chart's range first failed on the missing function. The other new tests were not seen failing before the code. |
| `make test-hostproc` cases `S3_COL_9` and `S3_COL_10` | Passed. |
| `make test-storage RACE=0` | Passed with temperatures in the fixture. Raw and minute tables used 64,692,224 bytes (80 MB limit), hourly tables 44,478,464 bytes (50 MB limit). |
| `make webcheck` | Passed. |
| Live: minute averages of the hub against the sensor files read once a second for five minutes | The averages agreed within 0.4 °C and the maxima within 1.1 °C; the two readers sampled at slightly different moments. |
| Live: servers with and without sensors | One line per device; graphics chips are left out; a server without sensors has no temperature chart and no temperature on its page. |
| Live: a threshold set on the server page, a CPU and a disk made hot and cooled again | The threshold survived a reload; zero, negative and empty values were refused. Each incident opened after its duration with the value, the threshold and the disk's name, and resolved by itself. The list named the hot server with its temperature only while it was over the threshold. |
