---
version: alpha
name: watchet-app
description: >
  App (SPA) layer of the watchet design system: shell, page patterns,
  monitoring components, charts, density and responsive rules.
# Extends DESIGN.md at the repository root. Every {colors.*}, {rounded.*},
# {spacing.*} and shared {typography.*} reference resolves there.
typography:
  page-title:
    fontFamily: Manrope
    fontSize: 20px
    fontWeight: 600
    lineHeight: 28px
    letterSpacing: -0.015em
  metric-lg:
    fontFamily: Manrope
    fontSize: 28px
    fontWeight: 600
    lineHeight: 32px
    letterSpacing: -0.02em
    fontFeature: tnum
  metric-md:
    fontFamily: Manrope
    fontSize: 20px
    fontWeight: 600
    lineHeight: 24px
    letterSpacing: -0.01em
    fontFeature: tnum
  table-cell:
    fontFamily: Manrope
    fontSize: 13px
    fontWeight: 400
    lineHeight: 20px
    fontFeature: tnum
  axis:
    fontFamily: JetBrains Mono
    fontSize: 11px
    fontWeight: 400
    lineHeight: 14px
components:
  sidebar:
    backgroundColor: "{colors.canvas}"
    borderColor: "{colors.line}"
    width: 240px
    padding: 12px 8px
  nav-item:
    textColor: "{colors.text-tertiary}"
    typography: "{typography.label-md}"
    rounded: "{rounded.md}"
    height: 32px
    padding: 0 10px
  nav-item-hover:
    backgroundColor: "{colors.fill-hover}"
    textColor: "{colors.text-primary}"
  nav-item-active:
    backgroundColor: "{colors.surface-selected}"
    textColor: "{colors.text-primary}"
    iconColor: "{colors.brand-blue}"
  topbar:
    backgroundColor: "{colors.canvas}"
    borderColor: "{colors.line}"
    height: 48px
    padding: 0 24px
  table-header:
    textColor: "{colors.text-tertiary}"
    typography: "{typography.caption}"
    height: 38px
    padding: 0 14px
  table-row:
    borderColor: "{colors.border-subtle}"
    typography: "{typography.table-cell}"
    height: 54px
    padding: 0 14px
  table-row-hover:
    backgroundColor: "{colors.fill-hover}"
  table-row-selected:
    backgroundColor: "{colors.surface-selected}"
    indicator: 2px inset left {colors.brand-blue}
  stat-tile:
    backgroundColor: "{colors.surface}"
    borderColor: "{colors.border-subtle}"
    rounded: "{rounded.xl}"
    padding: 16px 20px
  segmented-control:
    backgroundColor: "{colors.canvas}"
    borderColor: "{colors.border}"
    rounded: "{rounded.md}"
    height: 28px
    padding: 2px
  segmented-item-active:
    backgroundColor: "{colors.surface-selected}"
    textColor: "{colors.text-primary}"
  tabs-item-active:
    textColor: "{colors.text-primary}"
    indicator: 2px bottom {colors.brand-blue}
  menu:
    backgroundColor: "{colors.surface-raised}"
    borderColor: "{colors.border}"
    rounded: "{rounded.lg}"
    padding: 4px
  menu-item:
    textColor: "{colors.text-secondary}"
    typography: "{typography.body-sm}"
    rounded: "{rounded.md}"
    height: 32px
    padding: 0 8px
  dialog:
    backgroundColor: "{colors.surface-raised}"
    borderColor: "{colors.border}"
    rounded: "{rounded.xl}"
    padding: 24px
    width: 480px
  toast:
    backgroundColor: "{colors.surface-raised}"
    borderColor: "{colors.border}"
    rounded: "{rounded.lg}"
    padding: 12px 16px
    width: 360px
  meter:
    backgroundColor: "{colors.track}"
    height: 4px
    rounded: "{rounded.full}"
  chart-panel:
    backgroundColor: "{colors.surface}"
    borderColor: "{colors.border-subtle}"
    rounded: "{rounded.xl}"
    padding: 16px 20px
---

# watchet app

The SPA served by the hub. Read [DESIGN.md](../../DESIGN.md) first: colors,
type families, base components and all shared tokens are there.

## Principles

- **Status first.** Every list answers "is anything broken?" before anything
  else: failed objects sort to the top, and the status column comes first.
- **Dense, not cramped.** 13 to 14px text, 32px controls, 54px table rows
  (44px was cramped), so a 20-site list still fits a laptop screen with a short scroll. Whitespace separates groups, borders separate items.
- **One color story.** Grays for structure, status colors for state, blue
  for interaction. A screen with no problems is almost colorless except for
  green status dots.
- **Numbers line up.** Tabular figures, right-aligned numeric columns, units
  in `text-tertiary` after the value.

## Layout

### Shell

```
┌──────────┬──────────────────────────────────────────────┐
│ sidebar  │ topbar 48px: breadcrumbs · search ⌘K · hub   │
│ 240px    ├──────────────────────────────────────────────┤
│ canvas   │ page header                                  │
│ │line│   │ content (padding 32px, max width per page)   │
└──────────┴──────────────────────────────────────────────┘
```

- **Sidebar** (240px, `canvas`, `line` on the right): workspace switcher on
  top, nav groups with `overline` labels, hub admin group for admins, user
  menu at the bottom. Collapsible to a 56px icon rail; the collapsed state
  shows tooltips. "Customize menu" under the sections turns them into rows
  with a drag handle and an eye; hidden sections open from "More", the last
  row, which shows their problem count while it is closed. A right click on a
  section hides or shows it.
- **Topbar** (48px, `canvas`, `line` below, sticky): breadcrumbs in
  `label-sm`, search button showing `⌘K`, the hub's own network state (a dot
  that turns `warning` while the network check fails), page-level actions.
- **Content**: `canvas` background, 32px padding (24px below 1280px, 16px on
  mobile). Lists and dashboards use the full width up to 1440px. Detail pages
  cap at 1200px. Settings forms cap at 640px.

### Page header

Title in `page-title`, optional description in `body-sm` `text-secondary`
below (4px gap), actions right-aligned on the title line (primary last). A
description that waits for data ("5 sites") keeps its line empty until then.
24px below the header before content. Detail pages put the object's status
badge right after the title and its key facts (URL, interval, last check) in
a `caption` meta line.

### Page patterns

- **List page** (sites, servers, error projects, channels): header, a filter
  row (search input 240px, status filter, segmented time range), then a
  table in a card. Counts by status sit above the table as small badges
  ("3 down · 1 degraded · 42 up"), each one a filter.
- **Detail page**: header, a row of stat tiles (3 to 4), then tabs
  (Overview, Checks, Incidents, Settings). The overview tab holds charts,
  each in its own chart panel, stacked full width.
- **Settings page**: a 200px vertical sub-nav on the left, a form column of
  640px max. Sections separated by `line`, each with a `heading-md` title and
  a `body-sm` description. Save bar at the bottom of each section; a sticky
  bar appears only when there are unsaved changes.
- **Hub admin**: same patterns. An admin who joined a client workspace sees a
  `warning` callout across the top of every page of that workspace, stating
  that the join is logged.

## Typography additions

| Token        | Size / line  | Weight | Tracking | Use                                                                            |
| ------------ | ------------ | ------ | -------- | ------------------------------------------------------------------------------ |
| `page-title` | 20 / 28      | 600    | -0.015em | Page header title                                                              |
| `metric-lg`  | 28 / 32      | 600    | -0.02em  | Stat tile value                                                                |
| `metric-md`  | 20 / 24      | 600    | -0.01em  | Secondary values, chart panel headline                                         |
| `table-cell` | 13 / 20      | 400    | 0        | Table body                                                                     |
| `axis`       | 11 / 14 mono | 400    | 0        | Chart axes (canvas text cannot use `tnum`, the mono font is tabular by nature) |

Metric units ("ms", "%", "GiB") use the same size at weight 500 in
`text-tertiary`, 2px after the number.

## Components

### Navigation

- **Nav item**: 32px, `rounded.md`, 16px icon + `label-md`, `text-tertiary`.
  Hover `fill-hover` and `text-primary`. Active: `surface-selected`,
  `text-primary`, icon in `brand-blue`. A count or a status dot sits at the
  right edge (a red dot when something in that section is down).
- **Workspace switcher**: 32px row, a 20px square avatar (`rounded.md`,
  initials, `surface-selected`), workspace name, chevron. Opens a menu.
- **Tabs**: underline style, `label-sm`, `text-tertiary`, 36px high, `line`
  under the whole row. Active: `text-primary` and a 2px `brand-blue`
  indicator.
- **Segmented control** (time ranges 1h · 24h · 7d · 30d · 90d, view
  toggles): `canvas` track with `border`, `rounded.md`, 28px; active segment
  `surface-selected`, `text-primary`; inactive `text-tertiary`.
- **Breadcrumbs**: `label-sm`, `text-tertiary` with `/` separators in
  `text-disabled`, current page `text-primary`.
- **Back arrow** (`common/BackLink.svelte`): a page under another one (a
  site, a server, a backup job, an errors project, an issue) has a 32px ghost
  arrow before its title. It goes back in the browser history when the user
  came from another page of the app; a page opened directly (a shared link, a
  reload) sends it to the parent page instead.

### Data table

- Lives inside a card with no padding; the card border is the table frame.
- Header: 38px, `caption`, `text-tertiary`, sticky, `surface` background,
  `border-subtle` below. Sortable headers show a 12px arrow on hover and when
  active.
- Rows: 54px (46px in compact density), taller when a cell holds three lines
  or more, then with 6px (2px) above and below; 14px side padding (20px at
  the table edges), `table-cell`, `border-subtle` between rows, none after
  the last. Hover `fill-hover`. Selected
  `surface-selected` with a 2px `brand-blue` inset on the left; badges in a
  selected row drop their fill.
- Columns: status first (dot or badge), then the name in `label-sm`
  `text-primary` with a `caption` `text-tertiary` line under it when needed
  (URL, host). Numeric columns right-aligned. Timestamps relative ("2m ago"),
  absolute in a tooltip.
- Row actions: ghost `sm` icon buttons, visible on row hover and on focus,
  always visible on touch screens. Overflow goes into a "..." menu.
- Whole-row click opens the detail page; inner controls stop propagation.

### Monitor row (sites, SSL)

Status dot · name and URL (`mono-sm` `text-tertiary`) · uptime bar (90
segments on desktop, 30 on tablet, hidden on mobile) · uptime % · response
time sparkline with the last value · last check. Uptime % is truncated, never
rounded up: 99.996% shows as 99.99%, and 100.00% means no downtime at all.

### Stat tile

`surface` card, 16px 20px padding. Label in `caption` `text-tertiary`, value
in `metric-lg`, optional delta in `caption` (`success` or `danger` with an
arrow, only when the direction is good or bad unambiguously), optional
sparkline at the bottom (32px). Tiles sit in a 4-column grid with 16px gaps,
2 columns on tablet, 1 on mobile.

### Charts (uPlot)

- Panel: `chart-panel` card. Header row: `heading-md` title on the left,
  current value in `metric-md` and the time-range control on the right.
  Plot height 200px (160px on mobile; 240px for the main chart of a detail
  page).
- Canvas background transparent. Horizontal grid lines only, 1px
  `chart-grid`; no vertical grid. No axis lines. Y axis on the left, 4 to 5
  ticks, `axis` font in `text-muted`, as wide as its longest label needs; X
  axis ticks at natural boundaries (hours, days).
- Series: 1.5px lines in `chart-1` to `chart-5` order; from the sixth on the
  colors repeat with a dashed line and a hollow square. Single-series charts
  add an area fill from the series color at 16% to 0% (top to bottom). No
  point markers except the hovered one (6px dot with a 2px `canvas` ring).
- Gaps in data break the line; never interpolate across missing checks or
  agent downtime. A value with a gap on both sides is a 4px dot in the series
  color.
- Thresholds: 1px dashed lines in `warning` and `danger` with a `caption`
  label at the right end. A second threshold in the same chart has its label
  at the left end.
- Incidents: full-height bands in `danger` at 8% opacity; maintenance in
  `info` at 8%.
- Cursor: 1px vertical line in `border-hover`. Hover label (owner,
  2026-12-09): one line on a level 2 surface in a 30px strip reserved above
  the plot area, so it never covers a line; it follows the cursor
  horizontally (right of it, left near the right edge). Time in `caption`
  `text-tertiary`, then per visible series an 8px color square, the name
  (2 or more series) and the value in `tnum`. A label wider than the chart
  wraps and grows upward, over the panel header.
- Legend under the plot for 2 or more series: `caption`, 8px squares,
  clicking a series toggles it.
- Empty range: the plot area shows `body-sm` `text-tertiary` "No data for
  this period" centered.

### Sparkline

1.5px line in `chart-1` (or the status color when it encodes state), 24 to
32px high, no axes, no grid, a 4px dot on the last point. Latency
sparklines share one y scale per table so rows compare honestly.

### Meter

4px track (`track`, `rounded.full`) with a fill in `chart-1`; the fill turns
`warning` and `danger` at the object's configured thresholds. Label above in
`caption` `text-tertiary`, value right in `caption` `text-primary` `tnum`.
Used for CPU, memory, disk and backup quota.

### Server card

Card with status dot and name (`heading-md`), host and OS in a `caption` meta
line, agent version and "last seen" at the right, then three meters (CPU,
memory, disk of the fullest mount) and a 24h load sparkline. Offline servers
show the last values in `text-tertiary` with a `neutral` "Offline since..."
badge.

### Incident timeline

Vertical 1px `line` with 8px dots; each event row has the time (`caption`
`tnum`, `text-tertiary`), a title in `label-sm`, and details in `body-sm`
`text-secondary`. Dot colors: opened `danger` or `warning`, resolved
`success`, notification sent `neutral`, maintenance `info`. Durations read
"Down for 14 min". The ongoing incident sits on top with a pulsing dot.

### Error issue row and stack trace

- Issue row: exception type in `label-sm` `text-primary`, message in
  `body-sm` `text-secondary` (one line, truncated), culprit in `mono-sm`
  `text-tertiary`; on the right event count (`tnum`), last and first seen,
  and a status badge (unresolved `danger`, resolved `success`, ignored
  `neutral`). New and regressed issues get a `caption` badge in `warning`.
- Stack trace: `mono-sm` in a code-block container; frames collapsed into
  "N library frames" rows, in-app frames expanded with 5 lines of context.
  Line numbers right-aligned in `text-muted`; the error line on `danger-tint`
  with a 2px `danger` inset on the left.

### Secrets and one-time values

Tokens, DSNs and restore commands show in a code block with a copy button.
A value shown only once sits under a `warning` callout ("Copy it now. It will
not be shown again."). Masked values show `••••••••` with a ghost "Show"
toggle; re-masking happens when the dialog or page closes.

### Forms

Field stack with 16px gaps, 24px between groups. Required fields are not
starred; optional ones say "(optional)" in `text-tertiary`. Validation runs on
blur and on submit; the first invalid field takes focus. The submit button
is primary `lg`, right-aligned with "Cancel" (ghost) to its left; on mobile
both go full width, primary on top.

### Dialogs

`dialog` component on `backdrop`, level 3 elevation. Widths 400px (confirm),
480px (default), 640px (forms). Title `heading-md`, description `body-sm`
`text-secondary`, footer right-aligned. A close button (ghost icon) top
right; Escape and backdrop click close it.
A dialog or drawer whose form holds unsaved input (a field differs from the
value the form opened with; the password and the authenticator code do not
count, they are cheap to retype) asks before Escape, a backdrop click, the
close button or Cancel close it: "Close the form?", "What you entered will be
lost.", with "Keep editing" (ghost) and "Close" (danger). "Close" drops the
input; "Keep editing", Escape and a click outside the question return to the
form as it was. A form left as it opened closes at once, closing stays blocked
while a request runs, and a successful submit closes without asking.
A dialog that shows a value once (recovery codes, an invite link, a webhook
secret, an install command, a restore token) has no close button in the corner
and ignores Escape and the backdrop: only its footer button closes it.
Destructive confirmations name the object, use the danger button, and ask for
the password when the action requires it; the confirm button stays disabled
until the input is valid. A dialog or drawer keeps the object it was opened
for: a poll that reorders the list, or drops the object from it, changes
neither what the dialog names nor what its button acts on.

### Toasts

Bottom right (bottom center on mobile), stacked with 8px gaps, `toast`
component with level 2 elevation, 16px status icon, `label-sm` title and
optional `body-sm` text. Success and info dismiss after 5s; errors stay until
closed. Never use a toast for something the user must act on: that is a
callout or a dialog.

### Menus and command palette

- Menu: `menu` component, level 2. Items 32px, 16px icon, `body-sm`, shortcut
  in `kbd` at the right. Hover `fill-hover` and `text-primary`. Selected item
  shows a `brand-blue` check. Destructive items use `danger` text and sit
  last, after a separator.
- Command palette (`⌘K`) **(later)**: 560px dialog at 20vh from the top, search input
  without a border, results grouped under `overline` labels, keyboard first.

### Banners

Full-width bar under the topbar, 40px, status `-tint` fill and `-edge` bottom
border, 16px icon, `body-sm`. Used for hub-wide states: network check failing
("Hub offline: alerts paused"), maintenance in progress, low disk space on
the hub. Dismissable only when the state is informational.

### Empty, loading and error states

- **Empty**: centered in the content area or card. 40px square
  (`surface-raised`, `border`, `rounded.lg`) with a 20px icon, `heading-md`
  title, `body-sm` `text-secondary` description (max 400px), then the primary
  action. First-run empties explain the next step ("Add a site to start
  checking it every minute").
- **Loading**: skeleton blocks in `fill-hover` with `rounded.sm`, shaped like
  the content; a 1.5s shimmer that turns off under reduced motion. Show
  skeletons after 100ms, not before.
- **Error**: inline callout in the failed area with a "Retry" secondary
  button; the rest of the page keeps working.

## Screens

What each screen holds, as specified when its area was built. Where the code
differs, the code is the reference. Workspace screens live under
`/w/[slug]/` (the slug never changes, so links in old alerts keep working)
and show that workspace only. Observers see them read-only: no add, edit,
delete, pause, check-now, test, restore or command controls. Every write
control checks the member's permission keys from `/me`.

Common rules: skeletons after 100 ms; an error alert with Retry; 401 goes to
`/login?next=`; an unknown route shows a "Not found" card. A dangerous action
opens the confirm-password dialog and retries with the token. Lists poll
every 15 s while the tab is visible, at once on focus and after a write.
Items marked **(later)** are not built.

### Sign-in and invites

- **`/login`**: card with email, password and "Sign in"; inline errors for
  invalid credentials, `429` "Too many attempts, retry in Ns" and network
  errors with Retry; success goes to `?next=` (same-origin path only) or `/`.
  An account with two-factor sign-in then gets a code step that also takes a
  recovery code, with "Back" to the password; an expired ticket returns to
  the password, and while app codes are refused a recovery code can still be
  sent. No sign-up.
- **`/invite#<token>`**: loading; invalid or expired shows a message;
  otherwise the workspace, role, inviter and invited email, with texts per
  invite kind (name and slug fields for a new-workspace invite). Signed out:
  name and password twice create the account with the invited email (409:
  "You already have an account, sign in to accept"). Signed in with the
  invited email: "Join". Signed in as someone else: "This invite is for
  <email>". Then `/w/<slug>`.

### Overview

- **`/`**: the last used workspace, or a picker; an admin with no workspace
  yet sees "Create workspace".
- **`/w/[slug]`**: tiles from the registry (Sites: up, down, paused, colored
  by the worst state with icon and text; SSL: expiring, expired, invalid;
  Servers; Errors; Backups), "Problems now" (critical first, duration
  ticking; empty: "All systems operational"), a compact sites table (status,
  name, 24 h uptime, 24 h latency sparkline), recent notifications with
  delivery ✓/✗, and a first-run checklist while the workspace is empty. A
  suspended workspace shows a banner. A non-member gets the "No access" card;
  an admin sees "Add me as a member", confirmed and logged. In a workspace
  that requires two-factor sign-in, a member or admin without it sees only
  the "Turn on two-factor sign-in" card, which links to `/account`.

### Sites and SSL

Lists poll every 15 s, `/sites/[id]` every 5 s for the last checks,
sparklines every 60 s. SSL is a tab of Sites, not its own nav item.

- **`/sites`**: table with status dot, name, URL, last check, latency, 24 h
  uptime, sparkline, interval and actions (Check now, pause or resume, edit,
  delete with confirm). Filters by status and search; sort by name or status;
  `?status=down` works; bulk actions **(later)**; a card list on mobile.
- **Add or edit site** (sheet): the site fields with their defaults; interval
  30 s, 1, 2, 5, 10, 30 min or 1 h; the expected status checked against its
  grammar; headers as key and value (secret values masked); a body only for
  POST; tags; mute until. "Test now" shows status, latency, the keyword result
  or the egress error. Field errors from 400 inline, quota errors as an alert.
- **`/sites/[id]`**: header with name, link, status badge, since, Check now,
  Pause, Edit, Delete and Mute, and an SSL chip in the meta line (days left,
  colored by state, details in a tooltip) followed by a domain chip (days
  left of the registration or its state), both linking to `/ssl`; 90-day uptime
  bars with tooltips; a latency chart with ranges 1 h, 24 h, 7 d, 30 d and
  90 d and down periods as red bands; incidents (start, end, duration,
  reason, ack); the last 50 checks. States: loading skeleton, "waiting for
  first check", paused banner.
- **`/ssl`**: host with its sites and, when there is one, the error below;
  issuer; days left (red at the critical threshold, amber at the warning one)
  with the date below; chain and hostname OK; domain expiry (days left, or
  unknown, skipped, error with the reason in a tooltip); last checked; the row
  actions, always visible. The table fits a 1280 px window; sorted by days left.
  Actions: Recheck, Add host (host:port, enabled, domain check, mute), edit,
  delete (standalone targets only).

### Servers

- **`/servers`**: a card grid (one column on mobile, two or three on
  desktop): name and hostname, status dot, uptime, OS, agent version with an
  "outdated" badge, CPU, RAM and worst-disk bars, load 1, a 1 h CPU
  sparkline. Offline cards are greyed with "last seen". Polled every 15 s.
- **Add server** (sheet): name and tags, then the install command with Copy;
  tabs Linux (systemd) and manual binary; a Docker checkbox that adds
  `--docker` with the root-equivalent warning; a mount filter. "Waiting for
  agent…" turns into "Connected ✓" on the first accepted sample (polled
  every 3 s). A Docker install tab **(later)**.
- **`/servers/[id]`**: header with name, connection, platform, agent version
  and host info; Rotate token (confirm, shows the new command), Delete
  (confirm), recent commands; a never-connected server shows the install
  card. Range picker 1 h, 24 h, 7 d, 30 d, 1 y in the local time zone, auto
  refresh every 30 s, live mode on the 1 h range (samples every 5 s). Charts
  with a shared cursor: CPU (average and max band), memory (used, cached,
  swap), load 1/5/15, network rx/tx, disk I/O, temperature (one line per
  device, only on a server with sensors), fan speed (likewise); a disks list (bar, used and
  total, growth per day from the 7-day slope, sparkline); containers (name,
  image, state, CPU, memory; a drawer with the history of one). Offline: "No data
  since HH:MM" with the history still shown. A clock so wrong that the hub
  discards the samples: a warning banner with how far it is ahead or behind,
  and the same reason in the list. A Thresholds tab with toggles and
  values per kind, saved as rule overrides. A backups card with the restic
  version, the number of sources and the password status.

### Errors

- **`/errors`**: project cards with name, platform icon, open issues, 24 h
  sparkline with the number of events, and last event; actions add, edit,
  show DSN, rotate key (confirm), delete (confirm). The empty state links to
  "Create an error project".
- **Add project**: name, platform (Laravel/PHP, JS browser, Node, Python, Go,
  other), allowed origins, rate limit. After saving: the DSN with Copy, tabbed
  snippets with the platform preselected, and "Send test event" confirmed by
  polling. Laravel: `composer require sentry/sentry-laravel` and
  `SENTRY_LARAVEL_DSN=<dsn>` in `.env`. JS: `npm i @sentry/browser` and
  `Sentry.init({ dsn: "<dsn>" })`. Node.js, Python and Go snippets.
- **`/errors/[projectId]`**: tabs Issues and Settings. Issues: level badge,
  title, culprit, events, users, first and last seen, 24 h sparkline, status;
  filters for status (unresolved by default), level, environment, release and
  search; bulk resolve, ignore, unresolve and delete (asks first); a "N new
  issues, show" pill while polling.
  Settings: DSN and snippets, allowed origins, rate limit, scrubbing toggles,
  retention, alert toggles, storage usage.
- **`/errors/issues/[id]`**: header with level, status, events, users, first
  and last seen, release, environment, Resolve, Ignore (forever, 1 h, 24 h,
  next 100 events), Resolve in next release, Copy link and a 24 h histogram.
  Event pager (previous, next, latest, oldest; `?event=` in the URL). Stack
  trace with in-app frames expanded and library frames collapsed, context
  lines in mono, chained exceptions stacked, an "app only" toggle and raw
  JSON (lazy, copy). Breadcrumbs, context (request, user, browser, OS,
  runtime), tag chips and tag distribution (release, environment, browser).

### Backups

The hub storage card is on `/admin/settings`.

- **`/backups`**: grouped by server. Per server a repository card: size,
  trash, budget used, last maintenance and check, Run maintenance now, the
  failed last maintenance with its error, log tail and "Resolve by hand"
  (password dialog) while its incidents are open, "Large cleanup held" with
  Allow (a dialog explains why it was held) after a mass delete, and
  "Repository password not confirmed as saved" with
  `sudo watchet-agent backup password --confirm` until the agent reports it.
  Per source: name, type icon, Docker badge, schedule in words, next run, last
  status and age, last dump size, snapshot count, enabled toggle; actions Run
  now and Edit (schedule presets and cron with the next 3 runs, retention,
  timeout). A source in `error` shows red text; one gone from the server
  shows "removed on server". An empty server shows the
  `sudo watchet-agent backup setup` command with Copy, what it does, and a
  link to the manual `databases.yaml` fallback. Above the list the Storage
  card: where new dumps go, a pending change, and warnings for its last failed
  try (members who manage backups), for the servers that need setup again (with
  the command) and for hub storage turned off. "Details" is a side sheet with
  the bucket (with a warning that deletion is final when it has no versioning)
  or the SFTP server (with its fingerprint and free space), the change with
  Cancel, and the forms "Use own bucket", "Use SFTP server", "Use hub storage"
  and "Replace key" or "Change sign-in". An SFTP server that fails or is almost
  full has a warning under the card; a changed host key adds "Review the new
  key", which shows the old and the new fingerprint.
- **`/backups/[jobId]`**: Runs (status, trigger, start, duration, size, error
  with a log tail drawer) and Snapshots (time, size, short id, Restore).
  Restore asks for the account password, then shows a read token valid for
  1 h and the commands to run on any machine with restic 0.17 or newer and
  HTTPS access to the hub, in bash/zsh and PowerShell tabs with a link to
  restic's install page, followed by the database step (`pg_restore`,
  `mysql`, or copying the SQLite file with a stop-the-app note) and the line
  "watchet does not have your repository password; if it is lost, these
  backups cannot be read". The token is not bound to an IP or device; without
  the repository password it reads only ciphertext.

  ```bash
  export RESTIC_REPOSITORY=rest:https://<machine host>/api/watchet/restic/<serverId>/
  export RESTIC_REST_USERNAME=read-<tokenId> RESTIC_REST_PASSWORD=<token>
  restic --no-lock dump <short_id> /<file> > <file>   # asks for the repository password
  ```

  ```powershell
  $env:RESTIC_REPOSITORY = "rest:https://<machine host>/api/watchet/restic/<serverId>/"
  $env:RESTIC_REST_USERNAME = "read-<tokenId>"; $env:RESTIC_REST_PASSWORD = "<token>"
  restic --no-lock dump <short_id> /<file> --target <file>   # writes the file directly, no byte-changing redirect
  ```

### Maintenance

- **`/w/[slug]/maintenance`**: "Running now" (name, what it covers, "until
  14:30" badge, End now with a confirmation), "Planned" (name, schedule in
  words with its time zone, next start, length, what it covers, Edit and
  Delete) and "Past" (name, start, end, length; 20 at a time). Actions Start
  now and Plan a window, only with `maintenance.manage`. Polled every 15 s.
- **Plan or edit a window** (sheet): name, repeat, start and time zone (the
  user's by default), weekdays for a weekly one, length in hours and minutes,
  last date, and what it covers: the whole workspace, or groups, sites,
  servers and heartbeats picked from a searchable list. **Start now** (sheet)
  asks only for the name, the minutes (15 min to 4 h as buttons) and what it
  covers.
- The pages of a covered site, server and heartbeat show a "Maintenance until
  14:30" badge next to the status.

### Status pages

- **`/w/[slug]/status-pages`**: a card per page: title, On or Off badge,
  address with a copy button, Open (while it is on), Edit and Delete, then
  its objects with the names visitors read. Add a page is disabled at the
  workspace's limit, with the reason under the list. Actions only with
  `status.manage`. Polled every 30 s.
- **Page form** (sheet): on, title, name in the address after the page's code
  (`…` until the hub makes one), objects, text under the title, language
  (at first the one of the visitor's browser), time zone, incidents, search
  engines. Objects are added from a searchable
  list; each has a public name, "Visitors read: …", move up, move down and
  remove, and a server its values (CPU, memory, disk).
- **`/status/[code]/[[name]]`** (public, no app shell, 48rem wide): title and text,
  one line that says whether everything works, maintenance, the objects,
  incidents of 30 days. A bar per day in the uptime colors, blue for a day
  down only in maintenance; errors per day are bars by height. Load is a line
  per value on a 0 to 100% scale. In the page's time zone and its language,
  or the browser's when the page leaves it to the visitor.
  Polled every 60 s; when that fails the last data stays, with a notice from
  when it is. An unknown address and a failed load have a message each.
- The incident page of an outage has a card **For status pages** with the
  messages to visitors, added and deleted with `status.manage`.

### Reports

- **`/w/[slug]/reports`**: sites (all, a group, chosen) and days (last month,
  this month, last week, 30 days, other), four figures, a row per site with
  the worst uptime first, Download CSV. Below, the schedules: name, sites,
  period and form, next sending, channels, with Send now, Edit and Delete for
  `status.manage`. A link from a sent report opens its days, sites and zone.

### Notifications

- **`/w/[slug]/notifications`**: tabs Channels (type icon, name, masked
  target, enabled, default, last status; Add through type cards, then the
  type's fields; Send test with an inline result; saving works without a
  test), Rules (kind, scope, threshold and duration, repeat, channels,
  enabled toggle) and History (filters by channel, result and event; 50 per
  page). Observers see targets masked.

### Settings, account and admin

- **`/w/[slug]/settings`**: Members (list, owner badge, role change, "Edit
  access" with permission checkboxes grouped by area, keys the actor lacks
  disabled, "Make owner" for the owner, remove, with an offer to turn off the
  channels the member added; a 2FA mark per member for the
  owner, managers and admins), Invites (create a link with the same checkboxes
  and restore off, pending list, revoke), the audit log (paged, filter by
  action) and, for the owner, Security (the switch that requires two-factor
  sign-in; turning it on needs the owner's own two-factor sign-in first,
  turning it off opens a confirm dialog).
- **`/account`**: profile (name, email, time zone, password change with the
  current password), two-factor sign-in (on or off with the date and the
  recovery codes left; turning on takes the password, the QR code or secret
  and a code, then shows ten recovery codes once with Copy and Download;
  turning off takes the password and a code or a recovery code, new codes
  the password and a code), sessions (list,
  revoke, sign out everywhere), appearance (language, density).
- **`/admin/*`**: Workspaces (status, counts and owner; create, rename,
  suspend and resume, delete and restore with a 7-day countdown; limits and
  "Allow private targets" behind a confirm dialog with a warning; "Invite to a
  new workspace" with its pending list; "Transfer ownership", and
  "Ownership invite" when the owner is alone); Users (list with a 2FA column,
  disable, grant and revoke admin, "Reset two-factor" for a regular user);
  Hub alerts (hub channels, the `hub_health` rule,
  history); Settings (URLs, data retention, hub backup schedule and keep, the
  list, "Create now", the CLI command to download, network-check targets,
  the Telegram bot, email, backup storage; changing the URLs, the targets, the
  bot or the mail server, or keeping less history or fewer archives, opens a confirm dialog, and a refused field returns
  to the form with the input kept); System (system info, the network check state, version and
  commit).

## Formatting

- Time: relative for the last 24h ("3m ago", "5h ago"), then the date. The
  absolute timestamp with time zone is always one hover away.
- Durations: largest two units ("2h 14m", "45s").
- Latency: integer milliseconds ("182 ms"); seconds above 10 000 ms
  ("12.4 s").
- Sizes: binary units with one decimal ("1.4 GiB").
- Large counts: "1,284" in tables, "1.2k" in badges and nav counts.

## Responsive

| Breakpoint | Width          | Changes                                                                                                                                                                                               |
| ---------- | -------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Mobile     | < 768px        | Sidebar becomes a left drawer (menu button in the topbar); 16px padding; tables turn into stacked rows (status, name, one key value); stat tiles 1 column; charts 160px; dialogs become bottom sheets |
| Tablet     | 768 to 1023px  | Sidebar collapsed to the 56px rail; 24px padding; uptime bars show 30 segments; stat tiles 2 columns                                                                                                  |
| Desktop    | 1024 to 1279px | Full sidebar; 24px padding                                                                                                                                                                            |
| Wide       | 1280px and up  | 32px padding                                                                                                                                                                                          |

On touch screens controls grow to 40px high, row actions stay visible, and
inputs use 16px text so iOS does not zoom.

## Do's and don'ts

Do:

- Sort by status, then by name.
- Show the time a value refers to (last check, last seen).
- Keep charts in the same panel size and order on every detail page.
- Keep actions where the object is: row actions in the row, page actions in
  the header.

Don't:

- Color whole rows or cards by status; the dot or badge carries it.
- Animate numbers counting up or charts drawing in.
- Put more than one primary button in a page header.
- Hide a problem behind a hover: down and failing states are always visible.
