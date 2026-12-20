# Stage 5 evidence

## Pi measurements

| ID | Command | Hardware | Result | Date | Commit |
| --- | --- | --- | --- | --- | --- |
| S5-REL-1 | `make acceptance-stage5 RACE=0` and `make itest-backup RACE=0` | Pi 5 | Passed. Acceptance took 120 s. `itest-backup` took 91 s with both host-style images (Debian 13 with PostgreSQL 17, MariaDB 11.8 and SQLite; Ubuntu 24.04 with MySQL 8.0) and the Docker drills. | 2026-12-07 | `486000b` |
| S5-1, S5-9 | `WATCHET_PROFILE_SSD_DIR=/path/on/ssd make memtest-backups RACE=0` | Pi 5 | Pending owner run. The isolated profile uses the host process RSS sampler. Production container-limit parity remains to verify. | | |
| S5-8 | Combined profile commands below | Pi 5 | Pending owner run. | | |

Run both combined phases with `sqlite3` on `PATH` and `WATCHET_PROFILE_SSD_DIR` set to a writable directory on the SSD.
If the Pi lacks `sqlite3`, its owner can run `sudo apt-get install sqlite3`.

```sh
WATCHET_PROFILE_SSD_DIR=/path/on/ssd make memtest RACE=0 MEMTEST_FLAGS='-run ^TestS3_8_ -timeout 240m -args -profile combined -phase default'
WATCHET_PROFILE_SSD_DIR=/path/on/ssd make memtest RACE=0 MEMTEST_FLAGS='-run ^TestS3_8_ -timeout 240m -args -profile combined -phase max'
```

## Manual checks

| ID | Steps | Result | Date | Commit |
| --- | --- | --- | --- | --- |
| S5-MAN-1 | Install with `--backup --docker`, back up a throwaway PostgreSQL database, restore and compare row counts. | Pending owner run. | | |
| S5-MAN-2 | Verify backup alerts and recoveries in a real Telegram group. | Pending owner run. | | |

Both checks run on the Pi against the dev hub built from this branch. `test/manual/stage5-live.sh` does the
API calls; it signs in with a dev hub admin, asks for passwords without echo, and keeps its cookie in
`~/.local/state/watchet-manual/`. Steps that need root stay as commands to run by hand.

```sh
# The dev hub with Stage 5. Its data dir gets migration 0010.
cd ~/projects/watchet && git switch --detach feat/stage-5-backups && make dev
M=~/.t3/worktrees/watchet/t3-57fe2c6a-a2b1417cb23bc93b/test/manual/stage5-live.sh

# S5-MAN-1
$M prepare          # workspace backup-check, PostgreSQL watchet-it-man-pg with 1000 rows, server; prints the install command
# Run the printed install command (it already ends with --backup --docker).
sudo watchet-agent backup setup   # select only the watchet-it-man-pg entry; keep the repository password it shows
$M run              # want: run success
$M restore          # asks for the repository password; want: S5-MAN-1 passed

# S5-MAN-2, with a test Telegram group
$M telegram         # bot token and group chat id
$M fail             # backup_failed, then its recovery after the container is back
$M check-fail       # backup_check_failed and backup_maintenance_failed, then their recovery
sudo $M delete      # backup_unexpected_delete (the hub answers 403)
WATCHET_BACKUP_MIN_FREE_GB=100000 make dev   # backup_storage_low within a minute
make dev                                     # its recovery within a minute
$M hourly && sudo systemctl stop watchet-agent
# backup_missed arrives about 2 h after the next full hour (grace is 2 h, the check runs every 5 min).
sudo systemctl start watchet-agent && $M run   # its recovery

# Cleanup
curl -fsSL "$(docker inspect watchet-dev-watchet-1 --format '{{range .Config.Env}}{{println .}}{{end}}' | sed -n 's/^WATCHET_PUBLIC_URL=//p')/install-agent.sh" | sudo sh -s -- --uninstall
docker rm -f watchet-it-man-pg
git switch docs/stage-5-spec
```

## Automated checks

| IDs | Check | Result |
| --- | --- | --- |
| S5-DB-0 through S5-DB-4, S5-CFG-1, S5-BUD-1 (registration), S5-INS-5 | WP-01 scoped Go tests | Passed. The upgrade initially stopped at version 9. The constraint setup hit the missing table, the ownership check found no violations, and the new config values and quota were absent. The store and pin tests initially failed to compile against the missing declarations. |
| WP-01 | `make restic-bin RACE=0` | Passed on arm64. The cached executable reported restic 0.20.0. |
| WP-01 | `make lint RACE=0` | Passed, including the installer golden and shellcheck. |
| WP-01 | `make trace RACE=0` | The Stage 5 trace passed with WP-01 IDs required. The unfiltered trace lacks earlier-stage results in this worktree. The existing release dependency test also needs generated agent binaries under `internal/hub/agentdist/bin/`. |
| S5-GW-1 through S5-GW-4, S5-CMD-1, S5-CMD-2, S5-HTTP-1, S5-HTTP-2, S5-API-9 | WP-02 scoped Go tests and Stage 5 trace | Passed. The new tests initially hit missing gateway, runner, router and reload declarations. The first full check also confirmed that 507 refusals needed explicit router support. The SIGHUP hook passed. Source-file reload and reporting remain in WP-06. |
| WP-02 | `make agents RACE=0` | Generated the three agents for the release dependency test. The test passed with those fixtures. |
| WP-02 | `make lint RACE=0` and docs check | Passed. |
| WP-03 | `go test ./internal/hub/backups/...` | Passed. The new tests first failed to compile against the missing storage service. The real arm64 restic 0.20.0 initialized a repository, uploaded a fixture dump, and listed its snapshot. |
| WP-03 | Scoped lint, Stage 5 trace and docs check | Passed. Admission, the maintenance window policy and read-token authentication are tracked by later packages. |
| WP-04 | `go test ./internal/hub/backups/...`, scoped lint, Stage 5 trace | Passed. The policy tests first failed to compile against the missing registration API. Tests covered window transitions, restart close, snapshot age, the cleanup brake, same-day trash replacement, concurrent rescan, quota and reserve, and reservation release at deadline. A 128 MiB upload and download each allocated under 2 MiB. |
| WP-05 | `go test ./internal/hub/backups/... ./internal/hub/cli/...`, scoped lint, Stage 5 trace | Passed. The lifecycle tests first hit missing declarations, and the CLI rejected the `dumps` command. Restic 0.20.0 restored the historical file with later objects hidden. The long-download tests passed for both issuer removal and expiry. |
| WP-06 | `go test ./internal/agent/... ./cmd/agent`, `make lint RACE=0`, Stage 5 trace | Passed. Each new test file first hit missing declarations. The dump-check test streamed 1 GiB within its 2 MiB allocation bound. The fake Docker API returned split, interleaved output and confirmed stdin reached EOF before exit inspection. |
| WP-07 | `go test ./internal/agent/... ./cmd/agent`, L2 restic test, scoped lint, Stage 5 trace | Passed. The tests first hit the missing restic engine and recovery context. Pinned restic backed up generated PostgreSQL, MySQL and SQLite streams and a PostgreSQL source through fake Docker exec. Child argument and Docker request checks found no canary. |
| WP-08 | `go test ./internal/agent/... ./cmd/agent`, agenttest build, scoped lint, Stage 5 trace | Passed. Setup tests first failed on missing declarations. Fixtures verified dry-run queries, manual SQL, repeat setup, SQLite permissions, and repository password confirmation and recovery. Real database grants and agent reload are reserved for the disposable integration suites and owner checks. |
| WP-09 | `go test ./internal/hub/backups/...`, scoped lint, Stage 5 trace | Passed. Tests first failed against the missing service. The fake agent recovered a daily run within grace, and the next offline run failed with both required alerts within five minutes of its deadline. Tests also covered concurrent claims, late success after a 507 refusal, pending retention, and closing maintenance windows. |
| WP-10 | `go test ./internal/hub/backups/... ./internal/hub/alerting/...`, scoped lint, Stage 5 trace | Passed. The tests first failed against the missing housekeeping registration. A fake-clock prune removed 5001 expired tokens across transactions, with exact cutoff checks on the retained rows. The tests exercised hourly and post-maintenance snapshot reconciliation, reporting windows closed at restore, muted state alerts, mandatory point alerts, suspension, and incident resolution on disable, source removal and archive. |
| WP-11 | Hub and architecture tests, scoped lint and Stage 5 trace | Session tests first returned 404 or rejected the missing confirmation action. The architecture negative fixture first found no Stage 5 dependency violations. The API now exercises private reads, archived repositories, confirmed actions, stable command IDs, independent rate limits, usage, dashboard counts and fixed metric labels. |
| WP-12 | `go test ./internal/hub/agentdist/...`, `shellcheck -s sh dist/install-agent.sh`, scoped lint and Stage 5 trace | Passed. The new rendering test first reported missing installer flags and pin. The shell fixture followed a real HTTPS 302, rejected the wrong hash before installing, refused missing bzip2, skipped downloading the installed pin, and kept backup paths untouched on plain installs. The systemd container test compiled. |
| WP-13, S5-A1 and Docker portions of S5-A8/S5-A9 | `go test -tags dbtest ./test/backup/dbtest -run '^TestS5_(A1\|A8_S5_A9_Docker)'` | Passed in 142 s on arm64 with pinned restic, PostgreSQL 16, MySQL 8.4, and MariaDB 11.4. The first MySQL drill failed during restic pack creation. Creating the agent's private temp directory on startup fixed the fresh Docker-source path. The host-style drills compiled and require the owner images. |
| WP-13, S5-A2, S5-A4, S5-A6, S5-A7, S5-PWD-5 | `make acceptance-stage5 RACE=0` | The failure and recovery path, local copy restore, concurrent 1 GiB quota isolation, and point-in-time restore passed. A separate expanded S5-A4 run passed real SQLite setup with a supplied canary, backup, maintenance, child-argument and file checks, and local restore. The budget test first failed its notification assertion and passed when checked by the quota reason. |
| WP-13, S5-A5 review | `go test -p 1 ./internal/hub/backups -run '^TestS5_A5'` | Passed both drills. The 10 MiB fixture did not reach the brake. With 20 MiB per backup, restic 0.20.0 logged HTTP 403 during prune and still exited 0. The agent now reports those refused deletes as a failed prune. The tests cover maintenance after a retention change, the brake and incident, one-time Allow, a successful retry after the closing window, and a repository data check after server deletion. |
| WP-13, S5-A4 review | `go test -tags dbtest ./test/backup/dbtest -run '^TestS5_A1_'` | Passed with official PostgreSQL 16. The offline copy restored the same dump as the read-token path after the hub stopped and its database and key were moved away. The PostgreSQL canary was absent from hub data. |
| WP-13, S5-A6 review | `go test -tags itest,stage5acceptance ./test/acceptance -run '^TestS5_A6_HealthProbe'` | The standalone probe detects an HTTP 503 between run polls. |
| WP-13 final | `make acceptance-stage5 RACE=0` at `17651e8`, then `make trace RACE=0 PREFIX=S5-` | Acceptance passed in 120 s on arm64: S5-A2, S5-A4, both S5-A6 tests and S5-A7. The trace leaves open only S5-A8 and S5-A9 (owner images) and the `[pi]` and `[manual]` items. No `watchet-it-*` containers remained. |
| WP-13, S5-1, S5-8, S5-9 | `go test -tags memtest ./tools/memtest -run '^$'` | Profiles compiled. No Pi profile measurements recorded. |
| WP-13 | `make verify RACE=0` | Lint, Go tests, coverage gates (84.93% internal), storage and process tests, and Stage 3, Stage 4 and Stage 5 acceptance passed. `itest-backup` passed the official database image drills and failed the two host-image cases because neither owner-built image was present. The run stopped there. Scoped Stage 5 acceptance, canary, streaming and missed-alert tracing passed; no labeled database fixture containers or networks remained. |

### Restic release pin

Downloaded the three Linux archives for [restic 0.20.0](https://github.com/restic/restic/releases/tag/v0.20.0)
and compared their computed SHA-256 digests with the [published manifest](https://github.com/restic/restic/releases/download/v0.20.0/SHA256SUMS).

| Linux architecture | Verified SHA-256 |
| --- | --- |
| amd64 | `0ccd9fa7885074a24603b051e01bf9bd8b5e45d6a1791e9d9887e9e9372107f7` |
| arm | `34fcedbb2493ade701e166af0cef5ea3d3f5aad1b0c268c7105e1ec511b7d7e1` |
| arm64 | `1188daded239bccb5952a01d2ad33e77a0d3dc34f9d9fc1e7fdda618d44938ef` |

## Questions and deviations

- S5-MAI-5 is tested at the hub (`TestS5_MAI_5_DeletesAfterWindowExpiryFailMaintenance`): the fake clock
  moves past the 6 h window between the command and its deletes, which stands in for the agent's queue wait;
  the agent queue itself is covered by the `S5-CMD-1` tests.
- WP-12: owner command `make installtest RACE=0` builds the Debian systemd fixture and runs the container
  upgrade. The image build and that test remain pending.
- WP-13 host images (owner run, 2026-12-07): the first `make itest-backup RACE=0` failed both host-style drills.
  Two agent bugs: the agent ran the resolved target of `/usr/bin/psql`, so Debian's `pg_wrapper` did not know
  which client to start; and the PostgreSQL password file named the default socket directory, which libpq looks
  up as `localhost`. Two fixture gaps: no `watchet-agent` user, and Ubuntu's image keeps `/var/run/mysqld` at 0700
  where systemd creates it at 755. All four are fixed and both drills pass. Still unverified: the
  complete SQL write/connect denial matrix, PostgreSQL HBA refusal and repair, manual SQL with `--existing-user`,
  truncated-tool and corrupted-pack integration remain unverified. The existing focused setup, framing and alert
  tests cover parts of these paths. Proposal: finish the missing matrix and negative integration cases after
  running the host images.
- CI trace inputs: S5-A1, S5-A2, S5-A4, S5-PWD-5, S5-3 and S5-5 are tested only by `acceptance-stage5` and
  `itest-backup`, which the CI job does not run. Local trace and verify require them; CI passes `REQUIRE_BACKUP=0`,
  as it passes `REQUIRE_STORAGE=0` for storage.
- Accepted in review: S5-A6 checks the workspace quota reason and its notification. The result is
  `storage refused by hub: workspace storage limit reached`.
- Accepted in review: the isolated backup profile samples host process RSS. The Pi measurements remain pending.
- WP-13: `make installtest RACE=0` passed (owner run, 2026-12-07). `make proxytest RACE=0` failed only
  `TestS0_DEP_3_SplitMachineRoutes`: the split Caddy fixture lacked the new machine route
  `/api/watchet/agent/self`. The fixture now lists it and that test passes; the image tests passed in the same run.
- Owner, 2026-12-20: backup schedules and the maintenance slot run in UTC whatever zone the agent reports
  (S5-SCH-1, S5-MAI-1). Why: one zone for every agent, with no DST shifts or skipped and repeated slots; the DST
  case of S5-SCH-7 was dropped. The SPA labels schedules in UTC with the user's local time.
