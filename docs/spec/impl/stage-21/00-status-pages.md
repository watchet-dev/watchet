# Stage 21. Public status pages and SLA reports

A workspace shows its clients what works on a public page, and hands them uptime figures: on a page of the hub, as
CSV and as a report sent to channels on a schedule. The owner's decisions are in
[the evidence file](../../../evidence/stage-21.md#decisions). The user guide is [status-pages.md](../../../status-pages.md).

A **page** is public once it is turned on and shows only the **blocks** chosen for it. A **snapshot** is what a visitor
gets: the page's data as of a moment, kept in memory. A **report** is the uptime of chosen sites over a period.

## Pages

- **S21-PG-1** A page has a title (1 to 80 characters), an optional intro (up to 500), a slug, a language (`en`, `ru`,
  or `auto` for the one of the visitor's browser), an IANA time zone, and three switches, all off at first: on (`enabled`), open to search engines (`indexed`) and
  without incidents (`hide_incidents`, S21-INC-3). Its address is `/status/<code>/<slug>`. The code finds the page: the
  hub makes it, 10 random characters (50 bits), unique in the hub. The slug names the page and is required: 3 to 64
  characters `[a-z0-9-]`, a letter or a digit at both ends; pages may share one. An edit that changes the slug brings a
  new code, so the old address stops opening; any other edit, and the same one repeated, keeps the code. An address with
  the right code and another slug, or none, opens the page and is corrected in the browser.
- **S21-PG-2** A workspace holds as many pages as its limit `status_pages` allows: 1 by default, up to 10 when a hub
  admin raises it. One more is refused like the other limits. A lowered limit removes no page. The list of pages names
  the limit.
- **S21-PG-3** A page is turned on only with at least one block (field error `required` of `items`), and the last block
  of a page that is on cannot be taken away.

## Blocks

- **S21-BLK-1** A block shows one object of the workspace: a site, a heartbeat monitor, a server, a backup job or an
  error project. A page holds 1 to 100 blocks in the order the team gives them, none twice. An object of another
  workspace is refused with the `items` field error `not_found`. A deleted object leaves the page.
- **S21-BLK-2** A block shows the object's name, or a public name of 1 to 80 characters when it has one.
- **S21-BLK-3** A site and a heartbeat monitor show their state now (`up`, `degraded`, `down`, `paused`, `unknown`),
  the uptime of 90 days and one bar per day in the page's time zone for a heartbeat and in UTC for a site, with
  maintenance apart (S20-UP-2). A site with downtime in these days never reads as 100%.
- **S21-BLK-4** A server shows its state and the history of 24 hours of the values chosen for it, at least one of CPU,
  memory and disk, in percent. A backup job shows the last 30 days: a day with a good backup, with only failed ones, or
  with none. An error project shows the number of events per day over 30 days.

## What the public sees

- **S21-PUB-1** `GET /api/watchet/status/{code}` answers without a session. A page that is off, whose workspace is not
  active, or that does not exist answers with the same 404 `not_found`.
- **S21-PUB-2** The answer holds only what the page's settings chose: never an address, a host, a header, a DNS record,
  the text of an error or an alert, an id of the hub, the name of the workspace or the name of a window. A test lists
  every key of the answer.
- **S21-PUB-3** Visitors cause no database work of their own. A snapshot is built at most once a minute for a page,
  one at a time, and served from memory with an ETag and `Cache-Control: public, max-age=60`; an unknown code costs no
  query. A change the team makes to a page shows at once, so a page that is turned off or loses a block stops showing
  it; a changed state of an object shows with the next snapshot. A build that fails is tried again after a minute, and
  until then the last snapshot is served, or 503 `unavailable` when there is none.
- **S21-PUB-4** The page and its data carry `X-Robots-Tag: noindex` unless the page is open to search engines. An
  unknown code carries it too, and so does the address of a page with a slug that is not its own.

## Incidents and maintenance

- **S21-INC-1** The page lists the open incidents of its sites, heartbeat monitors and servers, and those of the last
  30 days: the object by its public name, start, end and duration. Kinds that mean the object is down or degraded
  count; certificates, thresholds, backups and errors do not. One that was only inside maintenance is left out.
  Of more than 100 the page leaves out the oldest that ended, never an open one.
- **S21-INC-2** With `status.manage` a member adds messages of 1 to 1000 characters to an incident and deletes them.
  They show with their time under the incident on every page that shows its object, as plain text. The messages of an
  incident are read by every member.
- **S21-INC-3** A page with `hide_incidents` shows neither incidents nor their messages, and its answer has no
  `incidents`; the state, the uptime and the day bars of its objects stay as they are. Pages made before the switch
  go on showing incidents.
- **S21-WIN-1** A window may have a public text of up to 500 characters. The page shows the running windows, and the next
  start of each window planned for the next 14 days, that cover an object of the page: start, end, the public text and
  the covered objects of the page. A run keeps the text it started with. A block covered by a running window is marked
  as under maintenance, and the page's state is `maintenance` when only such blocks have trouble.

## Reports

- **S21-REP-1** `GET /w/{ws}/reports/sla` returns to any member, for all sites, those of a group or chosen ones, over
  1 to 366 whole days in a time zone: uptime, downtime, downtime in maintenance, time without data, the number of
  outages and the average latency of each site. Hours are counted into the day their start falls on. Days before a
  site existed, and hours older than the hub keeps, count as time without data.
- **S21-REP-2** The same report as CSV (`/sla.csv`, UTF-8 with a byte order mark, quoted by RFC 4180)
  begins no cell with `=`, `+`, `-`, `@`, a tab or a line end, so a spreadsheet runs nothing.
- **S21-SCH-1** A schedule has a name, the sites (all, a group or chosen), a period (`week`: Monday to Sunday, or
  `month`), a local hour, a time zone, a language, 1 to 10 channels of the workspace and a form (`full` or `summary`).
  It is sent on the first day after its period, for that period. A workspace holds up to 20 schedules.
- **S21-SCH-2** Each period of a schedule is sent once: a repeated job, a crash and a restart send nothing twice. A
  period that ended while the hub was stopped is sent after its start, once the hours before the stop are summed up; of
  several missed ones only the last. A change of the hour or the zone loses no period: one that was still to be sent
  goes out at once when its new hour has passed.
- **S21-SCH-3** `full` sends the table and the CSV: as an attachment by email, as a file to Telegram, as fields to a
  webhook, as text to the other channels, cut with a link to the report when it is too long for them. `summary` sends
  the overall uptime, the worst sites and a link; it says that no site was down only when there is data. A delivery is
  retried and listed like an alert's (S1-OUT-4).
- **S21-SCH-4** "Send now" sends the last whole period to the schedule's channels and does not count as its sending;
  409 `no_sites` when none of its sites is left, `no_channels` when none of its channels is.
- **S21-SCH-5** `POST /w/{ws}/reports/send` sends the report of any sites and days S21-REP-1 allows to 1 to 10 channels
  of the workspace one time, in the chosen language and form, without a schedule; its title is the workspace's name.
  The link of the message opens the same report; one of more than 30 chosen sites opens with all sites. 409 `no_sites`
  when the report has none.
- **S21-SCH-6** A schedule whose last channel was deleted, or that covers no site any more (its group or its chosen sites
  were deleted, or the group is empty), carries `problem` `no_channels` or `no_sites` and is marked in the list. Its
  period passes without a sending, is not recorded as sent and is logged. The dialogs that delete a channel, a group or
  sites name the schedules that would stop.
- **S21-SCH-7** A report is computed before the transaction that queues it. "Send now" and reports sent once share a limit
  of 10 a minute per workspace (429 `rate_limited`).
- **S21-SCH-8** A hub restored from a backup moves every schedule that is already due to its next period without sending:
  the replaced database may have sent it. The restore prints the name, workspace and period of each.

## API and data

- **S21-API-1** Pages, incident messages and schedules are changed with the permission key `status.manage`, placed after
  `maintenance.manage`; no migration grants it. Every member reads them and the reports. Each change is audited
  (`status.*`, `reports.*`). A row of another workspace is 404 `not_found`.
- **S21-API-2** A create of a page, a message or a schedule, "Send now" and a report sent once take a request id
  `rid` (S20-API-3); the same one again makes and sends nothing more.
- **S21-MIG-1** One migration adds the tables of pages, blocks, incident messages, schedules and sent periods, and the
  public text of windows and runs; stored rows keep their values. A later one gives the pages there are a code; the
  address they had becomes their slug. Another allows the language `auto`; the pages there are keep theirs.
- **S21-RET-1** Sent periods are pruned with the delivery log; messages go with their incident; a purged workspace
  loses its pages, messages and schedules.

## Interface

- **S21-UI-1** The Status pages section lists the pages with their address and state. With `status.manage` a member
  creates, edits, orders blocks, turns a page on and off and deletes it. `[manual]`
- **S21-UI-2** The public page works signed out, on a phone and in both languages, without the menu of the hub, and
  shows an honest message when it cannot load. With the language `auto`, which a new page has, it speaks the first of
  the browser's languages that is English or Russian, else English. What the team wrote is not translated. `[manual]`
- **S21-UI-3** The Reports section shows a report for the chosen sites and period, downloads it as CSV, sends
  it to channels once, and lists the schedules with their next sending. `[manual]`
