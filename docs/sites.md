# Sites

The hub checks HTTP and HTTPS URLs on a schedule, records uptime and response time, and watches TLS
certificates. Everyone in the workspace can see sites and their history; adding, editing, pausing and checking
them needs the permission "Manage sites and SSL checks".

## Add a site

Open **Sites** and press **Add site**.

- **URL**: an `http://` or `https://` address the hub can reach. **Name** is optional; empty shows the host.
- **Method**: GET (default), HEAD or POST. POST adds a **Request body**.
- **Check every**: from 30 seconds to an hour, 60 seconds by default. **Timeout, s**: 1–60, 10 by default, and
  shorter than the interval.
- **Expected status**: codes or ranges, comma-separated, such as `200`, `200-299` or `200,204,300-399`.
  The default is `200-399`.
- **Keyword**: text the page must contain, or, with **Match: Does not contain**, must not contain. The match is
  case-sensitive and reads the first 1 MiB of the response. Not available for HEAD.

Under the advanced options:

- **Headers**: up to 20 name and value pairs, sent with every check. Values are stored encrypted and shown masked.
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
targets for the workspace ([Private targets](alerting.md#private-targets)).

## How a check runs

The check looks at the connection first, then the status code, then the keyword. A failure is shown with a short
reason such as `timeout`, `status 503` or `keyword missing`.

With redirects on, a check follows up to five within the same timeout. A 303 turns the request into a GET, and so
does a 301 or 302 after a POST; 307 and 308 keep the method and body. A redirect to another origin drops the
custom headers and never resends a body, and a redirect from HTTPS to HTTP fails the check. With redirects off,
the 3xx status itself is compared with the expected status.

## Status and incidents

A new or resumed site is **Pending** until its first check. A success makes it **Up**. A failed check is retried
once after five seconds; after **Failures before down** failed checks in a row (2 by default) the site is
**Down** and a "Site down" incident opens. The next success resolves it. With **Slow above** set, three slow
successes in a row make the site **Degraded** and a "Site degraded" incident opens, which sends nothing by default (see
[Rules](alerting.md#rules)).

While the hub itself has no internet access, failed checks are recorded as "hub offline" and change nothing.

On the sites list, **Check now** runs a check at once, and the **More actions** menu pauses, resumes, edits or
deletes a site. A paused site is not checked and its open incidents resolve. Deleting a site deletes its checks
and history and resolves its incidents. The site's page adds the **Mute** menu.

## History

The site's page shows:

- **Uptime**: daily bars over 7, 30 or 90 days. Paused time and time without checks do not count; a day
  with too little data is shown as partial. Days are in UTC.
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
  **Admin → Settings → Expiry thresholds**;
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
the warning or when the check is turned off. A failed lookup changes nothing.

## Limits

A workspace can have 20 sites and 20 hosts added with **Add host**; a hub admin changes both in
**Admin → Workspaces → Limits and access**. The hub runs at most 8 checks at the same time
(`WATCHET_CHECKS_CONCURRENCY`, see [Configuration](configuration.md)).
