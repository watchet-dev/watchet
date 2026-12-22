# Stage 2 evidence

## Pi measurements

| ID | Command | Hardware | Result | Date | Commit |
| --- | --- | --- | --- | --- | --- |
| S2-1 | `make memtest-sites RACE=0` | Raspberry Pi 5 Model B Rev 1.1, aarch64, kernel 6.18 | Idle RSS 22,507,520 bytes after 1 h (limit 60 MB) | 2026-12-04 | |
| S2-2 | `make memtest-sites RACE=0` | Raspberry Pi 5 Model B Rev 1.1, aarch64, kernel 6.18 | Minimum start spacing 25.02 ms. Drift p99 1.95–1.99 s while the 10-minute window held the creation burst of 40 monitors, then 0.001–0.014 s (15-minute run with per-minute logging); the owner moved the check past a 10-minute warm-up | 2026-12-05 | |
| S2-MNT-5 | `go test ./internal/hub/sites -run '^$' -bench '^BenchmarkS2_MNT_5' -benchtime=1x` | Raspberry Pi 5 Model B Rev 1.1, aarch64, kernel 6.18 | 3.69 s (limit 5 s; the owner raised it from 2 s on 2026-12-04) | 2026-12-04 | |

## Manual checks

| ID | Steps | Result | Date | Commit |
| --- | --- | --- | --- | --- |
| S2-API-22 | Run Vitest via make webcheck. In English and Russian: the site form warns on a URL whose query has a filled `token`, `key` or the like, not on an empty or an ordinary parameter, and still saves. | pending | | |
| S2-MAN-1 | Add a public HTTPS site and a LAN site, stop the LAN service for two minutes, restart it and check the Telegram down and recovery messages. | Waived by the owner (2026-12-05): not run. The automated `S2-A1` scenario covers the down and recovery delivery end to end with a fake Telegram. | 2026-12-05 | |

## Automated checks

| IDs | Check | Result |
| --- | --- | --- |
| S2-A1, S2-A2, S2-A3, S2-A6, S2-A7, S2-3, S2-5 | `make itest RACE=0` | Passed. `TestS2_A7_S2_5_ResultsSurviveCrash` passed in 209.82 s after verifying the two-second recovery window. |
| S2-A4, S2-A5, S2-A8 | `make test-sites RACE=0` with a local CA and fake network | Passed certificate alert escalation and renewal, offline coverage, and workspace lifecycle scenarios. |
| S2-SCH-7 | Real SIGTERM with one completed check and a second probe blocked at its target | Passed. The completed result was stored and the process exited within ten seconds. |
| S2-6 | Site write canary and keyed database backup/restore tests | Passed. |
| S2-DB-1, S2-ARCH-1, S2-MAT-1 | Migration and golden schema tests, untagged architecture scan, access matrix | Passed. Migration DDL matches the specification byte for byte. |
| S2-WIRE-1, S2-ALR-1, S2-ALR-4, S2-SSL-4 | Production registry, committed mute scope, and unreachable incident transitions | Passed. |
| Stage 2 | `make verify RACE=0` | Passed lint, unit and tagged tests, coverage, acceptance, memory, fuzz, builds and size, proxy, installer, and trace. The trace passed 118 Stage 2 requirements with the four owner items pending. |

## Decisions

| IDs | Decision |
| --- | --- |
| S2-EGR-2, S2-EGR-5, S2-TLS-1…3, S2-SCH-6, S2-A4 | The owner approved exactly two workspace-egress TLS verification exceptions. The insecure client is selected only for an opted-in HTTP monitor. The inspection connection supplies the peer chain for independent trust, validity, and hostname checks. Both use the workspace dial guard. |
| S2-UP-4 | Compute the current hour and up to the two newest closed hours after the watermark. Earlier missing hours count as unknown. |
| S2-5, S2-A7 | Both specifications use the same two-second crash recovery window. |
| S2-PRB-8 | Check results, metrics, logs, and audit metadata exclude header, body, and query canaries. User configuration keeps its URL and body and masks header values. |
| S2-RUN-5, S2-API-15 | The router accepts 504 `check_timeout` without details alongside the existing agent timeout response. |
| S2-SCH-1, S2-RUN-2 | Carry the retry revision through the run context. |
| S2-ALR-1…4, S2-DB-3 | Retain the committed workspace scope for alert lookups and read mutable mute state only through the read pool. |
| WP-01 backup manifest | Advance the existing self-backup assertion to schema version 7. |
| Local verification | Run on this Pi with `RACE=0`. ThreadSanitizer stopped before tests with `unsupported VMA range: Found 39 - Supported 48`. |

## Questions and deviations

None.
