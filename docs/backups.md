# Database backups

The agent dumps PostgreSQL, MySQL, MariaDB and SQLite databases on its server, on the host or in Docker, and
stores the dumps with [restic](https://restic.net) in an encrypted repository on the hub. The repository password
stays on the server and with you: the hub stores only encrypted data and cannot read the dumps. You restore with
restic on your own machine.

Everyone in the workspace can see backup jobs, runs and snapshots. Changing jobs and repositories needs the
permission "Manage backup jobs and repositories"; getting restore access needs "Restore from backups", which
invites do not grant by default.

## Prepare the server

Install the agent with `--backup`, or rerun its install command with `--backup` added ([agent guide](agent.md)).
Add `--docker` for databases in Docker containers; the `docker` group is root-equivalent on the host. The
installer adds a pinned, verified restic. **Set up on a server** on the **Backups** page repeats the next steps.

## Discover and configure sources

As root on the server, run:

```sh
watchet-agent backup setup
```

Setup finds the databases on the host and in containers, asks which to back up, checks a dump of each, writes them
to `/etc/watchet-agent/databases.yaml`, creates the repository if needed and reloads the agent. Useful options:

- `--dry-run` shows what it found and would change;
- `--yes` takes every database it found, without questions;
- `--laravel /path/to/project` adds the database of a Laravel project from its `.env`;
- `--database NAME` adds a database setup could not list.

Setup creates a database account `watchet_backup` with read access only, reachable only from the server itself.
It supports PostgreSQL 14 and newer, MySQL 8.0.20 and newer, and MariaDB 11.4 and newer. Without admin access to
the database (for example an unknown root password), setup saves a generated password and the grant SQL under
`/etc/watchet-agent/secrets/`, prints numbered commands to run, and exits with code 3. The last command reruns
setup with `--existing-user watchet_backup --password-file /etc/watchet-agent/secrets/<server>.pw`. If the
`watchet_backup` account exists but its password file is gone, rerun setup with `--rotate` to set a new password.

**PostgreSQL**: setup checks `pg_hba.conf`. Put these rules above any rule that allows remote access, and reload
PostgreSQL when setup asks for it:

```text
host all watchet_backup 0.0.0.0/0 reject
host all watchet_backup ::/0 reject
```

For a database with row-level security the account may get `BYPASSRLS`, so the dump has every row.

**SQLite**: the agent needs to read the database file and its `-wal` and `-shm` files through the file's group.
Setup accepts the primary group of the file's owner and web server groups (`www-data`, `nginx`, `apache`,
`http`), refuses `root` and privileged groups such as `shadow`, `disk`, `adm`, `sudo` and `docker`, and asks you to
type the name of any other group, so `--yes` refuses it. A path from a Laravel `.env` must point to a file inside
the project. The agent copies the database with SQLite's backup command and checks the copy's integrity.

The dump tools (`pg_dump`, `mysqldump` or `mariadb-dump`, `sqlite3`) come from the server's packages; a missing
tool is reported for its database. `pg_dump` must be at least the database server's major version. For SQLite in
a container, use the host path of its volume.

You can also edit `databases.yaml` yourself. It takes a `sources:` list, one entry per database; names are 1–40
lowercase letters, digits, `_` or `-`, and passwords go into files under `/etc/watchet-agent/secrets/`, never
into the YAML:

```yaml
sources:
  - name: app
    type: postgres
    docker: app-db
    database: app
    user: watchet_backup
    password_file: /etc/watchet-agent/secrets/app.pw
  - name: local
    type: sqlite
    path: /srv/app/app.db
```

A PostgreSQL source with `socket` can set `port` when the socket file is named `.s.PGSQL.<port>`.

## Keep the repository password

The repository password is in `/etc/watchet-agent/secrets/restic.pw`. Setup generates it and prints it once;
pass `--repo-password-file` to use one you already have. **Save a copy in your password manager**: without it
nobody, the hub's operator included, can read the dumps. Confirm you saved it during setup or later with
`watchet-agent backup password --confirm`; until then the repository card shows a warning.

`restic key add` gives other people keys of their own. The hub never deletes a key, so a leaked password cannot
be retired by removing its key. Whoever controls a server can read that server's whole repository, old dumps
included; they already have the live database.

## Schedule and retention

Each database setup reports appears on the **Backups** page as a disabled job. Open it, press **Edit** and set:

- the **Cron expression**, five fields in the server's time zone (UTC if unknown), or a preset such as "Daily at
  03:00". Runs must be at least an hour apart; the form shows the next three runs in your time;
- **Retention**: how many of the last, daily, weekly and monthly snapshots to keep, 3, 7, 4 and 6 by default.

Then turn the job on. **Run now** starts a backup at once while the agent is online. The **Runs** tab has the log
of each run, the **Snapshots** tab what is stored.

Lowering retention takes effect after 7 days and can be cancelled until then, so a mistake or a stolen account
cannot delete backups at once. On top of any retention, the hub never deletes snapshots younger than 14 days or
the 3 newest ones ([Configuration](configuration.md#hub)).

"Backup failed" opens when a run fails; "Backup missed" when a scheduled run did not happen within half the
interval or two hours after its time, whichever is longer.

## Repository maintenance

Every Sunday at 04:00 in the server's time zone the agent applies retention and checks part of the repository.
Deletions are possible only during this maintenance: the hub accepts them for its duration and ten minutes
after, six hours at most, and refuses and alerts on deletions at any other time. Deleted data stays in the hub's
trash for 30 days. A cleanup that would delete more than half the repository waits until someone presses
**Allow one large cleanup**.

**Repository**, next to each server on the Backups page, opens the repository card: size, trash, how much of the workspace budget is
used, the last maintenance and check, and **Run maintenance now**. A failed maintenance or check opens an
incident that the next successful maintenance resolves; the card shows the agent's error and the end of the
restic log. When the server will not run maintenance again soon (it is offline or retired), **Resolve by hand**
closes both incidents after you enter your password.

A workspace has 20 GiB for backups by default, counting live and archived repositories and trash; a hub admin
changes it in **Admin → Workspaces → Limits and access**. The hub also refuses uploads when its disk would fall
below 5 GiB free or 10% of the disk, whichever is larger.

## Restore a dump

You need restic 0.17 or later, the repository password and HTTPS access to the hub.

1. On the job's **Snapshots** tab, press **Restore** on a snapshot and enter your account password.
   **Repository as of** shows the repository as it was at an earlier time, within the days the trash keeps.
2. **Get commands** gives a read token valid for one hour and the commands for bash or zsh and for PowerShell.
   Copy them now: the token is not shown again.
3. Run them on your machine. They set the repository and token and fetch the dump; restic asks for the
   repository password, or reads it from the file in `RESTIC_PASSWORD_FILE`:

   ```sh
   export RESTIC_REPOSITORY='rest:https://watchet.example.com/api/watchet/restic/SERVER_ID/'
   export RESTIC_REST_USERNAME='read-TOKEN_ID' RESTIC_REST_PASSWORD='TOKEN'
   restic --no-lock dump SHORT_ID '/app.dump' > 'app.dump'
   ```

   In PowerShell, `--target` writes the file byte for byte:

   ```powershell
   $env:RESTIC_REPOSITORY = 'rest:https://watchet.example.com/api/watchet/restic/SERVER_ID/'
   $env:RESTIC_REST_USERNAME = 'read-TOKEN_ID'; $env:RESTIC_REST_PASSWORD = 'TOKEN'
   restic --no-lock dump SHORT_ID '/app.dump' --target 'app.dump'
   ```

4. Load the dump into an empty database: `pg_restore -d NEWDB app.dump` for PostgreSQL,
   `mysql NEWDB < app.sql` for MySQL and MariaDB (in PowerShell `cmd.exe /c 'mysql NEWDB < app.sql'`). For
   SQLite, stop the app and put the file in place after `sqlite3 FILE 'PRAGMA integrity_check'`.

Every read token sends a "Backup read access" notice to the workspace.

## Deleted servers and recovery without the hub

Deleting a server archives its repository: snapshots stay readable and restorable from the Backups page. After a
workspace is purged, the hub's operator can still issue a read token on the hub with
`watchet dumps repo read-token REPO_ID`; it also expires after one hour. Other commands on the hub:

- `watchet dumps repo list` lists repositories and their sizes;
- `watchet dumps trash list REPO_ID` lists what is in the trash;
- `watchet dumps trash restore REPO_ID` brings back missing objects from the trash without replacing live ones;
  run `restic check` on the repository afterwards, and `restic repair index` if it reports more than extra index
  files;
- `watchet dumps repo purge REPO_ID --yes` deletes an archived repository for good.

In Docker, run them as `docker compose exec watchet /watchet dumps …` ([install guide](install.md)).

Repositories live in `restic/` in the hub's data directory, separate from `watchet.db`; hub self-backups do not
include them. To read one without the hub, copy `restic/SERVER_ID` to any machine with restic and the password:

```sh
restic -r /path/to/copy --password-file /path/to/repository.pw --no-lock snapshots
```

For an off-site copy, copy the whole `restic/` directory while no upload or maintenance runs, for example from a
filesystem snapshot, and keep the passwords separately. Test a restore before relying on a copy.
