# MCP server

## Decisions

Owner, 2026-12-31:

- The server is a part of the hub, with one address and nothing to install, and is made with the official Go SDK.
- It signs in with the API tokens of Stage 26. OAuth, which ChatGPT in the browser needs, is left for later.
- About a dozen tools instead of one for each route: an assistant picks better from a short list.
- Application errors go out without the data of visitors: message, stack trace and tags only.
- An assistant changes only what its token allows, and a new token allows nothing. It never deletes.

## Manual checks

| ID | Steps | Result | Date | Commit |
| --- | --- | --- | --- | --- |
| S27-UI-1 | Make a token, connect a client with the command from the dialog, list the tools, ask for the overview; the dialog in English and Russian, desktop and phone. | pending | | |
