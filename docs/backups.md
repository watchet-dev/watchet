# Database backups

Install or upgrade the Linux agent with the install command from its server record and add `--backup`.
Add `--docker` for Docker databases. Docker group membership gives the agent root-equivalent access on that
host. The installer verifies the pinned restic release and creates the agent's cache and secrets directories.

## Discover and configure sources

As root on the agent machine, run `watchet-agent backup setup`. Use `--dry-run` to see discovered databases and
planned changes. Use `--yes` to select all discoveries without a terminal, or `--laravel /path/to/project`
to include a Laravel project's local database. Setup checks each selected dump, appends the sources to
`/etc/watchet-agent/databases.yaml`, initializes the repository if needed, and reloads the running agent.
If reload is unavailable, setup tries a restart.

Setup configures a dedicated `watchet_backup` account with database read permissions. It supports PostgreSQL
14 and newer, MySQL 8.0.20 and newer, and MariaDB 11.4 and newer. Without admin access (a random or unknown
root password), setup saves a generated password and the grant SQL under `/etc/watchet-agent/secrets/`, prints
numbered commands, one per step with a `#` comment above it, and exits 3. They run the SQL inside the database
(asking for the admin password) and end by rerunning setup with
`--existing-user watchet_backup --password-file /etc/watchet-agent/secrets/<server>.pw`. On an unsupported version
or with `--dry-run`, setup prints the SQL with a password placeholder instead.
If setup could not list that server's databases, it takes the one the container image created
(`MYSQL_DATABASE`, `MARIADB_DATABASE` or `POSTGRES_DB`) and puts it in the printed command. Add `--database NAME`
for any other database you want to back up.
If the `watchet_backup` user already exists but its password file is gone, setup stops and asks you to rerun
it with `--rotate`, which sets a new password.

For PostgreSQL, setup checks the order of `pg_hba.conf`. Place these rejection rules above any matching
remote allow rules and reload PostgreSQL when setup requests them:

```text
host all watchet_backup 0.0.0.0/0 reject
host all watchet_backup ::/0 reject
```

The backup role may receive `BYPASSRLS` for a selected database with row-level security so the dump includes
all rows. For SQLite, the agent needs access through the database's group and read access to WAL and shared
memory sidecars. Setup accepts the primary group of the file's owner and a web server group (`www-data`,
`nginx`, `apache`, `http`); it always refuses `root` and privileged groups (`shadow`, `disk`, `adm`, `sudo`,
`docker` and similar); any other group needs you to type its name at the prompt, so `--yes` refuses it. A SQLite
path from a Laravel `.env` must lead to a file inside that project, still the same file when setup changes the
permissions, and with no other hard link. Parent directories must be traversable by the agent. The agent takes a consistent copy with
SQLite's backup command and runs an integrity check on the copy.

The source file accepts the documented scalar subset of YAML. Use a `sources:` list of mappings, one source
per name, with scalar values. Names are 1–40 lowercase letters, digits, underscores or hyphens. Use a
`password_file` path inside `/etc/watchet-agent/secrets/`. A PostgreSQL `socket` source can set `port` when
its socket file is named `.s.PGSQL.<port>` in that directory. Do not put passwords in YAML.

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

Dump tools (`pg_dump`, `mysqldump` or `mariadb-dump`, `sqlite3`) come from the server's OS packages; a missing
tool is reported for its source. `pg_dump` must be at least the database server's major version; the agent
reports the version it found. For a SQLite database inside a container, point `path` at the host side of its
volume.

## Keep the repository password

The client-side repository password is kept in `/etc/watchet-agent/secrets/restic.pw` with mode 0640.
Setup prints a newly generated password once. Supply a password file with `--repo-password-file` if you
already have one. Save a copy in your password manager and confirm it during setup or with
`watchet-agent backup password --confirm`. Unattended setup leaves it unconfirmed. The hub stores encrypted
restic objects and cannot recover this password.

More people can get their own key with `restic key add`; every key opens the repository. The hub never deletes
a key, so a leaked password cannot be retired by removing its key. Whoever controls a server can read that
server's whole repository, old dumps included: they already have the live database. This risk is accepted.

## Schedule and retain backups

Reported sources create disabled jobs. A developer can enable a job and set its five-field cron schedule.
The hub uses the server's time zone, with UTC as the fallback. Slots must be at least an hour apart. A
developer can run a job immediately while the agent is online. Scheduled runs can be redelivered within
their grace period.

Retention starts at three latest, seven daily, four weekly, and six monthly snapshots. Lowering retention
waits seven days and can be cancelled before it takes effect. The hub enforces a minimum snapshot age
based on receipt time, 14 days by default. Maintenance retains at least three latest snapshots by default
and protects the recent time window as well. Weekly maintenance runs Sunday at 04:00 in the server's zone.
The hub opens a deletion window when the maintenance command is delivered. It closes ten minutes after
the result and lasts at most six hours. A large deletion can require an explicitly confirmed one-time
allowance. Accepted deletions move objects to trash for at least seven full UTC days by default.

A failed maintenance or integrity check opens an incident that the next successful maintenance resolves. The
repository card shows the agent's error and the end of the restic log. When that server will not run
maintenance again soon (it is offline or retired), a developer can resolve both incidents by hand from the card
after entering their password; the next failed maintenance opens them again.

The workspace storage budget includes live and archived repositories, trash and pending uploads.
The hub also stops accepting uploads that would reduce free space below the larger of 10% of the data
filesystem or its configured reserve. The default workspace budget is 20 GiB and the default configured
reserve is 5 GiB.

## Restore a dump

The workspace owner, or a developer with the `backups.restore` permission, issues a confirmed read token for the
repository. It expires after one hour.
Use a point-in-time token to see the repository as it was at the chosen time within the trash retention
period. Keep issued credentials out of shell history and unset them when finished. Obtain the snapshot
short ID and its file name from the snapshot listing.

In bash or zsh, assign the repository URL, username and password-file path, and read the token without
echo:

```sh
export RESTIC_REPOSITORY='rest:https://machine.example/api/watchet/restic/SERVER_ID/'
export RESTIC_REST_USERNAME='read-TOKEN_ID'
export RESTIC_PASSWORD_FILE="$HOME/.config/watchet/repository.pw"
printf 'Read token: ' >&2
stty -echo
IFS= read -r RESTIC_REST_PASSWORD
stty echo
printf '\n' >&2
export RESTIC_REST_PASSWORD

# For PostgreSQL. Create an empty destination database first.
restic --no-lock dump SHORT_ID /app.dump > app.dump
pg_restore --dbname restored_app app.dump

# For MySQL or MariaDB. Create an empty destination database first.
restic --no-lock dump SHORT_ID /app.sql > app.sql
mysql restored_app < app.sql

# For SQLite.
restic --no-lock dump SHORT_ID /local.sqlite > recovered.sqlite
sqlite3 recovered.sqlite 'PRAGMA integrity_check'

unset RESTIC_REST_PASSWORD RESTIC_REST_USERNAME RESTIC_PASSWORD_FILE RESTIC_REPOSITORY
```

In PowerShell, use byte-preserving redirection for the dump. The examples invoke `cmd.exe` for binary
redirection and MySQL input, which also works on Windows PowerShell 5.1.

```powershell
$env:RESTIC_REPOSITORY = 'rest:https://machine.example/api/watchet/restic/SERVER_ID/'
$env:RESTIC_REST_USERNAME = 'read-TOKEN_ID'
$env:RESTIC_PASSWORD_FILE = Join-Path $HOME 'repository.pw'
$env:RESTIC_REST_PASSWORD = [Net.NetworkCredential]::new('', (Read-Host 'Read token' -AsSecureString)).Password

cmd.exe /c 'restic --no-lock dump SHORT_ID /app.dump > app.dump'
pg_restore --dbname restored_app app.dump

cmd.exe /c 'restic --no-lock dump SHORT_ID /app.sql > app.sql'
cmd.exe /c 'mysql restored_app < app.sql'

cmd.exe /c 'restic --no-lock dump SHORT_ID /local.sqlite > recovered.sqlite'
sqlite3 recovered.sqlite 'PRAGMA integrity_check'

Remove-Item Env:RESTIC_REST_PASSWORD,Env:RESTIC_REST_USERNAME,Env:RESTIC_PASSWORD_FILE,Env:RESTIC_REPOSITORY
```

## Archive, trash and recovery without the hub

Deleting a server archives its repository. In a live workspace, members can still list its snapshots and
members with `backups.restore` can issue read tokens. After workspace purge, the hub operator may issue a read token using
`watchet dumps repo read-token REPO_ID`. CLI tokens also expire after one hour.

- `watchet dumps repo list` lists repository IDs and storage figures.
- `watchet dumps trash list REPO_ID` lists recoverable objects.
- `watchet dumps trash restore REPO_ID` restores missing objects without replacing live objects.
- `watchet dumps repo purge REPO_ID --yes` permanently deletes an archived repository.

After a trash restore, run `restic check` on the repository; extra index files are harmless, otherwise run
`restic repair index`. Hub self-backups never include dumps: `<dir>/restic` and `<dir>/restic-trash` are
separate from `watchet.db`.

Use `--dir` to point the CLI at the hub data directory where needed. To recover without the hub, copy the
whole repository directory `<dir>/restic/SERVER_ID` to a machine with restic and the saved password. For
example, run `restic -r /path/to/copy --password-file /path/to/repository.pw --no-lock snapshots` and then
use `dump` as above with the same `-r` and password file. The hub database and encryption keys are unnecessary.

To keep an off-host copy, stop uploads and maintenance while taking a consistent filesystem snapshot or
copy. Copy the complete `<dir>/restic` tree to storage you control and keep the client passwords separately.
Verify a restore before relying on a copy.
