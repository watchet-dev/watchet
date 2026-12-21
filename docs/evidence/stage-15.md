# Webhook, ntfy and email channels

## Decisions

| IDs | Decision |
| --- | --- |
| S15-LIM-1 | An email to several recipients counts once per recipient, refused ones included once the server took the message; a day is the last 24 hours (owner, 2026-12-21). The counts live in `email_sends`, not in the delivery log, so deleting a channel or pruning the history cannot reset them; a failed attempt gives its reservation back, one that reached the server keeps it even when some recipients were refused. |
| S15-WH-2 | The hub generates the webhook secret and shows it in full once, after a create and after New secret (owner, 2026-12-21). |
| S15-CH-3 | Webhook and ntfy channels of the hub may reach LAN, Tailscale and Docker networks, as a workspace with private targets allowed; loopback, link-local, metadata and broadcast stay refused (owner, 2026-12-21). The SMTP server is the hub admin's and is reached through the hub's dialer, like the Telegram API. |
| S15-MAIL-3 | A 5xx answer of the mail server fails the attempt at once, a 4xx answer is retried; a refused recipient is left out while another is accepted. |
| S15-SMTP-2 | The test email uses the saved settings and counts against no limit; saving the settings does not connect to the server. |
| S15-WH-1, S15-NTFY-1, S15-SMTP-1 | A stored secret goes only to the host it was entered for: moving a webhook URL, an ntfy server or the SMTP server to another host needs the header values, the token or the password entered again (owner, 2026-12-21). |
| S15-MAIL-2 | One message goes to all recipients with every address in `To`, so the team sees who got it and can reply to all (owner, 2026-12-21). |
| S9-MSG-4 | The test notification says "Watchet can send alerts here", which fits every channel type (owner, 2026-12-21). |
| S15-WH-4 | Every non-2xx answer is retried, 4xx included, and error texts may name the receiver's host (without the path, query or headers), also for observers (owner, 2026-12-21). |

## Manual checks

| ID | Steps | Result | Date | Commit |
| --- | --- | --- | --- | --- |
| S15-UI-1 | Browser check: Add channel in a workspace and in Admin → Hub alerts with and without SMTP settings. | Pass: own hub on a free port with a local SMTP server and a webhook receiver. The type step, in English and Russian, lists the hub bot (disabled without a bot), an own bot, Webhook, ntfy and Email. Without SMTP settings Email is disabled with "This hub cannot send email: SMTP is not set up yet." and the admin link to Admin → Settings → Email; with them it is enabled. The Telegram setup link first sat under the Email entry and the links opened Settings at the top; after the fixes each link sits under its own entry and lands on its section (`96aa904`, `ba95698`). | 2026-12-21 | `db23679`, `ba95698` |
| S15-UI-2 | Browser check: create, edit and test a webhook, an ntfy and an email channel; the webhook secret shows once and after New secret. | Pass: a webhook with an `Authorization` header showed its secret once with Copy and the warning; reopened, it read "Current secret: ••••…" with the header masked. New secret asked to confirm and showed the new secret once. Changing the URL kept the header, and the test reached the receiver with it. An ntfy channel saved and its test was sent. An email channel took recipients separated by commas and new lines and listed them; a bad, a repeated and an eleventh address gave translated errors. The ntfy token was set, kept on edit and removed with "Remove the stored token", in both languages (`96aa904`). | 2026-12-21 | `db23679`, `96aa904` |
| S15-UI-3 | Browser check: Admin → Settings → Email saves, tests and removes the SMTP settings. | Pass, in English and Russian: the password field stays empty with a masked placeholder and the daily limit shows the sends of the last 24 hours. A save keeps its values after a reload. TLS and STARTTLS switch the default port and keep a custom one. A bad host and sender show field errors, a refused login reads "The mail server refused the user name or password.", and a user without a password is refused. The test email arrived. Remove asks to confirm and empties the form. | 2026-12-21 | `db23679` |
| S15-UI-4 | Browser check: the limits dialog and the overview show emails a day; a limit skip and known errors read translated, in English and Russian. | Pass: the limits dialog shows "Emails a day", and the overview reads "Emails a day 9 of 10" and "Писем в сутки 9 из 10". A test over the workspace limit reads "Skipped: the workspace reached its daily email limit." and its Russian form. The history shows the skip and the webhook errors (a server error, a refused network) and email errors, translated in both languages. The Russian label of the limits dialog was not opened; it shares its catalog key with the overview. | 2026-12-21 | `db23679` |
| S15-A1 | On the dev hub with a real SMTP server, a webhook receiver and a phone with ntfy, after the merge (owner). | pending | | |
