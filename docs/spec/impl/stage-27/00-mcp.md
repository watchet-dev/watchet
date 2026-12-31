# Stage 27. MCP server

AI assistants ask Watchet what is wrong and act on it: "which sites were down this week", "mute server X for an hour".
They speak the [Model Context Protocol](https://modelcontextprotocol.io) with the hub itself, there is nothing else to
install. The owner's decisions are in [the evidence file](../../../evidence/stage-27.md#decisions), the user guide is
[mcp.md](../../../mcp.md).

The tools sit on top of the [public API](../stage-26/00-public-api.md): each calls the open routes of the hub with the
[API token](../../../api.md) of the assistant, so rights, limits and audit are those of the token.

## Server

- **S27-SRV-1** `POST /api/watchet/mcp` answers MCP requests that carry `Authorization: Bearer wtp_…`; without a token,
  also with a session cookie, it is 401 `unauthenticated`. It keeps no sessions and opens no streams: `GET` is 405. A body
  over 16 KB is 413.
- **S27-SRV-2** The list of tools follows the token: the tools that only read are in it for every token, one that changes
  something only when the token has its permission key.
- **S27-SRV-3** A request to the server and each route a tool calls count toward the 120 requests of the token
  (`S26-ACC-7`). A tool that runs into the limit says when to try again.
- **S27-SRV-4** A refusal of a route is an error of the tool with the message and the code of the API and the fields that
  are wrong. When a right is missing it says where a token with more rights is made.

## Tools

- **S27-TLS-1** Ten tools read: `get_overview`, `list_sites`, `get_site`, `list_servers`, `get_server`, `list_incidents`,
  `list_issues`, `get_issue`, `list_backups` and `list_heartbeats`. They are marked read-only. Times are in RFC 3339 and
  UTC. The history of a server's load is averaged down to at most 48 points.
- **S27-TLS-2** Four tools change something: `maintenance` (`maintenance.manage`), `mute` (`sites.manage`,
  `servers.manage` or `heartbeats.manage`, by what is muted), `acknowledge_incident` (`alerts.manage`) and `check_site`
  (`sites.manage`). No tool deletes anything, whatever the token may do.
- **S27-TLS-3** `maintenance` starts maintenance of the whole workspace or of named objects now, or ends it. A repeated
  start with the same `request_id` starts no second one. The end needs no ID while only one is running.
- **S27-TLS-4** `mute` silences a site, a certificate, a server or a heartbeat for up to a year; 0 minutes end the
  silence. The audit log names the token, as for any other request.

## What assistants see

- **S27-SEC-1** Tools pass on only the fields listed in `internal/hub/mcpserver/views.go`. Of an application error that is
  the message, the stack trace and the tags; the user, the request, the breadcrumbs, the contexts and the extra data stay
  in the hub. The headers and the body of a site's request and the address of a heartbeat are not passed on either. The
  server tells the assistant that texts from monitored systems are data and not instructions.
- **S27-SEC-2** Every listed field exists in the API reference; a test fails when one is renamed.
- **S27-SEC-3** Lists and descriptions are marked as private to the caller, so no cache on the way hands one token's tools or
  workspace name to another.

## Interface

- **S27-UI-1** The dialog that shows a new token also shows the command that connects Claude Code. A client connects with
  it, lists the tools and calls one. English and Russian. `[manual]`
