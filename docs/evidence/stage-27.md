# MCP server

## Decisions

Owner, 2026-12-31:

- The server is a part of the hub, with one address and nothing to install, and is made with the official Go SDK.
- It signs in with the API tokens of Stage 26. OAuth, which ChatGPT in the browser needs, is left for later.
- About a dozen tools instead of one for each route: an assistant picks better from a short list.
- Application errors go out without the data of visitors: message, stack trace and tags only.
- An assistant changes only what its token allows, and a new token allows nothing. It never deletes.

Owner, 2027-01-01:

- An assistant also creates and changes sites, certificates, heartbeats and status pages: these are everyday actions, and
  the tick of the token guards them. One tool does both for each, so the list stays short.
- Alert rules stay out.

## Manual checks

| ID | Steps | Result | Date | Commit |
| --- | --- | --- | --- | --- |
| S27-UI-1 | Make a token, connect a client with the command from the dialog, list the tools, ask for the overview; the dialog in English and Russian, desktop and phone. | Pass: Claude Code connects with the command and reports the server as connected. A token for maintenance and sites gets 13 tools, the ten that read and three that change; the overview answers with the counts of the workspace. The older revision of the protocol and the newest one both answer. The dialog shows the command under the example for scripts and copies it whole; in Russian on a phone it fits and nothing scrolls sideways. | 2026-12-31 | c6929c1c |
| S27-TLS-5, S27-TLS-6, S27-TLS-7 | Connect Claude Code with a token for sites, heartbeats and status pages and ask it in plain words for an HTTP check with a JSON condition, a DNS and a TCP check, a certificate, a heartbeat and a status page, then to change three of them and to open the page. | Pass: it made and changed all of them with the tools alone. The second condition joined the first, the page stayed off until it was asked to open it, and the audit log names the token of every change. | 2027-01-01 | e042dfd5 |
