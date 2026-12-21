# Stage 11. TCP and ping checks

Two check types join the HTTP site check in Sites: a TCP check connects to `host:port` (databases, SMTP, SSH), a
ping check sends ICMP echo requests (routers, NAS, VPN gateways) and tells a dead app from a dead host. They share
the list, the scheduler, uptime, history, incidents, thresholds, mute and pause of [Stage 2](../stage-2/00-brief.md),
and count in the `sites` quota. The hub's own security comes first: every target goes through the egress guard,
ping needs no privilege, and nothing from a target reaches users beyond up or down, latency and a short error
class.

## Data

- **S11-MIG-1** Migration `0016_site_types.sql` rebuilds `sites` with `type` (`http`, `tcp`, `ping`; default
  `http`), `host` and `port`. Every existing row becomes `http` and keeps its id and every column; its
  `site_state`, `site_status_log`, `site_checks`, `site_checks_1h` and `ssl_target_sites` rows, its incidents and
  its schedule stay attached, and the foreign key check passes after the upgrade.
- **S11-MIG-2** The table enforces per type: `http` has a `url` of 8 to 2048 bytes, an empty `host` and no `port`;
  `tcp` has an empty `url`, a `host` and a `port` 1–65535; `ping` has an empty `url`, a `host` and no `port`. A
  `tcp` or `ping` row keeps the HTTP fields at their defaults: GET, no body, headers or keyword, no
  `tls_skip_verify`, no `check_ssl` and no `check_domain`.

## API and validation

Additions to the Stage 2 [API](../stage-2/03-api.md): `Site` and the list item carry `type`, `host` (`""` for
`http`) and `port` (`null` for `http` and `ping`); `url` is `""` for `tcp` and `ping`. The writable fields of
create, PATCH and the draft test add `type`, `host` and `port`.

- **S11-API-1** `type` is `http`, `tcp` or `ping`; omitted on create it is `http`, so existing clients keep
  working. A PATCH naming another type → `validation` `not_allowed` on `type`: a check keeps its type.
- **S11-API-2** The list filter `q` also matches `host`.
- **S11-VAL-1** `host` of `tcp` and `ping` is required. Spaces around it are trimmed; it is lower-cased and a
  trailing dot removed; a non-ASCII DNS name is converted label by label to punycode (`xn--`, without the UTS 46
  mapping); the result then follows the DNS name rules of S2-VAL-1. An IP literal (IPv6 with or without brackets,
  no zone) is stored in canonical form. A scheme, userinfo, path, port or any other character → `validation`
  `invalid`.
- **S11-VAL-2** `port` is required for `tcp`, 1–65535 (`out_of_range`); `ping` and `http` refuse `port`, and `http`
  refuses `host` (`not_allowed`).
- **S11-VAL-3** `tcp` and `ping` refuse `url`, `method`, `body`, `headers`, `expected_status`, `keyword`,
  `keyword_mode`, `follow_redirects`, `tls_skip_verify`, `check_ssl` and `check_domain` (`not_allowed`) and store
  `check_domain` off. `name`, `interval_s`,
  `timeout_ms`, `fail_threshold`, `latency_threshold_ms`, `tags` and `muted_until_ms` follow S2-VAL-2, S2-VAL-3
  and S2-VAL-6; an empty name becomes the host.
- **S11-VAL-4** Save-time guard, for create, PATCH and the draft test: an IP literal is checked with
  `egress.Allows` and the workspace's private-target flag; a host name is resolved once before the write
  transaction (at most 5 s) and every address is checked the same way inside it. Any refused address →
  `validation` `not_allowed` on `host`. A name that does not resolve is saved; its checks then fail with a DNS
  error.
- **S11-VAL-5** While the hub cannot open an unprivileged ICMP socket (S11-EGR-4), creating a ping check →
  `validation` `ping_unavailable` on `type`.
- **S11-LIM-1** Create and PATCH of sites count against one limit per user and workspace, `sites.write`, and
  create and PATCH of SSL targets against another, `ssl.write`: each 10 a minute with a burst of 20 (one full
  default quota). Over it → 429 `rate_limited` with `Retry-After`, and nothing is written. Check now and the
  draft test keep their own limits; both names join the fixed limiter list of
  `watchet_ratelimit_rejected_total`.

## Egress guard

- **S11-EGR-1** Besides S1-EGR-3, `Allows` refuses unless `AllowPrivate`: `192.0.0.0/24`, `192.0.2.0/24`,
  `192.88.99.0/24`, `198.18.0.0/15`, `198.51.100.0/24`, `203.0.113.0/24`, `240.0.0.0/4`, `100::/64`,
  `2001:2::/48`, `2001:10::/28`, `2001:20::/28`, `2001:db8::/32`, `3fff::/20`, `5f00::/16` and `fec0::/10`.
  The IPv4-translated prefix `::ffff:0:0:0/96` carries IPv4 in its last 32 bits like the prefixes of S2-EGR-1.
  This holds for every workspace client: HTTP checks, certificate targets, TCP and ping.
- **S11-EGR-2** The broadcast address of every IPv4 subnet of the hub's interfaces (prefixes up to `/30`) is
  always refused, with or without `AllowPrivate`; it is part of the hub address refresh of S1-EGR-3.
- **S11-EGR-3** `ResolveWorkspace(ctx, workspaceID, host)` resolves the host once (an IP literal without DNS,
  test hosts of S2-EGR-4 first) and checks every address with the workspace's current policy. One refused address
  refuses the whole target with `ErrNotAllowed`; no address is a DNS not-found error; a retirement of the
  workspace's clients while it runs → `ErrNotAllowed`. It returns the addresses unmapped, without duplicates, in
  resolver order; TCP and ping use only these addresses and never resolve again.
- **S11-EGR-4** `DialWorkspaceAddr` connects over TCP to one returned address through the workspace dialer
  (its `Control` check and the retirement of S2-EGR-3), bounded only by the caller's context. `DialPing` opens an
  unprivileged ICMP datagram socket (`SOCK_DGRAM` with `IPPROTO_ICMP` or `IPPROTO_ICMPV6`: never a raw socket,
  never `SO_BROADCAST`, no capability), checks the address with the workspace's current policy and retirement
  right before `connect`, and connects the socket to it. A socket that cannot be created (`EACCES`, `EPERM`,
  `EPROTONOSUPPORT`, `EAFNOSUPPORT`, or a hub built for another OS than Linux) is `ErrPingUnavailable`.

## Probes

- **S11-TCP-1** A TCP check resolves through S11-EGR-3, then connects to each address in turn until one
  connects, all within the check's timeout. It sends and reads nothing and closes the connection at once. Up on
  a connection; the latency is the time from the start to the connection.
- **S11-PNG-1** A ping check resolves through S11-EGR-3 and uses the first address, moving to the next only when
  the socket cannot reach it (no route). It sends 3 echo requests with a fixed 16-byte payload, `min(500 ms,
  timeout / 3)` apart, and waits until all are answered, the timeout passes, or 1 s has passed since the last
  request with at least one reply. Up when at least one reply came; the latency is the mean round trip of the
  replies.
- **S11-PNG-2** A reply counts only when it is an echo reply (type 0 for IPv4, 129 for IPv6) with code 0, the
  socket's identifier, a sequence number this check sent and that is not answered yet, the target address as
  source and the payload sent; anything else is ignored. A read takes at most 1500 bytes, a check reads at most
  64 datagrams, and malformed input never panics (fuzz target `FuzzParseEchoReply`).
- **S11-PNG-3** A ping check on a hub without ping (`ErrPingUnavailable`) stores a `not_counted` check with the
  error `ping: not available on this hub` and leaves the status, counters and incidents unchanged, as a check
  during a hub connectivity outage does. An IPv6 address on a hub that opens IPv4 ping sockets but not IPv6 ones
  (`ErrPingIPv6Unavailable`) is handled the same way with the error `ping: IPv6 not available on this hub`, and
  the check does not move on to an IPv4 address of the host.
- **S11-ERR-1** TCP and ping results carry only up or down, the latency and one error class: `timeout`,
  `connect: refused`, `connect: reset`, `connect: unreachable`, `connect: failed`, `dns: no such host`,
  `dns: lookup failed`, `egress: address not allowed`, `egress: hub addresses unknown` (S2-RUN-7), `ping: no reply`, `ping: failed`,
  `ping: not available on this hub` or `ping: IPv6 not available on this hub`. No byte from the target and no OS
  error text reaches the API or an alert. Alerts show each class in the channel's language, as S9-MSG-3 does for
  HTTP errors.
- **S11-RUN-1** TCP and ping checks share with HTTP checks the scheduler and its worker pool, the interval and
  timeout limits, the confirm retry, the failure and latency thresholds, the status machine, the `site_down` and
  `site_degraded` incidents, mute, pause, uptime and history. A change of host or port runs a check at once, as a
  URL change does.

## SPA

- **S11-UI-1** The add sheet chooses HTTP, TCP or Ping and shows only that type's fields; the edit sheet shows
  the type fixed. The list shows a type badge for TCP and Ping and their target as `host:port` or `host`; the
  detail page shows the type's settings; a ping check on a hub without ping shows "Ping is not available on this
  hub"; refusals show their field messages; English and Russian. `[manual]`
- **S11-A1** On a hub of this branch: a TCP check to `example.com:443` and a ping check to a public host are up;
  with the workspace's private targets off, TCP and ping to a private, loopback, CGNAT and the hub's own address
  are refused; with the switch on, the private, CGNAT and own addresses are allowed and loopback is still
  refused. `[manual]`
