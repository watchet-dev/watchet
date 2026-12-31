# Sites

The hub checks HTTP and HTTPS URLs, TCP ports, hosts that answer ping and DNS records on a schedule, records uptime
and response time, and watches TLS certificates. Everyone in the workspace can see sites and their history; adding,
editing, pausing and checking them needs the permission "Manage sites and SSL checks".

## Add a site

Open **Sites** and press **Add site**, then choose the check type: **HTTP** (below), **TCP** or **Ping** (see
[TCP and ping checks](#tcp-and-ping-checks)), or **DNS** (see [DNS record checks](#dns-record-checks)). A check keeps its type; to check the same host another way, add a
second check.

- **URL**: an `http://` or `https://` address the hub can reach. **Name** is optional; empty shows the host.
- **Method**: GET (default), HEAD or POST. POST adds a **Request body**, which only people who may
  edit sites can see.
- **Check every**: from 30 seconds to an hour, 60 seconds by default. **Timeout, s**: 1–60, 10 by default, and
  shorter than the interval.
- **Expected status**: codes or ranges, comma-separated, such as `200`, `200-299` or `200,204,300-399`.
  The default is `200-399`.
- **Keyword**: text the page must contain, or, with **Match: Does not contain**, must not contain. The match is
  case-sensitive and reads the first 1 MiB of the response. Not available for HEAD.

Under the advanced options:

- **Headers**: up to 20 name and value pairs, sent with every check. Values are stored encrypted and shown masked. The
  request body is stored encrypted too. The URL is not, and every member sees it: put a key in a header rather than
  in the address.
- **Follow redirects (up to 5)**: on by default.
- **Skip TLS verification**: accepts any certificate. The certificate check is then off.
- **Check the SSL certificate**: on by default for HTTPS, see [Certificates](#certificates).
- **Check domain expiry**: on by default; it needs the certificate check, see [Domain expiry](#domain-expiry).
- **Failures before down**: 1–10, 2 by default.
- **Slow above, ms**: a response time above which the site counts as degraded; 0 turns it off.
- **Tags** and **Mute until**.

**Test now** runs one check with the form as it is and shows the result before you save. To be told about
incidents, the workspace needs a notification channel: see [Alerting](alerting.md).

A site on a LAN, a Tailscale address or the hub's own server is refused unless a hub admin allows private
targets for the workspace ([Private targets](alerting.md#private-targets)). The form then says "This address is
not allowed" under the URL or host.

## TCP and ping checks

TCP and ping checks share everything else with HTTP checks: the interval and timeout, **Failures before down**,
**Slow above**, tags, mute, pause, incidents, uptime, history and the site limit. They have no certificate or
domain expiry check; add a host under **SSL certificates** for those. The list shows a **TCP** or **Ping** badge
and the target as `host:port` or `host`.

- **Host**: a DNS name or an IP address, without a scheme, path, user or port. A name with non-ASCII letters is
  stored in its punycode form (`bücher.example` becomes `xn--bcher-kva.example`); an IPv6 address may come with
  or without brackets. **Name** is optional; empty shows the host.
- **TCP** also needs a **Port** from 1 to 65535. The check opens one connection, sends and reads nothing, and
  closes it at once. It is up when the connection opens, and the response time is the time to connect. Use it for
  databases, mail servers, SSH and other services without an HTTP endpoint.
- **Ping** sends three ICMP echo requests with a fixed 16-byte payload, up to half a second apart. It is up when
  at least one reply comes back, and the response time is the average round trip. Use it for routers, NAS boxes
  and VPN gateways, or next to an HTTP check to tell a dead app from a dead host.

A failed TCP or ping check shows only a short reason: `timeout`, `connect: refused`, `connect: reset`,
`connect: unreachable`, `connect: failed`, `dns: no such host`, `dns: lookup failed`,
`egress: address not allowed`, `egress: hub addresses unknown`, `ping: no reply`, `ping: failed` or one of the two
reasons in [Ping on the hub](#ping-on-the-hub). Nothing the target sends, such as a server
banner, reaches the hub's pages or alerts. A host name is resolved when the check is saved and again at every
check, and every address it resolves to must be allowed; a name that does not resolve yet can still be saved.

### Ping on the hub

The hub pings through unprivileged ICMP sockets: it runs as a normal user and needs neither root nor
`CAP_NET_RAW`. Linux allows these sockets for the groups in the `net.ipv4.ping_group_range` setting. Docker
allows every group inside containers by default, so the published image needs no change; a hub installed
directly on a host depends on the host, and systemd-based distributions usually allow every group.

When the hub cannot open a ping socket, a ping check's page says "Ping is not available on this hub", its
checks are recorded but change nothing, and new ping checks are refused. TCP and HTTP checks work as before.
A hub that pings over IPv4 but has IPv6 turned off records a ping to an IPv6 address the same way, with the reason
`ping: IPv6 not available on this hub`, and does not fall back to the host's IPv4 address. To
turn ping on, the server's administrator allows the group the hub runs as, for example with
`sysctl -w net.ipv4.ping_group_range="0 2147483647"` (kept across reboots in `/etc/sysctl.d/`), or, for a
container runtime that does not set it, with `sysctls: net.ipv4.ping_group_range: "0 2147483647"` in the hub's
compose service.

## DNS record checks

A DNS check asks for the records of one type under one name and compares them with the ones you expect, so a wrong,
missing or changed record brings the site down like any other failed check. It shares everything else with the other
types. The list shows a **DNS** badge and the target as `MX example.com`.

- **Domain name**: the name to ask for, such as `example.com` or `_dmarc.example.com`.
- **Record type**: A, AAAA, CNAME, MX, TXT, NS or CAA. For another type of the same name add a second check.
- **DNS server** is optional: a name or an IP address, with a port when it is not 53. Empty asks the hub's own
  resolver, which may answer from its cache until the record's TTL ends. A name server of your own zone, such as
  `ns1.example.com`, shows a change at once, but it does not follow an alias (CNAME) into another zone. A server on a
  private address needs [private targets](alerting.md#private-targets).
- **Comparison**: **Exactly these** fails on a missing, changed or extra record. **At least these** allows others next
  to the expected ones, for example the verification records other services keep in the TXT records of a domain.
  **No record** passes when the name or a record of this type does not exist.
- **Expected records**: up to 20, one per line. **Fill with current records** asks DNS and puts the present records
  there; check them before you save.

| Type | An expected record |
|---|---|
| A, AAAA | an address; the check follows an alias to its end |
| CNAME, NS | a name, such as `shop.example.net` |
| MX | `10 mail.example.com`, or `mail.example.com` for any priority |
| TXT | the text as it is, or in quotes as in a zone file; the parts of a long value count as one |
| CAA | `0 issue "letsencrypt.org"` |

The order of the records, their TTL and the case of names do not matter; TXT values compare character by character. A
CAA check reads only the records of the name itself, not those a parent domain adds.

A failed check names both sides, such as `dns: expected A 1.1.1.1; got 9.9.9.9`, with up to three records of each and
long ones shortened in the middle. Without an answer the reason is `timeout`, `dns: lookup failed`,
`dns: query refused`, `dns: server not found`, `dns: alias not resolved by this server`, or a `connect:` or `egress:`
reason of the TCP checks.

While the workspace has no [private targets](alerting.md#private-targets), the hub's resolver is asked for public names
only: `db`, `nas.local` and a public name that is an alias of one like these are refused, and an address from a private
network that you did not expect shows as `private address`. So a check does not show what only the hub's own network
knows. The other records of a public name are shown as the resolver gives them: when it answers for your public domain
with an internal version of the zone, set a public DNS server for the check.

## How a check runs

The check looks at the connection first, then the status code, then the keyword, then the
[conditions](#conditions-on-the-response). A failure is shown with a short reason such as `timeout`, `status 503`
or `keyword missing`. An answer with more than 64 KB of headers fails with `http: response headers too large`.

With redirects on, a check follows up to five within the same timeout. A 303 turns the request into a GET, and so
does a 301 or 302 after a POST; 307 and 308 keep the method and body. A redirect to another origin drops the
custom headers and never resends a body, and a redirect from HTTPS to HTTP fails the check. With redirects off,
the 3xx status itself is compared with the expected status.

### Conditions on the response

Under the keyword, **Add condition** puts up to 10 conditions on the answer; all must hold.

| Part of the response | What it names | Comparisons |
|---|---|---|
| JSON field | a path, such as `data.items[0].status` or `[0].id` | equals, does not equal, contains, exists, does not exist, is greater than, is less than |
| Header | a header name, in any case | equals, contains, exists, does not exist |
| Response body | nothing: the whole text | contains, does not contain |

- A name with a dot or a space goes in brackets and quotes: `data["first.name"]`. A path has no wildcards or filters.
- A JSON field is compared as text, letter case included; numbers of the same value are equal, so `1` equals `1.0`.
  "Contains" in an array looks for an element. A field that holds `null` exists. A missing field meets only "does not
  exist": "does not equal" fails too, since the answer no longer has what you watch.
- JSON conditions need an answer that is valid JSON and at most 1 MB; otherwise the check fails with "The response is not
  JSON" or "The response is larger than 1 MB". A body condition looks at the first 1 MB and fails the same way when the
  text is not there and the answer is longer.
- A `HEAD` check has headers only. When the server packs its answer, the hub unpacks it and no longer sees
  `Content-Encoding` and `Content-Length`.
- Conditions are checked in their order, on the last answer after redirects. **Test now** checks those of the open form.

A failed check says which condition was not met, such as "Condition 2 is not met: expected that the JSON field data.status
equals the set value". It never shows the value the server sent, nor stores or logs it, since it may be a secret. The
conditions themselves, with the values you expect, are visible to every member of the workspace, like the keyword.

## Status and incidents

A new or resumed site is **Pending** until its first check. A success makes it **Up**. A failed check is retried
once after five seconds; after **Failures before down** failed checks in a row (2 by default) the site is
**Down** and a "Site down" incident opens. The next success resolves it. With **Slow above** set, three slow
successes in a row make the site **Degraded** and a "Site degraded" incident opens, which sends nothing by default (see
[Rules](alerting.md#rules)).

While the hub itself has no internet access, failed checks are recorded as "hub offline" and change nothing. The same
goes for the hub's name servers: when a check by name times out or its lookup fails, the hub looks the name up again and,
without an answer, asks for a made-up name under `example.com`. No answer to that either means that the problem is the
hub's; otherwise the failure counts, so a broken domain of one site is still reported.
Ping checks on a hub without ping sockets are recorded the same way. So are the checks with the reason
`egress: hub addresses unknown`: in a workspace without private targets the hub also refuses its own addresses, and
until the names in its public and machine URLs resolve it does not know them. It tries again every few seconds. Once
they have resolved, a later DNS failure does not stop the checks. In a closed network
whose name server refuses outside names, a broken zone of your own therefore reads as "hub offline" too.

On the sites list, **Check now** runs a check at once, and the **More actions** menu pauses, resumes, edits or
deletes a site. A paused site is not checked and its open incidents resolve, those of its certificate and
domain included, unless another site that is not paused uses the same host. Deleting a site deletes its checks
and history and resolves its incidents. The site's page adds the **Mute** menu.

## Groups and bulk actions

Sites, certificate hosts added with **Add host**, servers and heartbeats share the workspace's groups, for example
one per client or project. An item is in one group at most. Everyone in the workspace sees the groups; adding,
renaming and deleting them, also through **New group…** in the bar below, needs the permission "Create, rename and
delete groups" (`groups.manage`), which a workspace owner grants like the other keys. Members who joined before
groups existed do not have it until the owner grants it.

- **Groups**, next to the group filter under the toolbar, lists the groups with how many items each holds. A
  workspace has up to 100 groups, each name up to 60 characters and different from the others, ignoring case.
  Deleting a group keeps its items: they are left without a group.
- The **Group** field of the add and edit forms puts a site or a certificate host in a group.
- Once the workspace has a group, the list shows a section per group, by name, and **No group** last. A section's
  title collapses it; the browser remembers which sections are collapsed. The **Group** filter shows one group or
  the items without one, and the page address keeps it, so a filtered list can be bookmarked.

With "Manage sites and SSL checks", a checkbox selects a site, a whole section, or every site in the expanded
sections. The bar at the bottom then moves the selected sites to a group, a new one or none, pauses or resumes
them, mutes them for a chosen time or unmutes them, or deletes them after a confirmation. Up to 100 items go in one request, and each
item is changed on its own: when some fail, for example because another user deleted one meanwhile, the rest are
still changed, a message names the failed ones, and only those stay selected. Moving a site changes nothing but
its group.

The **SSL certificates** tab works the same way for hosts added with **Add host**, except that its bar turns the
certificate check off and on instead of pausing. A certificate a site's check created has no checkbox and no
**Group** field: it shows in the group of its sites when they all share one, and under **No group** otherwise.

## History

The site's page shows:

- **Uptime**: daily bars over 7, 30 or 90 days. Paused time, time without checks and downtime inside a
  [maintenance window](maintenance.md) do not count; a day with too little data is shown as partial, and one that was
  down only during maintenance is blue. A day without downtime is green, from 99.5% (up to about 7 minutes down) yellow,
  from 99% (about 14 minutes) orange, below that red; [status pages](status-pages.md) use the same colors. Days are in
  UTC.
- **Response time**: over 1 hour, 24 hours, 7, 30 or 90 days.
- **Incidents** and **Recent checks**, and the site's **Check settings**.

Single checks are kept for 7 days, hourly summaries and the status history for 365 days. A hub admin changes
both in **Admin → Settings → Data retention**.

## Certificates

An HTTPS site with the certificate check on gets a certificate entry for its host and port; sites on the same
host and port share one. The **SSL certificates** tab of **Sites** lists every certificate of the workspace, sorted by days left, with
the issuer, expiry date and the last error. **Add host** adds a certificate to watch without a site, such as a
mail server on port 993 or the target of a redirect, which is not checked automatically.

Certificates are checked every 12 hours. **Recheck** runs a check at once. A check verifies the chain, the dates
and the host name, and opens:

- "Certificate expires" at 14 days left and again, as critical, at 3 days. A hub admin sets both in
  **Admin → Settings → Expiry thresholds**. A certificate that takes longer to renew can warn earlier: set **Warn, days
  before expiry** in its edit form. The critical threshold is the same for all;
- "Certificate invalid" when verification fails;
- "Certificate host unreachable" after two failed connections in a row, for hosts added with **Add host**.

A certificate entry of a site disappears with its last site. Changing a site's path keeps its certificate and
history; changing its host or port moves it to another entry. Hosts added by hand stay until you delete them.

## Domain expiry

Besides the certificate, the hub watches the registration of the domain and warns before it lapses. **Check domain
expiry** is on by default in the site form and in **Add host**. A site's domain is checked through its
certificate entry, so the switch needs an `https://` URL with **Check the SSL certificate** on; an entry shared
by several sites checks its domain while any of them has the switch on.

The **Domain** column of **SSL certificates** and the **Domain** chip on the site's page show the days until the
registration ends, or why there is no date:

- **Unknown**: the registry publishes no expiry date (`.de` and `.eu` among them) or has no lookup service;
- **Skipped**: not a public domain name, such as `localhost`, an IP address or a `.test` or `.internal` name;
- **Lookup failed**: the registry did not answer or does not know the domain. The hub asks again later.

Each domain is looked up once a day for the whole hub, over RDAP or, for zones without it (`.ru`, `.io`, `.md`
and others), over WHOIS. The registered domain is found by asking for the host, then for the host without its
first part, so `www.example.com` resolves to `example.com`. Lookups reach public addresses only, whatever the
workspace allows, and need outbound access to `data.iana.org` and the registries' RDAP servers over HTTPS, and
to `whois.iana.org` and the registries' WHOIS servers on TCP port 43. A registry that limits requests or stops
answering is left alone for 15 minutes, then up to 6 hours.

A "Domain expires" incident opens at 30 days left and turns critical at 7 days or once the date has passed; a hub
admin sets both in **Admin → Settings → Expiry thresholds**. It resolves when the registration is renewed beyond
the warning or when the check is turned off. While lookups fail, the incident still opens and turns critical by the
last date the registry gave; only a successful lookup resolves it.

## Limits

A workspace can have 20 sites and 20 hosts added with **Add host**; a hub admin changes both in
**Admin → Workspaces → Limits and access**. The hub runs at most 8 checks at the same time
(`WATCHET_CHECKS_CONCURRENCY`, see [Configuration](configuration.md)). When several workspaces have checks, one
workspace uses at most half of them, so slow sites in one do not delay the checks of the others.

Each person can add or edit 10 sites a minute in a workspace, with a burst of 20, and as many hosts added with
**Add host**; past that the form says "Too many attempts" with the seconds to wait.
