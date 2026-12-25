# Releases

## Manual checks

| ID | Steps | Result | Date | Commit |
| --- | --- | --- | --- | --- |
| S8-REL-2 | On the first release of the public repository: the release `v<version>` holds the three agents, `install-agent.sh` and `SHA256SUMS`, its notes are the `CHANGELOG.md` section, and the image job started after it. | Pass: release `v0.1.0` (run 49652208602) holds `watchet-agent-amd64`, `watchet-agent-arm64`, `watchet-agent-armv7`, `install-agent.sh` and `SHA256SUMS`; its notes equal `go run ./tools/release notes 0.1.0`; the image job started (21:31:50Z) after the release job ended (21:31:47Z). The downloaded arm64 agent matched `SHA256SUMS` and prints `0.1.0`; the release's `install-agent.sh` installed it on a Raspberry Pi 5 (service active). | 2026-12-16 | `cc2b8fb` |
| S8-REL-3 | On the same release: `docker buildx imagetools inspect ghcr.io/watchet-dev/watchet-hub:<version>` lists `linux/amd64` and `linux/arm64`, and `:latest` points to the same digest. | Pass: `ghcr.io/watchet-dev/watchet-hub:0.1.0` lists `linux/amd64` and `linux/arm64` (plus their attestations), digest `sha256:992b94b79a35`; `:latest` has the same digest; an anonymous pull of `0.1.0` answers 200. | 2026-12-16 | `cc2b8fb` |
| S8-REL-4 | Rerun the release workflow for that tag: no asset and no image digest changes. | pending | | |
| S8-REL-2, S8-REL-3 | On the first release after 2026-12-25 (the order changed: draft, image, publication): while the image job runs, the release is a draft and the previous release stays the latest one; after the run the release is published with its six files, and `:latest` has the digest of `<version>`. | pending | | |
