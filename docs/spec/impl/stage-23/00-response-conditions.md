# Stage 23. Conditions on the response, warning days of a certificate

An HTTP check judges more than the status code and one keyword: up to 10 **conditions** look at a field of a JSON
answer, at a header or at the body. A certificate gets warning days of its own next to the common threshold. Both extend
[Stage 2](../stage-2/00-brief.md); its probe, state machine and alert rules hold unless a line here says otherwise. The
owner's decisions are in [the evidence file](../../../evidence/stage-23.md#decisions).

What a server answers is untrusted and may hold a secret. A condition compares it and forgets it: the hub shows,
stores and logs only which condition was not met.

## Data

- **S23-MIG-1** Migration `0046_site_conditions.sql` adds the column `conditions` to `sites`: a JSON array of at most 10
  elements within 8192 characters, `[]` for every existing row and for every row that is not `http`.

## Conditions: API and validation

`Site` and the list item carry `conditions`, an array of `{source, name, op, value}` in the order they are checked;
`[]` when there are none and for the other types. It is writable in create, PATCH and the draft test, and a PATCH
replaces the whole array. Every member sees it, as the keyword (S2-API-20 holds only the request body back).

- **S23-VAL-1** `source`, `name`, `op` and `value` go together as in the table; anything else is refused. More than 10
  conditions → `too_long` on `conditions`. A mistake in one is reported under `conditions.<n>.<field>` with `<n>` from
  0: at most one error for a condition. `name` and `value` take up to 200 bytes each.

  | `source` | `name` | `op` |
  |---|---|---|
  | `json` | path of the field (S23-VAL-2) | `equals`, `not_equals`, `contains`, `exists`, `not_exists`, `greater`, `less` |
  | `header` | header name | `equals`, `contains`, `exists`, `not_exists` |
  | `body` | empty | `contains`, `not_contains` |

- **S23-VAL-2** A path is names and indexes from the top of the answer: `data.items[0].status`, `[0].id`. A name with a
  dot, a bracket, a quote or a space is quoted in brackets: `data["first.name"]`, or with single quotes. A leading `$`
  or `$.`, as JSONPath writes it, is dropped. Up to 20 steps; an index up to 999999. A wildcard, a filter, `..`, a
  negative index or an empty step → `invalid`. The path is stored in one canonical form.
- **S23-VAL-3** `value` is required for `contains`, `not_contains`, `greater`, `less` and for a header's `equals`; a JSON
  field may be compared with an empty text. `greater` and `less` take a decimal number (`invalid` otherwise). `exists`
  and `not_exists` take no value (`not_allowed`).
- **S23-VAL-4** A `HEAD` check takes header conditions only: another one → `not_allowed` on its `source`. TCP, ping and
  DNS checks refuse the field, as the other HTTP fields.

## Conditions: the check

- **S23-CHK-1** Conditions are the last step of S2-PRB-5: after the status code and the keyword, on the final response
  of the redirect chain, in their order. All must hold; the first that does not is the reason. The check's timeout
  covers them.
- **S23-CHK-2** The body is read once, up to 1 MiB after decoding, and only when a JSON or body condition needs it. For a
  JSON condition an answer that is not valid JSON fails with `http: response is not JSON` and a longer one with
  `http: response over 1 MiB`. A body condition that finds its text within the first 1 MiB is decided; one that does not
  find it in a longer answer fails with `http: response over 1 MiB`, since the rest was not seen.
- **S23-CHK-3** A JSON field is found by its path in one pass over the answer that builds no tree of it, so the memory a
  check takes does not grow with the number of fields. Of two fields with the same name the last one counts. A field that
  holds `null` exists. A missing field meets only `not_exists`: "does not equal" needs a field to compare.
- **S23-CHK-4** A field is compared as text: a string as its characters, a number, `true`, `false` and `null` as
  written. `equals` also takes two numbers of the same value (`1`, `1.0`), and long whole numbers are told apart by every
  digit. An object or an array equals nothing. `contains` looks for a part of the text, and in an array for an element
  equal to the value. `greater` and `less` compare numbers, also those the answer holds as text; anything else does not
  meet them.
- **S23-CHK-5** A header is found by its name in any case; one of several values is enough. Comparison is exact, letter
  case included. A body condition looks for the exact bytes, as the keyword.
- **S23-CHK-6** Ten conditions on the largest answer, an array of half a million numbers, take a fraction of a second, and the
  timeout of the check ends the search inside an array too.
- **S23-ERR-1** The reason names the condition by its number from 1, its source, its name and its operation:
  `condition 2 not met: json data.status equals`, `condition 1 not met: header Cache-Control contains`, `condition 3 not
  met: body not_contains`. Messages and pages word it in English and Russian.
- **S23-SEC-1** Neither a received value nor the expected one is in a reason, a stored check, an incident, a message, a
  log line or an audit row, also when the condition failed because the answer held exactly the expected text.
- **S23-RUN-1** A changed list of conditions runs the check at once, as a changed target does. **Test now** judges the
  conditions of the open form.

## Warning days of a certificate

- **S23-WRN-1** A certificate target carries `warn_days`: the days before expiry from which it warns, `null` for the
  common `ssl_warn_d`. It is writable in create and PATCH of route 103 and 105 for every target, the automatic ones
  included: 1 to 365 and, when it changes, more than `ssl_crit_d` (`out_of_range`). The critical threshold stays common.
- **S23-WRN-2** It is stored as the `threshold` of the target's override of the `ssl_expiry` rule (S1-API-4), the only
  place that holds it: setting it on a target without an override makes one with the enabled switch, the repeat and the
  channels of the workspace rule, and an override made or changed in **Rules** is read the same way. Clearing it removes
  an override that otherwise repeats the workspace rule and keeps one that differs, with threshold 0. The audit row is the
  target's `ssl.update` with the field `warn_days`.
- **S23-WRN-3** The effective warning days (the target's own or the common ones, never fewer than `ssl_crit_d`) decide the
  `ssl_expiry` alert (S2-SSL-2), the state `expiring` of the lists and of the dashboard, and the color of the days left.
  A change in the certificate form runs a check at once, so an alert that is due opens and one that is not closes
  (S2-SSL-7); one made in **Rules** counts for the alert from the next check, as a changed common threshold does.
- **S23-WRN-4** A deleted target takes its override of `ssl_expiry` with it.

## Interface

- **S23-UI-1** The site form lists the conditions under the keyword: kind, name, comparison and value in a row, with
  **Add condition** until there are 10. A refused row shows its error under it. With `HEAD` only headers can be chosen,
  and rows of another kind say so. `[manual]`
- **S23-UI-2** The settings card of the site shows every condition in words. The certificate form has **Warn, days before
  expiry**, empty for the common value, which it names. `[manual]`
- **S23-UI-3** The override of "Certificate expires" in **Rules** shows and takes the warning days. `[manual]`
