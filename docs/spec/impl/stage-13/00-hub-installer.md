# Stage 13. One-command hub install

A stranger installs and starts a hub with one command and no parameters:

```sh
curl -fsSL https://github.com/watchet-dev/watchet/releases/latest/download/install-hub.sh | sh
```

The script asks for what it needs, checks the machine before it writes anything, starts the hub from the image of
its own release, creates the first admin and prints the address and the password. It covers two cases (owner,
2026-12-20): a domain with HTTPS through Caddy, and an address in a private network (a home network, Tailscale,
WireGuard and the like) over plain `http`, which the hub already accepts for private addresses (S8-INS-2). The
hub's code does not change. Out of scope: upgrades (the manual steps of `docs/install.md` stay), uninstall,
installing Docker, HTTPS on a bare IP address, names such as `pi.local` over `http` (`docs/todo.md`), IPv6
addresses in the private case, rootless Docker.

The script does not touch the firewall, Docker's settings or a VPN. It publishes the hub's port only on the chosen
private address, because Docker's published ports bypass host firewalls such as ufw; in the domain case only
Caddy's ports 80 and 443 are published.

## Release

- **S13-REL-1** `go run ./tools/release assets` also renders `install-hub.sh` from `internal/installer` with the
  release version and the image `ghcr.io/watchet-dev/watchet-hub`, and lists it in `SHA256SUMS`; the release
  workflow uploads it with the other files. Rendering validates both values (an image of lowercase letters,
  digits and `._/:-`, a version of `[0-9A-Za-z.+-]`); a value that fails gives an error and no script.

## Before the questions

- **S13-RUN-1** The script body is one function called on its last line, so a cut download runs nothing. Answers
  are read from `/dev/tty`, or from standard input when there is no terminal; an answer that cannot be read stops
  the script with "The installer asks questions: download it and run it in a terminal." before anything is
  written. Every command the script runs gets `/dev/null` as standard input, so none can read the answers.
  Before the first question it prints "Press Enter to accept the value in [brackets]."
  Tests answer on standard input; the terminal path is checked by S13-A2 and S13-A3.
- **S13-RUN-2** Before the first question the script requires Linux on `x86_64`/`amd64` or `aarch64`/`arm64`
  with 64-bit programs (`getconf LONG_BIT`: a 32-bit system on a 64-bit kernel is refused too; a Raspberry Pi gets
  the advice to install the 64-bit OS), the commands `ip`, `ss`, `getent` and `getconf`, Docker,
  the Compose plugin, and a Docker daemon the caller may use (else how to join the `docker` group or use
  `sudo`). A missing one exits 1 with what to do; nothing is asked or written.
- **S13-RUN-3** On a terminal (standard output is one, `NO_COLOR` is empty and `TERM` is not `dumb`) headings,
  questions and the hub's address and password are bold, problems with an answer and the encryption key advice
  yellow, "The hub is running." green and errors red (on standard error, when it is a terminal too). Otherwise the
  output is plain text. Tests check the plain text; colors are checked by hand.

## Questions

- **S13-DIR-1** The directory is asked with `$HOME/watchet` as the default, the home of `SUDO_USER` when root runs
  it through sudo; `~/` is expanded and a relative path is
  taken from the current directory. A path with a `.` or `..` part or an empty one (`//`) is refused, since the
  checks below would read another directory than the one written. A directory that is not empty and holds no installer `compose.yaml`
  (S13-INS-2), a path through a file, or one the caller cannot create, read or write (its nearest existing
  directory must be writable and searchable), is refused with the reason and asked again. A directory
  with the installer's `compose.yaml` goes to S13-RE-1 without further questions.
- **S13-DIR-2** A directory on an SD card (`/dev/mmcblk*`) or on NFS or SMB is warned about (SQLite needs a
  reliable local disk) with "Install there anyway? [y/N]"; no asks for the directory again.
- **S13-DIR-3** A machine holds one hub from the installer, since they share the Compose project `watchet-hub`:
  when `docker compose ls -a` lists that project for another directory (both compared with links resolved), the
  script names that directory and stops before the next question, on a new install and on a rerun alike. A
  project list that cannot be read, or a `watchet-hub` project whose directory it does not give, stops the
  script too.
- **S13-ADR-1** The script asks how the hub will be opened: 1, by a domain name over HTTPS; 2, by an address in
  a private network. Any other answer is asked again.
- **S13-ADR-2** A domain is lowercased and must be a name of letters, digits, `-` and `.` with at least one dot,
  not an IP address (a name whose last label is all digits counts as one, such as `127.1`). It must resolve (`getent ahosts`), else it is asked again. When none of its addresses is an
  address of this machine or a loopback address (a name `/etc/hosts` gives this machine), the script says where it points and asks "Continue anyway? [y/N]" (a machine behind
  NAT with ports forwarded); no asks for the domain again. Ports 80 or 443 in use (`ss`) stop the script with
  exit 1, as does a port list `ss` cannot give (here and in S13-ADR-3). The address is `https://<domain>`.
- **S13-ADR-3** In a private network the script lists this machine's private and Tailscale IPv4 addresses
  (`10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`, `100.64.0.0/10`; Docker's own interfaces `docker*`, `veth*` and `br-` with 12 hex digits left out, other
  bridges such as `br-lan` kept) and offers
  the first as the default. After a Tailscale address it lists the `*.ts.net` name that a reverse lookup of that
  address gives (Tailscale's MagicDNS), when there is one. It accepts a number from the list, an address of this machine in those ranges,
  `127.0.0.1`, or a `*.ts.net` name that resolves to such an address. Anything else is asked again with the
  reason: not an address of this machine; not a private address; a name such as `pi.local`, which the hub does
  not accept over `http` yet. Then the port, default 8090, 1 to 65535 and not in use on that address. The
  address is `http://<address or name>:<port>`, without the port when it is 80.
- **S13-ADM-1** The admin's email is lowercased and must have one `@` with text on both sides, no spaces and at
  most 254 characters; the name must not be empty. A bad value is asked again. When the hub still refuses them
  (S13-INS-4), the reason is shown and both are asked again.
- **S13-INS-1** A summary (directory, address, admin, image) ends with "Install? [Y/n]"; no prints "Nothing was
  written." and exits 0.

## Install

- **S13-INS-2** The script writes `compose.yaml`, whose first line names the installer and its version, with the
  release image, the settings of `docs/install.md` (read-only root, no capabilities, 200 MB memory, restart unless
  stopped, a log of at most three files of 10 MB for each service), the project name `watchet-hub`, and `user` set to
  the caller's ids: `SUDO_UID`/`SUDO_GID` when root
  runs it through sudo, and the whole directory then belongs to them (the one a symbolic link points to, when
  the path is a link); the image's `65532:65532` for root
  otherwise, and `data/` then belongs to them. It creates `data/` with mode 700: the hub refuses a data directory
  its group or others may write. A domain adds the `caddy` service, a `Caddyfile`, and a network on the first
  `/24` of `172.30.89.0`, `172.30.90.0` … `172.30.99.0`, `10.231.89.0` … `10.231.99.0` that overlaps no Docker
  network and no route of this machine in any routing table, whatever its type (a route to one address counts
  as a `/32`; routes shorter than `/8`, such as a full-tunnel VPN's, aside); the hub trusts Caddy's address `.2`
  of it (`WATCHET_TRUSTED_PROXIES`). None free, or Docker networks or routes that cannot be read, stop the
  script before writing. A private address publishes `<address>:<port>:8090` and no other port. The owners are
  set before `compose.yaml` is written, so a failure there leaves a directory that S13-DIR-1 refuses rather
  than one S13-RE-2 would finish.
- **S13-INS-3** It pulls the image (a failure says the release may still be publishing it, exit 1), then runs
  `docker compose up -d --wait`; a hub not healthy in 120 s prints the last 30 log lines of its services and "Fix the cause and
  run the installer again." with exit 1. A domain then waits up to 120 s for `https://<domain>/api/watchet/health`;
  without an answer it prints Caddy's last log lines and the usual causes (DNS, ports 80 and 443 closed outside
  this machine) and goes on. Without `curl` it says to open the address in a browser to check the certificate,
  and goes on.
- **S13-INS-4** It creates the first admin (`/watchet user create-admin`) and prints the address, the email, the
  generated password once, then in blocks of their own: the advice to keep a copy of `data/encryption.key` off the
  machine, for an RFC 1918 address the advice to reserve it for the machine in the router, and the link to the
  everyday commands of `docs/install.md`. The caller's `COMPOSE_FILE`, `COMPOSE_PROJECT_NAME`, `COMPOSE_PROFILES` and
  `COMPOSE_PATH_SEPARATOR` are ignored from the start, so every Compose command acts on this directory's
  `compose.yaml` and the project `watchet-hub`.

- **S13-INS-5** In the domain case the network also gets IPv6 when the machine forwards IPv6 already (`ip -6 netconf`:
  on for `all` and `default`): a random `fd…::/64`, `::2` for Caddy, both of Caddy's addresses in
  `WATCHET_TRUSTED_PROXIES`.
  Without it Docker passes every IPv6 visitor on under one address, which the limits on sign-in then count as one
  visitor. Elsewhere the network stays IPv4 only, because Docker would turn on IPv6 forwarding for the whole machine,
  and one that takes its IPv6 route from router advertisements can lose it. When the domain has an IPv6 address, the
  last screen then says so and links "Visitors over IPv6" of `docs/install.md`. On a machine that forwards IPv6 but has
  a Docker older than 27, which still passes on one address, it says nothing.

## Rerun

- **S13-RE-1** A directory with the installer's `compose.yaml` whose hub has a user prints "already installed"
  with the address and exits 0 without changing a file, a container or a user. The users are listed with
  `docker compose exec -T watchet /watchet user list` when the hub runs, else with `docker compose run --rm
  --no-deps -T watchet user list` (also when this user cannot search `data/`); no `data/watchet.db` means no
  users. A listing that fails, the check whether the hub runs included, stops the script with exit 1 and
  changes nothing.
- **S13-RE-2** Such a directory whose hub has no user (a first run that stopped after writing) asks only for the
  admin and the confirmation, then runs S13-INS-3 and S13-INS-4 without rewriting a file, S13-RE-3 aside. Running
  the install twice leaves the files, the key and the single admin as the first run left them.
- **S13-RE-3** When such a hub has never started (no `data/watchet.db`; a `data/` this user cannot search may have
  one), its `compose.yaml` takes the version of the script that finishes it, after the confirmation: the first line
  and the hub's release image, nothing else. The first try may have named an image that was never published. An
  image from another registry stays.

## Acceptance

- **S13-A1** The install test runs the script of a rendered release against a published hub image: a private
  address on `127.0.0.1`, a healthy hub, a sign-in with the printed password, and a rerun that changes nothing.
- **S13-A2** On a VPS with a domain pointing to it: the command, the domain case, a real certificate, a sign-in,
  and a rerun that reports the install. `[manual]`
- **S13-A3** On a Raspberry Pi: the private case on a home network address and on a Tailscale address; after a
  reboot the hub is back on both. `[manual]`
