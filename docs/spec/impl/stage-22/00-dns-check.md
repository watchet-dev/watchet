# Stage 22. DNS record check

A fourth check type joins the HTTP, TCP and ping checks in Sites: a DNS check asks for the records of one type under
one name and compares the answer with the expected ones, so a wrong, missing or changed record opens an incident like
any other failed check. It shares the list, the scheduler, uptime, history, incidents, thresholds, mute, pause and
groups of [Stage 2](../stage-2/00-brief.md) and [Stage 11](../stage-11/00-tcp-ping.md), and counts in the `sites`
quota. The DNS server a user enters is a target like any other and goes through the egress guard; an answer is
untrusted text, so what a check shows of it is limited in number and length.

## Data

- **S22-MIG-1** Migration `0031_dns_checks.sql` rebuilds `sites` with the type `dns` and the columns `dns_type`,
  `dns_mode`, `dns_records` and `dns_server`. Every existing row keeps its id and every column, gets the new columns
  at their defaults (`''`, `''`, `'[]'`, `''`), and its state, history, rollups, certificate links and incidents stay
  attached; the foreign key check passes after the upgrade.
- **S22-MIG-2** The table enforces: a `dns` row has an empty `url`, a `host`, no `port`, a `dns_type` (`A`, `AAAA`,
  `CNAME`, `MX`, `TXT`, `NS`, `CAA`), a `dns_mode` (`exact`, `contains`, `absent`), and 1 to 20 `dns_records` within
  16384 characters of JSON, or none with `absent`; it keeps the HTTP fields at their defaults, as `tcp` and `ping`
  do. A row of another type keeps the four columns at their defaults.

## API and validation

`Site` and the list item carry `dns_type`, `dns_mode`, `dns_records` (an array of strings) and `dns_server` (`""` for
the hub's resolver); other types have `""`, `""`, `[]` and `""`. They are writable in create, PATCH and the draft
test. `host` is the name that is asked for.

- **S22-API-1** `type` also takes `dns`. `S11-API-1` holds: a check keeps its type.
- **S22-VAL-1** `host` of `dns` follows S11-VAL-1 with two differences: a label may contain `_` anywhere
  (`_dmarc.example.com`), and an IP address → `validation` `invalid`.
- **S22-VAL-2** `dns_type` is required and one of S22-MIG-2 in upper case. `dns_mode` is `exact` when omitted on
  create. `dns_records` is required with `exact` and `contains` (`required`) and refused with `absent`
  (`not_allowed`); a PATCH to `absent` without `dns_records` drops the stored ones. More than 20 records or more than
  16384 bytes of JSON → `too_long`.
- **S22-VAL-3** Each expected record is trimmed and stored in one canonical form; a record that is not valid for the
  type → `invalid` on `dns_records`, and repeated ones are stored once:
  - `A`, `AAAA`: an address of that family, canonical;
  - `CNAME`, `NS`: a name as in S22-VAL-1;
  - `MX`: `10 mail.example.com`, or `mail.example.com` for any priority; the name `.` (RFC 7505) needs a priority;
  - `TXT`: the text as it is, or in quotes as a zone file writes it, whose parts are joined and whose escapes `\"`,
    `\\` and `\DDD` are read; up to 2048 bytes. It is stored without quotes unless it is empty, starts with a quote,
    has spaces around it or holds a character that is not printable, whose bytes are then written as `\DDD`;
  - `CAA`: `0 issue "ca.example.net"`, the quotes optional, the tag lower-cased.
- **S22-VAL-4** `dns_server` is a DNS name or an IP address with an optional port, 53 by default and then not stored;
  an IPv6 address with a port is in brackets. Anything else → `invalid`. It passes the save-time guard of S11-VAL-4 on
  the field `dns_server`: any refused address → `not_allowed`, a name that does not resolve is saved.
- **S22-VAL-5** `dns` refuses `port` and the HTTP fields of S11-VAL-3, the other types refuse the four `dns_` fields
  (`not_allowed`).
- **S22-VAL-6** Without the workspace's private targets a check through the hub's resolver takes only public names: a
  single label or a name under a special-use or private top-level domain (`local`, `internal`, `lan`, `test` and the
  like) → `not_allowed` on `host`. The same rule holds at every run, where such a check fails with
  `egress: address not allowed`, and so does one whose public name is an alias (CNAME) of such a name. With
  `dns_server` set any name may be asked for.
- **S22-API-2** `POST /sites/dns-records` takes `host`, `dns_type` and `dns_server`, validated as above, and answers
  `{"records": [...], "omitted": n, "error": ""}` with what the name has now, in the canonical form of S22-VAL-3 and
  sorted. `omitted` counts the records left out: past 20, hidden by S22-SEC-1, or not writable as one line of text. A
  failed lookup answers 200 with its class in `error`. It needs `sites.manage`, changes nothing, runs in the check
  worker pool and shares the limit of the draft test.

## Lookup

- **S22-QRY-1** Without `dns_server` a check asks the name servers of the hub's `/etc/resolv.conf` (up to 3, on port
  53; `127.0.0.1` when there are none), read again at each check, with neither its search list nor `/etc/hosts`. With
  `dns_server` it resolves that name through S11-EGR-3 and asks up to 3 of its addresses, each connection opened
  through the workspace dialer of S2-EGR-3. A server name that does not resolve is `dns: server not found`.
- **S22-QRY-2** A query is sent over UDP with recursion desired and an EDNS buffer of 1232 bytes, and again over TCP
  to the same server when the answer is truncated. The check's timeout is shared by 2 rounds over the servers, at
  least 3 attempts, so one lost packet does not fail a check. A server that answers with an error is not asked again.
- **S22-QRY-3** An answer counts only with the query's ID, the response bit and the question asked; other datagrams
  are ignored until the attempt ends. Malformed input never panics (fuzz target `FuzzDNSAnswer`).
- **S22-QRY-4** The records of an answer are those of the asked type at the asked name or at the end of its CNAME
  chain within the answer; a `CNAME` check reads only the record at the name itself. Names compare without case. No
  such name (NXDOMAIN) and a name without records of the type both give no records.
- **S22-QRY-5** `SERVFAIL` and any other error code are `dns: lookup failed`, `REFUSED` is `dns: query refused`. An
  answer without records that is neither authoritative nor from a recursive server is `dns: lookup failed`. A server
  that does not recurse and gives an alias without its records is `dns: alias not resolved by this server`. None of
  them passes a check in any mode.

## Check

- **S22-CMP-1** `exact` passes when every expected record is in the answer and every record of the answer is expected;
  `contains` when every expected record is in the answer; `absent` when the answer has no records. Order, repeats and
  TTL do not matter. An `MX` record expected without a priority matches any.
- **S22-CMP-2** A mismatch fails the check with `dns: expected <type> <records>; got <records>`, in `absent` mode
  `dns: expected no <type> record; got <records>`; nothing received is `no record`. Each list shows at most 3 records
  and `+N more`, the ones that differ first; a record over 60 characters keeps its beginning and end around `…`. Records are
  written as in S22-VAL-3, so nothing unprintable shows. The error stays within 500 characters.
- **S22-SEC-1** Without the workspace's private targets an address the hub's resolver returned outside the public
  ranges (S1-EGR-3, S11-EGR-1) and not expected is shown as `private address` and never stored, logged or returned.
- **S22-ERR-1** Besides S22-CMP-2 a DNS check reports only the classes named above, `timeout`, the `connect:` classes
  of S11-ERR-1, `egress: address not allowed` and `egress: hub addresses unknown`. Alerts show each in the channel's
  language.
- **S22-RUN-1** A DNS check shares everything of S11-RUN-1. Its latency is the time from the start to the answer. A
  change of the name or of any `dns_` field runs a check at once.

## SPA

- **S22-UI-1** The add sheet offers DNS as the fourth type with the name, the record type, the comparison, the
  expected records (one per line, hidden for "no records") and the optional DNS server; "Fill with current records"
  puts the present answer there and says when records were left out or none were found. The edit sheet shows the type
  fixed. The list shows a DNS badge and the target as `MX example.com`; the detail page shows the check's settings.
  Refusals show their field messages; English and Russian. `[manual]`
- **S22-A1** On a hub of this branch against a local DNS server and a public name: a check in each mode passes and
  fails with the expected and the received records in its message, a changed record opens an incident and its return
  resolves it, and with private targets off a server on a private address, an internal name and a private address in
  the resolver's answer are refused or hidden. `[manual]`

## Later

- SRV, PTR and SOA records; a mode for pools that return a part of their addresses.
- DNSSEC validation, propagation from several locations, alerts on any change without an expected value.
