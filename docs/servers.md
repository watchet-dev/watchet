# Servers

An agent on each Linux server sends CPU, load, memory, swap, network, disk I/O, uptime, filesystem usage,
temperatures and fan speeds to the hub, and optionally the state of its Docker containers. The hub keeps the history, shows it in
charts and alerts when a server goes offline or crosses a threshold. Installing the agent is in the [agent
guide](agent.md).

Everyone in the workspace can see servers and their metrics. Adding, configuring and deleting servers needs the
permission "Add, edit and delete servers"; running commands on an agent needs "Run commands on servers".

## Add a server

On **Servers**, press **Add server**, give it a name and, optionally, tags, and review the collection settings
below. **Create install command** shows a command to run as root on the server. Copy it at once: it is shown once
and works once, for 30 minutes. The server page waits for the agent and shows "Connected" when it reports in.
If the command expired, press **New install command**.

**Rotate token** on the server page disconnects the agent at once and issues a new install command; rerun it on
the server. When the server has backups, the workspace also gets a "Backup read access" notice, because the agent
with the new token can read them. **Delete server** disconnects the agent, resolves its incidents and deletes its
metric history.

## Groups

Servers go into the workspace's groups, shared with sites, certificates and heartbeats: the **Group** field of
**Add server** and of the server's settings sets one. The list then shows a section per group and a **Group**
filter, as described in [Groups and bulk actions](sites.md#groups-and-bulk-actions). With "Add, edit and delete
servers", checkboxes select servers for the bar at the bottom, which moves them to a group or mutes and unmutes
them. Servers are not paused or deleted in bulk.

## Collection settings

Set them when adding the server or later on its **Settings** tab. The agent applies a change on its next tick.

| Setting | Default | Meaning |
| --- | --- | --- |
| Sample every, s | 10 | How often the agent reads the host, 5–60 seconds |
| Send every, s | 30 | How often it sends to the hub, 10–300 seconds |
| Disks every, s | 60 | How often it reads filesystem space and disk temperatures, 10–3600 seconds |
| Skip mounts | `/boot`, `/boot/*`, `/snap/*` | Up to 20 patterns; `*` matches any part |
| Skip network interfaces | `lo`, `veth*`, `docker*`, `br-*` | Up to 20 patterns |
| Monitor Docker containers | off | Collect the state, CPU and memory of containers |
| Alert when a container is removed | off | Treat a removed container as down instead of forgetting it |
| Keep the history of containers | off | Store their CPU and memory, see [Container history](#container-history) |

At most 50 containers per server are watched, the running ones first. On a server with more, those that just stopped
or started come before the others, so a stopped one still alerts.

Docker monitoring needs the agent in the `docker` group: rerun the install command with `--docker`. That group is
root-equivalent on the host. Container CPU and memory come from cgroup v2.

Filesystem usage matches what `df` reports. Each filesystem is counted once, and the hub keeps at most 64 mounts
per server. A mount that reports more than 1 PiB is left out, such as AWS EFS, which reports an artificial size.
The agent's log names such a mount once.

A filesystem that does not answer, such as a network share whose server is gone, does not hold up the others: they are
read as usual, and the disks on the server page show "Disk data is incomplete" until it answers again. Read-only
images (ISO, UDF, EROFS) are always full and are not listed.

## Temperatures

The agent reads the temperature sensors that Linux shows in `/sys/class/hwmon`. It needs no setting and no extra
rights, and a server without sensors, as most virtual machines are, shows no temperatures and never alerts on them.
There is one line per device:

- **CPU**: the hottest sensor of the processor. The server page also shows it in the CPU tile.
- Each disk by its name, such as `nvme0` or `sda`. NVMe disks work at once. SATA disks need the kernel module
  `drivetemp`: load it with `modprobe drivetemp`, and add it to `/etc/modules-load.d/` to keep it after a reboot.
- The other chips of the board by the name of the chip, such as `acpitz`. They are in the chart only and never alert,
  because many boards report wrong values there.

The chart shows the first five devices; press a name in its legend to show or hide a line. Graphics cards are not
collected. Temperatures and fans appear once the agent on the server is updated; an older agent keeps sending everything
else.

## Fans

The agent also reads the speed of the fans in `/sys/class/hwmon`, in revolutions per minute. A server that has any shows
the chart **Fan speed** under the temperatures; there is no alert, because a fan often stands still while the server is
cool. A fan is named after its chip and its label or number, such as `nct6798 fan2`. Boards list their fan headers even
when no fan is connected, and such a header reads 0 like a fan that stands still: the chart hides the lines that stayed at
0, and a press on the name in the legend shows them. Many boards need their sensor module first (`sensors-detect` from
the package `lm-sensors` finds it).

## Status

A new server is **Waiting for the agent** until the agent connects, then **Online**. It turns **Offline** when no
data arrives for 90 seconds or three send intervals, whichever is longer (three sample intervals when the agent
samples less often than it sends). After a hub restart, a loss of the
hub's internet access or the resume of a suspended workspace, the hub waits a little longer before it calls a
server offline.

The hub discards samples stamped more than 5 minutes in the future or older than it keeps raw data (at most 24
hours). A server whose clock is that wrong stays **Online**, but has no new data and its CPU, memory, disk and
container alerts cannot fire: its page and the list say how far its clock is ahead or behind. Correct the time on the
server, for example by turning on NTP.

While the hub is unreachable the agent keeps unsent data in memory, one hour by default
(`WATCHET_AGENT_BUFFER`, see [Configuration](configuration.md#agent)), and sends it after reconnecting, so the
history has no gap.

## Charts and history

The server page has the tabs **Overview** (charts of CPU, memory, disk, load, network, disk I/O, swap,
uptime, temperature and fan speed), **Containers** (with Docker monitoring on), **Disks**, **Incidents** and **Commands**,
**Thresholds** for members who manage alerts and **Settings** for members who manage servers.

Network traffic is that of the network cards: bonds, VLANs, bridges and VPN tunnels run over them and would count
twice. A server without a card of its own, such as a container, adds up all its interfaces. Likewise ZFS volumes do not
count in the disk I/O. A disk shows its growth per day once there are 24 hours of history, and when it will be full
after three days.

Charts cover 1 hour to 1 year, or a **Custom** range of up to 400 days. The hub picks the resolution: raw samples for
up to six hours, minute averages for up to seven days, hourly averages beyond. Minute data lags two to three minutes
behind, hourly data up to an hour. Disks, temperatures and fans have no raw samples: their last hour is shown in
minute averages too. Raw samples are kept for 24 hours, minute averages for 7 days and hourly averages for 365 days; a hub
admin changes this in **Admin → Settings → Data retention** (keeping less asks for the password, because the older
data is deleted).

### Container history

The **Containers** tab shows the last sample. To also keep the CPU and memory history of containers, turn on **Keep the
history of containers** in the server's **Settings**, or when you add the server. The agent needs no reinstall. Then
**History** next to a container shows its CPU, as a share of all cores of the server, and its memory, with the highest
value of each period as a band. The first values appear after about three minutes.

Minute averages are kept as long as those of the server (7 days), hourly averages for 30 days, which a hub admin changes
in **Admin → Settings → Data retention**. With 50 containers, the most the agent reports, a server adds about half a
million rows of minute averages, some 50 MB, to the hub's database. The history has a gap where the hub could not be
reached, unlike the charts of the server. A container that is created again under the same name continues its history.

## Alerts

| Alert | On by default | Opens when |
| --- | --- | --- |
| Server offline | yes | no data by the server's offline deadline |
| CPU high, Memory high | yes | above 90% for five minutes |
| Swap high | no | above 50% for ten minutes |
| Load high | yes | one-minute load above twice the core count for five minutes |
| Disk full | yes | any mount above 90% |
| CPU temperature high | yes | the CPU above 80 °C for five minutes |
| Disk temperature high | yes | any disk above 70 °C for five minutes |
| Container down | with Docker monitoring | a container that was running is down for two minutes |

A percentage alert resolves after two readings at least five points below the threshold, a temperature alert after two
readings at least 5 °C below it, and load after two readings at or below it. When a server stops sending its disks or
temperatures at all, their alerts resolve after 10 minutes, or three disk intervals when that is longer. Each hot disk has its own incident. A
Raspberry Pi starts to slow its processor down at 80 °C. A container that stops resolves its incident once it runs
again. A container that is removed and comes back under the same name within a day, as in an update, alerts too when it
does not start. A short Docker outage does not count: containers keep their last state until Docker has been unreachable for
the same two minutes.

Change thresholds for one server on its **Thresholds** tab, or for the whole workspace on
**Notifications → Rules** ([Alerting](alerting.md#rules)).

## Commands

The **Commands** tab lists what the hub asked the agent to do. **Request agent info** asks the agent for its
version, modules and state and waits up to 30 seconds. When the hub has a newer release than the agent, the
server shows "Update available" and the agent can be updated from here: see
[Remote updates](agent.md#remote-updates).
