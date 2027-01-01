# AI assistants

An AI assistant can ask your hub what is wrong and act on it: "which sites were down this week?", "why does the shop
throw errors since the last release?", "mute web-1 for an hour", "watch these three domains". The hub speaks the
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

Every assistant reads: the overview, sites, certificates, servers with their load, incidents, application errors,
database backups, heartbeats and status pages of the token's workspace.

It changes only what you ticked for the token:

| Tick | The assistant can |
|---|---|
| Plan, start and end maintenance windows | Start maintenance now and end it |
| Add, edit, pause and check sites and certificates | Create and change HTTP, TCP, ping and DNS checks with their [conditions](sites.md#conditions-on-the-response), and certificates; mute them; check a site now |
| Add and edit servers | Mute a server |
| Add, edit and pause heartbeats, and see their ping URLs | Create, change and mute a heartbeat |
| Edit status pages and incident messages | Create and change a status page; a new one stays off until you ask to turn it on |
| Edit alert rules and acknowledge incidents | Acknowledge an incident |

It never deletes anything and never changes alert rules, even with a token that may. The audit log names the token of
every change.

Some things stay in the interface. The headers and the body of a site's request often hold secrets, so the assistant
neither sees nor sets them, and it cannot move a site that sends them to another server. The address a heartbeat waits
for is a secret too: copy it from the heartbeat's page.

## What it sees

What the assistant reads goes to the company that runs its model. Of an application error it gets the message, the stack
trace and the tags, without the visitor: no user, address, request, breadcrumbs or extra data. If your messages or tags
hold personal data themselves, clean them [in the SDK](errors.md) or do not connect an assistant.

## Instructions from strangers

Some texts that the assistant reads were written by others, who may put instructions for it there:

- **Application errors**, and the incidents about them: any visitor can cause an error, and whoever has the DSN of a
  project, which is public on a web page, can send a made-up one.
- **Failures a heartbeat reports**: the first 500 characters of what the job sent.
- **DNS records** that a check got instead of the expected ones, and the issuer of a certificate.
- **Everything else in the same conversation**: a web page, a repository or a mail can ask the assistant to use the tools
  of your hub.

What a site answers is never among them: a failed check names only the condition that was not met.

The hub tells the assistant that such texts are data, but no assistant is immune. An assistant that believes them could
change what you ticked, or create a check whose address carries what it has read to a stranger's server. So:

- tick only what you would let it do by mistake, and keep a token without ticks for questions;
- let your client ask you before each tool that changes something.

## Limits

One question can take several requests of the [120 a token has at once](api.md#errors).
