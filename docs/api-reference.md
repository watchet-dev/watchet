# API reference

Every route an [API token](api.md) opens, with the fields it takes and returns. This file is written from the code by
`UPDATE_API_REFERENCE=1 go test ./internal/hub/access -run S26_DOC_1` and checked by the same test: do not edit it.

Paths start with `/api/watchet/w/{workspace}`. A field marked "optional" may be missing; "or null" means the field is
there without a value. Fields that end in `_ms` are Unix times in milliseconds.

## alert-rules

### GET /alert-rules

List alert rules.

- Query: `limit`, `cursor`
- Answer:
  - `items`: list of [Rule](#rule)
  - `next_cursor`: string or null

### POST /alert-rules

Create an alert rule.

- Needs: `alerts.manage`
- Body:
  - `name`: string or null
  - `threshold`: number or null
  - `duration_s`: integer or null
  - `repeat_s`: integer or null
  - `enabled`: boolean or null
  - `channel_ids`: list of string or null
  - `kind`: string
  - `target_type`: string
  - `target_id`: string
- Answer: [Rule](#rule)

### DELETE /alert-rules/{id}

Delete an alert rule.

- Needs: `alerts.manage`
- Answer: no JSON body

### GET /alert-rules/{id}

Read an alert rule.

- Answer: [Rule](#rule)

### PATCH /alert-rules/{id}

Change an alert rule.

- Needs: `alerts.manage`
- Body:
  - `name`: string or null
  - `threshold`: number or null
  - `duration_s`: integer or null
  - `repeat_s`: integer or null
  - `enabled`: boolean or null
  - `channel_ids`: list of string or null
- Answer: [Rule](#rule)

## backups

### GET /backups/jobs

List backup jobs.

- Query: `server`, `status`, `limit`, `cursor`
- Answer:
  - `items`: list of [backups.JobView](#backupsjobview)
  - `next_cursor`: string or null

### GET /backups/jobs/{id}

Read a backup job.

- Answer: [backups.JobView](#backupsjobview)

### PATCH /backups/jobs/{id}

Change the schedule or retention of a backup job.

- Needs: `backups.manage`
- Body, any of:
  - `enabled`: boolean
  - `label`: string or null
  - `retention`: [backups.Retention](#backupsretention)
  - `schedule`: string
  - `shrink_alert`: boolean
  - `timeout_s`: integer
- Answer: [backups.JobView](#backupsjobview)

### POST /backups/jobs/{id}/cancel-pending

Withdraw a retention change that waits.

- Needs: `backups.manage`
- Answer: [backups.JobView](#backupsjobview)

### POST /backups/jobs/{id}/run

Start a backup now; a repeated request_id starts no second one.

- Needs: `backups.manage`
- Body, any of:
  - `request_id`
- Answer:
  - `run_id`: string

### GET /backups/jobs/{id}/runs

List the runs of a backup job, newest first.

- Query: `limit`, `cursor`
- Answer:
  - `items`: list of [backups.Run](#backupsrun)
  - `next_cursor`: string or null

### GET /backups/jobs/{id}/snapshots

List the stored dumps of a backup job.

- Query: `limit`, `cursor`
- Answer:
  - `items`: list of [backups.Snapshot](#backupssnapshot)
  - `next_cursor`: string or null

### GET /backups/repos

List backup repositories.

- Query: `server`, `limit`, `cursor`
- Answer:
  - `items`: list of [backups.RepoView](#backupsrepoview)
  - `next_cursor`: string or null

### GET /backups/repos/{id}/snapshots

List the stored dumps of a repository.

- Query: `limit`, `cursor`
- Answer:
  - `items`: list of [backups.Snapshot](#backupssnapshot)
  - `next_cursor`: string or null

### GET /backups/runs

Latest runs of several backup jobs.

- Query: `job_ids`, `limit`
- Answer: object of list of [backups.Run](#backupsrun) by name or ID

### GET /backups/sources

List databases that can be backed up.

- Query: `server`, `limit`, `cursor`
- Answer:
  - `items`: list of [backups.SourceView](#backupssourceview)
  - `next_cursor`: string or null

### GET /backups/storage

Storage used by backups.

- Answer: [backups.WorkspaceUsage](#backupsworkspaceusage)

## channels

### GET /channels

List notification channels, their secrets hidden.

- Query: `limit`, `cursor`
- Answer:
  - `items`: list of [Channel](#channel)
  - `next_cursor`: string or null

### GET /channels/{id}

Read a notification channel, its secrets hidden.

- Answer: [Channel](#channel)

## dashboard

### GET /dashboard/summary

Counts of a workspace: what is up, what is not, open incidents.

- Answer: object of any JSON by name or ID

## errors

### GET /errors/issues

List issues.

- Query: `project`, `status`, `level`, `environment`, `release`, `q`, `limit`, `cursor`
- Answer:
  - `items`: list of [errtrack.Issue](#errtrackissue)
  - `next_cursor`: string or null

### POST /errors/issues/bulk

Resolve, ignore, reopen or delete several issues.

- Needs: `errors.triage`
- Body:
  - `ids`: list of string
  - `action`: string
- Answer:
  - `updated`: integer

### DELETE /errors/issues/{id}

Delete an issue.

- Needs: `errors.triage`
- Answer: no JSON body

### GET /errors/issues/{id}

Read an issue.

- Answer: [errtrack.Issue](#errtrackissue)

### PATCH /errors/issues/{id}

Resolve, ignore or reopen an issue.

- Needs: `errors.triage`
- Body:
  - `status`: string
  - `in_next_release`: boolean or null
  - `ignore_for_s`: integer or null
  - `ignore_count`: integer or null
- Answer: [errtrack.Issue](#errtrackissue)

### GET /errors/issues/{id}/events

List the events of an issue, newest first.

- Query: `limit`, `cursor`
- Answer:
  - `items`: list of [errtrack.EventItem](#errtrackeventitem)
  - `next_cursor`: string or null

### GET /errors/issues/{id}/events/{eventId}

Read an event with its stack trace and context.

- Answer: [errtrack.EventDetail](#errtrackeventdetail)

### GET /errors/issues/{id}/histogram

Events of an issue by hour.

- Query: `hours`
- Answer: [errtrack.Histogram](#errtrackhistogram)

### GET /errors/projects

List error projects.

- Query: `limit`, `cursor`
- Answer:
  - `items`: list of [errtrack.ProjectDetail](#errtrackprojectdetail)
  - `next_cursor`: string or null

### POST /errors/projects

Create an error project.

- Needs: `errors.projects`
- Body:
  - `name`: string or null
  - `platform`: string or null
  - `allowed_origins`: list of string or null
  - `rate_limit_per_min`: integer or null
  - `retention_d`: integer or null
  - `storage_budget_mb`: integer or null
  - `max_issues`: integer or null
  - `paused`: boolean or null
  - `muted_until_ms`: integer or null
  - `scrub_enabled`: boolean or null
  - `ip_mode`: string or null
  - `keep_email`: boolean or null
  - `keep_extra`: boolean or null
  - `alert_include_message`: boolean or null
  - `min_alert_level`: string or null
  - `alert_envs`: list of string or null
  - `rid`: string or null
- Answer: [errtrack.ProjectDetail](#errtrackprojectdetail)

### GET /errors/projects/histogram

Errors by hour of several projects.

- Query: `ids`
- Answer: object of [errtrack.Histogram](#errtrackhistogram) by name or ID

### GET /errors/projects/{id}

Read an error project.

- Answer: [errtrack.ProjectDetail](#errtrackprojectdetail)

### PATCH /errors/projects/{id}

Change an error project, or mute it with muted_until_ms.

- Needs: `errors.projects`
- Body:
  - `name`: string or null
  - `platform`: string or null
  - `allowed_origins`: list of string or null
  - `rate_limit_per_min`: integer or null
  - `retention_d`: integer or null
  - `storage_budget_mb`: integer or null
  - `max_issues`: integer or null
  - `paused`: boolean or null
  - `muted_until_ms`: integer or null
  - `scrub_enabled`: boolean or null
  - `ip_mode`: string or null
  - `keep_email`: boolean or null
  - `keep_extra`: boolean or null
  - `alert_include_message`: boolean or null
  - `min_alert_level`: string or null
  - `alert_envs`: list of string or null
- Answer: [errtrack.ProjectDetail](#errtrackprojectdetail)

### GET /errors/releases

List the releases of the errors.

- Query: `project`, `q`
- Answer:
  - `items`: list of [errtrack.Release](#errtrackrelease)

## groups

### GET /groups

List groups.

- Answer:
  - `items`: list of [groups.Group](#groupsgroup)

### POST /groups

Create a group.

- Needs: `groups.manage`
- Body:
  - `name`: string
- Answer: [groups.Group](#groupsgroup)

### DELETE /groups/{id}

Delete a group; its objects stay.

- Needs: `groups.manage`
- Answer: no JSON body

### PATCH /groups/{id}

Rename a group.

- Needs: `groups.manage`
- Body:
  - `name`: string
- Answer: [groups.Group](#groupsgroup)

## heartbeats

### GET /heartbeats

List heartbeat monitors.

- Query: `limit`, `cursor`
- Answer:
  - `items`: list of [heartbeats.View](#heartbeatsview)
  - `next_cursor`: string or null

### POST /heartbeats

Create a heartbeat monitor.

- Needs: `heartbeats.manage`
- Body, any of:
  - `name`: string
  - `schedule_kind`: string
  - `period_s`: integer
  - `cron`: string
  - `time_zone`: string
  - `grace_s`: integer
  - `muted_until_ms`: integer or null
  - `group_id`: string or null
  - `rid`
- Answer: [heartbeats.View](#heartbeatsview)

### POST /heartbeats/bulk

Move, pause, resume, mute, unmute or delete up to 100 heartbeat monitors.

- Needs: `heartbeats.manage`
- Body: [groups.Request](#groupsrequest)
- Answer:
  - `results`: list of [groups.Result](#groupsresult)

### DELETE /heartbeats/{id}

Delete a heartbeat monitor.

- Needs: `heartbeats.manage`
- Answer: no JSON body

### GET /heartbeats/{id}

Read a heartbeat monitor.

- Answer: [heartbeats.View](#heartbeatsview)

### PATCH /heartbeats/{id}

Change a heartbeat monitor, or mute it with muted_until_ms.

- Needs: `heartbeats.manage`
- Body, any of:
  - `name`: string
  - `schedule_kind`: string
  - `period_s`: integer
  - `cron`: string
  - `time_zone`: string
  - `grace_s`: integer
  - `muted_until_ms`: integer or null
  - `group_id`: string or null
- Answer: [heartbeats.View](#heartbeatsview)

### POST /heartbeats/{id}/pause

Pause a heartbeat monitor.

- Needs: `heartbeats.manage`
- Answer: [heartbeats.View](#heartbeatsview)

### GET /heartbeats/{id}/pings

List the pings of a heartbeat monitor, newest first.

- Query: `limit`, `cursor`
- Answer:
  - `items`: list of [heartbeats.Ping](#heartbeatsping)
  - `next_cursor`: string or null

### POST /heartbeats/{id}/resume

Resume a heartbeat monitor.

- Needs: `heartbeats.manage`
- Answer: [heartbeats.View](#heartbeatsview)

## incidents

### GET /incidents

List incidents.

- Query: `state`, `source_type`, `source_id`, `kind`, `limit`, `cursor`
- Answer:
  - `items`: list of [Incident](#incident)
  - `next_cursor`: string or null

### GET /incidents/{id}

Read an incident.

- Answer: [Incident](#incident)

### POST /incidents/{id}/ack

Acknowledge an incident; asks for alerts.manage.

- Answer:
  - `id`: string
  - `acked`: boolean

### GET /incidents/{id}/messages

List the public messages of an incident.

- Answer:
  - `items`: list of [status.Message](#statusmessage)

### POST /incidents/{id}/messages

Add a public message to an incident.

- Needs: `status.manage`
- Body: [status.MessageInput](#statusmessageinput)
- Answer:
  - `items`: list of [status.Message](#statusmessage)

### DELETE /incidents/{id}/messages/{message}

Delete a public message of an incident.

- Needs: `status.manage`
- Answer:
  - `items`: list of [status.Message](#statusmessage)

## maintenance

### GET /maintenance

List maintenance windows ahead and running.

- Answer: [windows.Overview](#windowsoverview)

### POST /maintenance

Plan a maintenance window.

- Needs: `maintenance.manage`
- Body: [windows.Input](#windowsinput)
- Answer: [windows.Window](#windowswindow)

### GET /maintenance/history

List past maintenance, newest first.

- Query: `limit`, `cursor`
- Answer:
  - `items`: list of [windows.Run](#windowsrun)
  - `next_cursor`: string or null

### POST /maintenance/runs/{id}/end

End running maintenance now.

- Needs: `maintenance.manage`
- Answer: [windows.Run](#windowsrun)

### POST /maintenance/start

Start maintenance now for a number of minutes.

- Needs: `maintenance.manage`
- Body: [windows.StartInput](#windowsstartinput)
- Answer: [windows.Window](#windowswindow)

### DELETE /maintenance/{id}

Delete a maintenance window.

- Needs: `maintenance.manage`
- Answer: no JSON body

### PATCH /maintenance/{id}

Change a maintenance window.

- Needs: `maintenance.manage`
- Body: [windows.Input](#windowsinput)
- Answer: [windows.Window](#windowswindow)

## notifications

### GET /notifications

List sent notifications, newest first.

- Query: `incident`, `channel`, `event`, `ok`, `limit`, `cursor`
- Answer:
  - `items`: list of [alerting.Delivery](#alertingdelivery)
  - `next_cursor`: string or null

## report-schedules

### GET /report-schedules

List report schedules.

- Answer:
  - `items`: list of [reports.Schedule](#reportsschedule)

## reports

### GET /reports/sla

Uptime report of a period.

- Query: `from`, `to`, `time_zone`, `group`, `sites`
- Answer: [reports.Report](#reportsreport)

### GET /reports/sla.csv

Uptime report of a period as CSV.

- Query: `from`, `to`, `time_zone`, `group`, `sites`
- Answer: no JSON body

## servers

### GET /servers

List servers.

- Query: `q`, `limit`, `cursor`
- Answer:
  - `items`: list of [servers.Server](#serversserver)
  - `next_cursor`: string or null

### POST /servers

Create a server and get the code its agent installs with.

- Needs: `servers.manage`
- Body:
  - `name`: string
  - `tags`: list of string
  - `group_id`: string or null
  - `rid`: string or null
- Answer: [servers.Enrollment](#serversenrollment)

### POST /servers/bulk

Move, mute or unmute up to 100 servers.

- Needs: `servers.manage`
- Body: [groups.Request](#groupsrequest)
- Answer:
  - `results`: list of [groups.Result](#groupsresult)

### GET /servers/live

Current load of every server.

- Answer: [hostmetrics.LiveResult](#hostmetricsliveresult)

### GET /servers/{id}

Read a server.

- Answer: [servers.Server](#serversserver)

### PATCH /servers/{id}

Change a server, or mute it with muted_until_ms.

- Needs: `servers.manage`
- Body, any of:
  - `disk_interval_s`
  - `docker_alert_removed`
  - `docker_enabled`
  - `docker_history`
  - `group_id`: string or null
  - `mounts_exclude`
  - `muted_until_ms`: integer or null
  - `name`: string
  - `nic_exclude`
  - `sample_interval_s`
  - `send_interval_s`
  - `tags`: list of string
- Answer: [servers.Server](#serversserver)

### GET /servers/{id}/commands

List the commands a server got, newest first.

- Query: `state`, `name`, `limit`, `cursor`
- Answer:
  - `items`: list of [servers.Command](#serverscommand)
  - `next_cursor`: string or null

### GET /servers/{id}/latest

Latest metrics of a server.

- Answer: [hostmetrics.LatestResult](#hostmetricslatestresult)

### GET /servers/{id}/metrics

Metrics of a server over time.

- Query: `from`, `to`, `res`, `fields`
- Answer: [hostmetrics.SeriesResult](#hostmetricsseriesresult)

### GET /servers/{id}/metrics/containers

CPU and memory of a container over time.

- Query: `name`, `from`, `to`, `res`
- Answer: [hostmetrics.ContainerSeriesResult](#hostmetricscontainerseriesresult)

### GET /servers/{id}/metrics/disks

Disk metrics of a server over time.

- Query: `from`, `to`, `res`
- Answer: [hostmetrics.DiskSeriesResult](#hostmetricsdiskseriesresult)

### GET /servers/{id}/metrics/fans

Fan speeds of a server over time.

- Query: `from`, `to`, `res`
- Answer: [hostmetrics.FanSeriesResult](#hostmetricsfanseriesresult)

### GET /servers/{id}/metrics/temperatures

Temperatures of a server over time.

- Query: `from`, `to`, `res`
- Answer: [hostmetrics.TempSeriesResult](#hostmetricstempseriesresult)

## sites

### GET /sites

List sites.

- Query: `q`, `status`, `sort`, `limit`, `cursor`
- Answer:
  - `items`: list of [sites.SiteItem](#sitessiteitem)
  - `next_cursor`: string or null

### POST /sites

Create a site.

- Needs: `sites.manage`
- Body, any of:
  - `body`: string or null
  - `check_domain`: boolean
  - `check_ssl`: boolean
  - `conditions`: list of [probe.Condition](#probecondition)
  - `dns_mode`: string
  - `dns_records`: list of string
  - `dns_server`: string
  - `dns_type`: string
  - `expected_status`: string
  - `fail_threshold`: integer
  - `follow_redirects`: boolean
  - `group_id`: string or null
  - `headers`: object of string by name or ID
  - `host`: string
  - `interval_s`: integer
  - `keyword`: string
  - `keyword_mode`: string
  - `latency_threshold_ms`: integer
  - `method`: string
  - `muted_until_ms`: integer or null
  - `name`: string
  - `port`: integer or null
  - `tags`: list of string
  - `timeout_ms`: integer
  - `tls_skip_verify`: boolean
  - `type`: string
  - `url`: string
  - `rid`
- Answer: [sites.SiteView](#sitessiteview)

### POST /sites/bulk

Move, pause, resume, mute, unmute or delete up to 100 sites.

- Needs: `sites.manage`
- Body: [groups.Request](#groupsrequest)
- Answer:
  - `results`: list of [groups.Result](#groupsresult)

### GET /sites/uptime

Uptime by day of several sites.

- Query: `ids`, `days`
- Answer: object of list of [sites.UptimeDay](#sitesuptimeday) by name or ID

### DELETE /sites/{id}

Delete a site.

- Needs: `sites.manage`
- Answer: no JSON body

### GET /sites/{id}

Read a site.

- Answer: [sites.SiteView](#sitessiteview)

### PATCH /sites/{id}

Change a site, or mute it with muted_until_ms.

- Needs: `sites.manage`
- Body, any of:
  - `body`: string or null
  - `check_domain`: boolean
  - `check_ssl`: boolean
  - `conditions`: list of [probe.Condition](#probecondition)
  - `dns_mode`: string
  - `dns_records`: list of string
  - `dns_server`: string
  - `dns_type`: string
  - `expected_status`: string
  - `fail_threshold`: integer
  - `follow_redirects`: boolean
  - `group_id`: string or null
  - `headers`: object of string by name or ID
  - `host`: string
  - `interval_s`: integer
  - `keyword`: string
  - `keyword_mode`: string
  - `latency_threshold_ms`: integer
  - `method`: string
  - `muted_until_ms`: integer or null
  - `name`: string
  - `port`: integer or null
  - `tags`: list of string
  - `timeout_ms`: integer
  - `tls_skip_verify`: boolean
  - `type`: string
  - `url`: string
- Answer: [sites.SiteView](#sitessiteview)

### POST /sites/{id}/check-now

Check a site now and wait for the result.

- Needs: `sites.manage`
- Answer: [sites.CheckResult](#sitescheckresult)

### GET /sites/{id}/checks

List the checks of a site, newest first.

- Query: `from`, `to`, `limit`, `cursor`
- Answer:
  - `items`: list of [sites.CheckView](#sitescheckview)
  - `next_cursor`: string or null

### GET /sites/{id}/latency

Response times of a site.

- Query: `range`
- Answer: [sites.Latency](#siteslatency)

### POST /sites/{id}/pause

Pause a site.

- Needs: `sites.manage`
- Answer: [sites.SiteView](#sitessiteview)

### POST /sites/{id}/resume

Resume a site.

- Needs: `sites.manage`
- Answer: [sites.SiteView](#sitessiteview)

### GET /sites/{id}/uptime

Uptime of a site by day.

- Query: `days`
- Answer: [sites.Uptime](#sitesuptime)

## ssl

### GET /ssl

List certificate hosts.

- Query: `state`, `limit`, `cursor`
- Answer:
  - `items`: list of [sites.TargetView](#sitestargetview)
  - `next_cursor`: string or null

### POST /ssl

Create a certificate host.

- Needs: `sites.manage`
- Body, any of:
  - `check_domain`: boolean
  - `enabled`: boolean
  - `group_id`: string or null
  - `muted_until_ms`: integer or null
  - `warn_days`: integer or null
  - `host`: string
  - `port`: integer
- Answer: [sites.TargetView](#sitestargetview)

### POST /ssl/bulk

Move, pause, resume, mute, unmute or delete up to 100 certificate hosts.

- Needs: `sites.manage`
- Body: [groups.Request](#groupsrequest)
- Answer:
  - `results`: list of [groups.Result](#groupsresult)

### DELETE /ssl/{id}

Delete a certificate host.

- Needs: `sites.manage`
- Answer: no JSON body

### GET /ssl/{id}

Read a certificate host.

- Answer: [sites.TargetView](#sitestargetview)

### PATCH /ssl/{id}

Change a certificate host.

- Needs: `sites.manage`
- Body, any of:
  - `check_domain`: boolean
  - `enabled`: boolean
  - `group_id`: string or null
  - `muted_until_ms`: integer or null
  - `warn_days`: integer or null
- Answer: [sites.TargetView](#sitestargetview)

### POST /ssl/{id}/check-now

Check a certificate now and wait for the result.

- Needs: `sites.manage`
- Answer: [sites.TargetView](#sitestargetview)

## status-pages

### GET /status-pages

List status pages.

- Answer: [status.Overview](#statusoverview)

### POST /status-pages

Create a status page.

- Needs: `status.manage`
- Body: [status.Input](#statusinput)
- Answer: [status.Page](#statuspage)

### DELETE /status-pages/{id}

Delete a status page.

- Needs: `status.manage`
- Answer: no JSON body

### PATCH /status-pages/{id}

Change a status page.

- Needs: `status.manage`
- Body: [status.Input](#statusinput)
- Answer: [status.Page](#statuspage)

## Types

### Rule

- `id`: string
- `name`: string
- `kind`: string
- `target_type`: string
- `target_id`: string
- `threshold`: number
- `duration_s`: integer
- `repeat_s`: integer
- `enabled`: boolean
- `global`: boolean
- `mandatory`: boolean
- `channel_ids`: list of string
- `created`: integer
- `updated`: integer

### backups.JobView

- `id`: string
- `server_id`: string
- `server_name`: string
- `time_zone`: string
- `label`: string or null
- `source`: [backups.SourceDetails](#backupssourcedetails)
- `enabled`: boolean
- `schedule`: string
- `next_run_ms`: integer or null
- `retention`: [backups.Retention](#backupsretention)
- `retention_pending`: [backups.Retention](#backupsretention) or null
- `retention_effective_ms`: integer or null
- `timeout_s`: integer
- `shrink_alert`: boolean
- `last_status`: string
- `last_run_ms`: integer or null
- `last_success_ms`: integer or null
- `last_size_bytes`: integer or null
- `missed_since_ms`: integer or null
- `snapshot_count`: integer
- `active_run_id`: string or null

### backups.Retention

- `last`: integer
- `daily`: integer
- `weekly`: integer
- `monthly`: integer

### backups.Run

- `id`: string
- `job_id`: string
- `trigger`: string
- `status`: string
- `error`: string
- `log_tail`: string
- `snapshot_id`: string or null
- `slot_ms`: integer or null
- `started_ms`: integer or null
- `finished_ms`: integer or null
- `duration_ms`: integer or null
- `dump_bytes`: integer or null
- `added_bytes`: integer or null
- `created_ms`: integer

### backups.Snapshot

- `repo_id`: string
- `snapshot_id`: string
- `short_id`: string
- `source_name`: string
- `file_name`: string
- `job_id`: string or null
- `time_ms`: integer
- `received_ms`: integer
- `size_bytes`: integer
- `present`: boolean

### backups.RepoView

- `id`: string
- `server_id`: string
- `server_name`: string
- `server_live`: boolean
- `restic_version`: string
- `initialized_ms`: integer or null
- `password_confirmed_ms`: integer or null
- `used_bytes`: integer
- `trash_bytes`: integer
- `unknown_snapshots`: integer
- `last_maintenance_ms`: integer or null
- `last_maintenance_ok`: boolean or null
- `last_maintenance_error`: string
- `last_maintenance_log`: string
- `last_check_ms`: integer or null
- `last_check_ok`: boolean or null
- `maintenance_active`: boolean
- `maintenance_alerts_open`: boolean
- `window`: [backups.WindowView](#backupswindowview) or null
- `large_cleanup_allowed`: boolean
- `archived_ms`: integer or null
- `archived_reason`: string or null
- `repo_url`: string or null
- `target`: string
- `target_id`: string or null
- `storage`: string
- `location`: string
- `frozen`: boolean
- `moving`: boolean

### backups.SourceView

- `id`: string
- `name`: string
- `type`: string
- `docker`: string
- `database`: string
- `present`: boolean
- `error`: string
- `server_id`: string
- `server_name`: string
- `tool_version`: string
- `job_id`: string
- `updated`: integer

### backups.WorkspaceUsage

- `used_bytes`: integer
- `trash_bytes`: integer
- `limit_bytes`: integer
- `repos`: list of [backups.RepoUsage](#backupsrepousage)

### Channel

- `id`: string
- `name`: string
- `type`: string
- `enabled`: boolean
- `is_default`: boolean
- `lang`: string
- `tz`: string
- `config`: object of any JSON by name or ID
- `last_status`: string
- `last_error`: string
- `last_sent_ms`: integer or null
- `created_by`: string or null
- `created`: integer
- `updated`: integer

### errtrack.Issue

- `id`: string
- `project_id`: string
- `title`: string
- `culprit`: string
- `level`: string
- `platform`: string
- `status`: string
- `first_seen_ms`: integer
- `last_seen_ms`: integer
- `event_count`: integer
- `user_count`: integer
- `environments`: list of string
- `first_release`: string
- `last_release`: string
- `last_env`: string
- `last_received_ms`: integer
- `resolved_ms`: integer or null
- `resolved_in_release`: string or null
- `ignored_until_ms`: integer or null
- `ignore_until_count`: integer or null
- `regressed_ms`: integer or null
- `regression_count`: integer

### errtrack.EventItem

- `id`: string
- `ts_ms`: integer
- `received_ms`: integer
- `level`: string
- `release`: string
- `environment`: string
- `message`: string

### errtrack.EventDetail

- `id`: string
- `issue_id`: string, optional
- `ts_ms`: integer
- `received_ms`: integer
- `level`: string
- `platform`: string
- `logger`: string, optional
- `transaction`: string, optional
- `release`: string, optional
- `environment`: string
- `server_name`: string, optional
- `dist`: string, optional
- `message`: string, optional
- `title`: string
- `culprit`: string, optional
- `exceptions`: list of [errtrack.Exception](#errtrackexception), optional
- `user`: [errtrack.EventUser](#errtrackeventuser) or null, optional
- `request`: [errtrack.EventRequest](#errtrackeventrequest) or null, optional
- `tags`: list of list of string, optional
- `contexts`: object of any JSON by name or ID, optional
- `breadcrumbs`: list of [errtrack.Breadcrumb](#errtrackbreadcrumb), optional
- `fingerprint`: list of string, optional
- `sdk`: [errtrack.SDK](#errtracksdk) or null, optional
- `extra`: object of any JSON by name or ID, optional
- `issue_id`: string

### errtrack.Histogram

- `step_s`: integer
- `ts_ms`: list of integer
- `n`: list of integer

### errtrack.ProjectDetail

- `id`: string
- `int_id`: integer
- `name`: string
- `platform`: string
- `dsn`: string or null
- `public_key`: string
- `allowed_origins`: list of string
- `rate_limit_per_min`: integer
- `retention_d`: integer
- `storage_budget_mb`: integer
- `max_issues`: integer
- `paused`: boolean
- `muted_until_ms`: integer or null
- `scrub_enabled`: boolean
- `ip_mode`: string
- `keep_email`: boolean
- `keep_extra`: boolean
- `alert_include_message`: boolean
- `min_alert_level`: string
- `alert_envs`: list of string
- `stored_bytes`: integer
- `dropped`: [errtrack.Drops](#errtrackdrops)
- `last_event_ms`: integer or null
- `created`: integer
- `updated`: integer
- `usage`: [errtrack.ProjectUsage](#errtrackprojectusage)

### errtrack.Release

- `release`: string
- `first_seen_ms`: integer
- `last_seen_ms`: integer

### groups.Group

- `id`: string
- `name`: string
- `created`: integer
- `updated`: integer
- `counts`: [groups.Counts](#groupscounts)

### heartbeats.View

- `id`: string
- `name`: string
- `schedule_kind`: string
- `period_s`: integer
- `cron`: string
- `time_zone`: string
- `grace_s`: integer
- `status`: string
- `status_since_ms`: integer
- `paused`: boolean
- `muted_until_ms`: integer or null
- `group_id`: string or null
- `ping_url`: string or null
- `last_ping_ms`: integer or null
- `last_ping_kind`: string or null
- `last_duration_ms`: integer or null
- `run_started_ms`: integer or null
- `next_due_ms`: integer or null
- `deadline_ms`: integer or null
- `uptime`: object of number or null by name or ID
- `created`: integer
- `updated`: integer

### groups.Request

- `action`: string
- `ids`: list of string
- `group_id`: any JSON
- `muted_until_ms`: integer or null

### groups.Result

- `id`: string
- `ok`: boolean
- `error`: [groups.ItemError](#groupsitemerror) or null, optional

### heartbeats.Ping

- `id`: integer
- `ts_ms`: integer
- `kind`: string
- `rid`: string
- `ip`: string
- `duration_ms`: integer or null
- `body`: string

### Incident

- `id`: string
- `source_type`: string
- `source_id`: string
- `detail_id`: string
- `source_name`: string
- `kind`: string
- `rule_id`: string or null
- `severity`: string
- `state`: string
- `point`: boolean
- `cause`: string
- `last_reason`: string
- `url`: string
- `value`: number or null
- `started_ms`: integer
- `resolved_ms`: integer or null
- `last_seen_ms`: integer
- `event_count`: integer
- `acked`: boolean
- `acked_by`: string

### status.Message

- `id`: string
- `text`: string
- `created`: integer

### status.MessageInput

- `text`: string
- `rid`: string or null

### windows.Overview

- `items`: list of [windows.Window](#windowswindow)
- `running`: list of [windows.Run](#windowsrun)

### windows.Input

- `name`: string
- `repeat`: string
- `start`: string
- `time_zone`: string
- `duration_min`: integer
- `weekdays`: list of integer
- `until`: string or null
- `all`: boolean
- `items`: list of [windows.Object](#windowsobject)
- `public_text`: string
- `rid`: string or null

### windows.Window

- `id`: string
- `name`: string
- `repeat`: string
- `start`: string
- `time_zone`: string
- `duration_min`: integer
- `weekdays`: list of integer
- `until`: string or null
- `all`: boolean
- `items`: list of [windows.Object](#windowsobject)
- `next_start_ms`: integer or null
- `public_text`: string
- `created`: integer
- `updated`: integer

### windows.Run

- `id`: string
- `window_id`: string
- `name`: string
- `all`: boolean
- `start_ms`: integer
- `end_ms`: integer
- `items`: list of [windows.Object](#windowsobject), optional
- `public_text`: string

### windows.StartInput

- `name`: string
- `duration_min`: integer
- `all`: boolean
- `items`: list of [windows.Object](#windowsobject)
- `public_text`: string
- `rid`: string or null

### alerting.Delivery

- `id`: string
- `incident_id`: string or null
- `channel_id`: string or null
- `event`: string
- `state`: string
- `ok`: boolean
- `error`: string
- `attempts`: integer
- `next_attempt_ms`: integer or null
- `sent_ms`: integer or null
- `title`: string
- `created`: integer

### reports.Schedule

- `id`: string
- `name`: string
- `scope`: string
- `group_id`: string or null
- `site_ids`: list of string
- `period`: string
- `hour`: integer
- `time_zone`: string
- `lang`: string
- `form`: string
- `channel_ids`: list of string
- `rid`: string or null, optional
- `next_ms`: integer
- `created`: integer
- `updated`: integer
- `problem`: string

### reports.Report

- `from`: string
- `to`: string
- `time_zone`: string
- `uptime`: number or null
- `sites`: list of [sites.SLA](#sitessla)

### servers.Server

- `id`: string
- `name`: string
- `tags`: list of string
- `muted_until_ms`: integer or null
- `group_id`: string or null
- `connected`: boolean
- `connected_ms`: integer or null
- `last_seen_ms`: integer or null
- `release_version`: string
- `agent_version`: string
- `outdated`: boolean
- `update_available`: boolean
- `update_cmd`: string
- `host_info`: any JSON
- `capabilities`: list of string
- `token_prefix`: string
- `token_shared`: boolean
- `enrolled`: boolean
- `enroll_pending`: boolean
- `enroll_expires_ms`: integer or null
- `created`: integer
- `updated`: integer

### servers.Enrollment

- `server`: [servers.Server](#serversserver) or null, optional
- `enroll_code`: string
- `install_cmd`: string
- `enroll_expires_ms`: integer

### hostmetrics.LiveResult

- `servers`: object of object by name or ID
  - `status`: string
  - `status_since_ms`: integer or null
  - `last_sample_ms`: integer or null
  - `offline_after_s`: integer
  - `received_ms`: integer or null
  - `clock_skew_s`: integer or null
  - `cpu`: number or null
  - `mem_pct`: number or null
  - `disk_max_pct`: number or null
  - `load1`: number or null
  - `cores`: integer or null
  - `uptime_s`: integer or null
  - `cpu_temp`: number or null
  - `disk_temp_max`: number or null
  - `containers`: object or null
    - `running`: integer
    - `down`: integer

### servers.Command

- `id`: string
- `name`: string
- `args`: any JSON
- `state`: string
- `timeout_s`: integer
- `redeliver`: boolean
- `until_ms`: integer or null
- `result`: any JSON
- `error`: string
- `created`: integer
- `sent_ms`: integer or null
- `acked_ms`: integer or null
- `last_progress_ms`: integer or null
- `finished_ms`: integer or null

### hostmetrics.LatestResult

- `status`: string
- `status_since_ms`: integer or null
- `last_sample_ms`: integer or null
- `offline_after_s`: integer
- `received_ms`: integer or null
- `clock_skew_s`: integer or null
- `sample`: object or null
  - `ts_ms`: integer
  - `cpu`: number or null
  - `load`: list of number or null
  - `mem`: object
    - `used`: integer or null
    - `total`: integer or null
    - `cached`: integer or null
    - `pct`: number or null
  - `swap`: object
    - `used`: integer or null
    - `total`: integer or null
    - `pct`: number or null
  - `net`: object
    - `rx`: number or null
    - `tx`: number or null
  - `diskio`: object
    - `read`: number or null
    - `write`: number or null
  - `uptime_s`: integer or null
- `disks`: list of object
  - `mount`: string
  - `used`: integer
  - `total`: integer
  - `avail`: integer
  - `pct`: number
  - `inodes_pct`: number or null
- `disks_partial`: boolean
- `temps`: list of object
  - `name`: string
  - `kind`: string
  - `c`: number or null
- `fans`: list of object
  - `name`: string
  - `rpm`: integer or null
- `docker`: object or null
  - `state`: string
  - `error`: string
  - `truncated`: boolean
- `containers`: list of object
  - `name`: string
  - `image`: string
  - `state`: string
  - `seen_running`: boolean
  - `down_since_ms`: integer or null
  - `cpu`: number or null
  - `mem_used`: integer or null
  - `mem_limit`: integer or null

### hostmetrics.SeriesResult

- `res`: string
- `step_s`: integer
- `ts_ms`: list of integer
- `series`: object of list of number or null by name or ID

### hostmetrics.ContainerSeriesResult

- `res`: string
- `step_s`: integer
- `ts_ms`: list of integer
- `cpu`: list of number or null
- `cpu_max`: list of number or null
- `mem`: list of number or null
- `mem_max`: list of number or null

### hostmetrics.DiskSeriesResult

- `res`: string
- `step_s`: integer
- `ts_ms`: list of integer
- `mounts`: object of [hostmetrics.MountSeries](#hostmetricsmountseries) by name or ID

### hostmetrics.FanSeriesResult

- `res`: string
- `step_s`: integer
- `ts_ms`: list of integer
- `fans`: object of [hostmetrics.FanSeries](#hostmetricsfanseries) by name or ID

### hostmetrics.TempSeriesResult

- `res`: string
- `step_s`: integer
- `ts_ms`: list of integer
- `sensors`: object of [hostmetrics.SensorSeries](#hostmetricssensorseries) by name or ID

### sites.SiteItem

- `id`: string
- `name`: string
- `type`: string
- `host`: string
- `port`: integer or null
- `url`: string
- `method`: string
- `body`: string
- `dns_type`: string
- `dns_mode`: string
- `dns_records`: list of string
- `dns_server`: string
- `tags`: list of string
- `interval_s`: integer
- `timeout_ms`: integer
- `expected_status`: string
- `keyword`: string
- `keyword_mode`: string
- `conditions`: list of [probe.Condition](#probecondition)
- `follow_redirects`: boolean
- `tls_skip_verify`: boolean
- `fail_threshold`: integer
- `latency_threshold_ms`: integer
- `check_ssl`: boolean
- `check_domain`: boolean
- `paused`: boolean
- `muted_until_ms`: integer or null
- `group_id`: string or null
- `ssl_target_id`: string or null
- `created`: integer
- `updated`: integer
- `status`: string
- `status_since_ms`: integer
- `last_check_ms`: integer or null
- `last_latency_ms`: integer or null
- `last_ok`: boolean or null
- `last_status_code`: integer or null
- `last_error`: string
- `body`: string or null, optional
- `uptime_24h`: number or null

### probe.Condition

- `source`: string
- `name`: string
- `op`: string
- `value`: string

### sites.SiteView

- `id`: string
- `name`: string
- `type`: string
- `host`: string
- `port`: integer or null
- `url`: string
- `method`: string
- `body`: string
- `dns_type`: string
- `dns_mode`: string
- `dns_records`: list of string
- `dns_server`: string
- `tags`: list of string
- `interval_s`: integer
- `timeout_ms`: integer
- `expected_status`: string
- `keyword`: string
- `keyword_mode`: string
- `conditions`: list of [probe.Condition](#probecondition)
- `follow_redirects`: boolean
- `tls_skip_verify`: boolean
- `fail_threshold`: integer
- `latency_threshold_ms`: integer
- `check_ssl`: boolean
- `check_domain`: boolean
- `paused`: boolean
- `muted_until_ms`: integer or null
- `group_id`: string or null
- `ssl_target_id`: string or null
- `created`: integer
- `updated`: integer
- `status`: string
- `status_since_ms`: integer
- `last_check_ms`: integer or null
- `last_latency_ms`: integer or null
- `last_ok`: boolean or null
- `last_status_code`: integer or null
- `last_error`: string
- `body`: string or null
- `headers`: object of string by name or ID
- `uptime_24h`: number or null

### sites.UptimeDay

- `day`: string
- `pct`: number or null
- `avg_ms`: integer or null
- `partial`: boolean
- `maintenance_s`: integer

### sites.CheckResult

- `ts_ms`: integer
- `ok`: boolean
- `status_code`: integer
- `latency_ms`: integer
- `error`: string

### sites.CheckView

- `ts_ms`: integer
- `ok`: boolean
- `status_code`: integer
- `latency_ms`: integer
- `error`: string
- `trigger`: string

### sites.Latency

- `ts_ms`: list of integer
- `ms`: list of integer
- `range`: string
- `step_s`: integer
- `down`: list of [sites.DownSpan](#sitesdownspan)

### sites.Uptime

- `uptime_pct`: object of number or null by name or ID
- `latency`: object of [sites.WindowLatency](#siteswindowlatency) or null by name or ID
- `days`: list of [sites.UptimeDay](#sitesuptimeday)

### sites.TargetView

- `id`: string
- `host`: string
- `port`: integer
- `enabled`: boolean
- `auto_created`: boolean
- `created`: integer
- `updated`: integer
- `muted_until_ms`: integer or null
- `group_id`: string or null
- `issuer`: string
- `subject`: string
- `serial`: string
- `error`: string
- `sans`: list of string
- `not_before_ms`: integer or null
- `not_after_ms`: integer or null
- `chain_valid`: boolean or null
- `hostname_ok`: boolean or null
- `last_checked_ms`: integer or null
- `last_ok_ms`: integer or null
- `warn_days`: integer or null
- `check_domain`: boolean
- `domain_on`: boolean
- `domain`: string
- `domain_expires_ms`: integer or null
- `domain_error`: string
- `domain_checked_ms`: integer or null
- `sites`: list of [sites.LinkedSite](#siteslinkedsite)
- `stale`: boolean
- `state`: string
- `days_left`: integer or null
- `domain_state`: string
- `domain_days_left`: integer or null

### status.Overview

- `items`: list of [status.Page](#statuspage)
- `objects`: list of [status.Object](#statusobject)
- `limit`: integer

### status.Input

- `slug`: string
- `title`: string
- `intro`: string
- `lang`: string
- `time_zone`: string
- `enabled`: boolean
- `indexed`: boolean
- `hide_incidents`: boolean
- `items`: list of [status.Item](#statusitem)
- `rid`: string or null

### status.Page

- `id`: string
- `code`: string
- `slug`: string
- `title`: string
- `intro`: string
- `lang`: string
- `time_zone`: string
- `enabled`: boolean
- `indexed`: boolean
- `hide_incidents`: boolean
- `items`: list of [status.Item](#statusitem)
- `created`: integer
- `updated`: integer

### backups.SourceDetails

- `id`: string
- `name`: string
- `type`: string
- `docker`: string
- `database`: string
- `present`: boolean
- `error`: string

### backups.WindowView

- `open_ms`: integer
- `close_ms`: integer or null
- `held`: boolean
- `allowed`: boolean

### backups.RepoUsage

- `repo_id`: string
- `server_name`: string
- `archived`: boolean
- `used_bytes`: integer
- `trash_bytes`: integer

### errtrack.Exception

- `type`: string, optional
- `value`: string, optional
- `module`: string, optional
- `mechanism`: [errtrack.Mechanism](#errtrackmechanism) or null, optional
- `frames`: list of [errtrack.Frame](#errtrackframe), optional

### errtrack.EventUser

- `id`: string, optional
- `username`: string, optional
- `email`: string, optional
- `ip_address`: string, optional

### errtrack.EventRequest

- `url`: string, optional
- `method`: string, optional
- `headers`: object of string by name or ID, optional

### errtrack.Breadcrumb

- `timestamp`: number, optional
- `type`: string, optional
- `category`: string, optional
- `level`: string, optional
- `message`: string, optional
- `data`: object of any JSON by name or ID, optional

### errtrack.SDK

- `name`: string, optional
- `version`: string, optional

### errtrack.Drops

- `rate`: integer
- `size`: integer
- `invalid`: integer
- `flood`: integer
- `budget`: integer

### errtrack.ProjectUsage

- `events`: integer
- `issues`: integer
- `unresolved`: integer
- `hub_full`: boolean

### groups.Counts

- `sites`: integer
- `ssl`: integer
- `servers`: integer
- `heartbeats`: integer

### groups.ItemError

- `code`: string
- `message`: string

### windows.Object

- `type`: string
- `id`: string
- `name`: string, optional

### sites.SLA

- `id`: string
- `name`: string
- `uptime`: number or null
- `down_s`: integer
- `maintenance_s`: integer
- `no_data_s`: integer
- `outages`: integer
- `avg_ms`: integer or null

### hostmetrics.MountSeries

- `used`: list of number or null
- `total`: list of number or null
- `pct`: list of number or null
- `pct_max`: list of number or null

### hostmetrics.FanSeries

- `avg`: list of number or null
- `max`: list of number or null

### hostmetrics.SensorSeries

- `kind`: string
- `avg`: list of number or null
- `max`: list of number or null

### sites.DownSpan

- `from_ms`: integer
- `to_ms`: integer

### sites.WindowLatency

- `avg_ms`: integer
- `p50_ms`: integer or null
- `p95_ms`: integer or null
- `p99_ms`: integer or null
- `coverage`: number

### sites.LinkedSite

- `id`: string
- `name`: string

### status.Object

- `kind`: string
- `id`: string
- `name`: string

### status.Item

- `kind`: string
- `id`: string
- `public_name`: string
- `metrics`: list of string
- `name`: string, optional

### errtrack.Mechanism

- `type`: string, optional
- `handled`: boolean or null, optional

### errtrack.Frame

- `filename`: string, optional
- `abs_path`: string, optional
- `module`: string, optional
- `function`: string, optional
- `lineno`: integer, optional
- `colno`: integer, optional
- `in_app`: boolean
- `pre_context`: list of string, optional
- `context_line`: string, optional
- `post_context`: list of string, optional
