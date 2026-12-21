# Webhook, ntfy and email channels

## Decisions

| IDs | Decision |
| --- | --- |
| S15-LIM-1 | An email to several recipients counts once per recipient; a day is the last 24 hours (owner, 2026-12-21). The counts live in `email_sends`, not in the delivery log, so deleting a channel or pruning the history cannot reset them; a failed attempt gives its reservation back, one that reached the server keeps it even when some recipients were refused. |
| S15-WH-2 | The hub generates the webhook secret and shows it in full once, after a create and after New secret (owner, 2026-12-21). |
| S15-CH-3 | Webhook and ntfy channels of the hub may reach LAN, Tailscale and Docker networks, as a workspace with private targets allowed; loopback, link-local, metadata and broadcast stay refused (owner, 2026-12-21). The SMTP server is the hub admin's and is reached through the hub's dialer, like the Telegram API. |
| S15-MAIL-3 | A 5xx answer of the mail server fails the attempt at once, a 4xx answer is retried; a refused recipient is left out while another is accepted. |
| S15-SMTP-2 | The test email uses the saved settings and counts against no limit; saving the settings does not connect to the server. |

## Manual checks

| ID | Steps | Result | Date | Commit |
| --- | --- | --- | --- | --- |
| S15-UI-1 | Browser check: Add channel in a workspace and in Admin → Hub alerts with and without SMTP settings. | pending | | |
| S15-UI-2 | Browser check: create, edit and test a webhook, an ntfy and an email channel; the webhook secret shows once and after New secret. | pending | | |
| S15-UI-3 | Browser check: Admin → Settings → Email saves, tests and removes the SMTP settings. | pending | | |
| S15-UI-4 | Browser check: the limits dialog and the overview show emails a day; a limit skip and known errors read translated, in English and Russian. | pending | | |
| S15-A1 | On the dev hub with a real SMTP server, a webhook receiver and a phone with ntfy, after the merge (owner). | pending | | |
