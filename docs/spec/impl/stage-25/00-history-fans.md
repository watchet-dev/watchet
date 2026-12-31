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
