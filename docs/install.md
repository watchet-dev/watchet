# Install Watchet

Watchet is one container: the hub, its web UI and its SQLite database. Each release publishes the image
`ghcr.io/watchet-dev/watchet-hub:<version>` for Linux amd64 and arm64; the versions and their notes are on the
[releases page](https://github.com/watchet-dev/watchet/releases). Pin a version: the guide below upgrades by
changing it on purpose.

Keep the data directory on a local SSD or VPS disk. SQLite uses file locks and a write-ahead log, so the disk
must provide reliable locking and durable writes. An SD card wears under repeated writes, and NFS and SMB are
unsuitable for SQLite WAL.

## Start the hub

You need a Linux host with Docker and the Compose plugin, and a domain name that points to the host. The hub
serves plain HTTP; Caddy in front of it gets the TLS certificate and passes the client address on.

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
       environment:
         WATCHET_PUBLIC_URL: https://watchet.example.com
         WATCHET_TRUSTED_PROXIES: 172.30.89.2
       volumes:
         - ./data:/data
       networks: [hub]
     caddy:
       image: caddy:2
       restart: unless-stopped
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
   mkdir data
   docker compose up -d
   docker compose exec watchet /watchet user create-admin you@example.com --name 'Your Name'
   ```

   The last command prints a generated password. Sign in with it at your address and change it under your
   account. To choose the password yourself, add `--password-stdin` and pipe it in.

4. Create workspaces in the UI. To monitor servers, add one and run its install command on that server: see
   the [agent guide](agent.md).

`WATCHET_PUBLIC_URL` is the exact origin your browser uses: the scheme, host and port. The hub answers 421 for
any other host and refuses sign-in from any other origin. Agents connect to the machine URL, which is the same
origin unless you set another one in Admin → Settings or with `WATCHET_MACHINE_URL`. To keep agent traffic on a
host of its own, see `test/proxy/Caddyfile.split`, which passes only the agent, backup and error-ingest routes
there. The [README](../README.md#hub-configuration) lists every setting.

The proxy test (`make proxytest`) runs the same pair of containers, with `test/proxy/compose.yml` and
`test/proxy/Caddyfile`.

**Inside a private network** without a domain, leave out the `caddy` service, its volumes and
`WATCHET_TRUSTED_PROXIES`, publish the hub's port (`ports: ["8090:8090"]`) and set `WATCHET_PUBLIC_URL` to
`http://<address>:8090`. Plain `http` is accepted for localhost, private and Tailscale addresses and `*.ts.net`
names, never for a public address.

## Data and the encryption key

`data/` holds the database `watchet.db`, self-backups in `backups/`, the encryption key `encryption.key`, and
the backup repositories of agents in `restic/` and `restic-trash/` when used.

Keep an encrypted copy of `data/encryption.key` outside the host and separate from DB backups. Self-backup
archives contain only the DB and manifest, never the key.

For restic-backed databases on agent machines, see the [database backup guide](backups.md).

## Everyday commands

Run these next to `compose.yaml`.

| Command | Does |
| --- | --- |
| `docker compose logs -f watchet` | follow the log |
| `docker compose ps` | container state and health |
| `docker compose restart watchet` | restart the hub |
| `docker compose exec watchet /watchet backup create` | create a self-backup now |
| `docker compose exec watchet /watchet backup list` | list self-backups |
| `docker compose exec watchet /watchet <command>` | any other CLI command, for example `user list` |
| `docker compose run --rm --no-deps watchet <command>` | a command that needs the hub stopped (`backup restore`, `key reencrypt`), after `docker compose stop watchet` |

The containers restart with Docker after a reboot.

## Upgrade

1. Read the release notes of every version between yours and the new one.
2. Create a self-backup and copy the archive from `data/backups/` to safe storage.
3. Change the image tag in `compose.yaml`, then run `docker compose pull` and `docker compose up -d`. The hub
   snapshots SQLite before pending migrations.

An older hub refuses a database that a newer one has migrated. To go back, restore the backup from step 2.

After the upgrade, servers whose agent is older than the hub's release show "Update available". Update them
from the server page, as the [agent guide](agent.md#remote-updates) describes.

## Backup and restore

- Export a scheduled archive with `docker compose exec watchet /watchet backup download NAME --out /data/NAME`;
  the file appears in `data/`.
- To restore, put the archive in `data/`, run `docker compose stop watchet`, then
  `docker compose run --rm --no-deps watchet backup restore /data/FILE` and `docker compose up -d`. Restore
  invalidates existing browser sessions and open invites. Agent tokens and DSN keys rotated after the backup are
  valid again. A clean-directory restore advances each saved counter by 10,000, so identifiers issued after the
  backup are not reused while fewer than 10,000 were issued per counter since that backup.

## Move the hub

1. Run `docker compose down` on the old host and keep the hub stopped while you copy the directory with
   `compose.yaml`, `Caddyfile` and `data/`.
2. On the new host, point the domain at it, put the directory in place and run `docker compose up -d`. A new
   domain also goes into `WATCHET_PUBLIC_URL` and the `Caddyfile`. Agents keep the address they enrolled with:
   rotate each server's token and rerun its install command.
3. Sign in at the address.

## Rotate the encryption key

1. Create a self-backup and keep a copy of the original `data/encryption.key`. Generate the new key with
   `docker compose exec watchet /watchet key generate` and keep the output private.
2. In `data/encryption.key` add the new value as the only `active` entry and change the former active entry to
   `old`. Retain any other old keys in use. Keep the file mode `0600`.
3. Run `docker compose restart watchet` and check `docker compose exec watchet /watchet key status`. Then run
   `docker compose stop watchet` and `docker compose run --rm --no-deps watchet key reencrypt`.
4. Run `docker compose up -d`. Confirm that `key status` reports only the active key in use. Remove the former
   key from `data/encryption.key` and run `docker compose restart watchet`. Keep the original key for backups
   that still need it.

## Heartbeat

Set `WATCHET_HEARTBEAT_URL` to an external dead-man's switch URL once the hub watches anything that matters. The
hub only sends pings while it is healthy, so the external service can alert if the hub or its network goes down.

## Build from the checkout

For work on Watchet itself, the checkout runs two hubs side by side from `compose.yaml` in the repository,
each with its own port and data:

- **prod**: the last commit of `main` on GitHub, whatever branch or uncommitted changes the folder holds.
  `make prod` fetches `main`, builds it and starts or updates the hub. Port 9090, data in the `data` folder.
- **dev**: the folder as it is, uncommitted changes included. `make dev` rebuilds and restarts it. Port 9091,
  data in the `data-dev` folder, its own admin.

Set `WATCHET_PORT`, `WATCHET_PUBLIC_URL` and `WATCHET_DATA` in a `.env` file in the checkout (`WATCHET_DEV_PORT`,
`WATCHET_DEV_PUBLIC_URL` and `WATCHET_DEV_DATA` for dev; the dev address defaults to the prod one with port
9091). Without `.env` prod accepts only `http://localhost:9090`. Then run `make prod-admin` (or `make dev-admin`)
for the first admin.

Every command of the table above has a target for both hubs, with `prod-` or `dev-` in front: `down`,
`restart`, `logs`, `ps`, `admin`, `backup`, `backups`, `cli ARGS='…'` and `cli-offline ARGS='…'`. `make help`
lists them. `make run` starts a hub without Docker, with `--dev` and the `wt_data` folder, for quick checks.

A hub built from the checkout reports the nearest `v*` tag, such as `0.2.0`, or `0.2.0-5-gabc1234` five commits
after it, and installs the agent of that release. Without any tag the version is `dev` (`main` for prod), and
the hub cannot install or update agents.
