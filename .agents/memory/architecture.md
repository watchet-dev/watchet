# Architecture

- Stacks: none (Go module; checks go through the project `Makefile`, see `checks.md`)
- Base branch: main
- Go 1.25 module, toolchain 1.27.5. Hub `watchet` (standard-library HTTP API, SQLite in WAL, a single writer) and
  agent `watchet-agent` (Linux, connects to the hub over WebSocket). The Svelte 5 SPA in `web/` is embedded in the
  hub through `web/embed.go`.
- UI language: English source strings with a Russian (`ru`) translation from the start, no text outside the i18n
  catalog.
- Personal data: self-hosted; the operator who runs a hub holds and answers for its data. No specific law is
  targeted (2026-12-06). The hub stores accounts (email, name); Stage 4 ingests error events that may carry site
  users' data, kept private by default.
- Environments: a dev hub (`make dev`) and a prod hub (`make prod`) on the development machine (`checks.md`).
- Human docs: `README.md`, `CONTRIBUTING.md`, user guides `docs/*.md` (install, configuration, agent, alerting,
  sites, servers, errors, backups), hub internals `docs/dev/`, `docs/architecture.md`, `docs/roadmap.md`,
  `DESIGN.md` and `docs/design/`, the implementation specs in `docs/spec/impl/`.
