# Contributing

Thank you for helping. Before a large change, open an issue to agree on the approach. Report a security
problem privately, as [SECURITY.md](SECURITY.md) describes. Everyone taking part follows the
[Code of Conduct](CODE_OF_CONDUCT.md).

## Licenses

- The hub, the web UI and the design system are licensed under the
  [GNU Affero General Public License v3.0 only](LICENSE).
- The agent and the packages it is built from are licensed under the [MIT license](cmd/agent/LICENSE): the
  folders `cmd/agent`, `internal/agent`, `internal/proto`, `internal/clock`, `internal/redact` and
  `internal/version`, each with its own `LICENSE` file. The agent may import only from these folders; the
  architecture test `S0-ARCH-12` checks it.

## Licensing your contribution

You keep the copyright in your contribution. By submitting it, you license it to the project and to everyone
who receives it under the [Apache License 2.0](https://www.apache.org/licenses/LICENSE-2.0), or under the
[MIT license](cmd/agent/LICENSE) for files in the MIT folders above. The project distributes it as part of
Watchet under the licenses above. There is no contributor license agreement.

Sign off every commit (`git commit -s`). The `Signed-off-by` line certifies that you wrote the change or
otherwise have the right to submit it, as the [Developer Certificate of Origin 1.1](https://developercertificate.org/)
states. Use a name and an email address you are willing to publish.

## Name and logo

Under section 7(e) of the AGPL-3.0, the licenses grant no rights to the Watchet name, logo or wordmark. A
modified version you distribute or run for others must not present itself as Watchet.

## Set up a checkout

You need Go (the version in `go.mod`), pnpm (`packageManager` in `web/package.json`) for the web UI, and Docker
with the Compose plugin for the local hubs and some tests.

| Folder | Holds |
| --- | --- |
| `cmd/hub`, `internal/hub` | The hub: HTTP API, SQLite storage, checks, alerting, ingest, backups |
| `cmd/agent`, `internal/agent` | The agent (MIT) |
| `internal/proto` | The hub–agent protocol (MIT) |
| `internal/installer` | The agent's install script |
| `web` | The Svelte 5 SPA embedded in the hub |
| `test` | Acceptance, proxy and SDK tests |
| `tools` | Release notices, requirement tracing and other build tools |
| `deploy` | The hub's Dockerfile |
| `docs` | User guides; [docs/dev](docs/dev/README.md) for the hub's internals, [docs/spec/impl](docs/spec/impl/README.md) for the requirements |

`make run` builds and starts a hub without Docker, in development mode with data in `wt_data/`, for quick checks.
`make web` builds the SPA, `make build-all` the hub for Linux and macOS, `make agents` the release agents with
their install script and `SHA256SUMS` in `dist/release/`.

### Two local hubs

A checkout runs two hubs side by side from the repository's `compose.yaml`, each with its own port and data:

- **prod**: the hub image of the newest release from `ghcr.io/watchet-dev/watchet-hub`, whatever branch or
  uncommitted changes the folder holds. `make prod` pulls it and starts or updates the hub;
  `make prod PROD_VERSION=0.2.0` picks another release. Port 9090, data in `data/`.
- **dev**: the folder as it is, uncommitted changes included. `make dev` rebuilds and restarts it. Port 9091,
  data in `data-dev/`, its own admin.

Set `WATCHET_PORT`, `WATCHET_PUBLIC_URL` and `WATCHET_DATA` in a `.env` file in the checkout
(`WATCHET_DEV_PORT`, `WATCHET_DEV_PUBLIC_URL` and `WATCHET_DEV_DATA` for dev; the dev address defaults to the
prod one with port 9091). Without `.env` prod accepts only `http://localhost:9090`. Then run `make prod-admin`
(or `make dev-admin`) for the first admin. `make help` lists the other targets of both hubs: logs, restart,
backups and CLI commands.

The dev hub reports the nearest `v*` tag, such as `0.2.0`, or `0.2.0-5-gabc1234` five commits after it, and
installs the agent of that release. Without any tag the version is `dev`, and the hub cannot install or update
agents. The prod hub reports its release.

## Making a change

- Before a pull request run `make lint test`, and `make webcheck` when the change touches `web/`.
  `make proxytest` runs the hub behind Caddy with `test/proxy/compose.yml`; `make verify` runs every check,
  including the slow suites.
- A change to the Go modules or to the web packages can change the license notices the release ships
  (`cmd/agent/licenses.txt`, `web/static/licenses.txt`): regenerate them with `make web && go run ./tools/notices`
  and commit the result. `make notices` checks them. A new Go module also gets a line in
  [docs/deps.md](docs/deps.md).
- Requirements carry IDs such as `S3-ING-1` in [docs/spec/impl](docs/spec/impl/README.md). A test of a
  requirement names its ID: `TestS3_ING_1_...`.
- The ping tests need unprivileged ICMP sockets ([Ping on the hub](docs/sites.md#ping-on-the-hub)); on a machine
  without them they skip, and `make trace` reports their IDs as skipped.
- A user-visible change gets a line under `## Unreleased` in [CHANGELOG.md](CHANGELOG.md), and its guide in
  `docs/` is updated in the same pull request.
- Commit subjects follow [Conventional Commits](https://www.conventionalcommits.org/): `feat(sites): add a
  keyword check`, imperative and at most 72 characters.

## Releasing

A pushed tag `v<MAJOR>.<MINOR>.<PATCH>` publishes the release ([release spec](docs/spec/impl/stage-8/00-releases.md)).
Maintainers only.

1. In a pull request, rename `## Unreleased` in `CHANGELOG.md` to `## v<version>` (exactly that: the release
   reads the heading) and start a new empty `## Unreleased` above it. The release notes are that section; a missing or empty one stops the release.
2. In the same pull request, record the shipped migrations, which may never change after this
   (`S0-MIG-5`):

   ```sh
   (cd internal/hub/db/migrations && sha256sum *.sql > released.sha256)
   ```

3. Merge it, then tag the merge commit on `main` and push the tag:

   ```sh
   git switch main && git pull --ff-only
   git tag -a v<version> -m v<version>
   git push origin v<version>
   ```

4. Watch the Release workflow in Actions. It uploads the files (agents, `install-agent.sh`, `install-hub.sh`,
   `SHA256SUMS`) to a draft release, pushes the image `ghcr.io/watchet-dev/watchet-hub:<version>`, then publishes the
   release and moves `:latest`. A job that failed for a reason
   outside the code (a permission, the network) can be rerun: a rerun uploads only what is missing. When the
   code is at fault, never move or reuse the tag: fix it and release the next patch version.
