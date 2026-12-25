# Backlog

Work the existing features still need: bugs, gaps, tests, performance and cleanup. New features are in
[roadmap.md](roadmap.md).

## Bugs

- [ ] **A failed /me refresh signs the user out**: `auth.load` (`web/src/lib/stores/auth.svelte.ts`) clears `me` on
      any error, so a network error or a 500 in the /me reload after a create, a rename, an ownership transfer or
      "Add me as a member" sends a signed-in user to /login. Clear it only on a 401 and keep it on other errors.
- [ ] **Two config pushes for one server can arrive in reverse order**: each push builds its snapshot before it
      waits to send, so two edits close together (or during a welcome) can send the older snapshot last, and the
      agent keeps it until the next edit or reconnect. Serialize the snapshot and the send per session (S1-GW-11).
- [ ] **500 on an error project page** when the page request took very long; seen once, a reload worked. Find the
      cause in the hub logs first (timeout, cancelled context, SQLite lock).
- [ ] **Some hub error texts are not translated**: known Telegram and delivery errors are translated in the SPA
      (S9-UI-4), but a Telegram description the hub does not know (a 400 other than "chat not found") and the
      hub's validation messages without a catalog code still show in English.
- [ ] **Russian notices leave a bucket's name in English**: `target` (`internal/hub/alerttext/reasons.go`) knows
      `bucket <name> at <endpoint>`, but `targetName` (`internal/hub/backups/targets.go`) sends `bucket "<name>"`, so a
      reason about a workspace's own bucket reads half in English.
- [ ] **Some hub log lines ignore `WATCHET_LOG_FORMAT`**: `internal/hub/backups` and `internal/hub/hostmetrics` log
      through the `slog` default, which the hub never sets, so their lines come as plain text without the redaction of
      the hub's own handler. Set the default in the hub as the agent does.
- [ ] **A channel row keeps its old status after Send test**: the list is not reloaded, so a failed test still
      shows "Delivered" (or "Not used") until the page is reloaded; refresh the row after a test.
- [ ] **Audit log shows raw codes**: the Action column shows `channel.create`, `workspace.limits`; Details shows
      the raw field JSON (workspace and hub audit).
- [ ] **`/admin` opens the 404 page**: only its subpages exist; redirect it to `/admin/workspaces`.
- [ ] **The workspace overview keeps the tab title of the previous page**: `routes/(app)/w/[slug]/+page.svelte`
      sets no `<title>`, so after moving to it inside the app the tab still reads, for example, "Create a
      workspace · Watchet".
- [ ] **"Change ignore" opens an empty form**: on an ignored issue the custom dialog keeps the title "Ignore this
      issue" and does not show the current time or count.
- [ ] **Custom range mixes time zones** on the server page: the inputs are in browser time, the label after
      applying is in the account time zone, so the two differ for a user whose zones differ.
- [ ] **A site check can start right after its workspace is suspended**: `internal/hub/sites/runs.go` can start a
      scheduled probe in the sub-millisecond window between the suspend commit and the key removal; read the
      workspace status in the pre-probe query.
- [ ] **The Thresholds tab of a server fails to save without `alerts.manage`**: the tab shows for members with
      `servers.manage` (`ServerPage.svelte`), but saving writes alert rules, which need `alerts.manage`. Gate the
      tab on both, or let `servers.manage` write the server's own overrides.
- [ ] **A disk or temperature incident stays open when the agent stops sending that group**: an agent rolled back to a
      version without temperatures, or one whose mount list always fails, sends no such group, and only a missing entry
      inside the group resolves an incident. The last values also stay on the server page until the hub restarts.
- [ ] **`backup_missed` never fires for long schedules**: `checkJobMissed` (`internal/hub/backups/schedule.go`)
      starts after `now - missedPeriod` (7 days), which is already past a slot whose grace ends later than that, so a
      schedule with gaps over about 14 days (monthly, quarterly) is never checked.
- [ ] **A moved repository can leave its disk directory behind**: `finishMove` (`internal/hub/backups/move.go`)
      removes `restic/<server>/` after the switch to the hub bucket commits; a hub stop or a failed removal in
      between leaves the directory (a duplicate copy) for good, and the move shows an error for a repository that
      moved. Remove leftover directories of moved repositories in the move job, unless the server has a disk
      repository again.
- [ ] **A lock deleted during a move can come back in the hub bucket**: the move copies `locks/` files too; a lock
      that restic deletes while its copy is in flight reappears in the bucket, and the read-back check skips it as
      gone from the disk. restic treats it as stale later. Skip `locks/` in the copy, or copy them under the
      repository lock.
- [ ] **An apply can switch to hub storage without the frozen repository**: the un-freezing `UPDATE` in
      `switchRepository` (`internal/hub/backups/store_buckets.go`) does not check rows affected, so a frozen hub
      repository purged by the CLI between the plan and the write leaves the server without an active
      repository until its next request creates one. Check it as the freeze does, so the next run plans again.
- [ ] **Lowering the trash days stops lock extension in an Object Lock bucket**: S3 refuses to shorten a retention,
      so after `WATCHET_BACKUP_TRASH_DAYS` goes down, `extendLock` (`internal/hub/backups/hub_bucket.go`) fails at
      the first object locked past the new date, never records the repository, and objects uploaded since lose
      their lock early. Skip an object whose retention already reaches the new date (read it with HEAD), then
      record the repository.

## Mobile layout

- [ ] **Make the whole SPA work on a phone** (390 px wide and up): no page scrolls sideways, tables either fit
      or scroll inside their own box, tab strips and pickers wrap or scroll. Known breaks:
  - admin section tabs overflow every `/admin` page by about 260 px; the last tab is cut off;
  - `/ssl`: the host column collapses to zero width;
  - overview: the problems column collapses to zero width;
  - site page: the incidents table overflows the page, and at 375 px the page is 387 px wide (the response time
    table and the four stat tiles in one row);
  - issue page: its three-column grid stays on a phone, so the events chart's range picker runs to 505 px;
  - servers list: the page is about 980 px wide, stat cards are cramped, table headers overlap;
  - server page: the tab strip and the range picker do not wrap.

## Gaps in existing features

- [ ] **New backup repository after a password leak.** A key cannot be removed (the hub never deletes keys), so
      retiring a leaked repository password means starting a new repository for the server and archiving the
      old one; define the command, the UI and what happens to the retention of the old one.
- [ ] **Per-workspace ingest budgets.** Error ingest is limited per project and hub-wide; one workspace with many
      projects can still take a large share of the hub's ingest.
- [ ] **Brotli in error ingest**: accept `Content-Encoding: br` once a supported SDK sends it. It needs a
      dependency (`andybalholm/brotli`, pure Go); today `br` gets 415.
- [ ] **Signed agent releases.** An agent self-update checks the binary only against `SHA256SUMS` from the same
      GitHub release, so whoever takes over the release account can ship code that agents run as root. Sign
      `SHA256SUMS` with an Ed25519 key kept offline (not in CI secrets) and verify it against a public key built
      into the agent (`internal/agent/release`, `crypto/ed25519`).
- [ ] **Local names over plain http**: the hub, the agent and the install scripts accept `http` only for IP
      addresses, `localhost` and `*.ts.net` (`proto.PlainAllowed`), so a home hub is opened by its IP, which can
      change. Accept names that exist only inside a network (`*.local`, `*.home.arpa`, `*.internal`); older agents
      refuse such a hub URL until they are updated.
- [ ] **Hub installer misses an SD card shown as `/dev/root`**: S13-DIR-2 matches `/dev/mmcblk*` in `df`, but
      Raspberry Pi OS without an initramfs (Bullseye and older) shows the SD root as `/dev/root`; resolve it first.
- [ ] **Hub installer accepts a directory that Docker from snap cannot mount**: the Docker snap, which the Ubuntu
      Server installer offers, reaches only home directories (`/home/*`, `/root`), and users report that a bind
      mount from elsewhere, such as `/opt/watchet`, is created without an error but does not show the host
      directory, so the hub would not see the files the installer wrote there. Detect a snap Docker (`docker` is
      `/snap/bin/docker`, or the daemon's root directory is under `/var/snap/docker`) and refuse such a directory.
- [ ] **Incident reasons are in English in the SPA**: notifications word them per recipient
      (`internal/hub/alerttext`), but the incident lists of sites and heartbeats show the raw hub text, such as
      "missed: no ping by 2026-12-16 11:00 UTC", with the time in UTC.
- [ ] **A purged workspace keeps its groups, channels and alert rules**: the 7-day purge of a deleted workspace
      runs hooks for sites, servers, heartbeats, errors and backups only, so `item_groups` rows (names that may be
      client names), notification channels and alert rules stay. Add purge hooks for them.
- [ ] **Leaving a page drops unsaved input**: a dialog or drawer asks before its form closes with unsaved input,
      but browser back, a reload or closing the tab drop it without a word, and so do the forms on pages (Admin →
      Settings, workspace settings) when a link leads elsewhere. Ask there too (`beforeNavigate` and
      `beforeunload`).
- [ ] **A picture in uptime reports**: send the table or the uptime bars as an image, so a report reads at a glance.
      Only Telegram and email can show one; the other channels keep the text. It needs drawing code in the hub, a font
      with Cyrillic and probably a new dependency (`golang.org/x/image`), which the owner has to approve first.
- [ ] **A status page on the client's own domain**: `status.shop.example` opens a page of the workspace instead of
      `/status/…` on the hub's address. The workspace proves the domain with a DNS record; the hub picks the page by the
      `Host` header and serves nothing else there, no sign-in and no API of the app. The open part is TLS: the proxy in
      front of the hub needs a certificate for each such name (with Caddy, on-demand TLS that asks the hub whether it
      knows the name), so [install.md](install.md) and the installer change too.

- [ ] **Later: dumps checked from outside the server.** Only the agent of a server checks its repository, so nobody
      notices when a server that was taken over reports good checks of spoiled dumps. The docs name `restic check` from
      another machine; few people will run it, so find a way that needs no work from them, or drop the item.

## Tests

- [ ] `internal/hub/sites/api/read_test.go`: the read-route test for `S2-API-7`…`11` checks only status 200; seed
      distinct rows and assert values and order.
- [ ] `internal/agent/cmd/runner_test.go`: `TestS1_AGT_11_RetryFailedJournalWrite` checks `running` and `slots`
      right after the result arrives, but the slot is released just after, outside the lock; wait for it as
      `TestS1_AGT_10_RetryFailedSpoolWrite` does, or the test can fail at random.
- [ ] **The database packages run close to their test time limit in CI**: every test of `internal/hub/hostmetrics` and
      `internal/hub/errtrack` runs all migrations on a new database, about ten seconds under the race detector, and
      each new migration adds to it. Copy a database migrated once, as `internal/hub/apptest/template.go` does.

## Performance

Measure and discuss before optimizing.

- [ ] `internal/hub/httpx/access.go` `authorize` authenticates on public SPA routes outside `/api/`: an
      undeadlined session read and an idle-session extension per static asset. Skip `Authenticate` there, or
      deadline every DB-reading route.
- [ ] `internal/hub/sites/read.go` SSL list: filters by state in memory and reads linked sites per row; filter and
      page in the store and read the page's links in one query.
- [ ] `internal/hub/sites/runs.go`: a check holds its worker until the result batch flushes (up to 1 s), so 8
      workers start about 8 checks a second. Creating many SSL targets at once queues their first checks for
      seconds (60 targets: about 7 s on a Raspberry Pi). Release the worker once the result is queued; retries and
      check-now still need the committed outcome.
- [ ] `internal/hub/backups/hub_bucket.go` `extendLock` sets the retention of a repository's objects one request
      at a time and records the repository only when all are done: a repository too large for the job's 50 minutes
      starts over every hour, and the locks of its live objects lapse. Record progress, or allow a longer run.

## Code cleanup

None of it changes behavior.

- [ ] **"Link inside the site" check exists three times**: one helper for the same rule.
- [ ] **Incident types are declared more than once** (`api/types/servers.ts`, `sites.ts` and the incidents
      types): one shared type.
- [ ] **Components over 150 lines**: `/sites`, `/ssl` and `admin/workspaces` pages, sites/[id] page,
      `MembersTab.svelte`, `JobEditSheet.svelte`; split them.
- [ ] **The mute handler is written twice**: one shared handler.
- [ ] **`Paged` lives in `components/backups/`** (`paged.svelte.ts`, and `mergeHead` in `head.ts`) but now serves
      incidents, commands and checks too: move them to a common place.
- [ ] **Test fixtures still use the old `/w/<x>/members` path** in `delivery_test.go` and `engine_test.go`.
- [ ] **`/dashboard/summary` is polled three times** (the status store, the overview page and the errors page): one
      poll.
