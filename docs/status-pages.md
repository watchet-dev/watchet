# Status pages and reports

Two ways to show your clients how their services are doing: a public page they open without signing in, and uptime
figures you download or have sent to a channel after each week or month. The requirements are in the
[Stage 21 spec](spec/impl/stage-21/00-status-pages.md).

Every workspace member sees the **Status pages** and **Reports** sections. Changing pages, incident messages and
report schedules needs the `status.manage` permission, which a workspace owner grants like the other keys.

## Make a page

1. Open **Status pages** and choose **Add a page**.
2. Give it a title and a name in the address: 3 to 64 lower case letters, digits or dashes. The hub puts a random code
   before the name, for example `/status/7k2mxq4wdn/shop`, so the name need not be unique and nobody guesses the address.
   A page has no password: whoever has the address can open it.
3. Add what it shows. Nothing is on a page that you did not add, and a page that is on shows at least one object.
4. Set the language and the time zone of the page. **As in the visitor's browser** shows the page in English or
   Russian, whichever comes first in the browser's settings, and in English when neither does. Choose one language to
   show it to everybody. The title, the public names and the messages you write are not translated. The time zone does
   not depend on the visitor.
5. Turn on **The page is on** and save. While it is off, the address answers as if there were no such page.

To take back an address you gave out, change the name: the code changes with it, and the old address stops opening.

A workspace has one page. A hub admin can allow up to 10 in **Admin → Workspaces → Limits and access**.

Search engines are asked not to list the page until you turn on **Let search engines list the page**.

## What it can show

| Object | On the page |
| --- | --- |
| Site | state now, uptime of 90 days and a bar for each day |
| Heartbeat | the same |
| Server | state now and 24 hours of the values you choose: CPU, memory, the fullest disk |
| Backup job | which of the last 30 days had a backup, and on which it failed |
| Error project | how many errors came on each of the last 30 days |

An object shows under the name it has in Watchet, so give it a **public name** when that name is a host name or
otherwise not for visitors. The form shows the name visitors read.

Below come the incidents of the last 30 days: which object, when, for how long. Only outages of the page's sites,
heartbeats and servers count, not certificates, thresholds, backups or errors, and not downtime inside maintenance.
Turn on **Hide incidents** to leave this list and your messages out; the state and the uptime of the objects stay.

**Never on a page**, unless you put them in a name or a text yourself: addresses and host names of your sites and
servers, request headers, DNS records, reasons and error texts, the name of the workspace or of a maintenance window.

## Tell visitors more

- **About an incident**: open it under **Incidents** and write a message under **For status pages**, for example what
  you found and when it will be over. Each message shows with its time. Deleting it takes it off the page.
- **About maintenance**: a page shows running windows and the next start of those planned within 14 days, when they
  cover an object of the page. The **Text for status pages** of the [window](maintenance.md) is what visitors read;
  without it they read that work is planned.

## How fresh it is

The hub makes a page's data at most once a minute and gives every visitor the same copy from memory, so a page that
many people open during an outage does not load the hub. A change of state shows within about two minutes. What you
change on the page yourself is taken over at once, though a browser or a proxy may keep its copy for up to a minute.

Behind a proxy or a CDN, `/api/watchet/status/` may be cached: its answers carry `Cache-Control: public, max-age=60`
and an `ETag`.

## Reports

**Reports** shows, for all sites, a group or chosen ones, over 1 to 366 whole days:

| Column | Meaning |
| --- | --- |
| Uptime | the share of the time with data the site was up, never rounded up |
| Down | how long it was down outside maintenance |
| Outages | how many times it went down |
| Maintenance | how long it was down inside [maintenance windows](maintenance.md); it does not lower uptime |
| No data | time without checks: before the site was added, paused, or the hub was offline |
| Response time | the average of its checks |

Days begin at midnight in your time zone, and an hour belongs to the day it starts in. **Download CSV** gives the same
rows as a file for a spreadsheet. Figures go back as far as hourly check summaries are kept, 365 days unless a hub
admin changed it.

**Send now** at the top of the page sends the report you see, with its sites and days, to 1 to 10 channels one time.
You choose the channels, the language and whether to send [everything or a summary](#send-reports-by-schedule). No
schedule is made or changed. The link in the message opens the same report, except that a report of more than 30 chosen
sites opens with all sites.

## Send reports by schedule

**Add a schedule** sends a report to 1 to 10 of the workspace's channels after each month (on the 1st) or week (on
Monday), at the hour and in the time zone you choose. A workspace holds up to 20 schedules.

- **Everything**: the table of all sites and the CSV. Email gets the file attached, Telegram gets it as a document, a
  [webhook](webhooks.md) gets the figures in its `report` field. The other channels take no files: they get the table
  as text, cut with a link to the report when it is too long.
- **A summary**: the overall uptime, the worst sites and a link.

The link opens the report in Watchet and needs signing in. **Send now** in a schedule's row sends the report of the last
whole period at once, for example to try the channel; the next sending stays as planned. Each period is sent once: if
the hub was stopped at that hour, the report goes out within about an hour after it starts, and of several missed ones
only the last. When you move the hour of a report that is still to come today to one that has passed, it goes out at
once.

Deliveries are listed under **Notifications → History** with the event **Report** and are retried like alerts.

A schedule whose last channel was deleted, or that has no site left, sends nothing: its row says **Not sent** and why. The
dialogs that delete a channel, a group or a site name the schedules this would stop. Edit such a schedule to choose
another channel or other sites; a period it missed goes out with **Send now**. Each workspace can send 10 reports a
minute by hand.

After the hub is restored from a backup, reports that were already due are not sent, since the hub may have sent them
before the restore. The restore command lists them, and **Send now** sends one again.
