# Stage 4: Design

Package APIs, behaviour rules and wiring. Field names refer to the DDL in [02-database.md](02-database.md); route
contracts are in [03-api.md](03-api.md). The brief says what and why; this file says exactly how.

## Packages and wiring

The package is `errtrack`, not `errors`, so it never shadows the standard library package.

| Package | Owns | May import |
|---|---|---|
| `internal/hub/errtrack` | machine authenticator, admission, decoding, envelope parser, normalizer, scrubber, grouping, issue transaction, storage rules, alert source and kinds, digest guard, maintenance task, purge hook, drop counter flush job, test event, dashboard key, self metrics, stores | Stage 0 packages, `alerting`, `maintenance`, `quota`, `dashboard`, `workspaces`, `secrets` |
| `internal/hub/errtrack/api` | session routes 116–130 | Stage 0 packages, `errtrack` |

- **S4-WIRE-1** `app.App` gains `Errors *errtrack.Service`, built after `HostMetrics`. `app.Modules()` gains an
  `errorsModule` after `hostMetricsModule` whose `Register` calls `Errors.Register` (machine auth `sentry`, source,
  kinds, quota column, maintenance task, purge hook, jobs, dashboard key, access actions, metrics) and registers the
  ingest routes 113–115 and the session routes. The secrets field is not registered there: `app.RegisterSecrets`
  (shared by serve, restore and the key CLI) gains `errtrack.RegisterSecrets(keys)`, which registers
  `error_projects.user_hash_key` (`S4-DB-6`). `Start` has nothing to start beyond the registered jobs.
  On SIGTERM the Stage 0 shutdown gives HTTP requests 5 s: an ingest request that has read its body and reached its
  transaction within that window commits and is answered; one still reading its body when the window ends is cut,
  its context is cancelled, nothing of it is written, and the SDK resends it (`S4-5`).
- **S4-WIRE-2** Dependency direction is enforced by an architecture test: `errtrack` does not import
  `errtrack/api`, `sites` or `hostmetrics`; nothing outside `errtrack` writes its tables (`S4-DB-4`).

## Router additions (`internal/hub/httpx`)

```go
func RawBody() RouteOption // S0-HTTP-4 does not apply; BodyLimit still does
func CORS() RouteOption    // only with a Machine policy; registers OPTIONS on the same path
```

- **S4-HTTP-1** A route with `RawBody()` accepts an unsafe request with any `Content-Type` (or none) and a body; the
  body limit (`S0-HTTP-5`, early 413 on a `Content-Length` over the limit) still applies. Every route without it
  keeps `S0-HTTP-4`. Test: a test route with `RawBody()` accepts `text/plain`; the same body on a route without it
  → 415.
- **S4-HTTP-2** `CORS()` on a route whose policy is not `Machine` panics at registration. For a route with it, the
  router:
  - answers `OPTIONS` on the same path with 204, no body, without running the policy, the pre-body check or the
    handler;
  - sets on every response of the route and of its `OPTIONS` (handler answers and router-rendered errors alike):
    `Access-Control-Allow-Origin: *`, `Access-Control-Allow-Methods: POST, OPTIONS`,
    `Access-Control-Allow-Headers: content-type, content-encoding, x-sentry-auth, authorization, sentry-trace,
    baggage`, `Access-Control-Expose-Headers: retry-after`, `Access-Control-Max-Age: 86400`;
  - never sets `Access-Control-Allow-Credentials`.
  `S0-HTTP-9` keeps holding for every other route: an `OPTIONS` request there → 405 and no `Access-Control-*`
  header. Test: preflight and a 401, 413 and 429 of a CORS route all carry the headers; `OPTIONS` on a session route
  → 405 without them; registering `CORS()` with `Public` panics.

## Ingest constants

Provisional values, constants in `errtrack` (change list #7). Every rule below names them.

| Name | Value |
|---|---|
| compressed body | 1 MiB (route `BodyLimit`) |
| decompressed body | 5 MiB |
| item payload | 1 MiB |
| items per envelope | 100 |
| event items per envelope | 10 |
| stored event, serialized | 64 KiB before compression |
| envelope header line | 64 KiB |
| item header line | 8 KiB |
| requests in work | 17 per project, 1 of them processed; 4 processed hub-wide |
| bodies on the way | 2 per project over 64 KiB compressed; 16 MiB of them hub-wide |
| slot wait | 2 s |
| body read deadline | 10 s |
| free decoding | 256 KiB per request before its first charged event |
| global rate | 600 events per minute, burst 600 |
| hub-wide stored events | 1 GiB of `error_events.size` |
| events kept per issue | 50 |
| flood guard | 100 stored events per issue per hour |
| event id ledger | 24 h |
| digest window | 10 min, 20 messages |

## Ingest (`errtrack`)

Routes 113–115 (03-api.md) use policy `Machine("sentry")`, `Hosts(AnyHost)`, `BodyLimit(1 MiB)`, `RawBody()`,
`CORS()`. The machine authenticator does every check that needs no body; the handler reads the body.

### Authenticator

- **S4-ING-1** Key: the first of these that carries a `sentry_key`: the `X-Sentry-Auth` header, then the
  `Authorization` header, each only with the scheme `Sentry` (case-insensitive) followed by comma-separated `k=v`
  pairs (spaces around `,` and `=` allowed, values optionally double-quoted); then the query parameter
  `sentry_key`. `sentry_secret`, `sentry_version`, `sentry_client` and `sentry_timestamp` are ignored. No key → 401
  `unauthenticated`. A key that is not 32 lower-case hex characters counts as a wrong key.
- **S4-ING-2** Project: the path's `{pid}` must be 1–10 decimal digits without a leading zero and at most
  2 147 483 647, else 404 `not_found`. The project is read by `int_id` through the read pool. Unknown `int_id`, a
  project with `deleted_ms` set, a key different from `public_key` (constant-time compare), or a workspace whose
  status is not `active` → 403 `forbidden`, one message for every case ("invalid key or project"); the body never
  says which check failed.
- **S4-ING-3** A `paused` project → 429 `rate_limited` with `Retry-After: 60`.
- **S4-ING-4** Origin: when the request has an `Origin` header and the project's `allowed_origins` is non-empty,
  the origin (lower-cased, default port removed; `null` never matches) must equal one entry, else 403 `forbidden`.
  Requests without `Origin` (server SDKs) skip this check.
- **S4-ING-5** Slots: a project has at most 17 requests in work; the next one → 429 `rate_limited` with
  `Retry-After: 5` at once. Only when its whole compressed body has arrived (`S4-ING-8`) does a request take its
  project's processing slot (1) and then a hub-wide one (4), waiting at most 2 s for each; a timeout → the same 429. So
  a slow sender keeps neither its own project nor another one from being served (tests: 16 stalled bodies of a project,
  its next request answers 200; four projects with stalled bodies, a fifth one answers 200).
  Memory of the bodies: up to 64 KiB a body needs no place; a larger one takes one of its project's two places as soon
  as it passes 64 KiB, waiting at most 2 s; the bodies of all requests in work together hold at most 16 MiB. Without a
  place or memory → the same 429. All of it is released by the authenticator's cleanup when the request ends, whatever
  the outcome.
- **S4-ING-6** Rate: events are charged, not requests, because browser SDKs send a `session` envelope with every page
  view. The authenticator takes one token from the project's request bucket (ten times `rate_limit_per_min` per
  minute, burst twice that) and looks, without taking a token, at the project's event bucket (rule:
  `rate_limit_per_min` per minute, burst twice that) and the global one. Any of them empty → 429 `rate_limited` with
  `Retry-After` = that bucket's wait, rounded up to whole seconds. A project's buckets are rebuilt with a full
  allowance when its `rate_limit_per_min` changes; buckets are in memory and start full after a restart.
- **S4-ING-7** Order: the checks run in the order `S4-ING-1` … `S4-ING-6`, after the router's host check, CORS
  headers and early body-size check; each failure answers at once and counts the request in
  `watchet_ingest_events_total` (`S4-OBS-1`). A refused request of a known project adds 1 to that project's
  in-memory drop counter for its reason (`S4-STO-6`).

### Handler

- **S4-ING-8** The handler sets the read deadline to now + 10 s and picks the decoder by `Content-Encoding`: absent
  or `identity` → as is; `gzip` → `compress/gzip`; `deflate` → `compress/zlib`; anything else, including a list of
  several encodings → 415 `unsupported_media_type`. It then reads the whole compressed body into memory, takes the
  slots for processing (`S4-ING-5`) and decodes the buffered body. The decoded stream is limited to 5 MiB. Reading past
  the decoded limit, or past the route's 1 MiB compressed limit (the router's `http.MaxBytesError`, also for a
  chunked body without `Content-Length`) → 413 `payload_too_large`. Another decoding error (a corrupt gzip stream,
  a bad checksum) or read error → 400 `bad_request`. In every one of these cases nothing of the request is written, also
  when items before the error were already parsed (`S4-ENV-7`).
- **S4-ING-9** Each `event` item takes one token from the project's event bucket and the global one; an item without a
  token is dropped as `rate_limited` and the request still answers 200. Other item types take none, but a request that
  has decoded more than 256 KiB before its first charged event takes one such token for that work, which its first event
  then uses; without one → the 429 of `S4-ING-6`, and nothing of the request is written. The `store`
  endpoint, whose body is one event, answers 429 as in `S4-ING-6` when there is no token.
- **S4-ING-10** Processing: parse the whole body (`S4-ENV-*`), then normalize, scrub and group each kept event
  (`S4-NRM-*`, `S4-SCR-*`, `S4-GRP-*`); then, when at least one event is left to record, one
  `db.WriteGrowth` transaction (`S4-ISS-*`, `S4-STO-*`, `S4-ALR-*`); then the response. The SDK gets its answer only
  after that commit. The item drops of a request without a kept event are flushed with the refusals (`S4-STO-6`).
- **S4-ING-11** Responses: 200 `{"id":"<32 hex>"}` (the envelope header's `event_id`, else the first event item's,
  else a new random id) even when items were dropped or the event was a duplicate. A write failing with
  `db.ErrBusy`, or with `context.DeadlineExceeded` (the writer's queue timeout or the request deadline running out
  while the write waits behind other work) → 429 with `Retry-After: 5`; with `db.ErrDiskLow` → 429 with
  `Retry-After: 60`; any other failure → 500 `internal`. No ingest response is a 5xx for load, size or rate. Test:
  a low-priority write that times out in the queue behind normal-priority work → 429.

## Envelope parser (`errtrack`)

- **S4-ENV-1** Envelope header: the first line, at most 64 KiB, must be a JSON object, else 400 `bad_request`; an
  empty body → 400. Fields read: `event_id` (normalized as `S4-NRM-3`; invalid → ignored), `sent_at`, `sdk`; any
  other field (`dsn`, `trace`) is ignored.
- **S4-ENV-2** Items: empty lines before an item header are skipped. The item header is one line of at most 8 KiB,
  a JSON object with a string `type` and an optional non-negative integer `length`. With `length`, the payload is
  exactly that many bytes, and the byte after it must be `\n` or the end of the body. Without `length`, the payload
  runs to the next `\n` or the end.
- **S4-ENV-3** Errors inside a valid envelope: an item header that is not such an object, or a byte after a
  length-prefixed payload that is not `\n`, stops item dispatch; items before it are kept. A body that ends inside a
  length-prefixed payload → 400 `bad_request`, nothing written. An `event` payload that is not a JSON object →
  that item is dropped as `invalid`, the rest is processed.
- **S4-ENV-4** Limits: a payload over 1 MiB is dropped as `too_large` and its bytes are discarded while reading,
  never held (with `length`: skipped by count; without: read and discarded up to the newline). After 100 items
  item dispatch stops. Event items after the tenth are dropped as `too_many`. At most one item payload is held in
  memory at a time before normalization.
- **S4-ENV-7** When item dispatch stops early (`S4-ENV-3`, `S4-ENV-4`), the rest of the body is still read to its
  end through the same bounded readers and discarded, before anything is written, so the size limits and the
  decoder's integrity check (`S4-ING-8`) apply to the whole body. Test: 100 small items followed by a tail that
  passes the 5 MiB decoded limit → 413 and nothing stored; the same with a truncated gzip trailer → 400.
- **S4-ENV-5** Item types: `event` → processed; `session`, `sessions`, `client_report`, `transaction`, `span`,
  `profile`, `profile_chunk`, `replay_event`, `replay_recording`, `check_in`, `statsd`, `metric_buckets`,
  `attachment`, `user_report`, `feedback` and any unknown type → skipped without decoding, counted only in
  `watchet_ingest_events_total{status="dropped"}`, never in the project's drop counters.
- **S4-ENV-6** Store route (114): the decoded body is one event JSON object treated as one `event` item (item
  limit 1 MiB → 413 when over); not an object → 400 `bad_request`. Security route (115): the request passes the
  authenticator, the body is not read, the answer is 200 `{"id":"<new random id>"}`, nothing is written.

## Normalization (`errtrack`)

The normalized event is a Go struct serialized with fixed JSON field names, the `EventDetail` type of 03-api.md.
Everything not listed in this table is discarded:

| Field | Rule |
|---|---|
| `event_id` | 32 hex or dashed UUID (normalized to 32 hex, R-20), else generated |
| `timestamp` | RFC3339 or unix float; outside [now−30 d, now+1 min] → now. `received_at` = hub clock |
| `level` | fatal/error/warning/info/debug, default error |
| `platform` | php, javascript, node, python, go, other |
| `exception` | `values[]` or legacy object; per value `type`, `value` ≤ 1 KiB, `module`, `mechanism.type/handled`, frames; max 5 chained |
| frames | `filename`, `abs_path`, `module`, `function`, `lineno`, `colno`, `in_app`, `context_line`, pre/post context the 5 lines nearest to it × 200 chars; ≤ 50 frames (innermost 40 + outermost 10) |
| `message` | `logentry.formatted` → `logentry.message` → `message` (string/object), ≤ 8 KiB |
| `logger`, `transaction`, `release`, `environment` (default `production`), `server_name`, `dist` | ≤ 200 chars |
| `user` | id (a string or a number), username, email, ip_address (after scrubbing) |
| `request` | url (query scrubbed), method, headers `User-Agent`, `Referer`, `Content-Type` only |
| `tags` | map or pair list; ≤ 50, key ≤ 32, value ≤ 200 |
| `contexts` | os, runtime, browser, device, app (name/version), `trace.trace_id` |
| `breadcrumbs` | last 30; message ≤ 500 chars, data ≤ 1 KiB |
| `fingerprint`, `sdk.name/version` | kept |
| `extra` | dropped; project toggle keeps ≤ 4 KiB |

Byte limits cut on a UTF-8 boundary; invalid UTF-8 is replaced by U+FFFD before cutting; "chars" in the table are
read as bytes.

- **S4-NRM-1** Each field follows its row of the table above, with these readings: `level` outside the
  five values → `error`; `platform` outside the six values → `other`; `environment` empty → `production`; tags as
  a map or as a list of `[key, value]` pairs, non-string values JSON-encoded, the first 50 pairs in input order;
  `contexts` keep only `os.name/version`, `runtime.name/version`, `browser.name/version`, `device.family/model`,
  `app.app_name/app_version` and `trace.trace_id`, each ≤ 200 bytes; breadcrumbs from `breadcrumbs.values` or a
  list, the newest 30 by position; `extra` kept only with `keep_extra`, cut to 4 KiB of JSON by dropping keys from
  the end. Every kept string the table gives no limit has one here: `request.url` 2000 bytes; frame
  `filename`, `abs_path` 500; breadcrumb `data` values 500 each (and the whole `data` 1 KiB);
  every other string (exception `type` and `module`, `mechanism.type`, frame `module` and `function`, `user.*`,
  `request.method`, kept header values, breadcrumb `type`, `category`, `level`, `fingerprint` entries, `sdk.*`) 200.
  A repeated key in `extra` or breadcrumb `data` replaces the earlier value and costs only its own entry, so the
  work stays linear in the payload (test: 2000 repeats of one key in a nearly full `extra`). Numbers in
  `extra` and breadcrumb `data` keep their digits from ingest to the event detail, so integers past 2^53 are not
  rounded; the SPA reads the event detail the same way (in browsers with JSON source text access). `user.id` may
  also be a JSON number, as apps with integer keys send it: its text is kept as a string, so `42` and `"42"` are the
  same user (`S4-SCR-7`).
- **S4-NRM-2** Missing or wrongly typed fields are treated as absent; a normalization never fails an item except
  when the payload is not a JSON object (`S4-ENV-3`).
- **S4-NRM-3** `event_id`: 32 hex characters, or a UUID with dashes, lower-cased to 32 hex. An event without a valid
  `event_id` takes the envelope header's valid `event_id` when it is the envelope's first event item (the PHP SDK
  sends the id only in the envelope header; owner, 2026-12-07), so a resent envelope is caught by `S4-ISS-2`;
  anything else → a new random id.
- **S4-NRM-4** `timestamp`: an RFC 3339 string or a number of Unix seconds (fractions allowed); missing, invalid,
  before receipt − 30 d or after receipt + 1 min → the receipt time. `received_ms` is the hub clock at the start of
  the request.
- **S4-NRM-5** Exceptions: `exception.values`, a bare list, or one exception object. Sentry order is kept (the
  cause first, the outermost exception last); when there are more than 5, the last 5 are kept. Frames come from
  `stacktrace.frames` in Sentry order (outermost call first, the crashing frame last); when there are more than 50,
  the first 10 and the last 40 are kept. A frame with no `in_app` counts as not in-app.
- **S4-NRM-6** `message`: `logentry.formatted`, else `logentry.message`, else `message` as a string or as an object
  with `formatted` or `message`; at most 8 KiB. The template used by grouping (`S4-GRP-3`) is `logentry.message`
  when present.
- **S4-NRM-7** Title and culprit, from the scrubbed event (`S4-SCR-7`): title = `"{type}: {first line of value}"`
  of the outermost exception (`"{type}"` when the value is empty; type `Error` when empty), else the first line of
  the message, else `<unlabeled event>`; at most 200 bytes. Culprit = of the outermost exception's frames, the last
  in-app one, as `"{module or filename} in {function}"` (each part omitted when empty), else `transaction`, else
  empty; at most 200 bytes.
- **S4-NRM-8** Size: when the serialized event exceeds 64 KiB, these are removed in order until it fits: breadcrumbs
  (oldest first), every frame's `pre_context`, `context_line`, `post_context`, `extra`, frames from the middle of each
  stack (keeping at least the first 3 and last 7), the message beyond 1 KiB, tags. When it still does not fit, the
  event is replaced by its minimal form: the scalar fields, title, culprit, and each exception's `type`, `value` cut
  to 200 bytes and `mechanism`, with no frames, breadcrumbs, tags, contexts, request or extra; by the byte limits of
  `S4-NRM-1` this form always fits the 64 KiB limit (escaped control characters can take it past 16 KiB). A test feeds
  the worst case of every field at its limit and checks both steps. The size after removing a breadcrumb or a frame is
  computed from the encoded size of that part, never by encoding the whole event again, and so are the keys that
  `extra` and breadcrumb `data` lose when scrubbing makes them longer than their limit: a small compressed request of
  large events must not keep a CPU core busy (tests bound the allocations of both). The stored `data` is the gzip of
  the JSON (`compress/gzip`, default level); `size` is the length of the gzip bytes, at most 65 KiB (gzip adds a few
  bytes per 16 KiB block to incompressible input).

## Scrubbing (`errtrack`)

Runs on the normalized event, before the title and culprit are derived, before grouping, persistence and any log
line.

- **S4-SCR-1** Sensitive keys: a key matching, case-insensitively and anywhere in the key,
  `password|passwd|secret|token|api[_-]?key|auth|authorization|cookie|session|csrf|xsrf|credit|card|cvv|ssn|private[_-]?key`
  has its value replaced by `[Filtered]`; so have the keys `http.query`, `http.fragment`, `url.query`,
  `url.fragment` and `query_string`. Applied to tag keys, breadcrumb `data` keys and `extra` keys at every depth.
- **S4-SCR-2** Sensitive values, in every kept string (exception values, messages, breadcrumb messages and data,
  tag values, `extra`, context lines, `user.id`, `user.username`, `transaction`): a run of 13–19 digits, optionally
  split by single spaces or dashes, that passes the Luhn check → `[Filtered]`; `Bearer ` (case-insensitive)
  followed by a token → `Bearer [Filtered]`; a URL's query and fragment are removed (`https://x/y?a=b#c` →
  `https://x/y`). In the strings a running program wrote (exception values, messages, `transaction`, tag values,
  fingerprints, contexts, `extra`, breadcrumb messages and data, `user.id`, `user.username`), not in lines of code
  and frame names, also:
  - an address without a host at the start of the string or after a space, quote, bracket, `=` or comma loses its
    query and fragment too (`/reset?token=x` → `/reset`);
  - the value of a sensitive key (`S4-SCR-1`) in `key=value`, `"key": value` and `'key' => value` → `[Filtered]`;
    `key: value` without quotes stays, as `token: unexpected end` is ordinary text. A value that is a list or an object
    hides the rest of the string;
  - a statement after `SQL: ` ends at its first `VALUES`, `SET`, `WHERE` or `HAVING` with `[Filtered]`, with all that
    follows it: Laravel writes the values into it without quotes;
  - the values in `Duplicate entry '…' for key`, `Key (…)=(…)` and `Failing row contains (…` → `[Filtered]`;
  - an email address → `<email>`, unless `keep_email`.
- **S4-SCR-3** Never stored, whatever the toggles: request cookies, `request.data`, `request.query_string`,
  `request.env`, and every request header except `User-Agent`, `Referer` and `Content-Type` (so `Cookie`,
  `Set-Cookie` and `Authorization` never pass). `request.url` and `Referer` keep scheme, host and path only.
- **S4-SCR-4** `user.ip_address`: `{{auto}}` becomes the request's client IP (`httpx.ClientIP`; none for the test
  event, then removed). Then by `ip_mode`: `truncate` (default) zeroes the last octet of IPv4 and all bits after
  /48 of IPv6; `full` keeps it; `none` removes it. A value that is not an IP is removed.
- **S4-SCR-5** `user.email` is removed unless `keep_email`.
- **S4-SCR-6** `scrub_enabled` off turns off `S4-SCR-1` and `S4-SCR-2` only; `S4-SCR-3`…`5` follow their own
  settings.
- **S4-SCR-7** User hash, computed before `S4-SCR-4` and `S4-SCR-5` from the raw values: the first present of
  `user.id`, `user.email`, `user.ip_address` (after `{{auto}}`), as `HMAC-SHA256(key, kind + ":" + value)` cut to
  16 bytes, where `key` is the project's `user_hash_key` opened with the secrets keyring
  (`Keyring.Open("error_projects", "user_hash_key", id, …)`). No such field → no hash. The raw values leave the
  scrubber only as this hash.

## Grouping (`errtrack`)

- **S4-GRP-1** Components, on the scrubbed event:
  - `fingerprint` non-empty (at most 10 entries kept, each a string or JSON-encoded, ≤ 200 bytes): its entries, with
    every entry equal to `{{ default }}` (spaces inside the braces optional, case-insensitive) replaced in place by
    the default components below;
  - default, with exceptions: for each kept exception in stored order, its type (`Error` when empty), then up to 5
    frames taken from the crashing end and listed crashing frame first: the in-app frames, or all frames when none
    is in-app, each as `"{M}:{F}"` (`S4-GRP-2`), and after them the place message when the frames do not name the
    place (`S4-GRP-5`…`8`); an exception with no frame adds `normalize(value)` (`S4-GRP-3`) instead;
  - default, with a message and no exception: `normalize(template)` (`S4-NRM-6`);
  - otherwise: `watchet:fallback:` + culprit, or `watchet:fallback:unknown`.

  `fingerprint` = lower-case hex of SHA-256 over the components joined by `\x00`; `grouping_version` 1.
- **S4-GRP-2** Frame parts. `M` = the frame's `module` when non-empty, else `filename`, else `abs_path`, normalized:
  scheme and host removed (`https://cdn.x/a.js` → `/a.js`; also `webpack://name/` and `app:///`), query and
  fragment removed, `\` → `/`, every `releases/<segment>/` removed, a leading `/var/www/<segment>/`,
  `/srv/<segment>/`, `/home/<segment>/` or `/app/` removed, `@<version>` removed from path segments
  (`.pnpm/react@18.3.1/` → `.pnpm/react/`), and in the last segment a bundle hash before the extension removed: a
  `.` or `-` followed by 6 or more hex digits with at least one of `0-9`, or by exactly 8 characters of `[A-Za-z0-9_]`
  that contain a digit or both cases and are not one capitalized word (`main.3f9a1c.js` → `main.js`,
  `index-DiwrgTda.js` → `index.js`, `app-settings.js` and `page-Settings.js` kept); more forms in `S4-GRP-6`. `F` = the
  function with `{closure:…}` → `{closure}`, `Object.<anonymous>` → `<anonymous>`, a trailing Go `.funcN` (and
  `.N` parts after it) removed. Line and column numbers are never used.
- **S4-GRP-3** `normalize(text)`, in order: UUIDs → `<uuid>`; runs of 8 or more hex digits → `<hex>`; e-mail
  addresses → `<email>`; IPv4 and IPv6 addresses → `<ip>`; URL queries removed; ISO 8601 dates and times →
  `<ts>`; remaining runs of digits → `<n>`; quoted strings longer than 32 characters → `<str>`; whitespace
  collapsed to single spaces and trimmed; cut to 512 bytes.
- **S4-GRP-5** Framework errors of PHP (platform `php`). An in-app frame without a function is the script that started
  the request or command (`public/index.php`, `artisan`). It counts as in-app only when another in-app frame has a
  function or when it is the crashing frame. Without an in-app frame the exception takes its last 5 frames and the
  place message, so two framework errors of one type are two issues. The place message is the first line of the value
  with a query (`(SQL: …)`, `(Connection: …, SQL: …)`) and the value of `Duplicate entry '…' for key` removed, the
  path of a URL and an absolute file path → `<path>`, runs of 20 or more letters and digits with two or more numbers
  → `<token>`, then `normalize` (`S4-GRP-3`): one error with changing ids, keys or paths stays one issue.
- **S4-GRP-6** More bundle names. A second extension `.chunk`, `.min` or `.bundle` stays and the hash before it is
  removed (`main.8f3a2b1c.chunk.js` → `main.chunk.js`). A hash is also exactly 8 characters of `[A-Z2-7]`
  (`main-QLTKTTBU.js`), and 8 characters of `[A-Za-z0-9_-]` with a dash and both cases, unless every part between
  dashes and underscores reads as a name (`app-B-x3k9Qa.js` → `app.js`, `User-Card-Row.js` kept). A script name that
  is only a hash becomes `<hash>` (`S0rvKe2V.js` → `<hash>.js`): hex digits or 8 characters as above that do not read
  as a name (`AppShell.js`, `s3Upload.js`, `my_app_2.js` kept); under `_app/immutable/` and `_nuxt/`, where the build
  names every file, any bundle hash. A frame with `<hash>` in `M` adds the place message (`S4-GRP-5`).
- **S4-GRP-7** Minified functions (platform `javascript`): in `F`, every name of 1 or 2 characters becomes `<v>`
  (`e`, `t.value`, `new t`), because each build picks new ones. An exception with such a frame adds the place message
  with the same replacement (`t.map is not a function` and `n.map is not a function` are one error). Other platforms
  keep short names.
- **S4-GRP-8** Inline scripts: a frame without a `module` whose file is an http or https address without a script
  extension (`.js`, `.mjs`, `.cjs`, `.ts`, `.mts`, `.cts`, `.jsx`, `.tsx`, `.vue`, `.svelte`) has `M` = `<page>`, and
  its exception adds the place message. One error on `/orders/123` and `/orders/124` is one issue.
- **S4-GRP-4** Golden tests: each fixture of `internal/hub/errtrack/testdata/sentry/` (04-verification.md) has its
  expected normalized JSON and fingerprint. The same Laravel exception thrown from two deploy paths and on another
  line groups together; a different exception type does not; the browser fixture with a bundle hash changed groups
  with the original.

## Issue transaction (`errtrack`)

One `db.WriteGrowth` per envelope (`S4-ING-10`). Inside it, first:

- **S4-ISS-1** The project is read again: `deleted_ms` set, `paused`, a key that changed since the authenticator
  (rotation), or a workspace not `active` → nothing is written and the response is what the authenticator would
  give now (403 or 429).
- **S4-ISS-7** Privacy settings: when `scrub_enabled`, `ip_mode`, `keep_email` or `keep_extra` differ from the
  values the events were processed with, each event is processed again inside the transaction (CPU only, no I/O):
  `extra` removed when `keep_extra` is now off, `S4-SCR-1`…`5` applied with the current values, then title,
  culprit and fingerprint recomputed. Scrubbing only removes data, so the stored event never holds more than the
  current settings allow. Test: a PATCH turning `keep_email` and `keep_extra` off between normalization and the
  transaction → neither value is stored.

Then for each kept event, in order:

- **S4-ISS-2** Dedupe: insert `(project_id, event_id, received_ms)` into `error_event_ids`; on conflict, or when an
  `error_events` row with that `(project_id, id)` exists, the event is a duplicate: nothing else changes for it
  (`watchet_ingest_events_total{status="accepted"}` still counts it).
- **S4-ISS-3** Issue: the row with `(project_id, fingerprint)`. When missing and the project already has
  `max_issues` ordinary issues (all statuses, the fallback issue not counted) and cannot make room (`S4-ISS-9`), the
  event goes to the project's fallback issue instead: fingerprint = 64 zeros (reserved; a SHA-256 result never
  equals it in practice, and the grouping code maps a computed all-zero hash to the fallback too), title
  `Too many issues`, culprit empty, created when missing. Deleting an ordinary issue frees its place for the next new
  fingerprint. A created issue takes
  `first_seen_ms` = `last_seen_ms` = the event's timestamp, `last_received_ms`, title, culprit, level, platform,
  `first_release`, and a pending new-issue alert (`S4-ALR-7`).
- **S4-ISS-4** A `resolved` issue, in order: (a) `received_ms − ts_ms` over 1 h and `ts_ms < resolved_ms` → late
  event, stays resolved; (b) `resolved_in_release` set: an event without a release, or with one the project had already
  seen at the resolve, stays resolved; an event with a release first seen after it regresses (`S24-REL-6`); (c) otherwise the event regresses. Regress → status
  `unresolved`, `resolved_ms` and `resolved_in_release` cleared, `regressed_ms` = now, `regression_count + 1`, and a
  pending regression alert (`S4-ALR-7`). (a) and (b) do not apply to the fallback issue.
- **S4-ISS-5** An `ignored` issue becomes `unresolved` silently (no alert but one still pending, `S4-ALR-7`) when
  `ignored_until_ms ≤ now` or when `ignore_until_count` is set and `event_count + 1 ≥ ignore_until_count`; both ignore
  fields are cleared. Otherwise it stays ignored and only its aggregates change.
- **S4-ISS-6** Aggregates: `event_count + 1`; `last_seen_ms` = max, `first_seen_ms` = min with the event's
  timestamp; `last_received_ms` = the event's receipt time (retention uses it, `S4-MNT-1`); `level` = the higher of stored and event level (fatal > error > warning > info > debug); `last_release`
  = the event's release when non-empty; `first_release` set when empty; `last_env` = the event's environment, added
  to `environments` when fewer than 10 are listed; `error_counts_1h` row of the receipt hour (Unix seconds of the
  hour start) incremented or inserted with 1; the user hash inserted into `error_user_hashes` when the issue has
  fewer than 1000, and `user_count + 1` when the insert added a row.

- **S4-ISS-9** Making room: a new fingerprint in a project at or over `max_issues` deletes one closed issue with its
  events, counts, user hashes and releases, and gets an issue of its own with the usual new-issue alert. The `resolved` issue
  with the oldest `last_seen_ms` goes first; without one, the `ignored` issue with the oldest `last_seen_ms`. Never
  deleted: an `unresolved` issue, an ignored one whose `ignored_until_ms` has passed (it is open again), the fallback
  issue, and an issue that received an event at or after this envelope's receipt time. `stored_bytes` shrinks by the
  deleted events. A duplicate (`S4-ISS-2`) deletes nothing. One issue has at most 3313 rows (`S4-DB-5`); one envelope
  deletes at most 5000, the chunk of `S4-MNT-1`, and its further new fingerprints go to the fallback issue. No audit
  entry is written, as with retention.

Once for the whole envelope, after its events:

- **S4-ISS-8** Project activity: when at least one event counted (`S4-ISS-6`), the project's
  `error_project_counts_1h` row of the receipt hour grows by the number of counted events, and `last_event_ms` = the
  later of the stored value and the receipt time. Events counted but not stored (`S4-STO-1`, `S4-STO-2`) and test
  events count; duplicates and refused events do not.

## Storage rules (`errtrack`)

Continuing the per-event steps of the issue transaction:

- **S4-STO-1** Flood guard: when the issue's `error_counts_1h` row of the receipt hour was already at 100 or more
  before this event's increment, the event is counted (`S4-ISS-6`) and not stored (`dropped_flood + 1`).
- **S4-STO-2** Budgets: the project's `stored_bytes` may not grow past `storage_budget_mb` MiB, nor the sum of
  `stored_bytes` over every project past 1 GiB. An event that would do so first replaces what `S4-STO-3` trims from its
  own issue; then the project's oldest events by `(received_ms, id)`, those of this envelope excepted, are deleted
  until it fits. Issues, their counts and the events of other projects stay. One event deletes at most 1 MiB beyond the
  need, one envelope at most 5000 rows together with `S4-ISS-9`. When the project's older events cannot free the event's
  size, none of them is deleted and the event is counted and not stored (`dropped_budget + 1`).
- **S4-STO-7** Lowering `storage_budget_mb` or `max_issues` (route 119) below current usage is allowed and deletes
  nothing by itself. Over a lowered budget every new event pushes out up to 1 MiB of the oldest ones (`S4-STO-2`), so
  the usage never grows and reaches the budget after a few events. Existing issues stay until retention or a delete
  removes them, and a new fingerprint takes the place of a closed issue (`S4-ISS-9`) or goes to the fallback issue
  (`S4-ISS-3`) as long as usage is at or over the new value, so the number of issues does not grow. The bounds of
  `S4-3` and `S4-DB-5` are therefore those of the largest value the project had within its retention. Test: lower
  both below usage → nothing deleted at once, new events stored while the usage shrinks to the budget.
- **S4-STO-3** Otherwise the event row is inserted and `stored_bytes` grows by `size`; then the issue's events
  beyond the newest 50 by `(ts_ms, id)` are deleted in the same transaction and `stored_bytes` shrinks by their
  sizes. After any commit no issue holds more than 50 events, and `stored_bytes` equals the sum of the project's
  `error_events.size` (a test checks both after random sequences, deletes and retention).
- **S4-STO-4** Item drops found while parsing (`too_large`, `invalid`, `too_many`, `rate_limited` items) are added
  to the project's drop counters in the same transaction.
- **S4-STO-5** Drop counters on `error_projects`: `dropped_rate` (requests and items refused for rate, slots,
  `paused` or a busy writer), `dropped_size` (`too_large` items and 413 requests), `dropped_invalid` (`invalid` and
  `too_many` items, 400 requests and requests in an encoding the hub does not take, 415), `dropped_flood`, `dropped_budget`. They only grow; the API shows them.
- **S4-STO-6** Refusals that write nothing (`S4-ING-3`, `5`, `6`, `8`, `11` busy or timed out, and 400, 413
  and 415 requests of a known project) add to an in-memory counter per project and reason; job `errors_drop_flush` (every minute) adds
  them to the columns in one `db.WriteLow` and clears what it wrote. Counts not yet flushed are lost on a crash
  (accepted). An abusive client therefore causes at most one write per minute for its refusals.

## Alerts (`errtrack`)

- **S4-ALR-1** Registered in `Register`: source `error_project` with a resolver: `Channels` → nil;
  `MutedUntil` → `muted_until_ms` (zero time when NULL); `Exists` → a project with that id in that workspace and
  `deleted_ms` NULL; reads through the read pool. Kinds `error_new_issue` and `error_regression`: source
  `error_project`, severity `warning`, `Point`, `DefaultOn`; neither `HubLevel` nor `Mandatory`. Per-project
  switches are rule overrides with `target_type` `error_project` (Block A rule routes). A third kind, `error_spike`,
  is a state and off by default: `S24-SPK-1`.
- **S4-ALR-2** Filters, applied before anything is emitted: the event's level ≥ the project's `min_alert_level`,
  and `alert_envs` empty or containing the event's environment. A filtered event emits nothing and does not count
  toward the digest; the alert of a new or regressed issue then waits for the first event that passes (`S4-ALR-7`).
- **S4-ALR-3** Emission: `Engine.Notify` in the envelope's transaction with `WorkspaceID`, `SourceType`
  `error_project`, `SourceID` = project id, `DetailID` = issue id, `SourceName` = project name, `Kind`, `Severity`
  = `critical` when the event level is `fatal`, else `warning`, `Reason` (`S4-ALR-5`), `Value` = the issue's
  `event_count`, `URL` = `/w/<slug>/errors/issues/<issue id>`, `At` = now. Several events of one envelope may emit
  several alerts.
- **S4-ALR-4** Digest guard, per project, persisted in `digest_window_ms` and `digest_count`. Only a qualifying
  emission counts: it passed `S4-ALR-2`, its kind's effective rule for this project is enabled
  (`alerting.EffectiveRules`, `S3-ENG-1`, read in the transaction), and the project is not muted
  (`muted_until_ms` ≤ now or NULL). A non-qualifying emission is still passed to `Notify` (the engine records it
  and sends nothing) and leaves the digest unchanged. For a qualifying one: when now − `digest_window_ms` ≥ 10 min,
  the window restarts at now with count 0; then the count grows by 1; counts 1–20 emit as `S4-ALR-3`; count 21
  emits one summary instead (the kind of that 21st emission, `DetailID` empty, `Reason` "More than 20 new or
  regressed issues in 10 minutes; the rest are not notified until the window ends", `URL`
  `/w/<slug>/errors/projects/<project id>`); higher counts emit nothing. Issues still open, regress and count as
  usual. Test: mixed kinds with `error_regression` disabled for the project → only new-issue emissions count, and
  the summary is a new-issue one.
- **S4-ALR-5** `Reason`: `"{type} at {culprit}"`, with `type` the outermost exception type (`Message` for an event
  without exceptions) and ` at {culprit}` omitted when the culprit is empty, then ` · {environment}` and
  ` · {release}` when non-empty. With `alert_include_message` the title replaces `{type}`. Neither the exception
  value nor the message text appears otherwise. Every part (type or title, culprit, environment, release) is
  client data, so before it is joined it passes an outbound filter that holds whatever `scrub_enabled` says: the
  value rules of `S4-SCR-2`, e-mail addresses → `<email>`, IPv4 and IPv6 addresses → `<ip>` (the `S4-GRP-3`
  patterns), and a cut to 100 bytes per part. `SourceName` is the project name, set by a developer. The engine
  cuts the result to 500 bytes. Canaries in the exception type, the `transaction` used as culprit, the environment
  and the release (`S4-A4`) never reach an incident or a message.
- **S4-ALR-6** The engine's workspace gate, rule match, routing and mute apply unchanged (`S1-ENG-5`…`12`); this
  stage adds no state outside the digest columns and `pending_alert`.
- **S4-ALR-7** A new issue and a regression set `error_issues.pending_alert` to their kind (a regression replaces a
  waiting new-issue alert). The first event, that one included, that passes `S4-ALR-2` while the issue is `unresolved`
  after its lifecycle step emits the pending kind and clears it, whatever mute, the rule or the digest then do with
  it. So an error first seen in staging, or as a warning, alerts once when it reaches production or rises to the
  lowest level, and so does an ignored issue once its ignore ends. Issues from before migration 0028 have nothing
  pending.

- **S4-ALR-8** The fallback issue (`S4-ISS-3`) takes a pending new-issue alert with its first event of each UTC day,
  besides those of `S4-ALR-7`. Whatever kind it emits says that the project reached its issue limit: `Reason` "The
  project reached its limit of {max_issues} issues; new kinds of errors are not reported until some are resolved, ignored
  or deleted",
  `DetailID` empty, `URL` `/w/<slug>/errors/<project id>`. It neither counts in the digest (`S4-ALR-4`) nor is dropped by
  it. Ignoring the fallback issue stops the notices.

## Maintenance, delete and purge

- **S4-MNT-1** `maintenance.Register(Task{Name: "errors", Prune})` (no `Rollup`). `Prune` deletes in chunks of at
  most 5000 rows, each chunk its own `db.WriteLow`, in this order:
  - `error_event_ids` with `received_ms` older than now − 24 h;
  - per project not deleted: `error_events` with `received_ms` older than now − `retention_d` days (adjusting
    `stored_bytes` in the same chunk), `error_counts_1h` rows older than the same cutoff (per issue, by primary-key
    range), `error_project_counts_1h` rows older than it, `error_releases` rows last seen before it, then issues with `last_received_ms` older than the cutoff
    (receipt time, so an event received now with an old SDK timestamp keeps its issue);
  - every project with `deleted_ms` set: its events, counts, user hashes, issues and ledger rows, then the project
    row, which takes its `error_project_counts_1h` rows (at most 2162) and `error_releases` rows (at most 1000) by
    cascade.

  Issues are deleted in batches whose cascaded rows (events, counts, user hashes, releases) total at most 5000, at least one
  issue per batch. The task is idempotent and resumes where a failed run stopped.
- **S4-MNT-2** Project delete (route 120) in one transaction: `deleted_ms` = now, audit. From that commit the
  authenticator refuses the key (`S4-ING-2`), every session route answers 404 for the project and its issues, the
  dashboard key and quota count leave it out, and the resolver's `Exists` is false. Its open spike alerts close
  (`S24-SPK-3`); its incidents stay in the alert history. Its rows go at the next hourly run (`S4-MNT-1`).
- **S4-MNT-3** `maintenance.RegisterPurge("errors", …)`: sets `deleted_ms` on every project of the workspace in one
  write, then deletes their rows as `S4-MNT-1` does, in chunks; idempotent.
- **S4-MNT-4** Issue delete (route 126, and per issue route 127 with `delete`) in one transaction: the issue row
  (events, counts and user hashes by cascade, at most 50 + 2162 + 1000 rows by the caps, the longest retention and the
  prune lag of `S4-DB-5`), `stored_bytes` reduced by the deleted events, audit. The project's hourly counts and
  `last_event_ms` stay: they say what came in (owner, 2026-12-23). A later event with the same fingerprint creates a
  new issue and a new-issue alert.
- **S4-MNT-5** Self-backup restore needs no hook: buckets, slots and drop counters are in memory and start fresh;
  nothing is cached across requests except buckets.

## Test event

- **S4-TST-1** Route 122 builds the event `{"level":"error","platform":"other","exception":{"values":[{"type":
  "WatchetTestEvent","value":"This is a test event sent from watchet"}]},"fingerprint":["watchet-test-event"]}`
  with a new `event_id`, and runs it through normalization, scrubbing, grouping and the issue transaction exactly as
  ingest does, without the authenticator's slots and buckets, so every normal rule applies to it (the issue cap and
  fallback, the alert filters, mute, rule overrides, the digest; it has no release). The response names the issue
  it landed in. On a project below its issue cap, with the default filters, no mute and the default rules, the first
  test event creates the issue and emits one new-issue alert, and after a plain resolve (no `in_next_release`) the
  next one regresses it with one regression alert; the test uses such a project. A `paused` project → 409
  `invalid_state`. Per-user rate limit `errors.test_event` (03-api.md).

## Self metrics and dashboard

- **S4-OBS-1** Registered through `App.RegisterMetrics`:
  `watchet_ingest_events_total{status="accepted"|"dropped"|"rate_limited"|"rejected"}`, where `accepted` counts
  event items that reached the issue transaction (stored, counted only, or duplicate), `dropped` items dropped by
  the parser (including skipped item types), `rate_limited` requests and items refused for rate, slots, `paused` or
  a busy writer, `rejected` requests refused by auth (401, 403, 404), size (413), encoding (415) or form (400);
  `watchet_ingest_requests_in_flight`; `watchet_error_stored_bytes` (the hub-wide sum). The limiter names
  `errors_project`, `errors_global` and `errors.test_event` join the fixed list of
  `watchet_ratelimit_rejected_total`. Labels are fixed sets only (`S0-OBS-2`).
- **S4-DSH-1** Dashboard key `errors`: `{unresolved, new_24h, latest:[{issue_id, project_id, project, title,
  last_seen_ms}]}`: `unresolved` = unresolved issues of live projects of the workspace, `new_24h` = issues whose
  `first_seen_ms` is within 24 h, `latest` = at most 5 unresolved issues by `last_seen_ms` descending (ties by id
  descending). Changed from the 5 busiest issues of 24 h at the owner's request (2026-12-12): the card lists the
  latest errors.
