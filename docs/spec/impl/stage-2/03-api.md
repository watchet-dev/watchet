# Stage 2 — HTTP API

Every Stage 0 convention applies ([`../stage-0/03-api.md`](../stage-0/03-api.md#conventions)): error body, paging,
`Decode` with writable fields only, one `db.Write` per write handler with `Require` and `Audit` inside, workspace
resolution, request ids. `Member` and `Developer` are workspace roles only (a hub admin who is not a member gets
403 `not_member`, as in Stage 1).

## Route catalog

Numbering continues Block B. `{ws}` = workspace slug; every path below starts with `/api/watchet/w/{ws}/`.

| # | Route | Policy | RL | Audit | Success |
|---|---|---|---|---|---|
| 89 | `GET sites` | Member | — | — | 200 page of `Site` |
| 90 | `POST sites` | Developer | — | `site.create` | 201 `Site` |
| 91 | `GET sites/{id}` | Member | — | — | 200 `Site` |
| 92 | `PATCH sites/{id}` | Developer | — | `site.update` | 200 `Site` |
| 93 | `DELETE sites/{id}` | Developer | — | `site.delete` | 204 |
| 94 | `POST sites/{id}/pause` | Developer | — | `site.pause` | 200 `Site` |
| 95 | `POST sites/{id}/resume` | Developer | — | `site.resume` | 200 `Site` |
| 96 | `POST sites/{id}/check-now` | Developer | `sites.check_now` | — | 200 `CheckResult` |
| 97 | `POST sites/test` | Developer | `sites.test` | — | 200 `CheckResult` |
| 98 | `GET sites/{id}/checks` | Member | — | — | 200 page of `Check` |
| 99 | `GET sites/{id}/uptime` | Member | — | — | 200 `Uptime` |
| 100 | `GET sites/{id}/latency` | Member | — | — | 200 `Latency` |
| 101 | `GET sites/sparklines` | Member | — | — | 200 `Sparklines` |
| 154 | `GET sites/uptime` | Member | — | — | 200 `{site_id: UptimeDay[]}` |
| 102 | `GET ssl` | Member | — | — | 200 page of `SSLTarget` |
| 103 | `POST ssl` | Developer | — | `ssl.create` | 201 `SSLTarget` |
| 104 | `GET ssl/{id}` | Member | — | — | 200 `SSLTarget` |
| 105 | `PATCH ssl/{id}` | Developer | — | `ssl.update` | 200 `SSLTarget` |
| 106 | `DELETE ssl/{id}` | Developer | — | `ssl.delete` | 204 |
| 107 | `POST ssl/{id}/check-now` | Developer | `ssl.check_now` | — | 200 `SSLTarget` |

The limits routes 75–76 gain the columns `sites` and `ssl_targets` through `quota.Register("sites", 20)` and
`quota.Register("ssl_targets", 20)`. Site incidents come from route 55 with `source_type=site&source_id=<id>`.

## Types

```
Site        {id, name, url, method, body | null, headers:{name: "••••"}, interval_s, timeout_ms, expected_status,
             keyword, keyword_mode, follow_redirects, tls_skip_verify, tags:[…], fail_threshold,
             latency_threshold_ms, check_ssl, paused, muted_until_ms, ssl_target_id, created, updated,
             status, status_since_ms, last_check_ms, last_ok, last_latency_ms, last_status_code, last_error,
             uptime_24h}
SiteItem    Site without body and headers (list items)
CheckResult {ts_ms, ok, status_code, latency_ms, error}
Check       {ts_ms, trigger: "scheduled"|"retry"|"check_now"|"not_counted", ok, status_code, latency_ms, error}
Uptime      {uptime_pct:{h24, d7, d30, d90}, latency:{h24, d7, d30, d90: {avg_ms, p50_ms, p95_ms, p99_ms,
             coverage} | null}, days:[{day:"YYYY-MM-DD", pct, avg_ms, partial}]}
Latency     {range, step_s, ts_ms:[…], ms:[…], down:[{from_ms, to_ms}]}
Sparklines  {<site_id>: {ts_ms:[…], ms:[…]}}
SSLTarget   {id, host, port, enabled, auto_created, muted_until_ms, sites:[{id, name}], issuer, subject,
             sans:[…], serial, not_before_ms, not_after_ms, days_left, chain_valid, hostname_ok, state,
             last_checked_ms, last_ok_ms, stale, error, created, updated}
```

Writable site fields (create and PATCH): `name`, `url`, `method`, `body`, `headers`, `interval_s`, `timeout_ms`,
`expected_status`, `keyword`, `keyword_mode`, `follow_redirects`, `tls_skip_verify`, `tags`, `fail_threshold`,
`latency_threshold_ms`, `check_ssl`, `muted_until_ms`. Any other key → 400 `bad_request`.

`uptime_24h` and `pct` are fractions 0–1 or `null`. `SSLTarget.state`, derived on read, the first that applies:
`pending` (`last_checked_ms` NULL); `error` (the last check failed to connect, or none ever connected);
`expired`, `invalid`, `expiring`, `ok` from the stored certificate (`expired` = `not_after_ms ≤ now`; `invalid` =
chain or hostname not OK or `not_before_ms > now`; `expiring` = `days_left ≤ ssl_warn_d`). `days_left` is `null`
without a certificate. `stale` = the target was checked and `last_ok_ms` is NULL or older than 24 h.

## Validation

- **S2-VAL-1** `url`: absolute, scheme `http` or `https` (lower-cased on save), a host, an optional port
  1–65 535 (a default port is dropped), no userinfo, no fragment (dropped), ≤ 2048 bytes after canonicalization.
  Host canonicalization, shared with SSL hosts: lower-case ASCII; a trailing dot removed; a DNS name is letters,
  digits, hyphens and dots, labels 1–63 bytes, total ≤ 253 (a non-ASCII name is `validation` `invalid`: enter it
  in punycode); an IP literal in canonical `netip` form (IPv6 in brackets in the URL). When the host is an IP
  literal and `egress.Allows(ip, {AllowPrivate:
  <workspace flag read in the transaction>})` is false → `validation` `not_allowed` on `url`. Host names are not
  resolved on save.
- **S2-VAL-2** `name`: trimmed, 1–80 bytes; empty or omitted on create → the URL's host, cut to 80 bytes.
- **S2-VAL-3** `interval_s` 30–86 400; `timeout_ms` 1000–60 000 and below `interval_s × 1000`;
  `fail_threshold` 1–10; `latency_threshold_ms` 0 or 100–60 000 and ≤ `timeout_ms`; `expected_status` by
  `S2-PRB-7`; `keyword` ≤ 200 bytes, not with HEAD; `body` ≤ 64 KiB, only with POST; `tags` as Block B servers
  (≤ 10, each 1–32 bytes, trimmed, unique) and ≤ 400 bytes as stored JSON.
- **S2-VAL-4** `headers`: an object of at most 20 entries; names are HTTP tokens ≤ 64 bytes, unique
  case-insensitively, and none of `Host`, `Content-Length`, `Transfer-Encoding`, `Connection`, `Upgrade`, `TE`,
  `Trailer`, `Keep-Alive`, `Proxy-*`; values ≤ 2048 bytes without CR, LF or NUL; the canonical JSON object
  (after resolving `••••`, `S2-API-3`) ≤ 8 KiB before sealing.
- **S2-VAL-5** `check_ssl`: omitted on create → true for https without `tls_skip_verify`, else false; true with an
  http URL or with `tls_skip_verify` → `validation` `invalid`.
- **S2-VAL-6** `muted_until_ms`: null, or a time after now and at most 365 days ahead.
- **S2-VAL-7** SSL `host`: canonicalized and checked as the URL host in `S2-VAL-1`; `port` 1–65 535, default
  443.
- Every failure is a Stage 0 `validation` error with per-field details; several fields fail together.

## Route details

- **S2-API-0** Route options: 90, 92 and 97 take `httpx.BodyLimit(160 KiB)`; 96 and 97 take
  `httpx.Deadline(70 s)` and `httpx.LongWrite(75 s)` (site timeout ≤ 60 s + the commit wait); 107 takes
  `httpx.Deadline(20 s)` (TLS deadline 10 s + confirm and commit).
- **S2-API-1** Site list: filters `status` (one of the five; unknown → 400 `bad_request`) and `q` (substring of
  `name` or `url`, case-insensitive, ≤ 80 bytes); `sort` `name` (default: name, id) or `status` (down, degraded,
  unknown, up, paused, then name, id); Stage 0 paging, at most 100 per page. Items are `SiteItem` with the
  `site_state` fields and `uptime_24h` (one bulk rollup read per page plus live hours, `S2-UP-4`).
- **S2-API-2** Site create: the writable fields above; quota `sites`
  in the transaction; writes the site, its state and first status row (`S2-DB-5`), the SSL link (`S2-LNK-1`);
  after commit `Upsert` the site key (and the target key of a new target).
- **S2-API-3** Site PATCH: the same writable fields; `paused` → 400 `bad_request`. `headers` present replaces the set;
  a value equal to `••••` keeps the stored value of that name (case-insensitive) and is `validation` `invalid` when no
  stored value exists; `headers` omitted keeps all. The site form sends `••••` for a stored value whose field was left
  or emptied, so only typing a new value or removing the header changes it. When the URL's origin (scheme, host,
  effective port) changes, any kept stored value (`••••` or `headers` omitted with stored headers) → `validation`
  `invalid` on `headers`: the caller sends fresh values or an empty set (2026-12-04). A draft test with `site_id`
  follows the same rule against that site's URL. Every PATCH bumps `config_rev`, resets `consecutive_fails` and
  `consecutive_slow` to 0 and keeps `status`. A change of `check_ssl` or of the URL's host or effective port relinks
  (`S2-LNK-2`). After commit `Upsert` with the new interval.
- **S2-API-4** Pause / resume: idempotent (a second call → 200, no audit row, no engine call); state per
  `S2-SM-2`, one status row, `config_rev` bumped (`S2-REV-1`); after commit `Remove` / `Upsert`.
- **S2-API-5** Check-now: a paused site → 409 `site_paused`; otherwise `S2-RUN-5`; the result counts as a check-now
  (trigger 2). Rate limit `sites.check_now`.
- **S2-API-6** Test draft: body = the create body plus optional `site_id`. With `site_id` (a site of this
  workspace, else 404), masked header values resolve as in `S2-API-3`. Validation as create (quota not checked);
  `S2-RUN-6`; nothing written. Rate limit `sites.test`.
- **S2-API-7** Checks: newest first by `ts_ms`; `from`, `to` (ms, optional); `limit` 1–200, default 50; cursor
  paging.
- **S2-API-8** Uptime: `days` 1–90, default 90; `days` entries oldest first, the current UTC day last.
- **S2-API-9** Latency: `range` one of `1h`, `24h` (raw counted checks, `step_s` 0), `7d` (10-minute buckets of
  raw, average), `30d`, `90d` (hourly `avg_ms` from `site_checks_1h` and live hours); `down` = the status log's
  down periods overlapping the range, clipped to it. Unknown `range` → 400 `bad_request`.
- **S2-API-10** Sparklines: `ids` (comma-separated, 1–100 site ids of this workspace; another workspace's or an
  unknown id → 404) and `hours` 1–168, default 24; hourly average latency of counted scheduled checks, oldest
  first; a site without checks maps to empty arrays.
- **S2-API-11** SSL list: filter `state` (the six values; unknown → 400); ordered by `not_after_ms` ascending with
  never-checked targets last, then host, port; Stage 0 paging.
- **S2-API-12** SSL create: writable `host`, `port`, `enabled`, `muted_until_ms`; quota `ssl_targets` counts rows
  with `auto_created` 0; an existing `(workspace, host, port)` → 409 `ssl_target_exists`; after commit `Upsert`
  with `Immediate`.
- **S2-API-13** SSL PATCH: writable `enabled`, `muted_until_ms`; `muted_until_ms` on an `auto_created` target →
  `validation` `not_allowed`; `enabled` false → `ResolveAll("ssl", id, "disabled")`, `S2-SSL-4`, and `Remove`;
  every PATCH bumps `rev` (`S2-REV-1`).
- **S2-API-14** SSL DELETE: only `auto_created` 0 targets with no linked site; otherwise 409 `ssl_target_linked`.
- **S2-API-15** SSL check-now: runs the TLS check through `RunNow` (`S2-RUN-4`), waits for its commit and returns
  the updated target; a disabled target → 409 `ssl_disabled`; no outcome within 15 s → 504 `check_timeout`. Rate
  limit `ssl.check_now`.
- **S2-API-16** Every id in a path or body that belongs to another workspace → 404 `not_found`, identical to an
  unknown id.
- **S2-API-17** Header values: every response shows `••••` for each value (names visible); no log line, error or
  audit meta holds a value (canary test with a header value).
- **S2-API-19** Uptime of many sites (route 154, added 2026-12-12 so the sites list sends one request instead of
  one per site): `ids` (comma-separated, 1–50 site ids of this workspace; an empty id or more than 50 → 400
  `bad_request`; another workspace's or an unknown id → 404) and `days` 1–90, default 90; each site maps to the
  `days` entries route 99 returns for it (`S2-API-8`).
- **S2-API-20** `Site.body` is the request body for a caller holding `sites.manage` and `null` for every other
  member: a check of a sign-in form carries a password in it.
- **S2-API-21** The request body is stored sealed with the hub key, as the headers are (keyring field
  `sites.body_sealed`). At its start the hub seals the bodies that an older hub stored as plain text in `sites.body`,
  empties that column and has SQLite overwrite the freed parts of the file; a second start changes nothing.
- **S2-API-22** The site form warns when the query of the URL holds a filled parameter named like a secret (`key`,
  `token`, `secret`, `password`, `auth`, `sig` and the like) and points to **Headers**: addresses are stored unencrypted
  and every member sees them. It does not stop the save. `[manual]`

## Rate limits

Own `ratelimit.Limiter`s in `sites/api`, per user id, 10 per minute, burst 10, as Block B's `servers.command`:
`sites.check_now`, `sites.test`, `ssl.check_now` → 429 `rate_limited` with `Retry-After`. Their names join the
fixed limiter list of `watchet_ratelimit_rejected_total`. Stage 11 adds `sites.write` and `ssl.write`, per user
and workspace, on create and PATCH (S11-LIM-1).

## Access actions

Registered through `access.RegisterAction`.

| Action | Scope | Allowed |
|---|---|---|
| `site.list`, `ssl.list` | workspace | member |
| `site.manage`, `site.check`, `ssl.manage`, `ssl.check` | workspace | developer |

## Audit catalog additions

| Action | Target | `meta` keys |
|---|---|---|
| `site.create`, `site.delete` | site | `name`, `url` (redacted by `redact.URL`) |
| `site.update` | site | `fields` (names only; `headers` listed as `headers`, never values) |
| `site.pause`, `site.resume` | site | `name` |
| `ssl.create`, `ssl.delete` | ssl target | `host`, `port` |
| `ssl.update` | ssl target | `fields`, `enabled{from,to}` when it changed |

- **S2-API-18** Every row above is written on success of its route and never on failure; no meta holds a header
  value or a URL query (checked by the canary test).

## Access matrix additions

Added to `internal/hub/access/matrix_test.go` with the Stage 0 actors and rules (`S0-MAT-*` keep holding,
including the suspended and deleted variants).

| # | Route | anon | other | obs | dev | adm | mach |
|---|---|---|---|---|---|---|---|
| 89, 91, 98–102, 104, 154 | workspace reads | 401 | 404 | 200 | 200 | 403 | 401 |
| 90, 92–97, 103, 105–107 | workspace writes | 401 | 404 | 403 | 2xx | 403 | 401 |

- **S2-MAT-1** Every row above holds for every route it covers.
