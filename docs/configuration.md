# Configuration

The hub and the agent read their settings from environment variables. Most hub settings that change during
operation (retention, expiry thresholds, network check targets, the hub's addresses, the Telegram bot, and the
SMTP server and daily limit for email alerts) are in the UI under **Admin → Settings** instead; the variables
below are the ones a running hub cannot change by itself. Changing the addresses, the network check targets, the
Telegram bot or the SMTP settings there asks for your password.

## Hub

Set the variables in the `environment` section of `compose.yaml` ([install guide](install.md)). A flag, where
there is one, overrides its variable.

| Variable | Flag | Default | Meaning |
| --- | --- | --- | --- |
| `WATCHET_PUBLIC_URL` | `--public-url` | saved in Admin → Settings | The origin your browser uses, see [Addresses](#addresses) |
| `WATCHET_MACHINE_URL` | `--machine-url` | saved in Admin → Settings, then the public URL | The origin agents, error SDKs and restic use |
| `WATCHET_HTTP` | `--http` | `127.0.0.1:8090`, in Docker `0.0.0.0:8090` | Listen address |
| `WATCHET_DATA_DIR` | `--dir` | `wt_data` in the working directory, in Docker `/data` | Data directory: database, self-backups, encryption key, backup repositories |
| `WATCHET_TRUSTED_PROXIES` | | `127.0.0.1/32,::1/128` | Comma-separated IPs or CIDRs of reverse proxies whose forwarded client address the hub trusts, or `none` |
| `WATCHET_ENCRYPTION_KEY` | | unset: the key file `encryption.key` in the data directory | 64 hex characters (32 bytes) that encrypt the hub's own secrets |
| `WATCHET_ENCRYPTION_KEYS_OLD` | | empty | Comma-separated previous keys, kept for reading |
| `WATCHET_LOG_LEVEL` | `--log-level` | `info` | `debug`, `info`, `warn` or `error` |
| `WATCHET_LOG_FORMAT` | `--log-format` | `text` | `text` or `json` |
| `WATCHET_METRICS_TOKEN` | | unset: no metrics endpoint | Bearer token of the Prometheus endpoint, at least 32 printable ASCII characters without spaces |
| `WATCHET_HEARTBEAT_URL` | | unset: no pings | External dead-man's switch URL (HTTPS) the hub pings while it is healthy |
| `WATCHET_TELEGRAM_API_URL` | | `https://api.telegram.org` | Telegram Bot API base URL; HTTPS, or HTTP on a loopback host |
| `WATCHET_CHECKS_CONCURRENCY` | | `8` | Workers shared by site checks, 1–64 |
| `WATCHET_MIN_FREE_MB` | | `512` | Free space the hub keeps on the data disk, in MiB. Below it the disk check fails, error ingest is refused, server metrics are not stored (their alerts go on) and self-backups stop |
| `WATCHET_BACKUP_MIN_FREE_GB` | | `5` | Free space, in GiB, below which the hub refuses database backup uploads (or 10% of the disk, whichever is larger; it also refuses them with fewer than 10% of the inodes free); must be above `WATCHET_MIN_FREE_MB` |
| `WATCHET_BACKUP_MIN_KEEP_DAYS` | | `14` | Snapshots younger than this many days, by the time the hub received them, cannot be deleted, 1–365 |
| `WATCHET_BACKUP_MIN_KEEP_LAST` | | `3` | The newest snapshots of a backup the hub tells the agent to keep, whatever the retention, 1–100 |
| `WATCHET_BACKUP_TRASH_DAYS` | | `30` | Days deleted backup data stays in the hub's trash, and in the trash on workspaces' SFTP servers, before it is removed, 1–365 |
| `WATCHET_BACKUP_S3_ENDPOINT` | | unset: repositories on the hub's disk | Endpoint of the hub's backup bucket, `https://host[:port]` (or `http://`), see [Backup bucket](#backup-bucket) |
| `WATCHET_BACKUP_S3_REGION` | | `us-east-1` | Region of the bucket as the provider names it in its S3 settings, up to 64 characters without spaces or `/` |
| `WATCHET_BACKUP_S3_BUCKET` | | | Bucket name; required with an endpoint |
| `WATCHET_BACKUP_S3_PREFIX` | | empty | Key prefix of the repositories in the bucket, up to 256 printable ASCII characters, no leading `/` |
| `WATCHET_BACKUP_S3_ACCESS_KEY_ID` | | | Access key ID; required with an endpoint |
| `WATCHET_BACKUP_S3_SECRET_ACCESS_KEY` | | | Secret access key; required with an endpoint |
| `WATCHET_BACKUP_S3_PATH_STYLE` | | `true` | `true` addresses the bucket as `endpoint/bucket`, `false` as `bucket.host` |
| `WATCHET_DEV` | `--dev` | `false` | Development mode, for work on Watchet itself; among other things it accepts plain HTTP on any address |
| `GOMEMLIMIT` | | `80MiB` | Go memory limit |
| `GOGC` | | `50` | Go garbage collector target |

The hub refuses to start with an invalid value and names the variable.

### Backup bucket

With `WATCHET_BACKUP_S3_ENDPOINT` set, the hub keeps every workspace's backup repositories in that S3-compatible
bucket instead of `restic/` in the data directory ([Database backups](backups.md#where-dumps-are-stored)); the
hub's own self-backups stay on the disk. The bucket needs:

- **versioning** enabled: deleted backup data stays as older versions, the hub's trash, and the hub removes them
  `WATCHET_BACKUP_TRASH_DAYS` days later. Cloudflare R2 has no versioning, so it can be only a workspace's own
  bucket. The hub reads the setting again every hour: when versioning is off, dumps go on, but the hub refuses deletes
  and opens an incident until it is on again;
- **Object Lock**, optional: when the bucket has it, the hub locks every object for 7 days more than
  `WATCHET_BACKUP_TRASH_DAYS`, in the mode of the bucket's default retention rule (governance without one), and
  extends the lock of live objects every week;
- a key that may put, get, list and delete objects and their versions under the prefix, read the bucket's
  versioning and Object Lock configuration and, with Object Lock, read and set object retention. In AWS terms:
  `s3:PutObject`, `s3:GetObject`, `s3:GetObjectVersion`, `s3:ListBucket`, `s3:ListBucketVersions`,
  `s3:DeleteObject`, `s3:DeleteObjectVersion`, `s3:GetBucketVersioning`, `s3:GetBucketObjectLockConfiguration`,
  `s3:GetObjectRetention` and `s3:PutObjectRetention`.

The hub starts even when the bucket fails its check, rechecks it every minute and shows the error in
**Admin → Backup storage**; meanwhile restic gets 503 for repositories in the bucket and retries. Repositories
already on the disk move into the bucket in the background, one at a time; each leaves the disk only after every
file was read back from the bucket and matched.

The first start with a bucket records it. Once repositories are in it, the hub refuses to start when the
variables name another endpoint, bucket or prefix, or none. Moving to another bucket, or back to the disk, is not
supported.

### Addresses

Both addresses are origins: `http(s)://host[:port]`, without a path. Use HTTPS for a public address. Plain HTTP
is accepted for localhost, private and Tailscale addresses and `*.ts.net` names, or in development mode.

- **Public URL** is the exact origin of the UI. The hub answers 421 to requests for any other host and refuses
  sign-in from any other origin.
- **Machine URL** is where agents connect, error SDKs send events and restic reaches backup repositories. It is
  the public URL unless you set another one, for example to keep agent traffic on a host of its own.

A variable or flag wins over the value saved in **Admin → Settings**.

### Endpoints for monitoring the hub

| Path | Access | Returns |
| --- | --- | --- |
| `/api/watchet/health` | public | `{"ok":true}` with 200, or `{"ok":false}` with 503; a signed-in hub admin also gets the version and each component's state and error |
| `/api/watchet/self/metrics` | `Authorization: Bearer <WATCHET_METRICS_TOKEN>` | Prometheus metrics; 404 while the token is unset |
| `/licenses.txt` | public | Licenses of everything the hub contains |

## Agent

The installer writes the agent's settings to `/etc/watchet-agent/agent.env`
([agent guide](agent.md)). Edit the file and run `systemctl restart watchet-agent` to change them.

| Variable | Default | Meaning |
| --- | --- | --- |
| `WATCHET_HUB_URL` | set by the installer | The hub's machine URL |
| `WATCHET_AGENT_TOKEN` | set by the installer | The server's token; rotate it in the UI to replace it |
| `WATCHET_AGENT_CA_FILE` | unset | PEM file with extra CA certificates for a hub whose certificate does not chain to a public CA; set by the installer's `--ca-file` |
| `WATCHET_AGENT_BUFFER` | `1h` | How long the agent keeps unsent metrics while the hub is unreachable, `10m`–`6h` |
| `WATCHET_AGENT_DATA_DIR` | `/var/lib/watchet-agent` | State directory. Remote updates work only with the default |
| `GOMEMLIMIT` | `18MiB` | Go memory limit |
| `GOGC` | `50` | Go garbage collector target |
