# Stage 12. Domain expiry

An alert before a domain's registration lapses, separate from the certificate expiry of Stage 2. It builds the
design that waited in the Stage 2 brief ("Later"), with the owner's changes of 2026-12-16: a WHOIS fallback for
zones without RDAP, the check and its alert on by default, and one lookup per domain for the whole hub.

The check belongs to SSL targets: a site's domain is checked through the certificate target it links to, and the
alert has source `ssl`, one incident per target (owner, 2026-12-16). A site without a certificate target (an
`http://` URL, or `check_ssl` off) has no domain check.

## Settings

- **S12-CFG-1** Sites and SSL targets carry `check_domain`, on for new ones unless the request sets it.
  Migration 0014 switches it on for existing sites and standalone targets. An automatic target has no switch of
  its own (stored off; a request that sets it is rejected with `not_allowed`): it checks its domain while a
  linked site has `check_domain` on. A standalone target checks its domain while its own switch or a linked
  site's switch is on.
- **S12-CFG-2** A domain is checked only for a target whose certificate checks run: enabled, in an active
  workspace, with an unpaused linked site or none. A site without a target keeps its `check_domain` value and
  checks nothing until it links to one.
- **S12-CFG-3** When a target's check stops (its switch or its sites' switches off, a site unlinked, its last
  unpaused site paused), its open `domain_expiry` incident is resolved and its evaluation cleared; when the check
  starts again the target is evaluated anew, from the cache or a new lookup. Disabling or deleting a target resolves
  the incident as for its other alerts.

## Lookups

- **S12-LKP-1** The registered domain of a target is found by asking for its host, then for the host with its
  leftmost label removed, down to the TLD plus one label; the first name the registry knows is the domain. IP
  literals, single-label names and the special-use TLDs `localhost`, `local`, `localdomain`, `test`, `example`,
  `invalid`, `onion`, `internal`, `intranet`, `private`, `alt`, `arpa`, `lan`, `home` and `corp` are skipped without a
  request, as is a TLD that IANA does not list (`not_public`). No public suffix list is used.
- **S12-LKP-2** RDAP: a TLD with an HTTPS base URL in the IANA bootstrap (`https://data.iana.org/rdap/dns.json`,
  cached 7 days, a failed fetch retried after 10 minutes at the earliest) is asked `GET <base>domain/<name>`. The
  `expiration` event of the domain object is the expiry. 404, 400 and 422 mean the name is not registered; a
  domain object for another name means the same; a domain object without the event means a registration without
  a published date.
- **S12-LKP-3** WHOIS: a TLD without an HTTPS RDAP base uses the WHOIS server that `whois.iana.org` names for it
  (cached 7 days), over TCP port 43. The expiry comes from a known field: `paid-till`, `Registry Expiry Date`,
  `Registrar Registration Expiration Date`, `Expiration Date`, `Expiry Date`, `Expires`, `Expires on`, `Expire`,
  `Expiration Time`, `Renewal Date`, `Valid Until`. An answer that names the queried domain without such a field
  is a registration without a published date (.de, .eu); a "not found" or "free" answer means not registered; a
  TLD for which IANA names neither RDAP nor WHOIS has no lookup service (`no_service`).
- **S12-LKP-4** One lookup per name for the whole hub: answers are cached in `domain_lookups` and shared by every
  target of every workspace. A registered name is asked again at its own time of day (a slot taken from the
  name's hash: the first slot at least 12 hours ahead, so every 24 hours once settled); a name that is not
  registered, has no service or is not public after 7 days; after a failure in 1, 2, 4 … hours, at most 24.
- **S12-LKP-5** One request at a time for the whole hub, at least 1 second apart per RDAP server and 15 seconds
  per WHOIS server. A 429 (with its `Retry-After`), a WHOIS rate-limit answer, an empty WHOIS answer or a timeout
  backs that server off for 15 minutes, doubling up to 6 hours, until it answers again. A request that could not
  end within the job's time waits for its next run.
- **S12-LKP-6** A failed lookup (unreachable, timed out, rate limited, an answer that cannot be read) keeps the
  last known answer of the name and records the error: a target with a known date keeps the state of that date, a
  name never answered leaves its targets in error. An IANA answer that cannot be read is such a failure, never a
  TLD that IANA does not list.

## Security

- **S12-SEC-1** Lookups use the restricted egress policy (public addresses only, never the hub's own) whatever
  the workspaces allow: a lookup serves every workspace and a registry is public. The hub contacts only
  `data.iana.org`, `whois.iana.org`, the servers they name and the HTTPS redirects of an RDAP answer (at most 3);
  RDAP and its redirects use HTTPS only.
- **S12-SEC-2** An RDAP answer is read up to 256 KiB and a WHOIS answer up to 64 KiB, each within 15 seconds.
  Nothing of an answer is stored or shown except the parsed date and a short error code.

## Alerts

- **S12-ALR-1** Kind `domain_expiry` (source `ssl`, warning, on by default). A fresh known date at most
  `domain_warn_d` days ahead (default 30) opens it as a warning; at most `domain_crit_d` days (default 7), or a
  date already past, as critical, escalating an open warning; a date beyond `domain_warn_d` resolves it. The reason
  names the domain, the days left and the date.
- **S12-ALR-2** Only a fresh known date resolves the alert: a failed lookup, a registration without a published
  date, a name not found or skipped never do.
- **S12-ALR-3** While lookups fail, the last known date of the name still opens and escalates the alert by the levels
  of `S12-ALR-1`, evaluated after each failed lookup: a registry that refuses the hub must not hide an expiry the
  hub knows about.

## Data and API

- **S12-MIG-1** Migration 0014 adds `sites.check_domain`, the `ssl_targets` columns `check_domain`, `domain`,
  `domain_expires_ms`, `domain_error` and `domain_checked_ms`, and the table `domain_lookups`. Existing sites and
  standalone targets are switched on; automatic targets follow their sites.
- **S12-API-1** Sites return and accept `check_domain` (create, PATCH, draft test). SSL targets return and accept
  `check_domain` (create, PATCH; S12-CFG-1 for automatic targets) and return `domain_on` (the check runs per
  S12-CFG-1), `domain` (the registered name found), `domain_expires_ms`, `domain_error` (`no_date`, `no_service`,
  `not_public`, `not_found`, `unreachable`, `timeout`, `rate_limited`, `bad_response`, or empty),
  `domain_checked_ms`, `domain_state` (`off`, `pending`, `ok`, `expiring`, `expired`, `unknown`, `skipped`,
  `error`) and `domain_days_left`.
- **S12-PRN-1** Hourly maintenance deletes cache rows whose next lookup is more than 30 days overdue: no target
  has asked for them since.

## Interface

- **S12-UI-1** The site form and the SSL target form have a "Check domain expiry" switch; on a site without a
  certificate check and on an automatic target it is unavailable, with a hint. The SSL list has a Domain column
  and the site page a domain line: date and days left with the warning tone, or "unknown", "skipped", "error"
  with the reason, or "off". The alert kind is listed in notification rules and incident filters. English and
  Russian. `[manual]`
- **S12-A1** On a hub with real registries: a .com or .org domain gets its date over RDAP, .ru, .md and .io
  over WHOIS, .de and .eu show "unknown"; one lookup per domain for two targets on it. `[manual]`
