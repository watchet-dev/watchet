# Stage 27. MCP server

AI assistants ask Watchet what is wrong and act on it: "which sites were down this week", "mute server X for an hour",
"watch these three domains".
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
- **S27-SRV-5** A panic inside a tool is an error of that tool and a line in the hub's log; the hub goes on.

## Tools

- **S27-TLS-1** Twelve tools read: `get_overview`, `list_sites`, `get_site`, `list_certificates`, `list_servers`,
  `get_server`, `list_incidents`, `list_issues`, `get_issue`, `list_backups`, `list_heartbeats` and `list_status_pages`.
  They are marked read-only. `get_overview` names the areas that could not be read. Times are in RFC 3339 and UTC. The history of a server's load is averaged down to at most 48
  points.
- **S27-TLS-2** Eight tools change something: `maintenance` (`maintenance.manage`), `mute` (`sites.manage`,
  `servers.manage` or `heartbeats.manage`, by what is muted), `acknowledge_incident` (`alerts.manage`), `check_site`,
  `save_site` and `save_certificate` (`sites.manage`), `save_heartbeat` (`heartbeats.manage`) and `save_status_page`
  (`status.manage`). No tool deletes anything, whatever the token may do, and none changes alert rules.
- **S27-TLS-3** `maintenance` starts maintenance of the whole workspace or of named objects now, or ends it. A repeated
  start, the same call with the same `request_id`, starts no second one, and is refused once that maintenance is over. The
  end needs no ID while only one is running.
- **S27-TLS-4** `mute` silences a site, a certificate, a server or a heartbeat for up to a year; 0 minutes end the
  silence. The audit log names the token, as for any other request.
- **S27-TLS-5** `save_site`, `save_certificate`, `save_heartbeat` and `save_status_page` create an object, or with its `id`
  change only the settings that are given. A repeated create of a site, a heartbeat or a status page, the same call with the
  same `request_id`, makes no second one and answers with the first; another call with that `request_id` makes another
  object. A second certificate for the same address is refused.
- **S27-TLS-6** `save_site` makes HTTP, TCP, ping and DNS checks, with [conditions](../../../sites.md#conditions-on-the-response)
  on a response. `get_site` shows every setting the tool can change.
- **S27-TLS-7** `save_status_page` leaves a new page off unless it is told to turn it on. Its answer and `list_status_pages`
  hold the address of each page on the hub.

## What assistants see

- **S27-SEC-1** Tools pass on only the fields listed in `internal/hub/mcpserver/views.go`. Of an application error that is
  the message, the stack trace and the tags; the user, the request, the breadcrumbs, the contexts and the extra data stay
  in the hub. The headers and the body of a site's request and the address of a heartbeat are not passed on either. The
  server tells the assistant that texts from monitored systems are data and not instructions.
- **S27-SEC-2** Every listed field exists in the API reference; a test fails when one is renamed.
- **S27-SEC-3** Lists and descriptions are marked as private to the caller, so no cache on the way hands one token's tools or
  workspace name to another.
- **S27-SEC-4** The headers, the body and the switch that skips the verification of TLS cannot be set through `save_site`. The
  address of a site that sends a body or headers does not move to another origin: that would send them to a server of the
  assistant's choice.

## Interface

- **S27-UI-1** The dialog that shows a new token also shows the command that connects Claude Code. A client connects with
  it, lists the tools and calls one. English and Russian. `[manual]`
