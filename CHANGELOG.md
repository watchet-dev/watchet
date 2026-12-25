# Changelog

## Unreleased

- Error tracking: the rate limit counts errors, not requests. Browser SDKs report every page view, and on a busy site
  these reports used up the limit, so real errors were refused. A small request with deeply nested data can no longer
  make the hub run out of memory.
- Many queued uptime reports on one channel no longer hold back the alerts of other channels.
- `backup setup` no longer leaves a cache of root, with which every later backup failed; rerun it on a server where
  backups fail with "restic exited with code 1". It also no longer lets database clients that run as root read
  settings from the agent's directory.
- Moving dumps to the hub's bucket: a file already damaged on the disk is named on the storage page and no longer
  uploaded again and again, and the other servers' dumps move on.
- A server that uploads and deletes one file over and over in a hub bucket can no longer block the trash, its cleaning and
  "Repository as of".
- The overview names channels whose last message did not arrive, and counts an enabled backup whose database is gone
  from the agent's list as missed. The hub's own backups show why the last scheduled one failed.
- Heartbeats keep the newest 10 000 status changes each.
- Restoring a SQLite dump: the commands now remove the old `-wal`, `-shm` and `-journal` files first. Without that SQLite
  could replay the app's old write-ahead log over the restored data, without an error.
- The hub starts also when the folder of one backup repository cannot be read; the log names the repository.
- Unfinished sign-in and invite requests can no longer fill the hub's memory: their number per address and their size are
  limited, and a refused one is closed after a second.
- `backup setup`: the owner of a PostgreSQL database can no longer plant functions that setup runs as the superuser. A
  MySQL server on another port, for example named in a site's dotenv file, is a server of its own and no longer gets the
  password of the main one. If `databases.yaml` lists a MySQL source with `host-mysql.pw` and a port that is not the one of
  your main MySQL server, that port got the main server's password: remove the source first, then run
  `backup setup --rotate`.
- An error project that reached its issue limit says so in an alert, once a day while new kinds of errors come. Before,
  it stopped alerting without a word.
- An object that changes state all the time can no longer use up the workspace's daily emails through summaries.
- When the hub's public or machine URL does not resolve on the hub, checks and messages of most workspaces are refused. The
  hub's health now fails then, so the hub's own channels and the outside dead-man's switch report it.
- One member or server can no longer take the hub's memory or all of its database connections: chart requests wait for one of
  two places, a list of agent commands leaves out results over 4 KiB, and long lists from an agent are refused while they
  are read.
- A rule whose own channels are all turned off now sends to the default channels; before, its alerts were lost. The rules
  table marks such a rule.
- When a channel stops delivering, one of the other channels says so, and says when it works again. New alerts: "Channel
  does not deliver" for workspaces and for the hub.
- An object that opens and closes the same alert more than 20 times an hour keeps one incident that opens again, and is
  announced when it stays open for a minute. More than 200 incidents of one kind about one object within an hour are cut
  off with the notice "Too many alerts".
- An enabled backup whose source disappears from the agent's list sends an alert once.
- The hub alerts when its own scheduled backup fails.
- A move to the hub's bucket finishes also when a file was already damaged on the disk, with a critical alert that
  names it.
- A tenth of a workspace's daily emails is kept for objects that had no email that day, so a few noisy ones cannot silence
  the rest.
- Error grouping: different Laravel and PHP framework errors no longer share one issue, and frontend deploys or page
  addresses no longer split one error into many. The affected issues regroup once after the upgrade: each comes back as a
  new issue with an alert.
- A project at its issue limit makes room for a new error by deleting its oldest resolved issue, or its oldest ignored one
  when none is resolved. Open issues are never deleted.
- **Scrub sensitive data** now also covers addresses without a host (`/reset-password?token=…`), `password=…` and
  `"password": "…"` inside texts, SQL statements from their first `VALUES`, `SET` or `WHERE` on, the values of a duplicate
  or refused row, and email addresses unless **Keep user email** is on. It applies to new events: events and issue titles
  stored before stay as they are until they expire or you delete the issue.
- The hub's log no longer grows without a limit in new installs. In an existing `compose.yaml` add this line to every
  service and run `docker compose up -d`:
  `logging: { driver: json-file, options: { max-size: 10m, max-file: "3" } }`.
- Enter in the object search of a maintenance form or a report form no longer starts the maintenance or sends the report.
- A hub that migrates a large database for minutes is no longer reported as unhealthy meanwhile.
- A new release is published only when its hub image is ready.
- A status page speaks the language of the visitor's browser, English or Russian. New pages start with this; pages made
  before keep their language until you choose **As in the visitor's browser** in the form. See [Status
  pages](docs/status-pages.md#make-a-page).
- Migration 0039 allows this choice; the pages there are stay as they are.
- Fix the sign-in page declaring itself English while it was shown in Russian: browsers offered to translate it, and
  screen readers read it with an English voice.

## v0.4.0

- The **Errors** page shows each project's activity under **By project**: the events of the last 24 hours as a
  sparkline with their number, and when the last event came, or "No events yet". Both stay when an issue is deleted,
  and the time of the last event also when the events have expired.
- Migration 0030 adds a table of hourly event counts per project and the time of its last event, and fills both from
  the issues stored so far.
- DNS record checks, a new check type under **Sites**: the hub asks for the A, AAAA, CNAME, MX, TXT, NS or CAA records
  of a name and compares them with the expected ones: exactly these, at least these, or no record. A wrong, missing or
  changed record opens an incident that names the expected and the received records. A check asks the hub's resolver or
  a DNS server you name, and **Fill with current records** takes the present ones into the form. See
  [Sites](docs/sites.md#dns-record-checks).
- Without private targets a DNS check cannot be used to look into the hub's own network: internal names, also
  behind a public alias, are refused and private addresses in the answers of the hub's resolver are hidden.
- Migration 0031 rebuilds the sites table for the new type; existing checks and their history stay as they are. New
  dependency: `golang.org/x/net` (BSD), only its DNS message parser.
- Maintenance windows: plan work once or repeating daily, weekly or monthly, for the whole workspace or chosen groups,
  sites, servers and heartbeats, or start one at once for a number of minutes. During a window checks go on and
  incidents are recorded, but no alerts are sent; what is still broken after it alerts then, and sites are checked once
  more first. Downtime inside a window does not count against uptime and has its own color on the uptime bars. Managing
  windows needs the new permission `maintenance.manage`, which members other than the owner get only when an owner
  grants it. See [Maintenance windows](docs/maintenance.md).
- Migration 0032 adds the tables of maintenance windows and the maintenance seconds of an uptime hour.
- Server temperatures: the agent reads the sensors of the CPU, the disks and the board, and the server page shows them
  in a chart with one line per device. A server without sensors shows nothing new. SATA disks need the kernel module
  `drivetemp`. Update the agents to get this; older ones keep working. See [Servers](docs/servers.md#temperatures).
- Two new alerts, on by default in every workspace: the CPU above 80 °C and a disk above 70 °C for five minutes. The
  thresholds change per workspace and per server, and a server over one is listed under "Needs attention".
- Migration 0033 adds two tables with the minute and hourly temperatures, kept as long as the other server metrics.
- A workspace can keep its dumps on its own SFTP server (a storage box, a NAS, another server), next to its own S3 bucket
  and with the same steps: a member proposes it, a hub admin approves, it applies 24 hours later. The hub signs in with a
  key it makes or with a password, and pins the server's host key: a changed key stops the connection until a member
  accepts it. Deleted dumps go to a trash folder on the server, so restoring as of an earlier time works, and the
  workspace is alerted when less than 10% of the server's space is free. The agents need no update. See
  [Where dumps are stored](docs/backups.md#an-sftp-server).
- A backup that fails because of an SFTP server says why: no space, a changed host key, a refused sign-in or no
  connection.
- Migration 0034 adds the settings of SFTP servers.
- Public status pages: a page at `/status/<code>/<name>` that opens without signing in and shows what you choose: sites
  and heartbeats with 90 days of uptime, the load of servers, the history of backups, errors per day, incidents with
  messages your team writes, and maintenance. Objects can have a public name; addresses, host names and error texts are
  never shown. The hub puts a random code before the name you choose, so nobody guesses the address; a new name brings a
  new code, and the old address stops opening. A page is off until you turn it on, can hide its incidents, and asks
  search engines not to list it. A workspace has one page, up to 10 when a hub admin raises the new limit. See [Status
  pages and reports](docs/status-pages.md).
- Reports: uptime, downtime, outages, maintenance and response time of sites over any days up to a year, as a table and
  as CSV. They go to channels after each week or month, in full or as a summary, or one time with **Send now**. Webhook
  channels get the new event `report`. See [Webhooks](docs/webhooks.md#reports).
- Status pages, messages on incidents and report schedules need the new permission `status.manage`, which members other
  than the owner get only when an owner grants it.
- Migrations 0035, 0036 and 0038 add the tables of status pages, incident messages, report schedules and sent reports,
  and the public text of maintenance windows.
- Show a day with a short downtime, up to about 7 minutes, in yellow on the uptime bars of sites and status pages.
  Orange now means 7 to 14 minutes, red still more than that. See [Sites](docs/sites.md#history).
- Every time zone field is a list with a search now. Before, the browser's own list covered the window, and the zone
  already in the field had to be erased first.
- The server list fits a window 1280 px wide without scrolling sideways, and its "Update available" badge opens the
  server's **Commands** tab, where the agent is updated. The open tab of a server stays after a reload.
- Fix pages that jumped when the count under their title loaded. Loading placeholders appear after 100 ms, not 300.
- Fix table rows of three lines or more that touched their borders, and the workspace switcher that a long menu squeezed
  on a low screen.
- Arrange the sidebar for yourself: **Customize menu** under the sections lets you drag them into another order and hide
  the ones you do not need. Hidden sections stay under **More**, which shows the number of problems in them. The menu is
  saved in your account and is the same in every workspace and on every device. See
  [Accounts](docs/accounts.md#the-sidebar-menu).
- A right click on a sidebar section opens it in a new tab or hides it.
- Migration 0037 adds the menu of an account; everybody starts with the standard one.

## v0.3.1

- Security: the request body of a site check is stored encrypted, like the headers. Bodies saved before are encrypted at
  the first start of this version; self-backups made earlier still hold them as plain text.
- Security: two-factor recovery codes are stored with a key of the hub, so a copy of the database alone is not enough to
  find them. Codes you already saved keep working.
- Security: `watchet-agent backup setup` gives PostgreSQL a hash of the backup user's password instead of the password,
  which a server with statement logging kept in its log. Update the agents to get this.
- The site form warns about a key or a token in the address, and the webhook, ntfy and Slack / Mattermost forms about an
  `http://` address on the internet.
- The install guide says what can be read in a self-backup without the encryption key.
- Migration 0029 adds the columns of the encrypted request body and of the recovery code key.

## v0.3.0

- Closing a dialog or drawer whose form holds unsaved input (Escape, a click outside, the close button or
  Cancel) now asks "Close the form?" first, in every form of the web interface: "Keep editing" returns to the form
  with the input intact, "Close" drops it. A form left as it opened still closes at once; passwords and
  authenticator codes do not count as input.
- Two-factor sign-in with an authenticator app (TOTP), optional for every account, hub admins included. Turn it on
  under **Account**: the password, then a QR code or the secret as text, then a code; ten one-time recovery codes
  are shown once and can be replaced. Sign-in asks for a code or a recovery code after the password, under the same
  throttling, and refuses a code used before. Turning it on or off ends your other sessions. See
  [Accounts and sign-in](docs/accounts.md).
- With two-factor sign-in on, the most dangerous confirmations also ask for a code: changing the password, turning
  it off, new recovery codes, granting or removing hub admin, disabling or enabling a user, resetting another
  user's two-factor sign-in, deleting or handing over a workspace (ownership invites included), removing a
  workspace member, backup read access and allowing a large backup cleanup.
- A workspace owner can require two-factor sign-in under **Settings → Security**: anyone without it sees only a
  screen asking to turn it on, and the hub refuses their requests to that workspace. The owner, members holding
  `members.manage` and hub admins see who has it in the members list.
- Lost phone: sign in with a recovery code and turn two-factor sign-in off with another one. Without recovery codes,
  a hub admin resets a user's two-factor sign-in under **Admin → Users**; an admin's is reset on the hub with
  `watchet user reset-2fa EMAIL`. Both resets end the user's sessions and are audited.
- Migration 0017 adds the two-factor columns to users and workspaces and a table of recovery codes. The QR code is
  drawn by the hub with `rsc.io/qr` (BSD), the one new dependency.
- Groups for sites, certificate hosts, servers and heartbeats, for example one per client or project. The lists
  show a collapsible section per group and filter by group, and checkboxes select several items for one action:
  move to a group, pause or resume, mute or unmute, delete. Servers are moved and muted only. Creating, renaming
  and deleting groups needs a new permission, "Create, rename and delete groups" (`groups.manage`), which a
  workspace owner grants. See [Groups and bulk actions](docs/sites.md#groups-and-bulk-actions).
- Migration 0018 adds the groups table and a group column on sites, certificate targets, servers and heartbeats.
- Three new notification channels next to Telegram, in workspaces and in Admin → Hub alerts:
  - **Webhook**: each alert as signed JSON (version 1) to a URL, with `POST` or `PUT` and headers of your own. The
    hub creates the signing secret and shows it once; **New secret** replaces it. The body, the headers and how to
    check the signature are in [docs/webhooks.md](docs/webhooks.md).
  - **ntfy**: push notifications through `https://ntfy.sh` or your own server, with an optional access token and
    the priority following the severity.
  - **Email**: up to 10 recipients per channel, plain text and HTML, through the SMTP server a hub admin sets in the
    new **Admin → Settings → Email** section (STARTTLS or TLS, the password stored encrypted, **Send test email**).
    Without SMTP settings an email channel cannot be added.
- Daily email limits, counted per recipient over the last 24 hours: 100 per workspace by default ("Emails a day" in
  the workspace limits dialog and on the overview) and 300 for the whole hub, set next to the SMTP settings. An
  alert over a limit is skipped and the delivery history says which limit stopped it.
- Webhook and ntfy channels of a workspace follow its private targets setting; those of the hub may reach LAN,
  Tailscale and Docker networks. Loopback, link-local, cloud metadata and broadcast addresses are refused for both.
- The delivery history and the channel list translate the known webhook, ntfy and mail server errors, and the
  channel list shows where each channel sends, a webhook or an ntfy channel only by its host.
- Webhook header values, the ntfy token and the SMTP password are stored encrypted and never shown again. They go
  only to the host they were entered for: moving the URL, the ntfy server or the SMTP server elsewhere asks for them
  again.
- The test notification of every channel reads "Watchet can send alerts here." instead of naming a chat.
- Migration 0019 adds the SMTP settings, the hub and workspace email limits and the count of emails sent.
- Database backups can live in S3-compatible storage (AWS S3, Backblaze B2, Wasabi, Hetzner, Cloudflare R2, MinIO
  and others, Google Cloud Storage with HMAC keys), through the hub's own S3 client. See
  [Database backups](docs/backups.md#where-dumps-are-stored).
  - The hub's operator can keep every workspace's repositories in a hub bucket set by the `WATCHET_BACKUP_S3_*`
    variables. The bucket needs versioning, which holds the trash; with Object Lock on it the hub locks every
    file for the trash period and extends the lock of live files weekly. Repositories already on the disk move
    to the bucket in the background and leave the disk only after a read-back check. Admin → Backup storage
    shows the bucket and the move's progress.
  - A workspace can keep new dumps in its own bucket: a member with the manage permission proposes it, the hub
    tests it (a failed test says what to fix), a hub admin approves it in Admin → Backup storage (the admin menu
    counts the changes that wait), and it applies 24 hours later. The old repositories are frozen and stay
    restorable; switching back to hub storage reuses them. Every step notifies the workspace. With two-factor
    sign-in on, proposing and approving also ask for a code.
  - A workspace's bucket has a required name, shown in its notifications and on the Backups page in place of the
    address. Only members with the manage permission see the endpoint, bucket, region, prefix and access key ID.
    The Storage card is one line with **Details**, which opens the settings, a pending change and the actions.
  - Hub admins decide which workspaces may keep dumps in hub storage (Admin → Workspaces → Limits and access).
    It is off for new workspaces and stays on for existing ones. Without it, backups run only into the
    workspace's own bucket: a scheduled backup fails with the reason and alerts, and dumps already in hub
    storage stay restorable.
- "Dump shrank" alert when a successful dump is under half the median of the job's last 7 successful dumps; on by
  default and turned off in the job's form.
- `watchet dumps repo list` shows where each repository is, and the `dumps` commands also take a repository id.
- Migration 0020 rebuilds the backup repositories table to record where each one is stored, adds the shrink alert
  setting to backup jobs and adds the tables of workspace storage and the hub bucket.
- Four more notification channels, in workspaces and in Admin → Hub alerts (see [Alerting](docs/alerting.md)):
  - **Slack / Mattermost**, **Discord** and **Google Chat** through an incoming webhook: each alert is one message in
    the service's own layout, colored by severity, with an "Open in Watchet" link. The webhook URL is stored
    encrypted and shown only as its host. Discord and Google Chat take only their own webhook addresses, and alert
    text never mentions anyone.
  - **Pushover**: push notifications to phones and computers, the priority following the severity. Optional
    emergency priority for critical alerts repeats every 30 seconds to 10 minutes, for up to 3 hours, until someone
    confirms it in the Pushover app or the incident resolves. A message Pushover refuses, or one over its monthly
    limit, fails at once with Pushover's reason.
- Telegram alerts about an open incident sent through the hub's own bot carry **Acknowledge** and **1 h**, **8 h**
  and **24 h** mute buttons that anyone in the chat can press. The message gets a line with the result and who
  pressed, the incident shows who acknowledged it, and the audit log names Telegram as the actor. A forwarded copy
  does nothing, and a press after the incident resolved removes the buttons. See
  [Buttons in Telegram](docs/alerting.md#buttons-in-telegram).
- Migration 0021 adds the new channel types, the ID of each sent message, who acknowledged an incident from
  Telegram and a table of handled button presses.
- Migration 0022 adds the bucket name (a saved bucket takes its bucket's name) and the per-workspace hub storage
  setting, on for the workspaces that exist.
- When a mute ends and an incident that began during it is still open, its alert is sent within a minute; the same for
  a severity that rose during the mute. Before, such an incident was never announced.
- Changing or removing the SMTP settings or the hub's Telegram bot, and changing the network check targets, ask for the
  password, and for a code with two-factor sign-in on. The hub audit log shows the old and the new mail server and
  targets. Inviting someone to a workspace, changing a member's role or permissions and a hub admin joining a
  workspace also ask for a code.
- The access key of a workspace's own backup bucket can be replaced without a new approval or the 24-hour wait. A
  storage change that cannot be applied shows the reason on the Backups page and in Admin → Backup storage and alerts
  once. When the old storage cannot be read for 24 hours, the change applies anyway, and the servers it names need
  `sudo watchet-agent backup setup` again.
- A backup file on the hub's disk counts at least 4 KiB toward the workspace's backup storage (about 11 KiB more per
  kept backup), and the hub refuses backup uploads and alerts when fewer than 10% of the disk's inodes are free.
- Removing a workspace member lists the notification channels they added and offers to turn them off too.
- Error tracking: select several issues in the list and delete them at once, for example after a flood of junk.
- Lowering how long history or how many hub backups are kept, and turning off a workspace's two-factor requirement, ask
  for the password and the code; changing the hub's addresses asks for the code too. Rotating the agent token of a
  server with backups sends the "Backup read access" notice.
- An account takes at most 20 wrong app codes an hour at sign-in, from all addresses together; a recovery code still
  works.
- Receivers that do not answer delay only the alerts of their own workspace. Alerts about one object use at most half
  of the workspace's daily emails and half of a channel's 20 messages a minute, and a tenth of the hub's daily emails is
  kept for alerts about the hub.
- Required notices, such as a hub admin joining a workspace, always go to the default channels too, and stay on the
  overview until a channel delivers them.
- The brake on large backup cleanups looks at the last four weeks, not at one maintenance. Maintenance can now clean a
  workspace that is at its storage limit, and the Backups page warns when deletion in a bucket without versioning is
  final.
- A server whose clock is so wrong that the hub cannot use its metrics says so in the list and on its page.
- With several workspaces, one uses at most half of the site check workers. A domain's last known expiry date opens
  the alert while registry lookups fail.
- The ping log of a heartbeat keeps at most 10,000 pings. After a hub restart a missed heartbeat is reported after its
  grace or one hour, whichever is shorter.
- Migration 0023 adds the reason a storage change failed and the repositories that wait for a new setup; 0024 the
  alert a mute held back; 0025 when an incident reached a channel and the object of each email; 0026 the size of
  repositories at their last maintenances; 0027 who added a channel; 0028 the alert an issue still waits to send.
- Security: a monitored site, a webhook receiver or a bucket can no longer exhaust the hub's memory with its answer:
  response headers are read up to 64 KiB, and the answers of S3-compatible storage within strict limits.
- Security: only members who may edit sites see the request body of a site check; agent connections that have not sent
  their hello are limited; refused sign-in attempts no longer push other clients out of the limits.
- Security: after a hub backup is restored, a pending retention reduction is dropped and an approved move of backup
  storage needs a new approval, so that neither takes effect at once.
- Fixed: a failed lookup of the hub's own name marked public sites as down for up to five minutes. The hub now keeps the
  addresses it knew, retries within seconds and does not count checks it could not make.
- Fixed: an open delete, edit or role dialog could switch to another object when the list refreshed, and Confirm then
  acted on that one.
- Fixed: a mistake in `databases.yaml`, or a file the agent cannot read, made the hub treat the server's databases as
  removed after an agent restart, and their backups stopped without an alert. Update the agents to get this.
- Fixed: a server with a mount larger than 1 PiB, such as AWS EFS, lost its metrics and disk alerts. That mount is now
  left out; installed agents need no update.
- Fixed: `backup restore` could leave an old `watchet.db-wal` beside the restored database, which damaged it or brought
  the old data back. The file is now kept as `pre-restore-*.db-wal`.
- Fixed: the install guide's way back to an older version did not work: restore the backup with the newer image first,
  then change the tag.
- Fixed: a channel that heard about a problem only from a reminder, an escalation or a "More alerts" message now gets
  the recovery too. A removed container or an unmounted disk closes its alert instead of being reported as recovered.
- Fixed: a full disk or a busy database made the hub send the same alert again and again, and reminders piled up while
  the hub was offline.
- Fixed: an error first seen in staging or below the lowest alerting level never alerted later in production. It now
  alerts when it first reaches an alerting environment and level.
- Fixed: numeric user IDs in error events are kept and counted, large error events no longer take seconds of the hub's
  CPU, and a bulk action applies to more than 100 selected issues.
- Fixed: an emptied threshold in an alert rule was saved as 0, which silently turned the alert off, and clicking into a
  stored header value of a site or a webhook erased it on save.
- Fixed: a cron heartbeat reported a missed run when the autumn clock change repeats an hour, or when the job pinged up
  to a minute early.
- Fixed: a corrected site URL is checked as soon as the running check of the old one ends.
- Fixed: a server that samples less often than it sends went offline after a short connection loss, and "Update agent"
  did nothing after an agent was restored to an older version.
- Fixed: resuming a suspended workspace reported the backups of the pause as missed. Space freed with
  `watchet dumps repo purge` now counts within an hour, and "Create now" for a hub backup no longer fails on a large
  database.
- Fixed in the agent: dumps lost to "agent busy" on a server with many databases, a container that was down when the
  agent started, SQLite databases in WAL mode that no application has open, and passwords that `backup setup --rotate`
  and `--existing-user` did not write to the files existing entries use. Update the agents to get this.
- Fixed: Copy buttons inside dialogs (recovery codes, invite links, restore and agent update commands) copied
  nothing on a hub opened over plain HTTP.
- Fixed: the install guide's `backup create` command lacked the `--out` file it needs, so it printed only the
  usage.
- Fixed: with 90 days chosen, the daily uptime bars in the sites list ran over the uptime and response columns.
- Fixed: on a narrow screen the buttons in the header of a site, heartbeat, server, incident or issue page ran off
  the screen; they now wrap under the title.
- Fixed: on a narrow screen the admin tabs made the page wider than the screen, and the cards of Admin → System
  cut their values off; the tabs now wrap and the cards stack.

## v0.2.1

- Install the hub with one command: `curl -fsSL https://github.com/watchet-dev/watchet/releases/latest/download/install-hub.sh | sh`
  asks for the directory, a domain (HTTPS through Caddy) or an address in a private network (plain http, the port
  published on that address only; with Tailscale's MagicDNS also the machine's `*.ts.net` name) and the first
  admin, checks the machine, starts the hub of its release and prints the password. Each release publishes the
  script next to the agents. See the [install guide](docs/install.md).
- The install guide creates `data/` with mode 700, since with a umask of 002 the hub refused a data directory its
  group could write, and publishes the port of a hub without a domain on its private address only, since Docker's
  published ports bypass host firewalls such as ufw.
- `make prod` runs the hub image of the newest release from ghcr.io instead of building `main` on the machine;
  `PROD_VERSION` picks another release.
- Update `golang.org/x/crypto` to v0.62.0 (and `golang.org/x/sys` to v0.51.0), which closes the advisories GitHub
  reports against its `ssh` packages. watchet uses only `argon2` from it and was not affected; the module now
  needs Go 1.26.
- Backups show their schedule in UTC, the zone the hub runs them in, with your local time next to it, and the
  repository facts show the weekly maintenance slot (Sundays 04:00 UTC). A backup schedule with no run within a
  year is refused.
- A hub backup of a database larger than a restore accepts (10 GiB) fails at once and keeps the older backups
  instead of writing an archive that cannot be restored. A hub backup schedule with no run within a year is refused.
- A heartbeat that misses its deadline after a hub restart goes down on time even when more than a thousand
  heartbeats with a longer grace are overdue as well.
- Telegram notifications due right after a hub restart go out with the hub bot's saved token, and after the bot's
  token changes the updates still queued from the old bot are dropped. When a group becomes a supergroup, a linked
  chat whose settings cannot be read shows an error asking to connect it again instead of being left behind
  silently.
- An SSL alert closed because its host was linked to a site says "Linked to a site".
- Error events keep integers above 2^53 in their extra and breadcrumb data exactly (in Chrome 114, Firefox 135,
  Safari 18.4 and later), and a `handled` value that is not true or false is ignored.
- Disabling a user who is already disabled changes nothing: no second audit entry, no notice, no sessions signed
  out.
- The rate limit metrics also report the limits on running backups, repository maintenance, backup tokens and
  heartbeat pings.
- Accepting an invite to a new workspace with its address left empty opens the new workspace.
- A command that cannot be redelivered to an agent no longer holds back the commands after it, a settings change
  made while an agent connects reaches it, and a server no longer stays marked connected when the close of an older
  connection is recorded late.
- A workspace a hub admin creates opens with the admin as its owner instead of "No access", and a workspace created
  or renamed in Admin shows in the workspace switcher without a reload.
- The hub serves its web interface compressed with brotli or gzip, so the sign-in page and the app open faster over
  a slow connection.
- The agent install command colors its warnings, errors and success line on a terminal and sets the success line
  apart from systemd's output.
- A domain whose WHOIS answer has an expiry date the hub cannot read counts as a failed lookup instead of a domain
  without expiry, and lookups through IANA wait 15 s between queries like the others.
- The agent sends a finished command's result again when writing it to disk failed, drops the metric samples it
  discarded after the clock stepped back, and applies a change to its backup sources made while it starts.
- Security fixes:
  - Throttle sign-in and password confirmation more tightly: every password check counts, right or wrong, an attempt
    dropped while it waits in the sign-in delay still counts as a failure, and IPv6 clients of one /48 share one
    budget of failed sign-ins. Nobody can keep the owner from signing in for free or keep the hub's password hashing
    busy for everyone else.
  - Always refuse the cloud metadata endpoints outside link-local (Google, Alibaba, Oracle, Akamai, Scaleway and
    Azure's WireServer), also for workspaces allowed to reach private targets.
  - `/api/watchet/health` shows the version and the components' errors only to a signed-in hub admin; everyone
    else sees only whether the hub is healthy.

## v0.2.0

- Rewrite the guides around the UI, with a [configuration reference](docs/configuration.md) of every hub and agent
  setting, Telegram setup, first steps and troubleshooting after the install. Building from a checkout moves to
  CONTRIBUTING.md and the hub's internals to [docs/dev](docs/dev/README.md).
- Connect a Telegram chat or group to alerts without a bot of your own: the hub admin sets the hub's bot token in
  Admin → Settings, and anyone who manages channels opens a link to the bot and presses Start. Each hub needs a
  bot of its own; a conflict shows in Admin → Settings and System. See [Telegram channels](docs/alerting.md).
- Every notification channel has a language (English or Russian) and a time zone, by default those of the person
  who adds it. Alert messages are shorter, say what happened, why and since when in that language and zone, and
  the test notification, the summary of collapsed alerts and known delivery errors are translated too.
- A chat that blocked the bot or removed it from the group fails the delivery at once instead of retrying.
- Heartbeat monitors for cron jobs, queue workers and backup scripts: a job calls its heartbeat's URL on every
  run (`/ping/<token>`, plus `/start` and `/fail`), and a missed, unfinished or failed run opens a `heartbeat_down`
  incident that the next success resolves. Each heartbeat has a period or a cron schedule with a time zone, a
  grace, uptime, a ping log, pause and mute. A new `heartbeats.manage` permission, granted to everyone who manages
  sites, controls them; the workspace quota `heartbeats` defaults to 20. See the
  [heartbeats guide](docs/heartbeats.md).
- Show the times in a site's incident table in the account's time zone, as their tooltips do, instead of the
  browser's.
- Add TCP port and ping checks to Sites: a TCP check connects to `host:port` and closes the connection at once
  (databases, mail, SSH), a ping check sends three ICMP echo requests (routers, NAS, VPN gateways). They share the
  list, history, incidents, thresholds and the site limit with HTTP checks, and ping needs neither root nor
  `CAP_NET_RAW`. See [TCP and ping checks](docs/sites.md#tcp-and-ping-checks).
- Security fixes:
  - Without the workspace's private targets setting, checks of every type and certificate hosts also refuse the
    reserved and documentation ranges and IPv4-translated IPv6 addresses; the broadcast address of each of the
    hub's subnets is refused always.
  - Adding and editing sites and certificate hosts is limited to 10 a minute per person and workspace, with a
    burst of 20.
- A short Docker hiccup no longer shows every container of a server as down: the agent waits 4 s for the container
  list instead of 2 s, and the hub counts running containers as down only once Docker has been unavailable for the
  `container_down` delay.
- A failed backup maintenance or check alert now says why, and the repository card shows the agent's error and the
  end of the restic log. A developer can resolve these alerts by hand, after entering their password, when the
  server will not run maintenance again.
- Get an alert before a domain's registration lapses. Certificate targets look up their registered domain once a
  day, over RDAP or, for zones without it, WHOIS; `domain_expiry` warns 30 days ahead and turns critical 7 days
  ahead (the `domain_warn_d` and `domain_crit_d` settings). It is on for sites with a certificate check and for
  standalone hosts, existing ones included; the SSL list and the site page show the date or why there is none
  (.de and .eu registries publish no date). See [Domain expiry](docs/sites.md#domain-expiry).
- The hub now connects out to `data.iana.org` and registry RDAP servers over HTTPS, and to `whois.iana.org` and
  registry WHOIS servers on TCP port 43, for the domain expiry lookups.

## v0.1.1

- Security fixes:
  - Login and confirmation attempts are reserved before the password hash runs and charged once it has run, so
    parallel wrong passwords, or a client that disconnects mid-hash, no longer get past the rate limit.
  - A restricted workspace can no longer reach private IPv4 hosts through an IPv4 address embedded in IPv6
    (NAT64, 6to4, Teredo, IPv4-compatible).
  - The agent installer spends the enrollment code before it downloads anything, so another local user can no
    longer read the code from the process list and enroll first. The hub refuses a code sent from another origin
    before spending it, and the script runs only once it is fully downloaded.
  - `backup setup` for SQLite pins its permission changes to the file it checked, so a symlink swapped in or a
    hard link to an outside file is refused. It quotes values taken from dotenv files, joins the agent only to
    allowed groups (others need their name typed), and refuses privileged groups instead of every system group,
    so `www-data` works again.
  - Error ingest bounds JSON normalization and how long a slow request may hold an ingest slot. Values of
    notification channels are masked only in that channel's errors, no longer in every log, audit row and
    response of the hub.
  - One agent can no longer store samples more often than its interval or an unbounded number of mounts.
- Fix a healthy server shown offline after its clock stepped back, and one metrics sample lost on most agent
  restarts.
- Write the pre-migration snapshot atomically: a crash while writing it no longer leaves a partial file that the
  next start takes as the rollback point.
- Keep backup runs of open slots when old runs are pruned, so a slot is not claimed twice and no false
  missed-backup alert opens.
- The agent installer accepts every machine URL the hub issues, tells you to rerun it without `--enroll` when a
  step after enrollment fails, and uses `--ca-file` for enrollment and restic too, not only the WebSocket link.
  It prints one line once the agent runs, instead of the systemd status; a service that does not start shows
  the status and fails the install.
- Uninstall keeps restic on the host and removes the backup secrets; backups are on only after `--backup`, so a
  plain reinstall does not turn them back on. An agent that cannot read its secrets folder runs without backups
  instead of exiting.
- Disabling a workspace owner from the CLI now sends the owner-changed notice, and editing a site's path no
  longer recreates its certificate check.

## v0.1.0

The first release.

- Sites: HTTP and HTTPS monitors with status and keyword checks, confirm retries, uptime and response-time
  history, and TLS certificate monitoring. See [Sites](docs/sites.md).
- Servers: a Linux agent with one-time enrollment and token rotation sends host and Docker metrics over a
  WebSocket link; live and historical views; alerts on offline servers, resource thresholds and stopped
  containers. See [Servers](docs/servers.md) and the [agent guide](docs/agent.md).
- Error tracking: Sentry-compatible ingest for Laravel and browser errors, grouping into issues, alerts on new
  issues and regressions. See [Error tracking](docs/errors.md).
- Database backups: encrypted dumps by the agent with restic, schedules, retention, archive and point-in-time
  read tokens. See [Database backups](docs/backups.md).
- Alerting: incidents with deduplication, escalation and recovery, rules per kind and per object, Telegram
  channels with an at-least-once outbox, notification history, hub health alerts, and an Incidents page with
  filters and acknowledgement. See [Alerting](docs/alerting.md).
- Workspaces with an owner, developers and observers, per-member permissions, invites bound to an email and an
  audit log; hub settings, health checks and scheduled self-backups.
- Workspace requests to private, metadata and hub addresses are refused unless a hub admin allows private
  targets for the workspace. The hub checks its own internet access and pauses delivery while offline.
- Old incidents, notifications and audit rows are pruned hourly; deleted workspaces are purged after 7 days.
- Releases from version tags: the agents, their install script and `SHA256SUMS` as a GitHub release, the hub
  image as `ghcr.io/watchet-dev/watchet-hub`. The hub installs and updates agents from the release of its
  version. See [Install and operate the hub](docs/install.md).
- The hub serves the license texts of everything it contains at `/licenses.txt`; `watchet-agent licenses`
  prints those of the agent.
