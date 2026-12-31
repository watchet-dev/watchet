# Stage 25. Container history and fan speeds

Two additions to the server metrics of [Stage 3](../stage-3/00-brief.md). The CPU and memory use of a container, which
the page showed only for the last sample, gets a history. And the agent reads the fans next to the temperatures, so a
fan that stands still under a hot processor can be seen.

## Container history

- **S25-CH-1** Migration `0044_container_history.sql` adds `servers.docker_history` (off), the setting
  `retention_containers_1h_d` (30) and the empty tables `container_metrics_1m` and `container_metrics_1h` with the key
  `(server_id, ts, container)`. `docker_history` is a field of the server like `docker_alert_removed` (S3-CFG-1). Rows
  are written only for a server with both Docker monitoring and the history on; turning it off keeps what is stored
  until its retention ends.
- **S25-CH-2** The newest sample of a live message adds the CPU and memory of its containers to the row of its minute as
  sums, highest values and counts; a container without a value, as a stopped one, adds nothing. A message received
  twice counts once. A server gets at most 50 containers per minute, the length of the list of an agent; the history
  has a gap for the time the hub was not reachable, because buffered samples carry no containers, and
  while its disk is low (S3-ING-3).
- **S25-CH-3** Hours are rolled up from the minutes with the disks (S3-ROL-5). Minutes are kept as long as the other
  minute metrics (`retention_1m_d`), hours for `retention_containers_1h_d` days (1 to 3650). A lower value is confirmed
  like every retention setting (S0-SET-5). A deleted server or workspace takes its rows with it.
- **S25-CH-4** `GET servers/{id}/metrics/containers?name=&from=&to=&res=`, policy Member, with the axis, the limits and
  the errors of the disk series (S3-API-7), returns `{res, step_s, ts_ms, cpu, cpu_max, mem, mem_max}`: averages and
  highest values, CPU in percent of the whole host, memory in bytes, `null` where nothing was recorded. The
  steps of the minute tier are the send interval, rounded up to whole sample intervals and then to whole minutes,
  because a message carries the containers once. A missing `name` or one over 128 bytes → 400. A container without
  history → 200 with `null` values.
- **S25-CH-5** The settings of a server and the add dialog offer "Keep the history of containers" under Docker
  monitoring. Every row of the Containers tab opens a drawer with the CPU and the memory of the container and the range
  picker of the page; with the history off it says so and still shows what is stored. English and Russian. `[manual]`

## Fan speeds

- **S25-FAN-1** The agent reads `fan*_input` of the hwmon chips whose temperatures it may read (S3-COL-10, so no
  graphics cards) with every sample, on a goroutine for each chip next to that of its temperatures (S3-COL-11): fans
  that do not answer are left out of the sample and hold up nothing else. A fan is named after its chip and its label
  (`dell_smm Processor Fan`), else its number (`nct6798 fan2`), else the chip alone when it has one fan (`pwmfan`). Of
  chips with the same name the second and later get a number, in the order of their devices. The sample carries
  `fans`: `[{"name":"pwmfan","rpm":1210}]`, `rpm` 0 for a fan that stands still and `null` for one that could not be
  read or reports over 100000; `[]` on a server without fans; at most 64. An older hub ignores it.
- **S25-FAN-2** `fans` is read like `temps` (S3-ING-12): an odd entry or value costs only itself, and a server has at
  most 64 tracked fans. An older agent sends none. The newest list is `Latest.fans`; a server that stops sending the
  group loses it after the time of S3-THR-9. There is no alert: a fan often stands still while the board is cool.
- **S25-FAN-3** Migration `0045_fans.sql` adds the empty tables `fan_metrics_1m` and `fan_metrics_1h`. Minutes are
  merged at ingest, hours rolled up, both kept and deleted like the temperatures (S3-ROL-7). A reading of 0 counts, one
  of `null` does not.
- **S25-FAN-4** `GET servers/{id}/metrics/fans`, policy Member, like the temperatures route (S3-API-11): 200
  `{res, step_s, ts_ms, fans: {<name>: {avg, max}}}`, `fans` `{}` on a server without any.
- **S25-FAN-5** The Overview tab has a chart "Fan speed" in revolutions per minute under the temperatures, only on a
  server with fans. The fans that turned in the range come first and show, at most five; the others, such as the empty
  headers of a board, are in the legend. English and Russian. `[manual]`
