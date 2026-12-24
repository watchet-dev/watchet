# Dumps in S3-compatible storage

## Decisions

| IDs | Decision |
| --- | --- |
| S14-CFG-1 | The hub bucket is set by environment variables, like the retention floor (owner, 2026-12-21): a stolen admin account cannot point every workspace's dumps elsewhere or start the move that deletes them from the disk. Rejected: Admin → Settings with password confirmation. |
| S14-HUB-1 | The hub bucket needs versioning, the trash of the Stage 5 design (owner, 2026-12-21). A provider without it (Cloudflare R2 has no PutBucketVersioning) can still be a workspace's own bucket. Rejected: a trash prefix with a server-side copy per delete. |
| S14-LCK-1 | Object Lock is used when the hub bucket has it, never required (owner, 2026-12-21). Because restic packs are deduplicated, a pack uploaded months ago may back today's snapshot, so the hub extends the lock of every live object weekly instead of relying on the upload date. |
| S14-TGT-5 | After a target change the old repositories are frozen like archived ones (owner, 2026-12-21): restic keeps snapshots relative to the newest one, so retention would delete almost nothing more in a repository that gets no new snapshots. Rejected: maintenance of the old repository through a second address, which needs an agent update. |
| S14-TGT-1 | A workspace's own bucket is set by its developers, per workspace, and a hub admin approval is always required (owner, 2026-12-21; O-14). Rejected: a bucket per server, and a hub setting that skips the approval. |

## Manual checks

| ID | Steps | Result | Date | Commit |
| --- | --- | --- | --- | --- |
| S14-A4 | With a bucket at a real provider (one of AWS, Backblaze B2, Wasabi, Hetzner, or Cloudflare R2 as a workspace bucket): propose it on the Backups page, approve it in Admin → Backup storage, wait for the change to apply, run a backup, restore the dump with the restore commands, and read the repository with `restic -r s3:…` and the bucket's own keys. | Passed, reported by the owner on this date; the provider and the version of the hub were not written down. | 2026-12-24 | not recorded |
| S14-UI-1 | In English and Russian: the Storage card (propose a bucket, a failed probe, cancel, use hub storage), repository markers and a frozen repository's restore, Admin → Backup storage (the changes table, hub bucket, move progress, approve and cancel, the count in the admin menu), the job form's shrink alert switch. | Pending owner check | | |
