# Implementation specs

[docs/architecture.md](../../architecture.md) holds what applies everywhere. Each stage's brief here says what the
stage delivers and why; its other files say exactly how it is built, how it is verified and when it counts as
done, precise enough to hand a stage to an implementing agent (another model or a person) and accept the result
by checks, not by trust. Every stage below is implemented; the specs stay the requirements the tests trace, and a
change to an area starts in its spec.

| Stage | Implementation spec | Covers |
|---|---|---|
| 0 Foundation | [stage-0/00-brief.md](stage-0/00-brief.md) | backend |
| 1 Platform, Block A | [stage-1/00-brief.md](stage-1/00-brief.md) | backend |
| 1 Platform, Block B | [stage-1b/00-brief.md](stage-1b/00-brief.md) | backend |
| 2 Sites | [stage-2/00-brief.md](stage-2/00-brief.md) | backend |
| 3 Servers | [stage-3/00-brief.md](stage-3/00-brief.md) | backend |
| 4 Errors | [stage-4/00-brief.md](stage-4/00-brief.md) | backend |
| 5 Backups | [stage-5/00-brief.md](stage-5/00-brief.md) | backend |
| 6 Workspace access | [stage-6/00-brief.md](stage-6/00-brief.md) | backend and SPA |
| 7 Agent updates | [stage-7/00-updates.md](stage-7/00-updates.md) | backend and SPA |
| 8 Releases | [stage-8/00-releases.md](stage-8/00-releases.md) | backend and SPA |
| 9 Telegram hub bot | [stage-9/00-telegram-bot.md](stage-9/00-telegram-bot.md) | backend and SPA |
| 10 Heartbeats | [stage-10/00-heartbeats.md](stage-10/00-heartbeats.md) | backend and SPA |
| 11 TCP and ping checks | [stage-11/00-tcp-ping.md](stage-11/00-tcp-ping.md) | backend and SPA |
| 12 Domain expiry | [stage-12/00-domain-expiry.md](stage-12/00-domain-expiry.md) | backend and SPA |
| 13 One-command hub install | [stage-13/00-hub-installer.md](stage-13/00-hub-installer.md) | install script |
| 14 Dumps in S3-compatible storage | [stage-14/00-s3-storage.md](stage-14/00-s3-storage.md) | backend and SPA |
| 15 Webhook, ntfy and email channels | [stage-15/00-channels.md](stage-15/00-channels.md) | backend and SPA |
| 16 Chat and push channels, Telegram buttons | [stage-16/00-chat.md](stage-16/00-chat.md) | backend and SPA |
| 17 Groups and bulk actions | [stage-17/00-groups.md](stage-17/00-groups.md) | backend and SPA |
| 18 TOTP two-factor sign-in | [stage-18/00-totp.md](stage-18/00-totp.md) | backend and SPA |
| 19 Dumps on an SFTP server | [stage-19/00-sftp-storage.md](stage-19/00-sftp-storage.md) | backend and SPA |
| 20 Maintenance windows | [stage-20/00-maintenance-windows.md](stage-20/00-maintenance-windows.md) | backend and SPA |
| 21 Status pages and SLA reports | [stage-21/00-status-pages.md](stage-21/00-status-pages.md) | backend and SPA |
| 22 DNS record checks | [stage-22/00-dns-check.md](stage-22/00-dns-check.md) | backend and SPA |
| 23 Conditions on the response, warning days of a certificate | [stage-23/00-response-conditions.md](stage-23/00-response-conditions.md) | backend and SPA |
| 24 Error spikes and releases | [stage-24/00-error-spikes-releases.md](stage-24/00-error-spikes-releases.md) | backend and SPA |
| 25 Container history and fan speeds | [stage-25/00-history-fans.md](stage-25/00-history-fans.md) | agent, backend and SPA |
| 26 Public API with tokens | [stage-26/00-public-api.md](stage-26/00-public-api.md) | backend and SPA |
| 27 MCP server | [stage-27/00-mcp.md](stage-27/00-mcp.md) | backend and SPA |

**The SPA of Stages 0–5 is out of these specs.** It follows the screens in
[docs/design/app.md](../../design/app.md#screens) without a spec of this depth. What the SPA relies on (API
contracts, error format, cookies, headers, the embed contract) is specified here, so the backend is complete and
testable without it.

## How a stage is run

1. **Hand-over.** The implementer gets the first file of the stage. It names the reading order, the rules and, in a large
   stage, the work packages (WP), done one at a time in order. A file with the details of the packages is deleted once
   the stage is built; those of Stages 0 to 5 are in the git history.
2. **Per work package.** Tests first for the WP's requirement IDs, then code, then the WP's check command, then
   one commit. The WP report lists the IDs covered, the check output and anything not done.
3. **Stage acceptance.** `make verify` green (lint, tests with `-race`, coverage gates, architecture tests,
   traceability, fuzz smoke, acceptance tests against the real binary), the evidence file filled for every
   `[pi]` and `[manual]` item, and the reviewer checklist (`06-verification.md` in Stage 0, `04-verification.md` in
   Stages 1 to 5) passed by someone other than the implementer.
4. **Conflicts.** The implementer never changes a requirement to make it fit. A contradiction, a gap, or a
   requirement that cannot be tested as written stops that item: it goes to the "Questions" section of the
   evidence file with a proposal, and the owner decides. The spec is then fixed first, the code second.

## Requirement IDs and traceability

| Form | Meaning | Example |
|---|---|---|
| `S<n>-<AREA>-<k>` | a requirement, defined exactly once, in bold at the start of a list item | `S0-AUTH-3` |
| `S<n>-A<k>` | an acceptance scenario (end to end, against the real binary) | `S0-A4` |
| `S<n>-<k>` | an NFR of the stage | `S0-1` |
| `O-n`, `R-n` | owner decision ([architecture](../../architecture.md#owner-decisions-o-n)), revision of the original stage spec (git history) | `O-19` |

Every requirement is a MUST unless its text says "should". The tag at the end of its line says how it is proven:

| Tag | Proof |
|---|---|
| none | an automated test (in CI or `make verify`) whose test or subtest name contains the ID |
| `[pi]` | measured on the reference Raspberry Pi 5 (8 GB); command, numbers and date in `docs/evidence/stage-<n>.md` |
| `[manual]` | checked by hand on a real install; steps and result in the same evidence file |
| `[review]` | checked by the reviewer with the checklist in `stage-<n>/06-verification.md` |
| `[out]` | listed for completeness, proven elsewhere (e.g. the frontend); never fails the trace |

ID grammar: `S<n>-<AREA>-<k>` with `AREA` of two or more capital letters, `S<n>-A<k>`, `S<n>-<k>`. In test names
`_` may stand for `-`.

Test names carry the ID with `-` or `_` as separators: `t.Run("S0-AUTH-3 new session per sign-in", …)` or
`func TestS0_AUTH_3_NewSessionPerSignIn`. One test may prove several IDs; one ID may need several tests.

`make trace` (`tools/trace`, built in Stage 0) reads the requirement definitions from `docs/spec/impl/**`, the
evidence files and the JSON output of the test run, and fails when:

- an ID is defined twice, or referenced (in docs, tests or evidence) but never defined;
- an untagged ID has no passing test naming it, or a test naming it failed or was skipped (CI excepts the IDs of
  `CI_UNTESTED` in the `Makefile`, whose tests only `make verify` runs);
- a `[pi]` or `[manual]` ID has no entry in the evidence file (reported as pending before the stage is accepted,
  as a failure in `make verify RELEASE=1`);
- a relative Markdown link anywhere under `docs/` points to a missing file or heading.

## Precedence

[docs/architecture.md](../../architecture.md) (canonical values, conventions, owner decisions) and each stage's
brief decide *what* and *why*; the other files of a stage are the only place for backend detail, and
[docs/design/app.md](../../design/app.md) holds the screens. A changed product decision goes into the
architecture document or the brief first, then into the detail files in the same commit. If two still
disagree, it is a spec bug: stop and ask, do not pick one.
