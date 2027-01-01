# Stage 24: error spikes and releases

Two additions to error tracking (Stage 4): an alert when an issue's events jump, and a record of the releases errors
came from. The record gives the issue list a filter by release and makes "resolve in the next release" right when two
releases run side by side.

## Owner decisions

| Date | Decision |
|---|---|
| 2026-12-31 | The spike alert is off by default and set per project. An issue spikes when the last hour's count is at least the larger of 50 and 10 times the average hourly count of the previous 24 hours; the alert resolves when the count falls below; at most one alert per issue in 6 hours. It does not go around the limits on repeated incidents, mutes and maintenance windows. |
| 2026-12-31 | Only the 50 newest events of an issue are stored, so the release filter does not rely on them: the hub records in which releases an issue occurred from the upgrade on, and fills the record once from the stored events and the first and last release of each issue. |
| 2026-12-31 | The next release is one first seen after the issue was resolved. It needs no version parsing and works with commit hashes. |

## Release record

Migration `0048_error_releases.sql`:

- `error_releases (project_id, release, first_seen_ms, last_seen_ms)`, key `(project_id, release)`: when the project's
  events first and last named the release, by the hub's receipt time;
- `error_issue_releases (issue_id, release, last_seen_ms)`, key `(issue_id, release)`: the releases an issue occurred
  in.

Rules:

- **S24-REL-1** An event that counts (`S4-ISS-6`) and names a release records it for its project and its issue in the
  transaction of the event, also when the event itself is not stored. A repeated event ID (`S4-ISS-2`) changes nothing.
  An event without a release records nothing.
- **S24-REL-2** Bounds: a project keeps at most 1000 releases and an issue at most 100; past that the ones not seen for
  the longest time go. A project's releases not seen within its retention go with the hourly task (`S4-MNT-1`), except
  those first seen before the latest resolve in a next release that still holds (`S24-REL-6`); an issue's go with the
  issue. The rows of an issue count where a transaction bounds its deletes (`S4-ISS-9`, `S4-MNT-1`).
- **S24-REL-3** The migration fills both tables from the stored events (receipt time), the first release of each issue
  (when the issue was created) and the last one (its last receipt time), within the bounds of `S24-REL-2`. An issue
  whose first events named no release dates its first release too early: when it came is not stored.
- **S24-REL-4** `GET errors/releases?project=&q=` (Member) → 200 `{items: [{release, first_seen_ms, last_seen_ms}]}`:
  the releases of the project, or of all live projects of the workspace, a name in several projects once; the one first
  seen last comes first; at most 50. `q`, at most 200 bytes, keeps the names that contain it, whatever the case. A
  project of another workspace → 404.
- **S24-REL-5** `GET errors/issues?release=` (at most 200 bytes) keeps the issues that occurred in exactly this
  release, together with every other filter and with paging. An empty value → 400, as for the other filters.
- **S24-REL-6** An issue resolved in the next release (`resolved_in_release` set) regresses only with an event whose
  release was first seen in the project after `resolved_ms` (`S4-ISS-4`). An event of the release named at the resolve,
  of any release already seen then, or without a release leaves it resolved. A release is known from its first error on:
  one that ran without errors before the resolve counts as next.

## Spike alert

Migration `0049_error_spikes.sql` adds `error_issues.last_spike_alert_ms`.

- **S24-SPK-1** Kind `error_spike`, source `error_project` with the issue as detail, severity `warning`, a state (not
  `Point`), off by default. A project turns it on with a rule override, as it does for the other error alerts
  (`S4-ALR-1`).
- **S24-SPK-2** The counts are the hourly ones of `error_counts_1h`, so events that were counted but not stored are in
  them. With `f` the part of the running hour that has passed, the last hour is the running hour + (1 − f) × the hour
  before it, and the average is that of the 24 hours before the last one, taken the same way. An issue spikes when the
  last hour ≥ max(50, 10 × average). An issue younger than a day is compared with the hours it has, the rest are 0.
- **S24-SPK-3** Job `errors_spikes`, every 5 minutes, for each live project of an active workspace where the kind is
  enabled: `Engine.Open` for a spiking issue without an open alert, `Engine.Resolve` for an open alert whose issue no
  longer spikes. Only `unresolved` issues spike: an issue that is resolved, ignored or deleted closes its alert at the
  next run. Turning the kind off closes the project's open alerts too, and deleting the project closes them at once.
- **S24-SPK-4** At most one alert per issue opens within 6 hours, counted from the last opening. A spike that still
  lasts when they are over opens then.
- **S24-SPK-5** At most 20 issues of a project have an open spike alert at once; the ones with the most events come
  first. The engine's own limits, mutes, maintenance windows and routing apply unchanged (`S1-ENG-5`…`20`).
- **S24-SPK-6** Filters: the issue's level is at least `min_alert_level`, and `alert_envs` is empty or holds one of the
  issue's environments. The hourly counts are not split by either, so they apply to the issue as a whole. The fallback
  issue never spikes: it holds many kinds of errors and has a daily notice of its own (`S4-ALR-8`).
- **S24-SPK-7** `Reason`: "N events in the last hour, about M an hour before", then the culprit; the title only with
  `alert_include_message`. Both pass the outbound filter of `S4-ALR-5`. `Value` = the last hour, `URL` = the issue.

## UI

- **S24-UI-1** The issue filters have a "Release" menu with a search field and the releases, newest first. The chosen
  release is in the address of the page (`release`), survives a reload and works with the other filters. Without
  recorded releases the menu says how to set one. Enter picks nothing until the list for the typed text is there.
  `[manual]`
- **S24-UI-2** The project's Alerts settings have a switch for spikes, off by default, that says when an issue spikes.
  `[manual]`
- **S24-UI-3** The DSN dialog shows for every SDK with a snippet how to set `release`. `[manual]`

## Out of scope

- Settable thresholds: 50 and 10 are constants until someone needs others.
- Deploy markers on the timeline, crash-free rates and comparing releases.
