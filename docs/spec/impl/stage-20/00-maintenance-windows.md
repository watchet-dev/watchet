# Stage 20. Maintenance windows

Planned maintenance, from the roadmap: during a window checks run and incidents open as usual, but nothing is sent,
and downtime does not count against uptime. The owner's decisions are in
[the evidence file](../../../evidence/stage-20.md#decisions). The user guide is [maintenance.md](../../../maintenance.md).

A **window** is the plan: when it happens and what it covers. A **run** is one occurrence of it, with its own start,
end and list of objects. Alerts and uptime look only at runs. The mute of an object stays as it is and keeps counting
downtime.

## Windows

- **S20-WIN-1** A window has a name (1 to 80 characters, `httpx.NameError`), a repetition (`once`, `daily`, `weekly`,
  `monthly`), a first start as local date and time to the minute, an IANA time zone (`httpx.TimeZoneError`) and a
  duration of 1 to 10 080 minutes (at most 1440 for a daily one). A weekly window names its weekdays, a repeating one
  may name the last date it can start on. The start of a `once` window must be in the future, else the field error
  `past`; a repeating window whose dates leave no start in the future is refused with the `until` field error `past`.
- **S20-WIN-2** A daily window starts every day at the local time of its first start, a weekly one on its weekdays, a
  monthly one on the day of the month of its first start, or on the month's last day when the month is shorter; none
  starts before the first start or after the last date. A start in the hour a clock change skips moves forward by
  that hour; a start in a repeated hour happens once. The duration is elapsed time.
- **S20-WIN-3** A window covers the whole workspace, or 1 to 200 chosen sites, servers, heartbeat monitors and
  groups of the workspace; another type is refused with the `items` field error `invalid`, an object that is not in
  the workspace with `not_found`. A deleted object or group leaves the window.
- **S20-WIN-4** A workspace holds at most 100 windows that still have a run ahead or running; one more, or an edit
  that gives a finished window a new start, is refused with 409 `window_limit`.

## Runs

- **S20-RUN-1** The hub creates the run of a window up to 2 minutes before its start, in the job
  `maintenance_windows` (every minute) and when it starts. A run that fell while the hub was stopped is created with
  its planned times. The job run twice, or after a crash, creates each run once.
- **S20-RUN-2** A run keeps the objects it covers from its creation on: a chosen group stands for the sites,
  standalone SSL targets, servers and heartbeat monitors it held then. A run of the whole workspace also covers objects
  created during it.
- **S20-RUN-3** "Start now" creates a `once` window whose run starts at once and lasts the given minutes. "End now"
  ends a running run at the current time; repeated, it changes nothing.
- **S20-RUN-4** The past is fixed: editing a window changes the runs that have not started, and deleting it removes
  them and ends a running one now. A `once` window whose run has started cannot be edited (409 `window_started`).
  Runs that started stay in the history with the window's name, also after the window is deleted.

## Alerts

- **S20-ALR-1** While a run covers the object of an incident, the incident is recorded and nothing about it is sent:
  no alert, no escalation, no reminder. An alert that would have gone out is held and sent after the run when its
  incident is still open, as after a mute (S1-ENG-12); one resolved meanwhile stays silent. Mandatory kinds are sent
  as always.
- **S20-ALR-2** A run covers, with a site, its certificate and domain alerts when it covers every site of that
  certificate; with a server, its thresholds and the alerts of its backups; with a group, also its standalone
  certificate hosts. Error projects are covered only by a run of the whole workspace.
- **S20-ALR-3** An incident the team was told about before the run and that resolves inside it sends its recovery at
  once.
- **S20-ALR-4** Before the held alert of a site or a certificate host goes out, the hub checks it again: the alert is
  sent only when a check that started after the end of the run still finds the problem, or when no such check came
  within 3 minutes. Servers and heartbeat monitors are announced as they are.
- **S20-ALR-5** New and returning errors held by a run of the whole workspace become one message per project after it,
  with their number and, when it was held too, the notice of `S4-ALR-8`; when the two kinds go to different channels, each
  gets a message of its own. A kind whose rule is
  off by then and a project deleted meanwhile send nothing. Each other single notice the run held is sent as it was. A
  notice held by a mute is not sent, as before.

## Uptime

- **S20-UP-1** The time a site is `down` inside a run that covers it is counted apart (`maint_s` of the hour) and leaves
  `known_s` of S2-UP-3, so it lowers no uptime figure; time `up` inside a run counts as before. The hourly rollup
  stores it, so later changes to windows do not change it.
- **S20-UP-2** `GET sites/{id}/uptime` and `GET sites/uptime` return `maintenance_s` per day. The heartbeat uptime
  (S10-ST-7) leaves out the time `down` inside a run the same way.

## API

- **S20-API-1** `GET /w/{ws}/maintenance` returns to any member the windows with a run ahead or running (their
  schedule, objects with names, next start) and the runs that are running now with their objects;
  `GET /w/{ws}/maintenance/history` returns past runs with their objects, newest first, in pages. Objects deleted
  since are left out.
- **S20-API-2** `POST /w/{ws}/maintenance`, `POST /w/{ws}/maintenance/start`, `PATCH` and `DELETE`
  `/w/{ws}/maintenance/{id}` and `POST /w/{ws}/maintenance/runs/{id}/end` need the permission key
  `maintenance.manage`, placed after `groups.manage`; no migration grants it to existing members. Each change is
  audited (`maintenance.create`, `.start`, `.update`, `.delete`, `.end`) with the window's name. A window or run of
  another workspace is 404 `not_found`.
- **S20-API-3** A create or a start may carry `rid` (1 to 64 characters `[A-Za-z0-9._-]`): a repeat with a `rid` the
  workspace already used returns the first window and creates nothing, as long as that window exists: until it is
  deleted, or for a day after its last run.

## Data

- **S20-MIG-1** Migration 0032 adds the tables `maintenance_windows`, `maintenance_window_items`, `maintenance_runs`
  and `maintenance_run_items`, the column `site_checks_1h.maint_s` (0 for the stored hours) and an index of held
  incidents.
- **S20-RET-1** Runs that ended longer than `retention_checks_1h_d` days ago are pruned by the hourly maintenance, as are
  windows with no run left ahead or running; a purged workspace loses its windows and runs.

## Interface

- **S20-UI-1** The Maintenance page lists running, planned and past windows with their time and objects. With
  `maintenance.manage` it creates, edits and deletes windows, starts one now for a number of minutes and ends a running
  one; without it, it shows no such buttons. The time zone of a new window is the user's. English and Russian. `[manual]`
- **S20-UI-2** Uptime bars show a day whose only downtime was inside windows in a color of its own, and the tooltip of
  a day names its maintenance downtime. The pages of a covered site, server and heartbeat show until when the
  maintenance lasts. `[manual]`
