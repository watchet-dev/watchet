# Agent

`watchet-agent` runs on each Linux server you monitor: a small Go binary under systemd that connects out to the
hub, sends metrics and runs database backups. It needs no open port on the server. Builds exist for amd64, arm64
and armv7.

## Install

Add the server in the UI (**Servers → Add server**, see [Servers](servers.md)) and run the install command it
shows, as root, on the server:

```sh
curl -fsSL 'https://github.com/watchet-dev/watchet/releases/download/v<version>/install-agent.sh' \
  | sudo sh -s -- --hub '<machine URL>' --enroll <code>
```

The agent and the script come from the GitHub release of the hub's version, never from the hub itself; check that
the command downloads from `github.com/watchet-dev/watchet`. The script verifies the agent's SHA-256 against the
release's `SHA256SUMS`. That proves the download is intact; trust rests on the release itself.

The installer spends the one-time code first, writes the server's token to `/etc/watchet-agent/agent.env`
(mode `0640`), then downloads the agent, creates the `watchet-agent` user and starts the service. It prints one
line once the agent runs.

A hub built without a release version (a checkout with no tags) still creates the server but shows no install
command.

### Installer options

| Option | Does |
| --- | --- |
| `--hub URL` | The hub's machine URL; the command already carries it |
| `--enroll CODE` | Exchanges the one-time code for the server's token |
| `--docker` | Adds the agent to the `docker` group for container metrics and Docker databases. The group is root-equivalent on the host |
| `--backup` | Installs a pinned restic for [database backups](backups.md) |
| `--ca-file FILE` | Trusts the CA certificates in `FILE` (PEM), for a hub whose certificate does not chain to a public CA. Used for enrollment, the agent's connection and backups |
| `--uninstall` | Removes the agent, see [Uninstall](#uninstall) |

### The enrollment code

The code works once and expires after 30 minutes. It is visible in the server's shell history, process list and
sudo log, which is why the installer spends it before anything else.

- **"The code was already used"**, and you did not use it: press **Rotate token** on the server page and run the
  new command. Rotation revokes everything issued from the old code. Do the same if a code leaks.
- **The server is already enrolled with this hub**: an earlier run spent the code. Rerun the command without
  `--enroll CODE` to finish.
- **A later step failed**, such as a download: the server is enrolled; rerun the command without `--enroll`.
- **The hub refuses the URL**: the installer prints the machine URL to use. Pass that exact URL to `--hub`.

### Hub address

The agent connects to `wss://` for an HTTPS hub and verifies its certificate. Plain `http://` works only for a
hub on localhost, a private or Tailscale address (`100.64.0.0/10`, a `*.ts.net` name), `::1` or an IPv6 address in
`fc00::/7`. A machine URL with an IPv4 address written as IPv6, such as `[::ffff:10.0.0.1]`, gets no enrollment
code: use the IPv4 address. More in [Configuration](configuration.md#addresses).

## Upgrade

Rerun the installer without `--enroll`: it keeps the server's token. Adding `--docker` or `--backup` to the rerun
turns those on.

### Remote updates

When the hub has a newer release than the agent, the server shows "Update available"; the badge opens the server's
**Commands** tab. There, members with the permission "Run commands on servers" press **Update agent** and confirm. The
hub sends the update for up to 15 minutes, and the tab shows downloading, checksum verification, restart and the
result.

The agent only moves to a newer stable version and downloads only from the GitHub releases of the repository it
was built from, checking each file against `SHA256SUMS`. If the new agent does not start and reconnect within
60 seconds, the next start brings back the previous one. An update does not wait for a running backup: the dialog
warns about one, and the backup starts again from the beginning after the restart. Agents built from `main` or without a version never
update remotely.

## Uninstall

```sh
curl -fsSL 'https://github.com/watchet-dev/watchet/releases/download/v<version>/install-agent.sh' \
  | sudo sh -s -- --uninstall
```

or `sudo watchet-agent uninstall`. It removes the service, the binary, the agent's user and group, its
configuration, state, cache and backup secrets. restic, if `--backup` installed it, stays in
`/usr/local/lib/watchet-agent`. Running it again does no harm. Delete the server in the UI to drop its history.

## When the server stays offline

- `systemctl status watchet-agent` and `journalctl -u watchet-agent` show whether the agent runs and why it
  disconnects.
- A rotated token or a deleted server makes the agent wait ten minutes between attempts; rerun the current
  install command.
- The agent reaches the hub's machine URL over HTTPS on port 443 (or the port in the URL); check that the
  server can open it.
- The log names every new reason once, then once an hour while the server stays offline: a DNS error, a closed port,
  a certificate, an answer of a proxy.
- A line about a damaged file that was set aside means that the disk or the file system lost data. The agent goes on
  without the file, which stays next to the others as `<id>.bad`.

## Cloned machines

Every machine needs a token of its own. A machine cloned or restored from an image together with
`/etc/watchet-agent/agent.env` connects as the same server: the two take the connection over from each other, and
their metrics mix. The server page and both agents' logs warn about it. Press **Rotate token**, run the new install
command on the machine the server stands for, and add the other one as a new server.

How the agent and the hub talk is in [docs/dev/agent-link.md](dev/agent-link.md).
