# Releases

## Manual checks

| ID | Steps | Result | Date | Commit |
| --- | --- | --- | --- | --- |
| S8-REL-2 | On the first release of the public repository: the release `v<version>` holds the three agents, `install-agent.sh` and `SHA256SUMS`, its notes are the `CHANGELOG.md` section, and the image job started after it. | pending | | |
| S8-REL-3 | On the same release: `docker buildx imagetools inspect ghcr.io/watchet-dev/watchet-hub:<version>` lists `linux/amd64` and `linux/arm64`, and `:latest` points to the same digest. | pending | | |
| S8-REL-4 | Rerun the release workflow for that tag: no asset and no image digest changes. | pending | | |
| S8-UI-1 | On a hub built without a tag (`make dev`): the add-server dialog shows the message instead of a command, in English and Russian. | pending | | |
