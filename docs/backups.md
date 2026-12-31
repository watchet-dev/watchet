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

In a new workspace, a hub admin first allows hub storage for it, or the workspace sets up its own storage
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

Setup never changes an entry that is already in `databases.yaml`. With `--rotate` or `--existing-user` it writes the
new password to the password file the entry names. When it cannot do that (the entry has another user or no password
file, or another database server uses the same file), it prints the `user` and `password_file` lines to put into the
entry and exits with code 3.

**PostgreSQL**: setup checks `pg_hba.conf`. Put these rules above any rule that allows remote access, and reload
PostgreSQL when setup asks for it. PostgreSQL uses the first rule that fits, so the two for this server come first:

```text
host all watchet_backup 127.0.0.1/32 scram-sha-256
host all watchet_backup ::1/128 scram-sha-256
host all watchet_backup 0.0.0.0/0 reject
host all watchet_backup ::/0 reject
```

For a database with row-level security the account may get `BYPASSRLS`, so the dump has every row.

**SQLite**: the agent needs to read the database file and its `-wal` and `-shm` files through the file's group.
Setup accepts the primary group of the file's owner and web server groups (`www-data`, `nginx`, `apache`,
`http`), refuses `root` and privileged groups such as `shadow`, `disk`, `adm`, `sudo` and `docker`, and asks you to
type the name of any other group, so `--yes` refuses it. A path from a Laravel `.env` must point to a file inside
the project. The agent copies the database with SQLite's backup command and checks the copy's integrity. A
database in WAL mode that no application has open is copied without its log, and copied again if it changes
meanwhile; after three tries the backup fails.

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

The agent looks for each dump tool when it starts and when you reload it. If a check failed, for example because
the database's container was still starting, the next backup checks again; no reload is needed.

A PostgreSQL source with `socket` can set `port` when the socket file is named `.s.PGSQL.<port>`.

### How setup connects to PostgreSQL on the host

Setup prefers the socket. The packages of Debian and Ubuntu let only system accounts in there (`peer`), so setup uses
`127.0.0.1` when PostgreSQL listens there and `pg_hba.conf` allows a password, which is the default. This needs `pg_dump` 16 or newer:
an older one would hand the password to any program that listens on the port while PostgreSQL is stopped. When neither
way works, for example with the packages of Debian 12 and Ubuntu 22.04, setup prints a line. Put it first in
`pg_hba.conf`, reload PostgreSQL and run setup again:

```
local all watchet_backup scram-sha-256
```

An entry that an earlier setup wrote for the socket stays as it is, and setup prints the same line for it. Instead of
the line you can also remove the entry and run setup again.

A rule with the method `password` for `127.0.0.1` does not work with `watchet_backup`; change it to `scram-sha-256`.

### Large objects

PostgreSQL's right to read all data leaves out large objects (`lo_create`, `@Lob` in Java), and a dump stops at the
first one with "permission denied for large object". Setup reports such a database. Run this in it as the superuser,
and again after the application stored new ones:

```sql
DO $$ DECLARE o oid; BEGIN
  FOR o IN SELECT oid FROM pg_largeobject_metadata LOOP
    EXECUTE format('GRANT SELECT ON LARGE OBJECT %s TO watchet_backup', o);
  END LOOP;
END $$;
```

### SQLite databases in use

Every backup first makes a copy in `/var/cache/watchet-agent/tmp`, so the disk needs free space for the whole database
and a reserve; without it the run fails before it writes anything. Setup makes its test copy in `/var/tmp`. A database
in WAL mode is copied while the application writes. Without WAL a database that is written all the time is locked for
the last of up to three tries. The application's writes then wait as long as its own busy timeout allows and fail after
it with "database is locked". WAL mode avoids that.

## Keep the repository password

The repository password is in `/etc/watchet-agent/secrets/restic.pw`. Setup generates it and prints it once;
pass `--repo-password-file` to use one you already have. **Save a copy in your password manager**: without it
nobody, the hub's operator included, can read the dumps. Confirm you saved it during setup or later with
`watchet-agent backup password --confirm`; until then the repository card shows a warning.

`restic key add` gives other people keys of their own. The hub never deletes a key, so a leaked password cannot
be retired by removing its key. Whoever controls a server can read that server's whole repository, old dumps
included; they already have the live database.

### Reinstall a server

The old backups open only with the old password, so take it from your password manager before you run setup:

1. Press **Rotate token** on the server page and run the new install command with `--backup`.
2. Save the old password in a file that only root can read and run
   `sudo watchet-agent backup setup --repo-password-file FILE`. Delete the file afterwards.

Without the option setup finds the old repository, stops and makes no new password. If the old password is lost,
nobody can read the old backups: delete the server in the hub, add it again and set up its backups anew.

## Schedule and retention

Each database setup reports appears on the **Backups** page as a disabled job. Open it, press **Edit** and set:

- the **Cron expression**, five fields in UTC (the page shows your local time next to it), or a preset such
  as "Daily at 03:00". Runs must be at least an hour apart; the form shows the next three runs in your time;
- **Retention**: how many of the last, daily, weekly and monthly snapshots to keep, 3, 7, 4 and 6 by default.

Then turn the job on. **Run now** starts a backup at once while the agent is online. The **Runs** tab has the log
of each run, the **Snapshots** tab what is stored.

Raising retention takes effect at once, also for a maintenance that waits for its server; one that is already running
deletes no more snapshots and fails, and the next one follows the new retention. Lowering it takes effect after 7 days and
can be cancelled until then, so a mistake or a stolen account cannot delete backups at once. On top of any retention, the hub refuses to delete a snapshot younger than 14 days, and
tells the agent to keep the 3 newest ones ([Configuration](configuration.md#hub)).

"Backup failed" opens when a run fails; "Backup missed" when a scheduled run did not happen within half the
interval or two hours after its time, whichever is longer.

**Alert when a dump shrinks**, on by default in the job's form, sends "Dump shrank" when a successful dump is
smaller than half the median of the job's last 7 successful dumps, which catches the empty dump of a broken
database. It needs at least 3 earlier successful runs.

## Repository maintenance

Every Sunday at 04:00 UTC the agent applies retention and checks part of the repository.
Deletions are possible only during this maintenance: the hub accepts them for its duration and ten minutes
after, six hours at most, and refuses and alerts on deletions at any other time. Deleted data stays in the hub's
trash for 30 days.

Every hour the hub also compares its list of snapshots with the storage. Snapshots younger than 14 days that vanished
from it, for example from your own bucket, raise "Unexpected backup deletion". A storage that answers without the
repository, such as an SFTP server that restarted without its disk, changes nothing in the list: "Backups missing
from the storage" opens and stays until the repository is back.

The hub cannot look into a repository, so it cannot tell whether a snapshot still has all its data. The agent checks
that, but an agent on a server that was taken over can report a good check. For dumps that must survive that, run
`restic check` with a read token from another machine at least once within the days the trash keeps. After a takeover
restore with **Repository as of** set to a time before it.

A cleanup waits until someone presses **Allow one large cleanup** when it would delete more than half of the
repository, or when it and the cleanups of the last four weeks together would leave less than half of the most the
repository held at a maintenance in that time. What was uploaded in the last eight days does not raise the first
limit, and less than 100 MiB never counts as too much. An allowed cleanup starts the four weeks anew.

This stops a sudden loss, not a patient one: who controls a server for about two weeks can first fill its repository with
junk and then have the old dumps go within the allowed share. What is deleted stays in the trash for its days, so look at
the dumps of a server that was taken over within that time.

**Repository**, next to each server on the Backups page, opens the repository card: size, trash, how much of the workspace budget is
used, the last maintenance and check, and **Run maintenance now**. A failed maintenance or check opens an
incident that the next successful maintenance resolves; the card shows the agent's error and the end of the
restic log. When the server will not run maintenance again soon (it is offline or retired), **Resolve by hand**
closes both incidents after you enter your password.

A workspace has 20 GiB for backups by default, counting live and archived repositories and trash; a hub admin
changes it in **Admin → Workspaces → Limits and access**. In hub storage, its disk or its bucket, a file counts at least
4 KiB; for an ordinary repository that adds about 11 KiB per kept backup.

A workspace at its limit gets no new dumps, but maintenance still works: while it runs, it may take up to 10% of the
limit more, at least 128 MiB, because restic writes new files before it deletes old ones. What it deletes stays in
the trash and frees the limit when the trash expires. If you lower a limit below what the workspace already holds by
more than that, raise it again for the next maintenance.

The hub also refuses uploads, those of maintenance too, when its disk would fall below 5 GiB free or 10% of the disk,
whichever is larger, and when fewer than 10% of the file system's inodes are free.

## Where dumps are stored

The **Storage** card on the Backups page shows where new dumps go: hub storage, or the workspace's own bucket or
SFTP server by its name. **Details** opens the storage's settings, a pending change and the actions. Only members with
"Manage backup jobs and repositories" see where a bucket or a server is and how the hub signs in to it.

**Hub storage** is the hub's disk, or an S3-compatible bucket when the hub's operator sets one
([Backup bucket](configuration.md#backup-bucket)). Repositories on the disk then move into the bucket in the
background; **Admin → Backup storage** shows the bucket's state and the move's progress and errors.

A hub admin decides which workspaces may keep dumps in hub storage: **May keep dumps in hub storage** in **Admin →
Workspaces → Limits and access**. It is off for a new workspace; workspaces that existed before this setting
have it on. While it is off and the workspace has no own storage, the hub starts no backup: each scheduled one
fails with the reason and alerts, and the Storage card says to set up an own bucket or SFTP server. The workspace cannot switch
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
repository: its old snapshots are there again, with the keys the servers used in the bucket added. While one of
those repositories is incomplete, for example because a `watchet dumps repo purge` of it did not finish, the change
waits and the Storage card gives the reason.

The hub does not delete old versions in a workspace's bucket and does not count it toward the workspace's backup
budget; the bucket's own rules apply. Deletions still pass the hub's maintenance window, so a stolen server cannot
delete dumps outside it.

**In a bucket without versioning, deletion is final.** The hub has no trash there: what a cleanup deletes, or a
compromised server deletes during maintenance (less than half of the repository, but up to 100 MiB even of a small
one), cannot be brought back, and **Repository as of** cannot show it. Turn versioning on if the provider has it,
with a lifecycle rule that removes old versions after the days you want, and let the key read the versioning state
and the versions. Storage **Details** warns while the hub does not know the bucket to have versioning; after you turn
it on, the hub notices within an hour, if the key can read the state and the versions; **Replace key**, with the same key
if you like, checks it at once and says what is missing.

### An SFTP server

**A workspace's own SFTP server** keeps new dumps on a storage box, a NAS or another server that offers SFTP. The agents
need no access to it: they go on talking to the hub, and the hub writes the files. A server in a private network needs a
hub admin to turn on **Allow private targets** for the workspace.

1. Make a user on the server for the dumps alone, with a folder it may write to.
2. A member with "Manage backup jobs and repositories" presses **Use SFTP server** and fills in a name, the address, the
   port, the user and the folder.
3. **SSH key** shows a public key the hub made for this workspace. Add it to `~/.ssh/authorized_keys` of the user, on
   OpenSSH best with the word `restrict` and a space in front, or to the SSH keys in the settings of the storage box. The
   private key stays on the hub, encrypted. **Password** signs in with a password instead.
4. **Read the key** asks the server for its host key. Compare the fingerprint with the one the provider publishes, or run
   this on the server itself, for the type of key the form shows:

   ```sh
   ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub
   ```

5. The hub signs in, creates a folder, and writes, reads, lists and deletes a test file. A failed step is shown with what
   to fix, and nothing is saved.

From here on the change goes as with a bucket: a hub admin approves it, it applies 24 hours later, the old repositories
stay frozen and restorable, and **Use hub storage** switches back.

**Deleted dumps go to a trash on the server**, the folder `watchet-trash` next to the repositories. The hub removes them
there after the same number of days as on its own disk (30 unless the
[operator changed it](configuration.md)), so **Repository as of** works, and the hub's operator can bring files back with
`watchet dumps trash restore`. Leave space for it. The hub never empties the trash early, not even on a full disk: a
compromised server could otherwise push the old dumps out by filling the disk.

**Free space.** The hub reads it every hour, when the server tells it, shows it in **Details**, and alerts the workspace
when less than 10% is free. It cannot see a quota the server does not count. When no space is left, backups fail and say
so.

**When the server's host key changes**, for example after a reinstallation, the hub stops connecting and backups fail
with that reason. **Review the new key** on the Storage card shows the accepted and the new fingerprint. Accept the new
one, with your password (and a code with two-factor sign-in on), only when you know why it changed: another machine may be
answering in the server's place. **Change sign-in** in **Details** sets a new key or password for the same server. Both
work at once, without an approval, also for frozen repositories in the same folder. To change the address, the user or the
folder, propose the server again.

Servers that offer only SHA-1 algorithms, such as OpenSSH before 5.9, are refused.

The folder of a repository is an ordinary restic repository. With a login of the server and the repository password it can
be read without the hub:

```sh
restic -r sftp:backup@nas.example.com:dumps/REPOSITORY_ID snapshots
```

The hub can delete what is on the server. Snapshots that the server or the storage box makes by itself protect the dumps
from a compromised hub too.

## Restore a dump

You need restic 0.17 or later, the repository password and HTTPS access to the hub.

1. On the job's **Snapshots** tab, press **Restore** on a snapshot and enter your account password.
   **Repository as of** shows the repository as it was at an earlier time, within the days the trash keeps.
2. **Get commands** gives a read token and the commands for bash or zsh and for PowerShell.
   Copy them now: the token is not shown again. It is valid for one hour; while restic reads with it, up to 24 hours.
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
   SQLite, check the file with `sqlite3 FILE 'PRAGMA integrity_check'`, stop the app, keep a copy of its database files,
   remove `DATABASE-wal`, `DATABASE-shm` and `DATABASE-journal`, then put the file in place. SQLite would replay an old
   `-wal` file over the restored data without an error. The new file needs the owner the old one had.

`restic dump` cannot continue a download that broke off. For a dump that takes longer than a day, or over an unstable
line, copy the snapshot into a repository on your machine first; started again, with a new token if needed, the
copy skips what it already has:

```sh
restic -r ./copy init --from-repo "$RESTIC_REPOSITORY" --copy-chunker-params
restic --no-lock -r ./copy copy --from-repo "$RESTIC_REPOSITORY" SHORT_ID
restic -r ./copy dump SHORT_ID_IN_THE_COPY '/app.dump' > 'app.dump'
```

`restic -r ./copy snapshots` shows the short id in the copy.

Every read token sends a "Backup read access" notice to the workspace, and so does **Rotate token** on a server with
backups.

## Deleted servers and recovery without the hub

Deleting a server archives its repository: snapshots stay readable and restorable from the Backups page. After a
workspace is purged, the hub's operator can still issue a read token on the hub with
`watchet dumps repo read-token REPO_ID`; it also lives an hour, or up to 24 while it is read. A repository in the workspace's own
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
for example from a filesystem snapshot, with a command that keeps file times, such as `rsync -aH` as root: the hub takes
the time of a file as the time it received it. Keep the passwords separately, or keep new dumps in a workspace's own
bucket. Test a restore before relying on a copy.
