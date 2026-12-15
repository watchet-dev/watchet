# Decisions

Stage-level decisions live in `docs/evidence/` (one file per stage) and the specs; this file holds the ones about how the
project is worked on.

- 2026-12-06 The full `make verify RACE=0` runs only before merging into `main`; a task ends with the targeted
  checks in `checks.md`. Why: the full run takes about 22 minutes on a Raspberry Pi 5, and it was run after every
  small fix. Applies to watchet only.
- 2026-12-06 Project memory is committed in `.agents/memory/`, with `AGENTS.md` holding the shared workflow.
- 2026-12-06 Personal data: no specific law for the self-hosted product (`architecture.md`).
- 2026-12-10 `DESIGN.md` and the token block of `web/src/lib/styles/app.css` are the source of the design system;
  the website copies them, never the other way.
- 2026-12-10 Workspace access (Stage 6, `docs/spec/impl/stage-6/00-brief.md`, decisions D-1…D-15): a protected
  workspace owner and per-member permission flags instead of named roles. Why: a workspace's developers needed
  narrowing (no restore, no member management), and a hub admin must not enter or take over a workspace
  unnoticed. Hub admin and owner never mix: no invite sets `is_admin`, the hub admin invite was removed (admins
  come only from `create-admin` and `user.admin`), and a non-member admin cannot touch invites or members.
- 2026-12-10 vitest is the SPA unit test runner (dev dependency, `make webcheck`, part of `make verify`), for pure
  logic only; components stay covered by svelte-check. Owner's call after frontend logic tests had nowhere to run.
- 2026-12-11 Brand: the logo is `docs/brand/watchet-logo.svg`; the wordmark is `docs/brand/watchet-wordmark.svg`
  (`Wordmark.svelte`, replacing the green dot), chosen by the owner from mockups: the logo W, its right arm raised
  into a pulse line with two blips that fades out over "atchet". A gradient-filled letter W was tried and dropped.
  The name is "Watchet" wherever people read it as a name (UI, titles, prose in docs and CLI messages) and stays
  lowercase as a command, binary, identifier, path, tag or URL.
- 2026-12-12 Any member with servers.commands in the server's workspace may trigger agent.update.
  Hub administrators may have no workspace access. The caller controls no arguments, URL or executable.
  Compile the public GitHub repository into the agent so a compromised hub can at most trigger a
  genuine newer release through this command. The root hook fetches the checksum again because the
  service account can write staging files.
- 2026-12-12 The build version comes from the nearest `v*` tag with the "v" stripped (`git describe`), tagged by
  the owner at releases. Why: deployed agents reported `main`, so `agent_min_version` could never mark an
  outdated agent; that check accepts only `MAJOR.MINOR.PATCH` (a "v" would silently disable it again).
- 2026-12-15 Agents and their install script come only from the GitHub release of their version; the hub serves
  neither and shows a command that names the release URL. Why: a compromised hub could otherwise hand servers
  its own agent or script, and the script runs as root (owner). A hub installs the agent of its nearest tag, so
  a build with commits on top of a tag still installs; a build without a tag shows no command. Rejected: the hub
  serving agents of its own version (O-2 before), which also cost about 10 MB of image.
- 2026-12-15 Licenses are declared by path: the root `LICENSE` (AGPL-3.0-only) and a `LICENSE` in each of the six
  MIT folders; source files carry no SPDX or copyright headers (owner). Why: pkg.go.dev, go-licenses and GitHub
  read `LICENSE` files, not headers, and comparable mixed-license projects such as Grafana work the same way;
  headers would touch every file for little gain. Rejected: headers in all own code, or only in the MIT folders.
