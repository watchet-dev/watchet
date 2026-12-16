# Domain expiry

## Manual checks

| ID | Steps | Result | Date | Commit |
| --- | --- | --- | --- | --- |
| S12-UI-1 | Run Vitest via make webcheck. In English and Russian: the "Check domain expiry" switch in the site form (unavailable with a hint for an http URL or with the certificate check off) and in the SSL target form (unavailable with a hint on an automatic target); the Domain column of the SSL list and the domain chip on a site page show days left with the warning tone, or unknown, skipped, error with the reason, or off; `domain_expiry` is offered in the incident filters and named in notification rules. | pending | | |
| S12-A1 | On a hub with outbound access: add sites or standalone targets for a .com or .org domain, for .ru, .md and .io domains, and for .de and .eu domains, two of them on the same domain. After the domain job runs: the .com or .org one has its date over RDAP, .ru, .md and .io over WHOIS, .de and .eu show unknown; `domain_lookups` holds one row per domain. | pending | | |
