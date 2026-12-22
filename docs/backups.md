# Database backups

The agent dumps PostgreSQL, MySQL, MariaDB and SQLite databases on its server, on the host or in Docker, and
stores the dumps with [restic](https://restic.net) in an encrypted repository: on the hub, or in the workspace's
own S3-compatible bucket ([Where dumps are stored](#where-dumps-are-stored)). Servers send dumps only to the hub.
The repository password stays on the server and with you: the hub stores only encrypted data and cannot read the
dumps. You restore with restic on your own machine.

Everyone in the workspace can see backup jobs, runs and snapshots. Changing jobs and repositories needs the
permission "Manage backup jobs and repositories"; getting restore access needs "Restore from backups", which
invites do not grant by default.

## Prepare the server

Install the agent with `--backup`, or rerun its install command with `--backup` added ([agent guide](agent.md)).
Add `--docker` for databases in Docker containers; the `docker` group is root-equivalent on the host. The
installer adds a pinned, verified restic. **Set up on a server** on the **Backups** page repeats the next steps.

In a new workspace, a hub admin first allows hub storage for it, or the workspace sets up its own bucket
([Where dumps are stored](#where-dumps-are-stored)). Until then setup cannot create the repository and stops at the
repository check.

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

Run `sudo systemctl reload watchet-agent` after an edit. If the file cannot be read or is not valid in
this format, no database of the server is backed up until it is fixed: the Backups page shows the error at each of
them, and scheduled backups fail and alert. Removing the file, or every entry under `sources:`, removes the databases from the page.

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

- the **Cron expression**, five fields in UTC (the page shows your local time next to it), or a preset such
  as "Daily at 03:00". Runs must be at least an hour apart; the form shows the next three runs in your time;
- **Retention**: how many of the last, daily, weekly and monthly snapshots to keep, 3, 7, 4 and 6 by default.

Then turn the job on. **Run now** starts a backup at once while the agent is online. The **Runs** tab has the log
of each run, the **Snapshots** tab what is stored.

Lowering retention takes effect after 7 days and can be cancelled until then, so a mistake or a stolen account
cannot delete backups at once. On top of any retention, the hub never deletes snapshots younger than 14 days or
the 3 newest ones ([Configuration](configuration.md#hub)).

"Backup failed" opens when a run fails; "Backup missed" when a scheduled run did not happen within half the
interval or two hours after its time, whichever is longer.

**Alert when a dump shrinks**, on by default in the job's form, sends "Dump shrank" when a successful dump is
smaller than half the median of the job's last 7 successful dumps, which catches the empty dump of a broken
database. It needs at least 3 earlier successful runs.

## Repository maintenance

Every Sunday at 04:00 UTC the agent applies retention and checks part of the repository.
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
changes it in **Admin → Workspaces → Limits and access**. On the hub's disk a file counts at least 4 KiB, the
least it takes there; for an ordinary repository that adds about 11 KiB per kept backup. The hub also refuses uploads
when its disk would fall below 5 GiB free or 10% of the disk, whichever is larger, and when fewer than 10% of the
file system's inodes are free.

## Where dumps are stored

The **Storage** card on the Backups page shows where new dumps go: hub storage, or the workspace's own bucket by
its name. **Details** opens the storage's settings, a pending change and the actions. Only members with "Manage
backup jobs and repositories" see a bucket's endpoint, region, bucket, prefix and access key ID.

**Hub storage** is the hub's disk, or an S3-compatible bucket when the hub's operator sets one
([Backup bucket](configuration.md#backup-bucket)). Repositories on the disk then move into the bucket in the
background; **Admin → Backup storage** shows the bucket's state and the move's progress and errors.

A hub admin decides which workspaces may keep dumps in hub storage: **May keep dumps in hub storage** in **Admin →
Workspaces → Limits and access**. It is off for a new workspace; workspaces that existed before this setting
have it on. While it is off and the workspace has no own bucket, the hub starts no backup: each scheduled one
fails with the reason and alerts, and the Storage card says to set up an own bucket. The workspace cannot switch
back to hub storage while it is off. Dumps already in hub storage stay restorable and are cleaned by retention.

**A workspace's own bucket** keeps new dumps outside the hub, for example as an off-site copy. Any S3-compatible
service works (AWS S3, Backblaze B2, Wasabi, Hetzner, Cloudflare R2, MinIO and others; Google Cloud Storage with
HMAC keys), with or without versioning. Give it a key that may put, get, list and delete objects under the prefix.
If the key may also read the bucket's versioning state and versioning is on, it must also read and list object
versions; a key that may not read the state (such as a token limited to one bucket's objects) works as with a
bucket without versioning, and the storage card shows versioning as unknown. On AWS: `s3:PutObject`,
`s3:GetObject`, `s3:ListBucket` and `s3:DeleteObject`, plus `s3:GetBucketVersioning`, `s3:GetObjectVersion` and
`s3:ListBucketVersions` for a bucket with versioning.
1. A member with "Manage backup jobs and repositories" presses **Use own bucket**, fills in a name (the workspace
   sees it in place of the address), the endpoint, region, bucket, prefix and key, and enters their password (and
   a code from the authenticator app, with two-factor sign-in on). The hub first writes, reads, lists and deletes a
   test object (and reads its versions when the bucket has versioning) through the workspace's network rules; a
   failed step is shown with what to fix and the provider's error code, and nothing is saved.
2. A hub admin approves the change in **Admin → Backup storage** (password, and a code with two-factor sign-in
   on), which tests the bucket again. The admin menu shows how many changes wait there.
3. The change applies 24 hours after the approval, once no backup or maintenance of the workspace is running. The
   servers go on with the same repository password and need no change.

Until the change applies, the member or a hub admin can cancel it. The workspace is notified at every step. The
secret key is stored encrypted with the hub's key and never shown again.

When a change cannot be applied, the workspace gets one notification, and the Storage card (for members with "Manage
backup jobs and repositories") and **Admin → Backup storage** show the reason and the time of the last try. The hub
tries again every minute and applies the change once the cause is gone; the changes of other workspaces do not wait
for it.

**If the bucket's key was revoked or is due for rotation**, press **Replace key** in the storage's details and enter
a new access key ID and secret key for the same bucket, with your password (and a code with two-factor sign-in on).
The hub tests the bucket with the new key first and saves nothing when a step fails. The new key works at once,
without an approval, and frozen repositories in the same bucket and prefix are readable with it too. To change the
endpoint, region, bucket or prefix, propose a new bucket.

**If the old storage is gone for good** (the bucket was deleted, or no key opens it), propose the new storage as
usual. A server's repository key is copied from the old storage, so the change first waits: when a server's old
repository could not be read at any try for 24 hours, the change applies without it. Such a server starts a new,
empty repository, and the notification and the Storage card name it. Run setup on it again:

```sh
sudo watchet-agent backup setup
```

It creates the repository with the password the server already has. Until then the server's backups fail. Its old
dumps are readable only if the old storage comes back. Servers whose old repository can be read need nothing.

The repositories that held the dumps so far stay where they are, frozen: they get no new dumps and no maintenance,
and their snapshots stay restorable from the Backups page. To copy old dumps into the bucket, run `restic copy`
where the password is. **Use hub storage** switches back the same way and reuses each server's frozen hub
repository.

The hub does not delete old versions in a workspace's bucket and does not count it toward the workspace's backup
budget; the bucket's own rules apply. Deletions still pass the hub's maintenance window, so a stolen server cannot
delete dumps outside it. In a bucket without versioning, **Repository as of** cannot show deleted files.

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

Every read token sends a "Backup read access" notice to the workspace, and so does **Rotate token** on a server with
backups.

## Deleted servers and recovery without the hub

Deleting a server archives its repository: snapshots stay readable and restorable from the Backups page. After a
workspace is purged, the hub's operator can still issue a read token on the hub with
`watchet dumps repo read-token REPO_ID`; it also expires after one hour. A repository in the workspace's own
bucket is then readable only with the bucket's keys, since the purge forgets them on the hub. Other commands on the
hub (`REPO_ID` also takes a server id, which names the server's current repository):

- `watchet dumps repo list` lists repositories, their sizes and where each is: `disk`, `hub-bucket` or `bucket`
  (a workspace's own);
- `watchet dumps trash list REPO_ID` lists what is in the trash;
- `watchet dumps trash restore REPO_ID` brings back missing objects from the trash without replacing live ones;
  run `restic check` on the repository afterwards, and `restic repair index` if it reports more than extra index
  files. Both trash commands refuse a repository in a workspace's bucket, whose trash the hub does not keep;
- `watchet dumps repo purge REPO_ID --yes` deletes an archived repository for good. In a workspace's bucket it
  deletes only the hub's records, and the files stay the bucket owner's.

In Docker, run them as `docker compose exec watchet /watchet dumps …` ([install guide](install.md)).

On the disk, repositories live in `restic/` in the hub's data directory, separate from `watchet.db`; hub
self-backups do not include them. To read one without the hub, copy `restic/SERVER_ID` to any machine with restic
and the password:

```sh
restic -r /path/to/copy --password-file /path/to/repository.pw --no-lock snapshots
```

A repository in a bucket is readable with the bucket's keys: its location is the server id under the hub
bucket's prefix, or the repository id under a workspace bucket's prefix.

```sh
export AWS_ACCESS_KEY_ID='KEY_ID' AWS_SECRET_ACCESS_KEY='SECRET'
restic -r s3:https://s3.example.com/BUCKET/PREFIX/LOCATION --password-file /path/to/repository.pw --no-lock snapshots
```

For an off-site copy of disk repositories, copy the whole `restic/` directory while no upload or maintenance runs,
for example from a filesystem snapshot, and keep the passwords separately, or keep new dumps in a workspace's own
bucket. Test a restore before relying on a copy.
