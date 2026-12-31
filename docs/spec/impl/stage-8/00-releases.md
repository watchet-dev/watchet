# Stage 8. Releases

A pushed version tag publishes the agents, their install script and the hub image. The hub no longer embeds or
serves agents or the install script (O-2), so a compromised hub cannot hand a server an agent or a script of its
own: both come from a GitHub release whose address is visible in the install command. This supersedes the agent
download of Stage 0 ("Agent binary" in [05-operations.md](../stage-0/05-operations.md)) and the install script
route of Stage 1b ("Install script" in [01-design.md](../stage-1b/01-design.md)). `CONTRIBUTING.md` holds the
release checklist.

## Release workflow (`.github/workflows/release.yml`)

- **S8-REL-1** The workflow starts only on a pushed tag `v<MAJOR>.<MINOR>.<PATCH>` (numbers without leading zeros);
  a branch, a pull request or any other tag publishes nothing.
- **S8-REL-2** It runs `make agents` with the tag's version (S8-BLD-1) and uploads the files of `dist/release/`
  to a draft of the GitHub release `v<version>`, with the notes of S8-REL-5. Then it pushes the image `<version>`,
  and only then publishes the release. A visitor never gets an installer whose image does not exist, and a failed
  build leaves the previous release the latest one. `[manual]`
- **S8-REL-3** The image job builds `deploy/Dockerfile` for `linux/amd64` and `linux/arm64` and pushes
  `ghcr.io/watchet-dev/watchet-hub:<version>`. After the release is published, `:latest` moves to it, only when no
  released tag is a higher version: a hub from `:latest` always finds its agents. `[manual]`
- **S8-REL-4** A rerun for the same tag uploads only the files the release lacks (one whose upload broke off counts as
  lacking) and skips the image when `<version>` already exists in the registry: published bytes never change.
  `[manual]`
- **S8-REL-5** `go run ./tools/release notes <version>` prints the body of the `## v<version>` section of
  `CHANGELOG.md` without its heading. A missing or empty section exits 1, so a release without notes stops
  before anything is published.

## Release files (`make agents`, `tools/release`)

- **S8-BLD-1** `make agents` builds `./cmd/agent` for linux `amd64`, `arm64` and `armv7` (`GOARM=7`) with the
  version ldflags into `dist/release/watchet-agent-<arch>`, then `go run ./tools/release assets <version>
  dist/release` renders `dist/release/install-agent.sh` (S8-INS-1) and `dist/release/install-hub.sh` (S13-REL-1) and
  writes `dist/release/SHA256SUMS`: one `<sha256>  <file>` line for each of those five files, sorted by name. The agent updater reads the same file (S7-SRC-2).

## Install script (`internal/installer`)

- **S8-INS-1** `install-agent.sh` is rendered from `internal/installer` with the release version, the SHA-256 of
  each agent and the restic pin. Rendering escapes nothing because every value is validated first (a base that is
  an origin, `https` or plain `http` where `proto.PlainAllowed` allows it (S1-PRO-1), plus a plain path; hex
  digests; version `[0-9A-Za-z.+-]`); a value that fails gives an error and no script. The script takes
  the arch from `uname -m` (`x86_64` amd64, `aarch64`/`arm64` arm64, `armv7l` armv7; else exit 1) and downloads
  `watchet-agent-<arch>` from `<repository>/releases/download/v<version>/`, where `<repository>` is the constant
  the agent's updater compiles in (S7-SRC-1), over HTTPS only with at most 5 redirects, each HTTPS. The SHA-256
  is compared with the rendered one; a mismatch exits 1 with no binary installed (an enrollment done before the
  download, S1-INS-5, stays, so a rerun without `--enroll` finishes the install). The script prints once: "The
  checksum proves the download was not corrupted, not who built it." Tests render it with a local `http` base,
  which switches curl to `http`.
- **S8-INS-2** `--hub <origin>` names the hub and is required with `--enroll` (exit 1, "--enroll needs --hub");
  the script spends the code at that hub itself, as its first network request and before it downloads the agent or
  restic (S1-INS-5), and sends it as `hub_url` so a hub with another machine URL refuses before the code is spent
  (S1-SRV-3). Without `--enroll` the existing
  `/etc/watchet-agent/agent.env`, and the hub in it, is kept. The other flags (`--ca-file` among them) and steps are
  those of S1-INS-2 and S1-INS-4 to S1-INS-7. One origin rule holds for the hub's `installer.ValidOrigin` (the
  machine URL of an install command, S1-SRV-2), the script's `--hub` and the hub URL it accepts back, and is
  accepted by the agent (`config.Origin`, S1-PRO-1): `https://` or `http://`; a host name of `[0-9A-Za-z._-]` or a
  bracketed IPv6 address of hex groups; an optional port 1–65535 without a leading zero; `http` only to `localhost`,
  a name ending in `.ts.net` with a label before it, a loopback, private or `100.64.0.0/10` IPv4 dotted quad,
  `::1` or `fc00::/7` (any spelling). The hub further refuses forms a normalized machine URL never has: an
  uppercase host and an IPv6 address with an embedded or mapped IPv4 address (`::ffff:10.0.0.1`).

## Hub

- **S8-HUB-1** The hub serves neither `/dl/agent/*` nor `/install-agent.sh` (both answer 404), embeds no agent
  binary, and the `agents` build tag is gone.
- **S8-HUB-2** The agent release of a hub comes from its version: `X.Y.Z` and a build after that tag
  (`X.Y.Z-N-g<hash>`, as `git describe` names it) give `X.Y.Z`; anything else (`dev`, `main`) gives none.
- **S8-HUB-3** With an agent release, `install_cmd` (S1-SRV-2) is
  `curl -fsSL '<repository>/releases/download/v<release>/install-agent.sh' | sudo sh -s -- --hub '<machine_url>' --enroll <code>`
  and `update_cmd` (S1-SRV-12) is the same command up to `sudo sh`. Without one, both are `''`; the enrollment code
  is still issued and returned.

## Agent

- **S8-BAK-1** `watchet-agent backup setup` without restic names the install command of the agent's own release
  with `--backup` (`curl -fsSL '<repository>/releases/download/v<version>/install-agent.sh' | sudo sh -s -- --backup`);
  an agent whose version is not a release only says to rerun the agent installer with `--backup`.

## License notices (`tools/notices`)

The agent binaries and the hub image carry the license texts of everything they contain. Both files are
generated and committed, so a changed license shows up in review and the release builds stay as they are.

- **S8-LIC-1** `watchet-agent licenses` prints `cmd/agent/licenses.txt`, embedded at build time: the Watchet MIT
  license, then the license files of Go and of every module the agent links for linux `amd64`, `arm64` and
  `armv7`; it exits 0.
- **S8-LIC-2** `web/static/licenses.txt`, which the SPA build copies into `web/build` and the hub serves as
  `/licenses.txt` (S0-WEB-2), holds the Watchet AGPL-3.0 and MIT licenses, the license files of Go and of every
  module the hub links for linux `amd64` and `arm64`, and those of every npm package in the SPA bundle (Vite's
  `build.license` inventory) plus the stylesheet and font packages that inventory does not list
  (`tailwindcss`, `tw-animate-css`, `@fontsource/manrope`, `@fontsource/jetbrains-mono`). The UI does not
  link to it.
- **S8-LIC-3** `go run ./tools/notices`, after `make web`, writes both files. A license file is a file in the
  module or package root whose name contains `licen` or starts with `copying`, `notice` or `patents` (any
  case), code files excluded; a replaced module is read from its replacement. A module or package without one,
  or a missing Vite inventory, fails the run with its name. Names carry no version, so a version bump changes
  nothing unless a text changes; a text shared by several files appears once under all their names; the order
  is fixed, so the same inputs give the same bytes.
- **S8-LIC-4** `go run ./tools/notices -check` (after the web build, in `make verify` and in the `web` job of CI)
  regenerates both files and names each committed one, and `web/build/licenses.txt`, that differs from the
  regeneration. The tests of S8-LIC-1 and S8-LIC-2 also compare the agent file and the Go part of the hub file, without
  a web build.
