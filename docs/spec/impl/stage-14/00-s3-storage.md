# Stage 14. Dumps in S3-compatible storage

Backup repositories can live off the hub's disk: in a hub bucket the hub operator configures, or in a workspace's
own bucket. It builds the "External storage targets" design that waited in the Stage 5 brief
([Later](../stage-5/00-brief.md#later)), with the owner's decisions of 2026-12-21:

- S3 for the hub's storage (`hub`) and for a workspace's own bucket, with the Stage 5 target-change procedure;
  SFTP is [Stage 19](../stage-19/00-sftp-storage.md). Any S3-compatible provider, Google Cloud Storage through its S3-compatible mode (HMAC keys).
- The S3 client is the hub's own, on the standard library, like the restic REST protocol (`S5-RST-*`); `go.mod`
  gains no module.
- The hub bucket is server configuration (environment variables), like the retention floor (O-13): a stolen admin
  account cannot point the dumps elsewhere. It needs versioning: a delete leaves a non-current version, the S3 form
  of the trash. A provider without versioning (Cloudflare R2) can still be a workspace's own bucket.
- Repositories on the hub disk move to a newly configured hub bucket in the background: copied as they are (no
  password needed), verified, and only then deleted from the disk; each keeps one history.
- Object Lock is used when the hub bucket has it: every object is locked for the trash period, and the hub extends
  the lock of live objects every week, because restic packs referenced by new snapshots outlive the lock of their
  upload date.
- A workspace's own bucket is set per workspace, by its developers (endpoint, bucket, prefix, access keys); a hub
  admin only approves the change, always. Existing dumps stay where they are (their repository is frozen), new
  dumps go to the new target; copying old dumps is the client's own `restic copy`.
- A workspace's own bucket has a name the workspace sees in place of its address; the address and the access key
  id are shown only to members who manage backups.
- A hub admin decides per workspace whether it may keep dumps in hub storage: off for a new workspace, on for the
  workspaces that existed before. Without it, a workspace backs up only to its own bucket.
- An alert when a successful dump is smaller than half of the median of the job's last 7 successful dumps, on by
  default, off per job.

Everything of Stage 5 applies to every target unless a requirement here says otherwise: agents talk only to the
hub's REST endpoint and never receive storage keys, and the hub enforces windows, floor, brake and budgets (O-19).

## S3 client (`internal/hub/s3`)

- **S14-S3-1** Requests are signed with AWS Signature Version 4 (service `s3`, the configured region): headers
  `host`, `x-amz-date` and `x-amz-content-sha256` (the hex SHA-256 of the body, also for an empty body; never
  `UNSIGNED-PAYLOAD`) and every other `x-amz-*` or `content-md5` header are signed. Tested against the signature of
  AWS's published GetObject example.
- **S14-S3-2** Addressing is path-style (`<endpoint>/<bucket>/<key>`) or virtual-hosted (`<bucket>.<host>/<key>`);
  a key is escaped segment by segment (RFC 3986 unreserved characters kept, `/` kept).
- **S14-S3-3** Operations: PutObject (`Content-Length`, `Content-MD5`, user metadata, optional Object Lock mode and
  retain-until date), GetObject with `Range` and a version, HeadObject, DeleteObject with an optional version,
  ListObjectsV2 and ListObjectVersions (every page, versions and delete markers in key order, newest first),
  GetBucketVersioning, GetObjectLockConfiguration, PutObjectRetention. Nothing else. A ranged GET needs a 206
  answer starting at the offset asked; a whole-object answer is accepted only from offset 0, cut to the length.
- **S14-S3-4** A non-2xx answer becomes an error with the HTTP status and the S3 `Code` (a missing key or version is
  `ErrNotFound`); an XML answer other than a listing page is read up to 64 KiB, a larger one is an error. No error,
  log line or response names a secret key.
- **S14-S3-5** `internal/hub/s3/s3test` is an in-memory S3 server for tests: path-style, SigV4 checked with the
  same signer, versioning on or off, Object Lock retention, `Content-MD5` and payload SHA-256 checked, ListObjectsV2
  and ListObjectVersions paging. The hub's tests run against it; the `s3test` suite runs against MinIO
  (`S14-A1`…`S14-A3`).
- **S14-S3-6** A listing page is decoded as a stream, and only the fields the hub uses are kept. A page is refused
  over 4 MiB (a full page of 1024-byte keys is about half of that), with more than 2000 elements (S3 sends at most
  1000 entries), with a tag, text or comment over 16 KiB, or nested deeper than 16. The end of the request's context
  ends the decoding. A listing whose next marker repeats is an error. Where names are kept in memory their number is
  bounded: 10,000 versions of one key, and 200,000 snapshots of one repository in the reconcile (`S5-HK-2`), which
  then fails for that repository alone.

## Hub bucket

- **S14-CFG-1** `app.LoadConfig` reads, from the environment only:

  | Variable | Default | Rule |
  |---|---|---|
  | `WATCHET_BACKUP_S3_ENDPOINT` | empty (dumps on the hub disk) | `https://` or `http://` URL with a host and nothing else |
  | `WATCHET_BACKUP_S3_REGION` | `us-east-1` | the provider's region name: 1–64 printable ASCII, no `/` |
  | `WATCHET_BACKUP_S3_BUCKET` | | 3–63 characters, S3 bucket name rules |
  | `WATCHET_BACKUP_S3_PREFIX` | empty | up to 256 bytes of printable ASCII, no leading `/`, no `.` or `..` segment; stored with a trailing `/` |
  | `WATCHET_BACKUP_S3_ACCESS_KEY_ID` | | 1–128 printable ASCII |
  | `WATCHET_BACKUP_S3_SECRET_ACCESS_KEY` | | 1–256 printable ASCII; shown masked |
  | `WATCHET_BACKUP_S3_PATH_STYLE` | `true` | `true` or `false` |

  With an endpoint, bucket and both keys are required; any of them without an endpoint is an error. An invalid
  value → config error naming the variable, exit 2.
- **S14-HUB-1** The hub bucket is checked at start and then every minute until it passes: versioning `Enabled`
  (else the error "versioning must be enabled on the hub backup bucket") and the Object Lock configuration
  (`S14-LCK-1`). Until it passes, a request to a repository in the hub bucket gets 503 `storage_unavailable` with
  `Retry-After: 60`, no move runs, and the admin storage route shows the error. The hub starts either way.
- **S14-HUB-2** The first start with a bucket records its endpoint, bucket and prefix. A later start whose
  variables name another endpoint (compared by scheme and host), bucket or prefix, or none, while repositories are
  in the recorded one, refuses to start ("backup repositories are in bucket <bucket> at <endpoint>;
  WATCHET_BACKUP_S3_* must name it"). Moving from one bucket to another, or back to the disk, is not built.
- **S14-HUB-4** (owner, 2026-12-31) A bucket that passed is read again every hour; one that does not answer keeps its
  state. When versioning is off while repositories have files in the bucket, also at a start, a delete would be final: the hub
  refuses deletes of anything but locks and starts no move, takes uploads and serves reads as before, opens
  `backup_bucket_unversioned` and shows the error on the admin storage route. Versioning on again ends all of it within a
  minute. Versioning that a workspace turns on in its own bucket is noticed
  at the next reconcile, when its key can read versions (as the probe of `S14-TGT-2` checks); turned off it changes nothing
  there, since the versions it has still are the trash.
- **S14-HUB-3** A new repository of the hub target goes to the hub bucket when one is configured, else to the
  disk; requests to it, its budget and its trash follow where it is.

## Repositories in a bucket

- **S14-STO-1** A repository in a bucket is the restic layout under `<target prefix><location>/`: `config`,
  `keys/<n>`, `locks/<n>`, `snapshots/<n>`, `index/<n>`, `data/<n[0:2]>/<n>`. The location is the server id in the
  hub bucket and the repository id in a workspace bucket (two targets can share a bucket and prefix). The
  repository is readable by `restic -r s3:<endpoint>/<bucket>/<prefix><location>` with the bucket's own keys and
  nothing from the hub (O-19). Reads and deletes name a version id only in a bucket with versioning on.
- **S14-STO-2** Upload (`S5-RST-5` with a bucket): an existing name (HeadObject) follows step 2; otherwise the body
  is copied into a spool file under `<dir>/restic-spool/` (0700, emptied at start) through the size limit with
  SHA-256 and MD5 computed, the hash check of step 5 runs before anything is sent, then PutObject with
  `Content-MD5`, the payload SHA-256, metadata `watchet-received` (the hub's receipt time, ms) and the Object Lock
  headers when on (`S14-LCK-2`). The spool file is removed in every case. The reservation turns into used bytes
  under the repository lock once the object is stored; a rescan running meanwhile leaves that name out, so the
  upload is counted once (`S5-BUD-5`).
- **S14-STO-3** Download, list and config (`S5-RST-3`, `S5-RST-4`, `S5-RST-6`) read the bucket: HeadObject for
  `Content-Length` and the time, GetObject with the request's range; a list is ListObjectsV2 under the type's
  prefix, streamed page by page, keeping only well-formed names (a `data` key only under its own two-character
  directory).
- **S14-STO-4** Delete (`S5-RST-7`, `S5-POL-*`): a lock is deleted for good (DeleteObject of its version, so no
  delete marker is left; when the bucket's default retention refuses that, a delete marker hides it and the version
  stays in the trash until it expires); `snapshots/`, `index/` and `data/` pass the window, floor and brake rules, the floor by
  the `watchet-received` metadata (else Last-Modified), and are deleted with DeleteObject without a version: in a
  versioned bucket the object becomes a non-current version, the trash.
- **S14-STO-5** Trash in a versioned bucket: a non-current version is trash; its trash day is the UTC day of the
  next newer version or delete marker of its key. Used bytes are the current versions, trash bytes the
  non-current ones (`S5-BUD-5`, rescanned with ListObjectVersions). In the hub bucket only, the maintenance task
  (`S5-HK-1`) deletes non-current versions whose trash day ended `WATCHET_BACKUP_TRASH_DAYS` days ago, then delete
  markers with no older version left; a version still under Object Lock is left for a later run. A workspace's
  bucket keeps its versions under its own rules: the hub deletes none. Of a key with more than 10 000 versions and
  markers the trash (list, restore, cleaning) reads only the newest 10 000; its expired ones are deleted in such parts,
  run by run, and the other keys are not affected.
- **S14-STO-6** Point-in-time view (`S5-TOK-5`) in a bucket: as of `T`, a key shows the newest of its versions and
  delete markers whose time is at most `T`, when that is a version; a version's time is its receipt time (the
  `watchet-received` metadata of an object the move wrote, else Last-Modified), a delete marker's its
  Last-Modified; `locks/` is empty. A bucket without versioning shows its current objects received by `T`.
- **S14-STO-7** Reconcile (`S5-HK-2`) reads the bucket: a listing for snapshot presence and unknown snapshots.
  `received_ms` of a new snapshot row (`S5-RES-1`) is the hub's receipt time of that upload, kept in memory for a day
  (the newest 1000 of each repository), else the time the run is recorded. At start a bucket repository's counters
  come from the database until its first rescan. A workspace's bucket that answers slowly or never holds neither the
  hub's own repositories nor those of other buckets up (`S5-HK-2`).
- **S14-STO-8** A failed bucket request answers restic with 503 `storage_unavailable` and `Retry-After: 5`; the
  log line has the repository, the operation and the S3 status and code. Bucket requests of a workspace's own
  bucket go through that workspace's egress (O-18); the hub bucket through the hub's own client.
- **S14-STO-9** Hub CLI (`S5-CLI-*`): every `<server-id>` argument also takes a repository id (a server id names
  the server's active repository, else its newest). `dumps repo list` shows where each repository is (`disk`,
  `hub-bucket`, `bucket`). In the hub bucket, `trash list` counts trash by trash day; `trash restore` deletes the delete
  markers of trash days from `--since` on whose key has an older version (the object is current again, with its
  receipt time) and skips keys that are current; both refuse a workspace-bucket repository. `repo purge` deletes every version and delete marker of a
  hub-bucket repository (objects still locked are reported, and the row stays until a rerun removes all) and only
  the hub's records of a workspace-bucket repository: what is in that bucket is the client's. Before it deletes the
  first file it marks the repository (`purge_started_ms`): one whose purge did not finish is never reused
  (`S14-TGT-5`).

## Object Lock (hub bucket)

- **S14-LCK-1** The hub reads the bucket's Object Lock configuration in `S14-HUB-1`. Enabled → objects are locked
  in the mode of the bucket's default rule, `GOVERNANCE` when it has none, for `WATCHET_BACKUP_TRASH_DAYS` + 7
  days. Not enabled → nothing is locked. The admin storage route shows the mode and days.
- **S14-LCK-2** Every PutObject into the hub bucket (uploads, the move) carries the mode and a retain-until date of
  now plus that duration, except restic's `locks/` files, which restic deletes minutes later.
- **S14-LCK-3** Job `backups_lock` (hourly) extends, for each active (neither archived nor frozen) hub-bucket
  repository whose last extension is at least 7 days old, the retention of every current version but `locks/` to
  now plus the duration (PutObjectRetention), then records the time; a failure leaves the repository for the next run. An
  object that refuses the new date because it is locked past it already, as after the trash days were lowered, is no
  failure (HeadObject tells its date, to a key with `s3:GetObjectRetention`; without the date the run fails after it has
  extended the others). A live object therefore stays locked for at
  least the trash period, whatever its upload date, and a deleted one stays locked in the trash.
- **S14-LCK-4** With Object Lock on the hub bucket, trash pruning and `repo purge` leave versions the bucket refuses
  to delete (403, or MinIO's 400 `InvalidRequest`) and retry later; without it, a refusal fails the run.

## Moving the hub disk to the hub bucket

- **S14-MOV-1** With the hub bucket checked (`S14-HUB-1`), job `backups_move` (every minute, at most 10 minutes of
  work a run) moves the hub-target repositories still on the disk, one at a time, archived ones included; one with a
  file the disk cannot read stays unfinished while the next ones move. One with more than 500,000 files does not start,
  so its maintenance goes on, and an initialized one whose `config` is neither on the disk nor in the bucket does not
  move: its volume may not be mounted. For the same reason a move that has begun stops while the `config` it copied is no
  longer on the disk. It does
  not start a repository whose maintenance window is open or closing or whose maintenance command is not final.
- **S14-MOV-2** While a repository moves (`move_state` set), uploads go to the bucket; downloads, lists and
  config read the bucket first and the disk second; a lock is deleted from both; no maintenance is claimed or
  accepted (run-now → 409 `invalid_state`). Its counters cover both, each name once.
- **S14-MOV-3** Copy: every file of the disk repository (`config`, keys, locks, snapshots, index, data) missing in
  the bucket or there with another size is put with its modification time as `watchet-received`, with the
  checksums of `S14-STO-2` and the Object Lock headers. A run resumes where the bucket stands. A lock is copied under the
  repository lock, so one that restic deletes meanwhile does not come back in the bucket.
- **S14-MOV-4** Verify: every disk file is read back from the bucket; its size and SHA-256 must match (the name,
  or the disk file's hash for `config`). A mismatch puts that file again and verification goes on at the next run. When
  the bucket holds exactly what the disk holds, the file was damaged on the disk before the move: it is not put again,
  the move finishes with it, and its last transaction sends `backup_files_damaged` (source `backup_repo`, critical,
  point, mandatory) with the number of such files and the first one.
- **S14-MOV-5** When every file verified, one write sets the repository's storage to the bucket and records the
  move's start and end; then the disk repository directory is removed. A directory that stays behind, because the hub
  stopped or the removal failed, is no error of the move: the next runs remove it, but only when the bucket has, or had before its
  maintenance, every file in it except locks. A file that is not restic's keeps the directory and is named.
  Otherwise all of it stays, and the job fails with the number of those files. Its trash on the disk stays until it
  expires (`S5-HK-1`) and is still read by the point-in-time view, `trash list` and `trash restore` (which puts a
  restored file into the bucket).
- **S14-MOV-7** The job `backups_move` fails with what stopped a repository, so a move that fails at every run is told to
  the hub's admins (`S0-JOB-8`). A repository over the limit of files is not such a failure: it is maintained on the disk.
- **S14-MOV-6** Progress (repositories left, the current one with files and bytes copied or verified of the
  total, the last error and its time) is kept in memory and shown on the admin storage route; an error is retried
  at the next run.

## A workspace's own bucket

- **S14-TGT-1** A workspace's target is the hub (its default) or its own bucket: a name (1 to 60 characters once
  trimmed, no control characters), endpoint (`https://`, or
  `http://` when the workspace may reach private addresses), region, bucket, prefix, path style, access key id and
  secret key, with the rules of `S14-CFG-1` and an endpoint of at most 300 characters. The secret key is sealed
  with the hub key (`backup_targets.secret_key`) and never returned.
- **S14-TGT-2** Propose (route `S14-API-3`, permission "Manage backup jobs and repositories", confirm token, with an
  authenticator code when two-factor sign-in is on as in `S18-CNF-1`): no change may be pending, and a change to
  the hub needs a current bucket. The confirm token is checked before anything else and burned in the write. A
  bucket is probed first through the workspace's egress: put a probe
  object `<prefix>watchet-probe-<random>`, read it back, find it in a listing, delete it (a delete marker when the
  bucket's default retention keeps the version; the key alone when the store answers 501 to a version id, as one
  that names versions without keeping them does), and read the bucket's versioning state (a 403 records `Unknown`,
  used as without versioning, owner 2026-12-21); with versioning on, also
  read the probe's version and find it in a version listing (step `versions`), as a repository's reads pin a version
  and its scans list versions. The probe reads at most 3 pages of a listing; a longer one fails its step.
  A failed step → 422 `probe_failed` naming the step and the S3 status and code;
  nothing is stored, and a failure after the put still deletes the probe object as far as the key may. A passed
  probe stores the proposal, notifies the workspace
  (`backup_target_proposed`) and the hub admins (`backup_target_review`, linking to Admin → Backup storage), and
  is audited.
- **S14-TGT-3** Approve (route `S14-API-5`, hub admin, confirm token checked first, with an authenticator code as
  in `S14-TGT-2`): a change whose proposer is no longer an enabled member with `backups.manage` → 409 `proposer_left`, it
  stays for someone to cancel or propose again; a proposed change is probed again (a failure → 422 `probe_failed`, the proposal stays), becomes
  approved with `effective_ms` = now + 24 h, notifies the workspace (`backup_target_approved`) and is audited.
  Restoring a self-backup withdraws the approval (`S5-HK-4`).
- **S14-TGT-4** Cancel (`S14-API-4` by a member with the manage permission, `S14-API-5` by a hub admin): a proposed
  or approved change not yet applied is cancelled, its secret key forgotten, the workspace notified
  (`backup_target_cancelled`), and audited.
- **S14-TGT-5** Apply: job `backups_targets` (every minute) applies an approved change once `effective_ms` has passed
  and no backup run of the workspace is queued or running and no maintenance command of it is pending or window open.
  For each active repository of the workspace: the server's frozen repository on the new target is reused when there
  is one (the hub target only), else a new repository is created there (its id derived from the change and the
  server, so a retry resumes the same copy). The old one's `keys/` files and then its `config` are copied into it
  (encrypted files, no password: the server goes on with the same password and no action; for a repository that
  cannot be read, `S14-TGT-13`). A frozen repository gets what it lacks: one that never held a dump gets both, one
  with the same config the keys added meanwhile; one with another config is another repository and keeps its own keys.
  A frozen repository that was initialized and has no config, or whose purge began (`S14-STO-9`), is not reused:
  the change waits with `new_missing` (`S14-TGT-12`). Then, in one write, the old repository is frozen
  (`archived_reason` `target_changed`, window closed, its alerts resolved), the new target becomes the workspace's
  current one and the old one retired, the workspace is notified (`backup_target_applied`), and it is audited. A copy
  that fails leaves the change approved and is retried at the next run. So does a write that finds the change no longer
  approved, the workspace's active repositories other than the ones it copied for, or a backup or maintenance of them
  begun during the copy (checked on the rows the write reads): it writes nothing. One workspace's change takes at most
  5 minutes of a run, a change that failed or took too long leaves the others of the run to go on, and changes that
  failed before are tried last.
- **S14-TGT-6** A frozen repository is like an archived one (`S5-REPO-4`): no uploads, no maintenance, readable
  through read tokens, removed only by `dumps repo purge`; in the hub target it counts toward the workspace's
  budget. A repository in a workspace's bucket never counts toward the budget (`S5-BUD-1`), only the hub's spool
  and reserve apply to its uploads.
- **S14-TGT-7** A new server's repository is created on the workspace's current target (`S5-REPO-1`).
- **S14-TGT-8** Workspace purge (`S5-REPO-3`) also cancels a pending change and forgets the secret keys of the
  workspace's targets; their repositories are then readable through nothing, and the bucket's content stays the
  client's.
- **S14-TGT-9** A bucket's name stands for it in the workspace's notifications (`backup_target_*`) and on its
  Storage card; the hub admins' review alert and table also give the bucket and the endpoint.
- **S14-TGT-10** `S14-API-2` gives the endpoint, region, bucket, prefix, path style and access key id only to
  members with the manage permission; other members get them empty (path style false), with the name, kind,
  versioning, state and dates, and no apply error (`S14-TGT-12`). The workspace's audit log names a target by its
  kind and name only.
- **S14-TGT-11** Replace the key (route `S14-API-8`, permission and confirmation as in `S14-TGT-2`): the workspace's
  current bucket takes a new access key id and secret key; its endpoint, region, bucket, prefix, path style and name
  cannot be changed here. The bucket is probed with the new key as in `S14-TGT-2`; a failure → 422 `probe_failed`
  and nothing is stored. Otherwise the key is used from the next request on, without an approval or a wait, also by
  the retired targets of the workspace with the same endpoint, region, bucket and prefix, so frozen repositories
  there are readable again. The time of `S14-TGT-13` starts over. The workspace is notified
  (`backup_target_key_replaced`), and it is audited (`backup_target.key`) without the key.
- **S14-TGT-12** A change that cannot be applied keeps the class of its last error and the time: `old_` (the current
  storage) or `new_` with `denied` (401 or 403), `missing` (404, or a repository that lost its config or keys, or
  whose purge began),
  `unreachable` (no connection or no answer), `blocked` (the workspace's network rules) or `failed` (anything else),
  or `hub_failed`. Never the storage's own text: it may hold an address or a key. The first failure of a change
  notifies the workspace (`backup_target_failed`), later ones do not; the error is cleared when the change applies
  or is cancelled.
- **S14-TGT-13** Old storage gone: a server's old repository is unreadable when the old storage answers `denied`,
  `missing` or `unreachable` (`S14-TGT-12`) while the new one answers. When every try found it so for 24 hours,
  counted from the first of them after the change was due, the change applies without its keys: the server gets an
  empty repository on the new storage (a complete copy from an earlier try, or its complete frozen repository there, is
  used as it is), the other servers keep theirs. A try that reads the old repository or gets `failed` or `blocked` from
  its storage starts the 24 hours over; an error of the new storage never counts. A repository that was initialized and
  has no config or no keys in its storage is `missing`, never a repository without keys. The notice of
  `backup_target_applied` and the Storage card name the servers that started empty: they back up again once `sudo
  watchet-agent backup setup` ran there, which initializes the repository with the password the server has
  (`S5-SET-14`); the card drops a server then.

## Hub storage per workspace

- **S14-HST-1** `workspaces.allow_hub_storage` is off for a workspace made after migration 0022 and on for the
  ones that existed (`S14-MIG-2`). A hub admin sets it in Admin → Workspaces → Limits and access, through the
  limits route (`allow_hub_storage`, confirm `workspace.limits`, audited with its old and new value).
- **S14-HST-2** While it is off and the workspace has no active own bucket, no dump goes to hub storage: each
  scheduled slot records a failed run with the reason "hub storage is off for this workspace: set up its own
  bucket" and opens `backup_failed`; run now → 409 `hub_storage_off`. A change to the hub cannot be proposed or
  approved (409 `hub_storage_off`), and an approved one is cancelled when it would apply (`backup_target_cancelled`,
  audited as the system).
- **S14-HST-3** Dumps already in hub storage stay: readable through read tokens and cleaned by retention. A new
  server's repository is not created there: the agent's status report makes no repository, and restic's create call and
  uploads get 403 `hub_storage_off` as long as the repository was never initialized.

## Dump shrink alert

- **S14-SHR-1** Jobs carry `shrink_alert`, on by default and for existing jobs; PATCH (route 134) sets it.
- **S14-SHR-2** A successful run of a job with `shrink_alert` on, whose earlier successful runs number at least 3,
  is compared with the median `dump_bytes` of the last 7 of them (the mean of the two middle values for an even
  count): a dump smaller than half of it sends `backup_shrunk` with the sizes in the reason. Fewer than 3 earlier
  successes send nothing.
- **S14-SHR-3** `backup_shrunk`: source `backup_job`, warning, a point alert on by default and not mandatory, so
  notification rules and mutes apply.

## Data, API and alerts

- **S14-MIG-1** Migration 0020 rebuilds `backup_repos` (with its cascading children kept, as `S11-MIG-1`): it adds
  `target_id`, `storage` (`disk` or `bucket`), `move_state`, `move_started_ms`, `moved_ms`, `lock_extended_ms`,
  replaces the one-repository-per-server rule with one active repository per server and one per server and
  target, allows any location, and adds `archived_reason` `target_changed`. It adds `backup_jobs.shrink_alert`
  (1 for existing jobs) and the tables `backup_targets` and `backup_hub_bucket`. Existing rows keep their values.
- **S14-MIG-2** Migration 0022 adds `backup_targets.name` (a stored bucket takes its bucket's name, cut to 60
  characters) and `workspaces.allow_hub_storage` (on for the workspaces that exist, off by default).
- **S14-MIG-3** Migration 0023 adds `backup_targets.apply_error` and `apply_error_ms`, and
  `backup_repos.unreadable_since_ms` and `setup_again`: no error, time or repeated setup for the rows that exist.
- **S14-MIG-4** Migration 0026 adds `backup_repos.purge_started_ms` (`S14-STO-9`) and `backup_windows`, the start of
  each repository's maintenance windows for the cleanup brake (`S5-POL-5`); the last window of each repository, unless
  a large cleanup was allowed in it, is its first row.
- **S14-API-1** Repository rows (`GET /repos`) gain `target` (`hub` or `bucket`), `storage` (`disk` or `bucket`),
  `location`, `frozen` (archived because the target changed), `moving` and `target_id`; snapshot rows gain
  `repo_id`, so a restore asks the read token of the repository holding the snapshot.
- **S14-API-2** `GET /api/watchet/w/{ws}/backups/target` (members): `{current, pending, hub_storage, setup_servers}`;
  each a target `{id, kind, name, endpoint, region, bucket, prefix, path_style, access_key_id, versioning, state,
  proposed_by, proposed_by_id, proposed_ms, approved_by, approved_ms, effective_ms, applied_ms, apply_error,
  apply_error_ms}`, where `proposed_by` is a name and `proposed_by_id` the user,
  `current` null for the hub, `pending` null when nothing is pending; `hub_storage` says whether the workspace may
  keep dumps in hub storage (`S14-HST-1`); `setup_servers` names the servers of `S14-TGT-13` that wait for setup. No
  route returns a secret key.
- **S14-API-3** `POST /api/watchet/w/{ws}/backups/target` (manage permission, confirm `backup.target_propose`,
  target = the workspace id, 10 a minute per user): body `{kind: "hub"|"bucket", name, endpoint, region, bucket, prefix,
  path_style, access_key_id, secret_access_key}` → 201 with the target; 400 `validation` with the fields,
  409 `invalid_state` (a change pending, or the hub while on the hub), 409 `hub_storage_off`, 422 `probe_failed`.
- **S14-API-4** `POST /api/watchet/w/{ws}/backups/target/cancel` (manage permission) → 200 with the cancelled
  target, 409 `invalid_state` when nothing is pending.
- **S14-API-5** `GET /api/watchet/hub/backups/targets` (hub admin): pending changes of every workspace with the
  workspace's slug and name; `POST …/targets/{id}/approve` (confirm `backup.target_approve`, target = the change
  id) → 200, 409 `invalid_state` unless proposed, 422 `probe_failed`; `POST …/targets/{id}/cancel` → 200.
- **S14-API-6** `GET /api/watchet/hub/backups/storage` gains `hub_bucket` (null on the disk, else `{endpoint,
  bucket, prefix, region, ok, error, versioning, lock_mode, lock_days}`) and `move` (null when nothing is left to
  move, else `{repos_left, current: {repo_id, workspace_slug, server_name, phase, files_done, files_total,
  bytes_done, bytes_total} | null, error, error_ms}`).
- **S14-API-7** Jobs (`GET /jobs`, `GET /jobs/{id}`) return `shrink_alert`.
- **S14-API-8** `POST /api/watchet/w/{ws}/backups/target/key` (manage permission, confirm `backup.target_key`,
  target = the workspace id, in the same 10 a minute as `S14-API-3`): body `{access_key_id, secret_access_key}` →
  200 with the target; any other field → 400; 400 `validation` with the fields, 409 `invalid_state` without a
  current bucket, 422 `probe_failed`.
- **S14-ALR-1** Kinds, all on by default: `backup_target_proposed`, `backup_target_approved`,
  `backup_target_cancelled`, `backup_target_applied`, `backup_target_key_replaced` (source `workspace`, info, point,
  mandatory: the workspace's default channels always get them, S1-ENG-11) and `backup_target_failed` (the same, a warning);
  `backup_target_review` (hub level, info, point); `backup_shrunk` (`S14-SHR-3`). Texts in English and Russian.

## Interface

- **S14-UI-1** The Backups page has a Storage card: one line with the current target (a bucket by its name), a short
  line for a pending change, a warning with the last failed try to apply it (for members who manage backups), one
  with the servers that need setup again and its command, one when hub storage is off for the workspace, and
  "Details", a side sheet with the bucket's settings (for members who manage backups), the pending change with who
  proposed and approved it, when it takes effect and Cancel, and the "Use own bucket" (its name first), "Use hub
  storage" and "Replace key" (the bucket's address as text) forms that ask for the password and show a failed probe
  step. For a bucket whose versioning is not `Enabled` (off, suspended or unknown) the side sheet and a pending change
  to it warn that deletion there is final, and so does the confirmation of a large cleanup in a workspace's bucket;
  the "Use own bucket" form asks to turn versioning on first. Repository cards show where the repository is and mark
  frozen ones; the restore dialog asks the snapshot's repository. Admin → Backup storage, a section of its own, lists
  the pending changes in a table (state, workspace, new storage by name with its address, who proposed it and when,
  when it takes effect, its last failed try) with Approve and Cancel, then the space backups use and the hub bucket
  (versioning, Object Lock, errors) with the move's progress; the admin menu shows how many changes wait for approval.
  Admin → Workspaces shows and sets whether each workspace may keep dumps in hub storage. The job form has the "Alert
  when a dump shrinks" switch. English and Russian. `[manual]`

## Verification

- **S14-A1** Against MinIO (`make itest-s3`): restic through the hub into a hub bucket with versioning and Object
  Lock: backup, maintenance with forget and prune into the trash, a restore through a read token, a point-in-time
  token that sees a forgotten snapshot, the lock extension, trash pruning that leaves locked versions.
- **S14-A2** Against MinIO: a disk repository with snapshots and trash moves to the hub bucket while restic keeps
  backing up; `restic check --read-data` passes on the bucket afterwards with the bucket's own keys, and the disk
  directory is gone.
- **S14-A3** Against MinIO: a workspace switches to its own bucket (a second bucket without versioning) through
  propose, approve and apply; the next backup lands there with the same password; the old repository is frozen
  and still restorable; switching back reuses it.
- **S14-A4** A real provider (one of AWS, Backblaze B2, Wasabi, Hetzner, Cloudflare R2 as a workspace bucket):
  propose, approve, a backup and a restore. `[manual]`

## Out of scope

SFTP ([Stage 19](../stage-19/00-sftp-storage.md)); hub self-backups to S3; moving between buckets or back to the disk; append-only REST, Azure Blob, cold
storage classes; copying old dumps between a workspace's targets in the UI; multipart uploads (objects are at
most 128 MiB).
