# Install and operate the hub

The hub is one container: the server, its web UI and its SQLite database. Each release publishes the image
`ghcr.io/watchet-dev/watchet-hub:<version>` for Linux amd64 and arm64; the versions and their notes are on the
[releases page](https://github.com/watchet-dev/watchet/releases). Pin a version: you upgrade by changing it on
purpose.

## What you need

- A Linux host, amd64 or arm64, with Docker and the Compose plugin. The compose file below caps the hub at 200 MB
  of memory; a Raspberry Pi is enough.
- Swap on a host with less than 1 GB of memory. The hub itself needs little, but Docker, the system and its
  automatic updates together can fill such a host: without swap it then rereads programs from disk all the time
  and slows to a crawl.
- A domain name that points to the host, for HTTPS. Inside a private network an IP address will do, see
  [below](#inside-a-private-network).
- The data directory on a local SSD or VPS disk. SQLite needs reliable file locks and durable writes: an SD card
  wears out under constant writes, and NFS and SMB do not work with SQLite's write-ahead log.

## Install with one command

Run it in a terminal on the host, as a user who may use Docker, or with `sudo`:

```sh
curl -fsSL https://github.com/watchet-dev/watchet/releases/latest/download/install-hub.sh | sh
```

The script checks the machine, then asks:

1. **The directory**, `~/watchet` unless you enter another. It holds `compose.yaml`, `data/` and, with a domain,
   `Caddyfile`.
2. **How the hub is opened:**
   - **By a domain name, over HTTPS.** The domain must point to the host and ports 80 and 443 must be free;
     Caddy gets the certificate. A host behind NAT needs both ports forwarded to it.
   - **By an address in a private network**: a home network, Tailscale, WireGuard and the like, over plain
     `http`. The script lists the host's private addresses and publishes the hub's port on the chosen one only,
     so other networks cannot reach it: Docker's published ports bypass host firewalls such as ufw. Reserve a
     home network address for the host in your router (a DHCP reservation): the hub stops answering when the
     address changes. With Tailscale's MagicDNS the list also offers the host's `*.ts.net` name; a name such as
     `pi.local` does not work yet.
3. **The first admin**: email and name.

After a summary and your confirmation it writes the files, pulls the hub image of its release, starts the hub,
creates the admin and prints the password. Sign in, change the password under **Account**, and keep a copy of
`data/encryption.key` off the host ([Data and the encryption key](#data-and-the-encryption-key)). Everything
below applies to the result: run the commands in its directory.

Run again on the same directory, the script reports the hub and changes nothing; after a failed start it
finishes the install without asking the first questions again. It does not install Docker, change the firewall or
Docker's settings, or upgrade the hub ([Upgrade](#upgrade)).

## Start the hub

To set the hub up by hand, or to see what the script writes: the hub serves plain HTTP; Caddy in front of it gets
the TLS certificate and passes the client address on.

1. In an empty directory create `compose.yaml`. Replace `<version>`, the domain, and `1000:1000` with your user
   and group ids (`id -u`, `id -g`), so the files in `data/` belong to you:

   ```yaml
   services:
     watchet:
       image: ghcr.io/watchet-dev/watchet-hub:<version>
       user: "1000:1000"
       restart: unless-stopped
       mem_limit: 200m
       read_only: true
       tmpfs: [/tmp]
       cap_drop: [ALL]
       security_opt: [no-new-privileges:true]
       logging: { driver: json-file, options: { max-size: 10m, max-file: "3" } }
       environment:
         WATCHET_PUBLIC_URL: https://watchet.example.com
         WATCHET_TRUSTED_PROXIES: 172.30.89.2
       volumes:
         - ./data:/data
       networks: [hub]
     caddy:
       image: caddy:2
       restart: unless-stopped
       logging: { driver: json-file, options: { max-size: 10m, max-file: "3" } }
       ports: ["80:80", "443:443"]
       volumes:
         - ./Caddyfile:/etc/caddy/Caddyfile:ro
         - caddy_data:/data
         - caddy_config:/config
       networks:
         hub:
           ipv4_address: 172.30.89.2

   networks:
     hub:
       ipam:
         config:
           - subnet: 172.30.89.0/24
             ip_range: 172.30.89.128/25

   volumes:
     caddy_data:
     caddy_config:
   ```

2. Next to it create `Caddyfile`:

   ```
   watchet.example.com {
   	encode zstd gzip
   	reverse_proxy watchet:8090
   }
   ```

3. Start it and create the first admin:

   ```sh
   mkdir -m 700 data
   docker compose up -d
   docker compose exec watchet /watchet user create-admin you@example.com --name 'Your Name'
   ```

   The last command prints a generated password. Sign in with it at your address and change it under
   **Account**. To choose the password yourself, add `--password-stdin` and pipe it in.

`WATCHET_PUBLIC_URL` is the exact origin your browser uses: scheme, host and port. Agents and error SDKs use the
same address unless you set a separate machine URL. Every setting is in [Configuration](configuration.md). To
give agent traffic a host of its own, [`test/proxy/Caddyfile.split`](../test/proxy/Caddyfile.split) shows a
Caddyfile that passes only the agent, backup, error-ingest and [heartbeat ping](heartbeats.md) routes there.

### Visitors over IPv6

The network above has IPv4 only. When your domain has an AAAA record, Docker accepts IPv6 visitors too, but passes them
on under one address of its own. The hub then counts them as one visitor: wrong passwords of one of them can block
sign-in for the others, and sessions and the audit log show that address. The network needs IPv6 as well.

Docker then **turns on IPv6 forwarding for the whole machine**, and a kernel that forwards stops taking its IPv6 route
from router advertisements. Before you start, look at `cat /proc/sys/net/ipv6/conf/eth0/accept_ra`, with your network
interface in place of `eth0`. `0` or `2` is fine. With `1`, tell the kernel to keep accepting them:

```sh
echo 'net.ipv6.conf.eth0.accept_ra = 2' | sudo tee /etc/sysctl.d/90-accept-ra.conf
sudo sysctl -p /etc/sysctl.d/90-accept-ra.conf
```

Then change `compose.yaml` (Docker 27 or newer) and run `docker compose down` and `docker compose up -d`. Take a prefix
of your own instead of `fd12:3456:789a`: `fd` and ten random hex digits.

```yaml
# services → watchet → environment: both addresses of Caddy
      WATCHET_TRUSTED_PROXIES: 172.30.89.2,fd12:3456:789a::2

# services → caddy → networks
      hub:
        ipv4_address: 172.30.89.2
        ipv6_address: fd12:3456:789a::2

networks:
  hub:
    enable_ipv6: true
    ipam:
      config:
        - subnet: 172.30.89.0/24
          ip_range: 172.30.89.128/25
        - subnet: fd12:3456:789a::/64
          ip_range: fd12:3456:789a::1:0/112
```

To check it, sign in over IPv6 and look at the address of your session under **Account**. The installer writes these
lines by itself on a machine that forwards IPv6 already.

### Inside a private network

Without a domain, leave out the `caddy` service, its volumes and `WATCHET_TRUSTED_PROXIES`, publish the hub's
port on the host's private address only (`ports: ["<address>:8090:8090"]`) and set `WATCHET_PUBLIC_URL` to
`http://<address>:8090`. Plain `http` is accepted for localhost, private and Tailscale addresses and `*.ts.net`
names, never for a public address. `ports: ["8090:8090"]` would publish it on every address of the host, a public
one included, and Docker's published ports bypass host firewalls such as ufw.

## After the first sign-in

1. **Admin → Workspaces**: create a workspace, for yourself or for each client, and invite its people.
2. In the workspace, the overview lists the first steps:
   - add a notification channel ([Alerting](alerting.md#connect-telegram));
   - add a site ([Sites](sites.md));
   - add a server and run its install command ([Servers](servers.md), [Agent](agent.md)).
3. Set `WATCHET_HEARTBEAT_URL` to an external dead-man's switch, such as a heartbeat monitor of another
   service. The hub pings it only while it is healthy, so you hear about it when the hub itself or its network is
   down.

## Data and the encryption key

`data/` holds the database `watchet.db`, self-backups in `backups/`, the encryption key `encryption.key`, and the
database backup repositories of agents in `restic/` and `restic-trash/` when used.

The key encrypts the hub's own secrets, such as Telegram bot tokens and site headers. Self-backups contain only the
database, never the key.

**Without the key a self-backup cannot be restored.** The hub refuses it, and refuses to start on such a database, even
though only the secrets are lost. No command gets around that today.

Keep these outside the host, or a lost disk is the end of the hub:

- `data/encryption.key`, encrypted and apart from the backups;
- a recent self-backup from `data/backups/`;
- `compose.yaml` and `Caddyfile` with all settings, such as the address of the hub and the keys of its backup bucket:
  a self-backup does not contain them;
- `data/restic/`, when repositories are on the hub's disk ([how to copy it](backups.md#deleted-servers-and-recovery-without-the-hub)).

A self-backup is not encrypted as a whole. Without the key its secrets stay closed, but the rest can be read:
accounts and email addresses, addresses of sites, error events, incidents and the audit log. Encrypt a copy
before you store it anywhere else, for example with `age` or `gpg`. Database backups of your servers are
encrypted with their own passwords, see [Database backups](backups.md).

## Everyday commands

Run these next to `compose.yaml`.

| Command | Does |
| --- | --- |
| `docker compose logs -f watchet` | follow the log |
| `docker compose ps` | container state and health |
| `docker compose restart watchet` | restart the hub |
| `docker compose exec watchet /watchet backup create --out /data/FILE` | create a self-backup now, with a copy at `data/FILE` |
| `docker compose exec watchet /watchet backup list` | list self-backups |
| `docker compose exec watchet /watchet user reset-password EMAIL` | print a new password for an account |
| `docker compose exec watchet /watchet user reset-2fa EMAIL` | turn off two-factor sign-in for an account, a hub admin's included |
| `docker compose exec watchet /watchet <command>` | any other command, for example `user list` |
| `docker compose run --rm --no-deps watchet <command>` | a command that needs the hub stopped (`backup restore`, `key reencrypt`), after `docker compose stop watchet` |

The containers start again with Docker after a reboot. Self-backups also run on the schedule set in
**Admin → Settings → Hub backup**, where you also set for how many days they are kept: the newest archive of each day
stays, so making many in one day removes no earlier day.

## Upgrade

1. Read the release notes of every version between yours and the new one.
2. Create a self-backup and copy the archive from `data/backups/` to safe storage.
3. Change the image tag in `compose.yaml`, then run `docker compose pull` and `docker compose up -d`. The hub
   snapshots the database before it migrates it.

An older hub refuses a database that a newer one has migrated, and so does its `backup restore`. To go back, let the
newer image restore the backup from step 2, and change the tag only then:

1. Put the archive in `data/`. Leave the newer image tag in `compose.yaml` for now; if you have already changed it,
   set it back.
2. Run `docker compose stop watchet`, then
   `docker compose run --rm --no-deps watchet backup restore /data/FILE`. Do not start the hub yet: the newer one
   would migrate the database again.
3. Change the image tag to the older version, then run `docker compose pull` and `docker compose up -d`.

What the hub recorded after the backup is not in it. The replaced database stays in `data/` as `pre-restore-*.db`.

After the upgrade, servers whose agent is older than the hub show "Update available"; update them from the
server page ([Remote updates](agent.md#remote-updates)).

## Backup and restore

- Copy a self-backup out with `docker compose exec watchet /watchet backup download NAME --out /data/NAME`; the
  file appears in `data/`.
- To restore, put the archive in `data/`, run `docker compose stop watchet`, then
  `docker compose run --rm --no-deps watchet backup restore /data/FILE` and `docker compose up -d`.

A restore signs everyone out and cancels open invites. Agent tokens and DSN keys rotated after the backup work
again, so rotate them once more if they leaked. Changes that were waiting to take effect are held: an approved move of
backup storage needs a new approval, and a pending reduction of backup retention is dropped. A workspace that was
deleted when the backup was made is kept for 7 more days, and the restore names it: restore it in
**Admin → Workspaces** if you had saved it since. Restoring into an empty directory moves every internal counter 10,000
ahead, so identifiers issued after the backup are not reused.

The replaced database stays in `data/` as `pre-restore-*.db`. A damaged one does not stop the restore: it is kept the
same way, as it is.

## The hub's disk died

On a new host, with the copies from [Data and the encryption key](#data-and-the-encryption-key):

1. Install Docker, create the directory of the hub and put `compose.yaml` and `Caddyfile` in it. Point the domain at the
   new host.
2. Create `data/` and put the key at `data/encryption.key` and the self-backup at `data/FILE`. If you have a copy of
   `restic/`, put it at `data/restic/` with a command that keeps file times (see [Move the hub](#move-the-hub)).
3. Give all of it to the user in the `user:` line of `compose.yaml`; only that user may read the key. As root, for
   `user: "1000:1000"`:

   ```sh
   chown -R 1000:1000 data && chmod 700 data && chmod 600 data/encryption.key
   ```

4. Run `docker compose run --rm --no-deps watchet backup restore /data/FILE`, then `docker compose up -d`.

The refusal "missing backup key ids" means that `data/encryption.key` is not the key of this backup.

Agents connect by themselves once the address answers. Without a copy of `restic/` the old dumps are gone and backups
fail with "repository not initialized" until you run `sudo watchet-agent backup setup` on each server: it makes a new,
empty repository. Repositories in a bucket or on an SFTP server need nothing.

## Move the hub

1. Run `docker compose down` on the old host and keep the hub stopped while you copy the directory with
   `compose.yaml`, `Caddyfile` and `data/`. Copy it as root with `rsync -aH OLD_HOST:/opt/watchet/ /opt/watchet/`, or
   pack it with `tar -cpf` and unpack it with `tar -xpf`. The time of a file in `data/restic/` is when the hub received
   it: after `scp -r` or `cp -r` every old dump looks new, so the cleanup is refused with critical alerts and
   "Repository as of" shows nothing from before the move. The owners have to stay too, or the hub cannot read its files.
2. On the new host, point the domain at it, put the directory in place and run `docker compose up -d`.
3. Sign in at the address.

Agents and error SDKs keep working when the domain stays the same. A new domain goes into `WATCHET_PUBLIC_URL`
and the `Caddyfile`; then rotate each server's token and rerun its install command, and update the DSNs in your
applications.

## Rotate the encryption key

1. Create a self-backup and keep a copy of the current `data/encryption.key`. Generate a new key with
   `docker compose exec watchet /watchet key generate` and keep the output private.
2. In `data/encryption.key` add the new value as the only `active` entry and mark the previous active entry
   `old`. Keep any other old keys still in use. Keep the file mode `0600`.
3. Run `docker compose restart watchet` and check `docker compose exec watchet /watchet key status`. Then run
   `docker compose stop watchet` and `docker compose run --rm --no-deps watchet key reencrypt`.
4. Run `docker compose up -d`. When `key status` reports only the active key in use, remove the previous key
   from `data/encryption.key` and run `docker compose restart watchet`. Keep the original key for backups that
   still need it.

## Troubleshooting

- **The browser gets error 421**: the address in the browser is not `WATCHET_PUBLIC_URL`. The hub answers only
  on its public and machine URLs; set the variable to the exact origin, port included.
- **Sign-in fails from a working page**: the page was opened at another origin than `WATCHET_PUBLIC_URL`, for
  example `http` instead of `https`, or another host name of the same server.
- **The hub does not start**: `docker compose logs watchet` names the setting that is wrong. An unreadable or
  wrong encryption key also stops the start, on purpose.
- **The hub sees every visitor as Caddy's address**: `WATCHET_TRUSTED_PROXIES` must match the proxy's address.
- **The hub sees all IPv6 visitors as one address** that starts with `172.30.89.`: see
  [Visitors over IPv6](#visitors-over-ipv6).
- **"Disk space is low"** under **Admin → System**: free space on the data disk. Below the
  `WATCHET_MIN_FREE_MB` floor the hub refuses error events and self-backups and stores no server metrics, so
  charts get a gap. Checks, alerts and the hourly cleanup go on: shorter retention under **Admin → Settings** frees
  space.
- **A hub without a domain is down after a reboot**: its port is published on one address, and Docker could not
  publish it while that address was missing, for example a VPN that came up after Docker or a changed home
  network address. Once the address is there, run `docker compose up -d` in the hub's directory.
- **A server stays offline**: see [Agent](agent.md#when-the-server-stays-offline).
- **Lost the admin password**: `docker compose exec watchet /watchet user reset-password EMAIL` prints a new one.
- **A hub admin lost the phone with the authenticator app and has no recovery codes left**:
  `docker compose exec watchet /watchet user reset-2fa EMAIL` turns two-factor sign-in off and ends the admin's
  sessions; see [Accounts and sign-in](accounts.md#lost-phone).

Building and running the hub from a checkout of this repository is in [CONTRIBUTING.md](../CONTRIBUTING.md).
