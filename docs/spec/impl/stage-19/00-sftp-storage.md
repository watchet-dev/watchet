# Stage 19. Dumps on an SFTP server

A workspace can keep its backup repositories on an SFTP server (a storage box, a NAS, another server) as its own
storage, next to the S3 bucket of [Stage 14](../stage-14/00-s3-storage.md). Decisions of the owner (2026-12-23):

- The SFTP client is the hub's own, on `golang.org/x/crypto/ssh`, which the hub already depends on; `go.mod` gains
  no module.
- The hub signs in with a key pair it generates, whose public half the user installs on the server, or with a
  password. A private key of the user's own is not taken.
- SFTP has no versions but it has rename, so deleted files go to a trash folder on the same server and the hub removes
  them after `WATCHET_BACKUP_TRASH_DAYS`, as on the hub's disk. The hub never empties the trash early, not even on a
  full disk: a compromised server could otherwise destroy it by filling the disk.
- The server's host key is pinned. A changed key stops every connection until a member who manages backups accepts
  the new one, with their password and code; it then works at once, as a replaced S3 key does.
- The workspace is alerted when the server has less than 10% of its space free.

Everything of Stage 5 and the target change of Stage 14 (`S14-TGT-*`) apply unless a requirement here says otherwise:
agents talk only to the hub's REST endpoint and never receive storage credentials, and the hub enforces windows, floor
and brake (O-19). A workspace has one current storage: the hub's, a bucket or an SFTP server. SFTP is not offered for
the hub's own storage.

## SFTP client (`internal/hub/sftp`)

- **S19-SSH-1** The host key is checked in every key exchange against the pinned one, before any sign-in: another key is
  `ErrHostKey` and nothing but the key exchange was sent. The client asks for the pinned key's type only, so a server
  that gained a second key still matches; one that no longer has a key of that type is `ErrHostKey` too. Reading a
  server's key for the first time stops before the sign-in.
- **S19-SSH-2** Only algorithms without SHA-1 are offered, for the key exchange, the host key, the MAC and the sign-in.
  A server that has none of them is `ErrAlgorithms`.
- **S19-SSH-3** Sign-in is by an Ed25519 key or by a password; a password also answers a keyboard-interactive question
  without echo. A refused sign-in is `ErrAuth`; a server without the SFTP subsystem is `ErrNoSFTP`.
- **S19-SSH-4** The protocol is SFTP version 3 with the OpenSSH extensions `fsync@openssh.com` and
  `statvfs@openssh.com` when the server names them. Reads and writes keep up to 32 requests of 32 KiB in flight. A short
  read is continued; a file that ends before its size is an error.
- **S19-SSH-5** The server is not trusted: a packet over 256 KiB, a malformed one, an answer to nothing asked, or one
  to a read that is larger than a read asks for ends the connection, a directory is read as a stream, and one with more than 1,000,000 entries is an error. A request
  without an answer for 60 seconds, or 16,384 of them, end the connection; the end of a request's context ends the
  wait.
- **S19-SSH-6** No error, log line or response carries the server's own text, a password or a key.
- **S19-SSH-7** `internal/hub/sftp/sftptest` is an in-process SSH server for tests: a key or a password, a changeable
  host key, a folder of the test, a full disk, a dropped connection, and either its own SFTP version 3 server or
  one the test hands the session to, such as OpenSSH's `sftp-server`.

## Connections

- **S19-CON-1** Every connection to a workspace's server, the probe included, goes through that workspace's egress
  (O-18): private addresses need the workspace's private targets. Once that policy changes, an open connection of the
  old policy sends nothing more.
- **S19-CON-2** Requests of one target share one connection, which is opened when needed, closed after a minute without
  requests and open files, and replaced once it is lost or the login or the host key changed. A login the server
  refused is not sent again for 10 minutes, whatever is asked meanwhile; one saved in the settings is used at once.

## Repositories on an SFTP server

- **S19-STO-1** A repository is the restic layout under `<path>/<repository id>/`, with the uploads in progress in its
  `.tmp/` folder and its trash under `<path>/watchet-trash/<repository id>/<day>/<kind>/<name>`. It is readable by
  `restic -r sftp:<user>@<host>:<path>/<repository id>` with a login of the server and nothing from the hub (O-19).
  Missing folders are created, with mode 0700; files have mode 0600.
- **S19-STO-2** Upload (`S5-RST-5`): spooled and hashed on the hub as for a bucket (`S14-STO-2`), then written into
  `.tmp/`, given the hub's receipt time as its modification time, flushed when the server can, checked for its size and
  renamed to its name. A name that exists by then is kept. The temporary file is removed when any step fails; one older
  than a day is removed by the maintenance task.
- **S19-STO-3** Download, list and config (`S5-RST-3`, `S5-RST-4`, `S5-RST-6`) read the server; a list keeps only
  regular files with well-formed names. The folders under `data/` are listed 16 at a time.
- **S19-STO-4** Delete (`S5-RST-7`, `S5-POL-*`): a lock is deleted for good; `snapshots/`, `index/` and `data/` pass the
  window, floor and brake rules, the floor by the modification time, and are renamed into the trash of the UTC day.
- **S19-STO-5** Used bytes are the repository's files, trash bytes its trash. The maintenance task (`S5-HK-1`) removes
  trash days that ended `WATCHET_BACKUP_TRASH_DAYS` days ago, after the hub's own repositories, at most 5 minutes a
  repository and 20 minutes together; a server that does not answer leaves the others and the task itself unharmed.
- **S19-STO-6** Point-in-time view (`S5-TOK-5`): the files received by then, and those of them that went to the trash
  since that day, as on the disk; `locks/` is empty. The live files are read first, so a file that the maintenance
  moves meanwhile is not missed.
- **S19-STO-7** Reconcile (`S5-HK-2`) treats the repository as one in a workspace's bucket (`S14-STO-7`), and it stays out
  of the workspace's budget (`S14-TGT-6`).
- **S19-STO-8** A failed request answers restic with 503 `storage_unavailable` and `Retry-After: 5`, a write that found
  no space (the server says so, or `statvfs` shows less than the file needs) with 507 `target_full`. A run that fails
  after such an answer says why: no space left, the host key changed, the sign-in refused, the server unreachable, or
  the address refused by the workspace's network rules. A failed write stays the reason when restic's next requests
  work, such as removing its lock, until a write works.
- **S19-STO-9** Hub CLI (`S5-CLI-*`): `dumps repo list` shows `sftp`; `trash list` and `trash restore` work on the
  server's trash; `repo purge` deletes only the hub's records, what is on the server is the client's.
- **S19-STO-10** A server that answers without an initialized repository, as after a restart without its disk, is a failure
  of the storage (`S5-HK-5`): the Storage card shows it with the class `missing`, and a run that fails says that the
  repository is not on the server and its disk may not be mounted. It stays until a request or the hourly reconcile
  finds the `config` of that repository again; another server's repository in the same place does not end it.

## The storage change

- **S19-TGT-1** An SFTP target has a name (as `S14-TGT-1`), a host (a name or an IP address, up to 253 characters), a port
  (22 by default), a user name (1 to 64 printable characters without spaces), a path (up to 256 printable characters
  without a `..` segment; relative to the login folder unless it starts with `/`, empty for the login folder), the
  sign-in (`key` or `password`, 1 to 256 characters without control characters) and the host key. The password or the
  private key is sealed with the hub key and never returned.
- **S19-TGT-2** Before the proposal the hub reads the server's host key (route `S19-API-2`) and the form shows its
  SHA-256 fingerprint to compare; the proposal names the key the user saw. A server that then shows another key fails
  the probe, before the login is sent.
- **S19-TGT-3** The key pair for the sign-in is made by the hub (route `S19-API-3`) and its public half shown in the form.
  A workspace has one such pair waiting; it stays until a change that uses it applies or a login that uses it is saved,
  so a cancelled proposal or a failed probe needs no new key on the server. A purge of the workspace deletes it.
- **S19-TGT-4** The probe of `S14-TGT-2` does on the server what a repository needs: connect and sign in (`connect`,
  `host_key`, `login`, `sftp`), create a folder `<path>/watchet-probe-<random>` (`folder`), write a file and rename it
  (`put`), read it (`read`), list it (`list`), delete it and the folder (`delete`). A failed step → 422 `probe_failed`
  naming the step and a code of the hub's own; nothing is stored and the probe's file and folder are removed as far as
  possible. The approval probes again. These requests may take 55 seconds.
- **S19-TGT-5** Propose, approve, cancel, apply, freeze and purge work as `S14-TGT-2` to `S14-TGT-8`, between the hub, a
  bucket and an SFTP server in any order. A purge of the workspace forgets the password and the private key.
- **S19-TGT-6** Only members with the manage permission get the host, port, user name, path, sign-in, host key, public key
  and errors; others get the name, kind, state, dates and free space (`S14-TGT-10`). Notices and the workspace's audit
  log name the storage by its name; the hub admins' alert and table also give the host, port and path.
- **S19-TGT-7** New login or host key (route `S19-API-4`, permission and confirmation as in `S14-TGT-11`): the current SFTP
  storage takes another sign-in, or a new host key, or both; its host, port, user name, path and name cannot be changed
  here. The server is probed with them; a failure stores nothing. Otherwise they are used at once, without an approval,
  also by the workspace's retired targets with the same host, port, user name and path. The workspace is notified
  (`backup_target_key_replaced`), and it is audited (`backup_target.key`; `backup_target.host_key` for a new host key)
  with nothing of the login.
- **S19-TGT-8** The classes of a failed apply (`S14-TGT-12`) gain `host_key` and `full`. A changed host key or a full disk
  does not make an old repository unreadable (`S14-TGT-13`): a member can accept the key.
- **S19-TGT-9** The hub keeps in memory the class of the current storage's last failed request and its time until one
  succeeds (after a failed write a write, unless only the connection failed) or a new sign-in or host key passes the
  probe; the Storage card shows it to members who manage backups.

## Free space

- **S19-SPC-1** The probe and then the hourly reconcile read the server's free and total space (`statvfs`) into the
  target; a server that does not tell leaves both unknown. The hub trusts what the server reports, also when an account
  has a quota the server does not count.
- **S19-SPC-2** `backup_target_low` (source `workspace`, warning, an incident, on by default) opens when the active SFTP
  storage has less than 10% free, and resolves when it has 10% again, when its space is unknown, or when the storage is
  no longer the current one.

## Data and API

- **S19-MIG-1** Migration 0034 rebuilds `backup_targets` with the kind `sftp` and the columns `host`, `port`, `username`,
  `path`, `auth`, `host_key`, `public_key`, `free_bytes`, `total_bytes` and `space_ms`, every stored target and the
  repositories that name it kept, and adds `backup_ssh_keys`. `backup_repos.storage` stays `bucket` for a repository
  off the hub's disk; the target's kind says which storage it is.
- **S19-API-1** Targets (`S14-API-2`, `S14-API-5`) gain `host`, `port`, `username`, `path`, `auth`, `host_key`,
  `host_fingerprint`, `public_key`, `free_bytes`, `total_bytes`, `space_ms`, `error` and `error_ms`; the kind can be
  `sftp`. Repository rows (`S14-API-1`) say `sftp` for `target` and `storage`. `POST …/backups/target` takes
  `{kind: "sftp", name, host, port, username, path, auth, password, host_key}`; a field of another kind → 400
  `validation`.
- **S19-API-2** `POST /api/watchet/w/{ws}/backups/target/host-key` (manage permission, in the 10 a minute of `S14-API-3`):
  body `{host, port}` → 200 `{host_key, type, fingerprint}`; 400 `validation`, 422 `probe_failed` with the step
  `connect`.
- **S19-API-3** `POST /api/watchet/w/{ws}/backups/target/ssh-key` (manage permission) → 200 `{public_key}`: the waiting
  key, made when there is none; the same key on every call.
- **S19-API-4** `POST /api/watchet/w/{ws}/backups/target/login` (manage permission, confirm `backup.target_key`, in the
  same 10 a minute): body `{auth, password, host_key}`, an empty `auth` keeps the sign-in and an empty `host_key` the
  pinned key, as they are when the change is written → 200 with the target; 400 `validation` with the fields (also when
  both are empty), 409 `invalid_state` unless an SFTP storage is current, 422 `probe_failed`.

## Interface

- **S19-UI-1** The Storage card offers "Use SFTP server" next to "Use own bucket". The form takes the address, the user,
  the path and the sign-in (the public key to install with a copy button, or a password), reads the server's host key
  and shows its fingerprint to confirm before it can be sent, then asks for the password and shows a failed step with
  what to do. Details show the settings, the fingerprint and the free space, with "Change sign-in". A changed host key
  shows a warning on the card and "Review the new key", which shows the old and the new fingerprint. The admin table
  shows the server's address. Repository cards say that the dumps are on an SFTP server. English and Russian. `[manual]`

## Verification

- **S19-A1** Against OpenSSH's `sftp-server` (`make itest-sftp`): restic through the hub into an SFTP storage: init,
  backup, maintenance with forget and prune into the trash, `check --read-data`, a restore through a read token, a
  point-in-time token that sees a forgotten snapshot; and restic reads the repository directly over its files.
- **S19-A2** Against OpenSSH's `sftp-server`: a workspace moves from hub storage to an SFTP server through propose,
  approve and apply; the next backup lands there with the same password, the old repository stays restorable, and
  switching back reuses it.
- **S19-A3** A real storage (a storage box or a NAS): propose with a key, approve, a backup and a restore. `[manual]`

## Out of scope

SFTP for the hub's own storage and for hub self-backups; a private key of the user's own; copying old dumps between
targets; a jump host; FTP, FTPS and SCP.
