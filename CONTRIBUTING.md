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

## Making a change

- Go version: `go.mod`. The web UI uses pnpm (`web/package.json`).
- `make help` lists the targets. Before a pull request run `make lint test`, and `make webcheck` when the change
  touches `web/`.
- A change to the Go modules or to the web packages can change the license notices the release ships
  (`cmd/agent/licenses.txt`, `web/static/licenses.txt`): regenerate them with `make web && go run ./tools/notices`
  and commit the result. `make notices` checks them.
- Requirements carry IDs such as `S3-ING-1` in [docs/spec/impl](docs/spec/impl/README.md). A test of a
  requirement names its ID: `TestS3_ING_1_...`.
- Commit subjects follow [Conventional Commits](https://www.conventionalcommits.org/): `feat(sites): add a
  keyword check`, imperative and at most 72 characters.

## Releasing

A pushed tag `v<MAJOR>.<MINOR>.<PATCH>` publishes the release ([Stage 8](docs/spec/impl/stage-8/00-releases.md)).
Maintainers only.

1. In a pull request, rename `## Unreleased` in `CHANGELOG.md` to `## v<version>` and start a new empty
   `## Unreleased` above it. The release notes are that section; a missing or empty one stops the release.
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

4. Watch the Release workflow in Actions. It publishes the GitHub release (agents, `install-agent.sh`,
   `SHA256SUMS`), then the image `ghcr.io/watchet-dev/watchet-hub:<version>`. A job that failed for a reason
   outside the code (a permission, the network) can be rerun: a rerun uploads only what is missing. When the
   code is at fault, never move or reuse the tag: fix it and release the next patch version.
5. After the first release, make the `watchet-hub` package public in the organization's package settings: a
   first push to ghcr creates it private.
