# Maintenance windows

A maintenance window is planned work: an update, a deploy, a move to another server. While it runs, checks go on and
incidents are recorded as usual, but nobody is alerted, and downtime does not count against uptime. The requirements
are in the [Stage 20 spec](spec/impl/stage-20/00-maintenance-windows.md).

Every workspace member sees the **Maintenance** section. Planning, starting, ending, editing and deleting windows need
the `maintenance.manage` permission, which a workspace owner grants like the other keys.

## Plan a window

1. Open **Maintenance** and choose **Plan a window**.
2. Name it, for example "Server updates". Only the workspace's members see the name.
3. Pick how it repeats: **Once**, **Every day**, **Every week** on the weekdays you choose, or **Every month** on the
   day of the first start. In a month without that day the window falls on the month's last day.
4. Set the start, the time zone and the length, from 1 minute to 7 days (at most 24 hours for a daily window). The
   zone is yours by default. A repeating window keeps its local time across clock changes, and can have a last date.
5. Choose what it covers: the **Whole workspace**, or chosen groups, sites, servers and heartbeats.
6. If a [status page](status-pages.md) shows some of it, write the **Text for status pages** that visitors read about
   the work.

A group stands for what it holds up to 2 minutes before the window starts, and a window of the whole workspace also
covers what is added while it runs. A workspace holds up to 100 windows that are planned or running.

## Start and end now

**Start now** opens a window at once for the number of minutes you pick, for work nobody planned. **End now** on a
running window ends it early; a repeating window still comes at its next time.

## What a window holds back

| Covered object | Held back |
| --- | --- |
| Site | down and slow alerts; the alerts of its certificate and domain once every site of that certificate is covered |
| Server | offline, its thresholds, containers, and its backups |
| Heartbeat | missed and failed runs |
| Group | the same for everything in it, and for certificate hosts without a site |
| Whole workspace | all of the above and new or returning errors |

Notices that can never be turned off, such as an unexpected deletion of backups or a hub admin joining, are always
sent.

After the window:

- A problem that is over by then sends nothing.
- A site that is still down is checked once more, and its alert goes out only if that check fails too, or if none ran
  within 3 minutes. Servers and heartbeats that are still down alert within a minute.
- New and returning errors come as one message per project with their number, or as two when the two alerts go to
  different channels.

A problem you were told about before the window and that ends inside it still sends its recovery at once.

## Uptime

The time a site or a heartbeat was down inside a window that covered it leaves the uptime figures; time it was up
counts as usual. On a site's uptime bars a day that was down only inside windows is blue, and the tooltip of any day
says how long it was down during maintenance.

The past is fixed: a window cannot start in the past, and editing or deleting one changes only what is ahead. Deleting
a running window ends it now. Past windows stay in the list as long as hourly check summaries are kept, 365 days
unless a hub admin changed it.

## Window or mute

The [mute](alerting.md#mute) of a single object only silences its alerts: downtime still counts against uptime, and
single notices are dropped instead of being sent later. Use a window for planned work, and a mute for an object whose
alerts you do not need for a while.
