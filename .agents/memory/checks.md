# Checks

All checks run on the host through the `Makefile`; there is no check image. On a Raspberry Pi pass `RACE=0`:
the race detector cannot run there (39-bit address space). Race runs belong to amd64 CI, which runs on pull
requests and pushes to `main`, only in `watchet-dev/watchet`: the suite in three parts, acceptance, lint, the web app
with the hub image, and the trace, as parallel jobs (S0-CI-1). A change only to `.agents/`, `README.md`,
`CONTRIBUTING.md`, `docs/todo.md` or `docs/roadmap.md` starts no CI run (owner, 2026-12-16).

## End of a task

The "full run" of the workflow means this, not `make verify`:

- `golangci-lint fmt --diff` and `golangci-lint run ./<changed packages>/...`
- `go test -count=1 -shuffle=on ./<changed packages>/...`
- the tagged suite of any changed tagged code (the `Makefile` target that sets its build tag), narrowed with
  `-run` where possible, e.g. `go test -tags itest ./test/acceptance -run <Name>` after
  `make build-alerttest-hub build-agenttest-agent`
- web changes: `make webcheck` (svelte-check, prettier and eslint, vitest unit tests); a fresh worktree needs
  `pnpm install --frozen-lockfile` in `web/` first
- a new criterion ID: `trace` reads only Go test results, so one that only vitest covers is tagged `[manual]` with a
  `pending` row in `docs/evidence/`; S15-CH-4 and S2-API-22 went without it and failed CI (2026-12-22). The tag stands at
  the end of the item; right after the ID the trace does not read it (2026-12-31)
- a test that needs a database opens it with `migrated.Open` (`test/migrated`), an upgrade test with `migratedDB`
  (`internal/hub/db`): both copy a database migrated once. Running every migration per test took ten seconds each under
  the race detector and brought packages close to their time limit in CI (2026-12-31)
- `internal/hub/backups` needs the pinned restic: a fresh worktree has no `.cache/restic`, and its real-restic tests
  fail with "build the pinned restic" until `make restic-bin` (2026-12-20)
- a new API route: also `./internal/hub/access`, whose route matrix needs a row for every route; the Stage 15 SMTP
  routes went without rows and failed CI (2026-12-21)
- a new hub package, quota or migration: also `./internal/archtest` (SQL only in `store.go`/`store_*` files),
  `./internal/hub/dashboard` (the usage map lists every quota) and `./internal/hub/selfbackup`; Stage 10 left
  them out and failed CI on all three

## Before a pull request or a merge

Only the end-of-task checks above, for what the task changed; no `make verify`. CI checks every pull request, and
the merge waits for it to pass (owner, 2026-12-16: a 12-minute verify before each PR repeated what CI runs).

## `make verify` (only when the owner asks)

`make verify RACE=0`: lint, all tests with coverage, every tagged suite, memtest, size, the license notices, proxy,
installer and the trace of every untagged ID (CI leaves out `CI_UNTESTED` of the `Makefile`). `webcheck` runs only when
the branch changes `web/` against `main` (`WEBCHECK=1` forces it); fuzz runs nightly in CI instead (owner, 2026-12-16).
It took 12 minutes on a Pi 5 on 2026-12-16 (698 s, branch without web changes), so never run it between edits or after
each fix. `make test` runs three packages at a time (`TEST_P`): with Go's default of one per core a 3 s wait in
`hostmetrics` timed out under the load (2026-12-15). It runs every step even after a failure (owner, 2026-12-12: a rerun
per failure cost 20+ minutes each): read `dist/verify/summary.txt` for the failed steps and their failing tests,
`dist/verify/NN-<step>.log` for the full output (the log of the test step holds only the failures, all of it is in
`dist/test.json`); fix all of them, then rerun once.

A verify stopped midway leaves `dist/go-build*` and `dist/Test*` directories (`acceptance-stage5` sets `TMPDIR` to
`dist`); `go test ./...` then fails on them as packages. Remove them before the next run (2026-12-16).

## Owner runs

Pi measurements and `[manual]` checks are listed per stage in `docs/evidence/` (one file per stage); the owner runs them.

## Local hubs

- prod: `make prod` pulls the newest release's hub image from ghcr.io and tags it `watchet:prod` (owner, 2026-12-17:
  prod runs releases, not unreleased `main`); port 9090, data in `data/`.
- dev: `make dev` builds the folder as it is; port 9091, data in `data-dev/`.
- The agent may run `make dev-ps`, `make dev-logs`, `make dev-restart`, and rebuild the dev hub with `make dev`
  whenever a check needs the current code, without asking (owner, 2026-12-10). `make prod`, `*-down` and anything
  on the prod hub only on the owner's word.
- A throwaway hub for a live browser check listens on its own loopback address (`127.0.0.2` and up), never
  `127.0.0.1`: the session cookie `wt_session` belongs to the host, not the port, so other branches' browser checks
  signing in to their hubs on `127.0.0.1` replaced it, and confirmations failed with 401 and a jump to the sign-in
  page (2026-12-21).
