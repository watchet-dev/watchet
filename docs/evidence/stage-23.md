# Conditions on the response, warning days of a certificate

## Manual checks

| ID | Steps | Result | Date | Commit |
| --- | --- | --- | --- | --- |
| S23-UI-1 | In the site form of an HTTP check: add a condition of each kind, reach ten, remove one; save a mistake and see it under its row; switch the method to HEAD; test and save a passing and a failing check, in English and in Russian | Pass: every step in English; the button is off at ten, an error stays with its row when one above is removed, HEAD offers headers only and says so on the other rows. A failing test reads "Condition 4 is not met: the JSON field queue.depth is less than the set value"; the same reason stands on the site page, in the incidents and on the overview, and the value the server sent is in none of them. In Russian the form, a row error, "not JSON" and the reason on the site page; its wording lost a colon afterwards. | 2026-12-31 | aad9960c |
| S23-UI-2 | The settings card names every condition; the certificate form takes, keeps and clears its own warning days, and the list colors the days left by them | Pass: with 24 days left, 30 days of its own open the alert within seconds, 10 close it, an empty field names the common 14; 2 and 400 are refused under the field. English and Russian. | 2026-12-31 | aad9960c |
| S23-UI-3 | In Rules add an override of "Certificate expires" with warning days, change and clear them; the certificate form shows the same number | Pass: added at 60, changed to 25 and deleted in Rules; the certificate form showed 60, 25 and an empty field. English, the dialog also in Russian. | 2026-12-31 | aad9960c |

## Decisions

| IDs | Decision |
| --- | --- |
| S23-VAL-1 | Three kinds, a JSON field, a header and the body, with a fixed set of comparisons, up to 10 for a site, all must hold; the keyword stays as it is (owner, 2026-12-31). Rejected: regular expressions, "any of" groups. |
| S23-VAL-2 | A simple path with names, indexes and quoted keys (owner, 2026-12-31). Rejected: JSONPath with filters and wildcards, which needs a library. |
| S23-SEC-1 | The received value is never shown, stored or logged, since it may hold a secret (owner, 2026-12-31). The expected value stays out of the reason too: for "does not equal" and "does not contain" it is what the server sent. |
| S23-CHK-3 | "Does not equal" fails on a missing field: an answer that lost the field is no sign of health. |
| S23-WRN-1, S23-WRN-2 | Warning days for one certificate, empty for the common threshold; the critical threshold stays common (owner, 2026-12-31). Stored as an override of the alert rule, as the thresholds of a server are, so a rule has one place. |
