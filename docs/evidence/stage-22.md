# DNS record checks

## Manual checks

| ID | Steps | Result | Date | Commit |
| --- | --- | --- | --- | --- |
| S22-UI-1 | In the add sheet choose DNS: its fields, each comparison, the records field gone for "No record"; fill with the current records of a public name; test and save a passing and a failing check, edit its records (the type stays fixed), see the badge and the target in the list, find it with the filter, the settings on the detail page, the field messages, the same in Russian; the other types still open and save. | pending | | |
| S22-A1 | On a hub of this branch against a local DNS server and a public name: each comparison passes and fails with the expected and the received records in its message; a changed record opens an incident and its return resolves it; with private targets off a server on a private address and an internal name are refused and a private address in the resolver's answer is hidden. | pending | | |

## Decisions

| IDs | Decision |
| --- | --- |
| S22-QRY-2, S22-VAL-2 | Queries are built and read with `golang.org/x/net/dns/dnsmessage` (owner, 2026-12-23). Rejected: `net.Resolver`, which has no CAA and shows only the end of a CNAME chain, and a parser of our own for untrusted answers. |
| S22-VAL-2 | A, AAAA, CNAME, MX, TXT, NS and CAA; SRV and PTR wait for a need (owner, 2026-12-23). |
| S22-QRY-1, S22-VAL-4 | The hub's resolver by default and an optional server per check (owner, 2026-12-23). Rejected: always the zone's authoritative servers, which needs a search for the zone cut and for aliases into other zones. |
| S22-VAL-6, S22-SEC-1 | Without private targets internal names are refused and private addresses of the hub's resolver are hidden (owner, 2026-12-23): a check would otherwise read the names of the hub's network, which the other types never show. |
| S22-CMP-1 | "Exactly" or "at least" per check, and "no record" as a mode of its own, so an empty list stays a mistake in the form (owner, 2026-12-23). |
| S22-VAL-3 | The priority of an MX record is optional in the expected value (owner, 2026-12-23). |
| S22-API-2 | "Fill with current records" in the form (owner, 2026-12-23): long DKIM and SPF values are not typed by hand. |
| S22-VAL-6 | A name is judged when it or the server is written, and again at every run, so an edit of other fields and a bulk action still work after private targets were turned off. |
