# AI assistants

An AI assistant can ask your hub what is wrong and act on it: "which sites were down this week?", "why does the shop
throw errors since the last release?", "mute web-1 for an hour". The hub speaks the
[Model Context Protocol](https://modelcontextprotocol.io) (MCP) itself, there is nothing to install next to it.

Like the [API](api.md) it stands on, this is a **beta** until version 1.0.

## Connect

1. Make an [API token](api.md#make-a-token) in **Account → API tokens**. Without a tick the assistant only reads.
2. Give the assistant the address `https://watchet.example.com/api/watchet/mcp` (with your hub's name) and the token in
   the `Authorization` header.

**Claude Code**

```sh
claude mcp add --transport http watchet https://watchet.example.com/api/watchet/mcp \
  --header "Authorization: Bearer $WATCHET_TOKEN"
```

**Codex**, in `~/.codex/config.toml`; it reads the token from the variable `WATCHET_TOKEN`:

```toml
[mcp_servers.watchet]
url = "https://watchet.example.com/api/watchet/mcp"
bearer_token_env_var = "WATCHET_TOKEN"
```

**Others**, such as VS Code and Cursor, have settings of their own for a remote MCP server: give them the address, the type
"HTTP" and the header `Authorization: Bearer` with the token. Keep the token out of files that you share.

Assistants that sign in only with OAuth, such as ChatGPT in the browser, cannot connect yet.

## What it can do

Every assistant reads: the overview, sites, servers with their load, incidents, application errors, database backups and
heartbeats of the token's workspace.

It changes only what you ticked for the token:

| Tick | The assistant can |
|---|---|
| Plan, start and end maintenance windows | Start maintenance now and end it |
| Add, edit, pause and check sites and certificates | Mute a site or a certificate, check a site now |
| Add and edit servers | Mute a server |
| The one for heartbeats | Mute a heartbeat |
| Edit alert rules and acknowledge incidents | Acknowledge an incident |

It never deletes anything, even with a token that may. The audit log names the token of every change.

## What it sees

What the assistant reads goes to the company that runs its model. Of an application error it gets the message, the stack
trace and the tags, without the visitor: no user, address, request, breadcrumbs or extra data. If your messages or tags
hold personal data themselves, clean them [in the SDK](errors.md) or do not connect an assistant.

Texts of errors and answers of sites come from outside, and someone may write instructions for an assistant into them.
The hub tells the assistant to treat them as data, but no assistant is immune: tick only what you would let it do by
mistake.

One question can take several requests of the [120 a token has at once](api.md#errors).
