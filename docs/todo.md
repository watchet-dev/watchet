# Backlog

Work the existing features still need: bugs, gaps, tests, performance and cleanup. New features are in
[roadmap.md](roadmap.md).

## Bugs

- [ ] **A dead first name server makes checks time out**: when the hub's machine lists two name servers and the first
      one does not answer, Go waits 5 s for it before it asks the second. The dialer's own limit
      (`internal/hub/egress/egress.go`) is 5 s too, so HTTP and certificate checks time out although names resolve.
- [ ] **A half-typed "Until" date makes a window endless**: the date field of a repeating maintenance window
      (`maintenance/WhenFields.svelte`, `form.ts`) reads as empty while it is incomplete, so the window is saved without
      an end. Refuse it, as the mute form does.
- [ ] **Times on the error pages are in the browser's zone**: `clock` (`web/src/lib/components/errors/format.ts`) does
      not use the zone of the account, as the rest of the app does.
- [ ] **The chart time axis is always English**: the server charts show "12pm" and 12/31 also in Russian and for people
      who use 24 hours; `servers/chart.ts` leaves the format to uPlot.
- [ ] **The overview hides that there are more problems**: the summary holds at most 50 open problems, and the heading
      counts these 50 without a "50+".
- [ ] **The servers card says "All 0 online"** while every server is still pending (`overview/ServersCard.svelte`).
- [ ] **An incident of an error shows an internal ID**: `IncidentRow.svelte` prints the issue's ID next to "New error"
      and "Error spike"; the reason beside it already names the error.
- [ ] **A rule is named by its code**: the name field of an alert rule shows `ssl_expiry` and the like until somebody
      renames the rule.
- [ ] **The Target column of the audit log shows `type:id`**: name the object where the hub still knows it.
- [ ] **The browser tab keeps an old title**: only a few pages set their own `<title>`, so after signing in the tab
      reads "Sign in · Watchet", and other pages keep the title of the page before.
- [ ] **Cut-off parts at 1280 px**: the Error column of `/ssl` lies outside the visible part of the table (its fixed
      widths add up to more than the card), the buttons of a pending storage change are cut, and in Russian the search
      box of the sites list shrinks to one letter (`sites/SitesToolbar.svelte`).

## Mobile layout

- [ ] **Make the whole SPA work on a phone** (390 px wide and up, as `docs/design/app.md` describes): no page scrolls
      sideways, tables either fit or scroll inside their own box, tab strips and pickers wrap or scroll. Known breaks:
  - admin section tabs overflow every `/admin` page by about 260 px; the last tab is cut off;
  - `/ssl`: the host column collapses to zero width;
  - overview: the problems column collapses to zero width;
  - site page: the incidents table overflows the page, and the four uptime cards stay in one row, so the percent sign
    leaves its card; in Russian the page is 6 px and the site form 8 px wider than the screen;
  - issue page: its three-column grid stays on a phone, so the events chart's range picker runs to 505 px; the issue
    table hides the titles;
  - settings of an error project, Overview, Sites, Heartbeats and Account: grids without breakpoints;
  - servers list: the page is about 980 px wide, stat cards are cramped, table headers overlap;
  - server page: the tiles and charts have fixed grids, the tab strip and the range picker do not wrap;
  - Backups: the four cards at the top overflow;
  - in Russian the tab row overflows on more pages than in English.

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
- [ ] **Texts from the hub are in English in the SPA**: notifications word reasons per recipient
      (`internal/hub/alerttext`), but the app shows the raw hub text with times in UTC, such as "missed: no ping by
      2026-12-16 11:00 UTC": in the incident lists, in the notices of the overview, for the hub's own incidents and the
      health card on Admin → System, and in the bucket status on Admin → Backup storage.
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

- [ ] `internal/hub/sites/api/scenarios_egresstest_test.go`: `TestS2_A5_OfflineChecksDoNotCount` failed once in CI
      (2026-12-31): its wait for "every 503 is stored as hub offline" was not reached. The cause is not known.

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
