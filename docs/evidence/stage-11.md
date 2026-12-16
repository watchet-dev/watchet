# TCP and ping checks

## Manual checks

| ID | Steps | Result | Date | Commit |
| --- | --- | --- | --- | --- |
| S11-UI-1 | In the add sheet choose HTTP, TCP and Ping in turn: each shows only its fields; save a TCP and a ping check, edit both (the type stays fixed), see the type badge and target in the list, the type's settings on the detail page, the refusal message for a private address, the field messages, and the same in Russian; an existing HTTP site still opens, edits and checks. | Passed (agent run in a browser, English and Russian, on a hub upgraded from main with an HTTP site and its certificate target). The draft test with a refused target also marked the empty optional name as required; fixed in 2b2426c and checked again over the API. The ping-unavailable banner was not seen live: this hub has ping sockets. | 2026-12-16 | 9339a6a, 2b2426c |
| S11-A1 | On a hub of this branch: a TCP check to `example.com:443` and a ping check to a public host are up; with the workspace's private targets off, TCP and ping to a private, a loopback, a CGNAT and the hub's own address are refused; with the switch on, the private, CGNAT and own addresses are allowed and loopback is still refused. | Passed (agent run over the API). TCP to `example.com:443` up in 8 ms, ping to `one.one.one.one` up in 4 ms, `example.com:1` timeout. Private targets off: TCP and ping to RFC 1918, `127.0.0.1`, `::1`, `localhost`, CGNAT, `169.254.169.254`, the hub's LAN and tailnet addresses and its subnet broadcast refused with `not_allowed`. Switch on: private, CGNAT and own addresses saved; loopback, `localhost`, metadata and the subnet broadcast still refused. | 2026-12-16 | 9339a6a |

## Decisions

| IDs | Decision |
| --- | --- |
| S11-UI-1 | TCP and ping are check types inside Sites, sharing its list, uptime, history, incidents, thresholds, mute and maintenance; the section keeps the name "Sites" (owner, 2026-12-16). |
| S11-EGR-4, S11-PNG-1 | Ping uses only unprivileged ICMP datagram sockets from the standard library: no raw socket, no capability, no new dependency; the image, compose files and deploy stay unchanged (owner, 2026-12-16). |
| S11-A1 | Loopback stays refused with the workspace's private targets setting on (owner, 2026-12-16). |
| S11-LIM-1 | Create and edit of sites and certificate targets get a rate limit: the quota bounds how many exist, not how often a target changes (owner, 2026-12-16). Separate `sites.write` and `ssl.write` limiters with a burst of 20, so one full default quota of each can be created at once, as the memory profiles do. |
| S11-EGR-1, S11-EGR-2 | The reserved and documentation ranges are refused for every workspace check without the private targets setting, HTTP and certificate targets included, and the hub's subnet broadcasts always; egress tests that need a public address use well-known public resolver addresses instead of documentation ones. |
| S11-PNG-3 | A ping to an IPv6 address on a hub without IPv6 ping sockets says so in its own error, `ping: IPv6 not available on this hub`, and does not fall back to an IPv4 address of the host (owner, 2026-12-16). |
| S11-EGR-1, S11-LIM-1, S11-PNG-3, S11-VAL-5 | Confirmed at the end of the task: the reserved and documentation ranges are refused for all check types, certificate hosts keep their own write limit, and a hub without ping sockets keeps ping results uncounted and refuses new ping checks (owner, 2026-12-16). |
| S11-VAL-3, S11-MIG-2 | The domain expiry check of Stage 12 is HTTP-only, like `check_ssl`: it runs through the certificate target of an HTTPS site, which TCP and ping checks never have. |
| S11-API-1 | A check keeps its type: a type change would leave a different monitor under the same history and incidents. |
| S11-VAL-4 | A host name is resolved before the write transaction, so a slow resolver never holds the single SQLite writer; a name that does not resolve is saved and its checks report the DNS error. |
| S11-PNG-3, S11-VAL-5 | A hub without ping sockets stores ping results uncounted, as during a hub outage, so a hub setting never opens incidents; creating a ping check there is refused. |
| S11-VAL-1 | Non-ASCII names are converted to punycode without the UTS 46 mapping, which would need `golang.org/x/net/idna`. |
