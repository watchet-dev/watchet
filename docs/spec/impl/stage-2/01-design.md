# Stage 2 — Design

Package APIs, behaviour rules and wiring. Field names refer to the DDL in [02-database.md](02-database.md); route
contracts are in [03-api.md](03-api.md).

## Packages and wiring

| Package | Owns | May import |
|---|---|---|
| `internal/hub/sites/probe` | HTTP probe, TLS probe, keyword matcher, status grammar, error normalization | standard library, `internal/clock`, `internal/redact`, `internal/version`, the `egress` interfaces below |
| `internal/hub/sites/schedule` | heap scheduler, worker pool, in-flight set, drift samples | standard library, `internal/clock` |
| `internal/hub/sites` | store, service, state machine, result writer, rollups, uptime maths, SSL evaluator, alert kinds and resolvers, quotas, purge, dashboard keys, health, metrics | Stage 0 packages, `alerting`, `egress`, `netcheck`, `maintenance`, `quota`, `dashboard`, `probe`, `schedule` |
| `internal/hub/sites/api` | routes 89–107 | Stage 0 packages, `sites`, `quota` |

- **S2-WIRE-1** `app.App` gains `Sites *sites.Service`, built after `Dashboard` and before the modules register.
  `app.Modules()` gains a `sitesModule` after `gatewayModule` whose `Register` calls `Sites.Register` (kinds,
  sources, quotas `sites` and `ssl_targets`, maintenance task, purge hook, dashboard keys, health component,
  metrics, workspace status hook, access actions) and the routes; `Start` loads the schedule and starts the
  writer, the scheduler and the workers; `Stop` runs `S2-SCH-7`. `Sites.Freeze()` runs with the other registries.
- **S2-WIRE-2** Dependency direction is enforced by an architecture test: `probe` and `schedule` import nothing
  under `internal/hub/` except `egress` (probe only, for the error sentinel and client types); `sites` does not
  import `sites/api`; nothing outside `sites` imports `probe` or `schedule`.
- **S2-ARCH-1** No `http.Client{`, `http.Transport{`, `net.Dialer{`, `net.Dial(`, `tls.Dial(`, `http.Get(` or
  `http.DefaultClient` in non-test Go files of the packages that make workspace-initiated connections:
  `internal/hub/sites/...`, `internal/hub/alerting/...`, `internal/hub/notify/...`, `internal/hub/netcheck/...`
  (architecture test, a source scan). Hub-level clients elsewhere (heartbeat, CLI, agent, test harness) are out
  of its scope.

## Egress additions (`internal/hub/egress`)

```go
func (s *Service) Allows(ip netip.Addr, p Policy) bool
type ProbeOptions struct{ InsecureTLS bool }
func (s *Service) Probe(ctx context.Context, workspaceID string, o ProbeOptions) (*http.Client, error)
func (s *Service) DialWorkspace(ctx context.Context, workspaceID, network, address string) (net.Conn, error)
func (s *Service) RootCAs() *x509.CertPool // nil = system roots
```

- **S2-EGR-1** `Allows` applies exactly the address rules of `S1-EGR-2` and `S1-EGR-3` to one address (IPv4-mapped
  IPv6 unmapped first) and is what the dialer's `Control` hook calls. An IPv6 address that carries IPv4 is allowed
  only if the carried IPv4 is allowed by the same rules too: NAT64 `64:ff9b::/96` and the local-use `64:ff9b:1::/48`
  (IPv4 in the last 32 bits, the `/96` layout), 6to4 `2002::/16` (bits 16 to 47), IPv4-compatible `::/96` (except
  `::` and `::1`), and Teredo `2001::/32`, where both the server (bits 32 to 63) and the client (last 32 bits,
  inverted) must be allowed.
- **S2-EGR-2** `Probe` returns a client cached per `(workspace, InsecureTLS)` whose `CheckRedirect` returns
  `http.ErrUseLastResponse` (the caller follows redirects), with the workspace dialer, `Proxy: nil`, dial and TLS
  handshake timeouts 5 s, `MaxIdleConnsPerHost` 1, `IdleConnTimeout` 30 s, `RootCAs()` as roots, and
  `InsecureSkipVerify` only for the insecure variant. Every path that retires the workspace client today
  (`Invalidate`, `CloseIdleConnections`, the address refresh and `OriginsChanged` through
  `retireRestrictedLocked`) retires both probe clients of that workspace the same way (`S1-EGR-5`): a retired
  client's next request and dial fail with `ErrNotAllowed`, and its idle connections are closed.
- **S2-EGR-5** `func (s *Service) InspectTLS(ctx, workspaceID, host string, port int) (*tls.ConnectionState,
  error)`: `DialWorkspace`, then a TLS handshake with SNI = host (none for an IP literal) and
  `InsecureSkipVerify`, so the leaf is always readable; the caller verifies. This and the insecure probe variant
  are the only `InsecureSkipVerify` uses (`S0-ARCH-8`).
- **S2-EGR-3** `DialWorkspace` dials with the workspace dialer (the same `Control` check), for the TLS probe; the
  caller sets its own deadline. It takes the workspace's current retirement generation before resolving and
  fails with `ErrNotAllowed` when a retirement happened before the connection is returned (a policy change
  during DNS cannot leak a connection).
- **S2-EGR-4** Test seam, compiled only with build tag `egresstest` (file `testhook_egresstest.go`):
  `egress.SetTestHooks(s *Service, h TestHooks)` with `TestHooks{Loopback bool; Roots *x509.CertPool; Hosts
  map[string][]netip.Addr}`. `Loopback` moves `127.0.0.0/8` and `::1` from "always refused" to "refused unless
  `AllowPrivate`"; `Roots` is returned by `RootCAs()`; `Hosts` answers those names before DNS. `cmd/hub` built with
  the tag reads `WATCHET_TEST_EGRESS_LOOPBACK=1`, `WATCHET_TEST_ROOTS=<pem path>` and
  `WATCHET_TEST_HOSTS=<name>=<ip>,…` at start and calls it. Without the tag none of these symbols exist; an
  architecture test builds `./cmd/hub` without tags and checks `SetTestHooks` is absent (as for `alerttest`).

## HTTP probe (`probe`)

```go
type Request struct {
    WorkspaceID      string
    URL              string
    Method           string            // GET, HEAD, POST
    Body             []byte            // POST only
    Headers          map[string]string // decrypted
    Timeout          time.Duration
    ExpectedStatus   StatusSet
    Keyword          string
    KeywordMode      string            // contains, not_contains
    FollowRedirects  bool
    InsecureTLS      bool
}
type Result struct {
    StartMS    int64
    OK         bool
    StatusCode int    // 0 when no response
    LatencyMS  int64
    Error      string // normalized, ≤ 500 bytes, "" when OK
}
func (p *HTTP) Check(ctx context.Context, r Request) Result
```

- **S2-PRB-1** One check = one `context.WithTimeout(Timeout)` covering every hop and the body read. `StartMS` is
  the clock time before the first request; `LatencyMS` is the time from the first request's start to the final
  response's headers (body reading excluded); when no final response arrives, `LatencyMS` is the elapsed time at
  failure.
- **S2-PRB-2** Request headers: `User-Agent: watchet/<version>` unless the site sets one; the site's headers;
  `Accept-Encoding` left to the transport. The request uses `Probe(ctx, WorkspaceID, {InsecureTLS})`. Only the
  first request of a chain may carry the body; a redirected POST body is replayed from the site's stored bytes.
- **S2-PRB-3** Redirects, when `FollowRedirects` (at most 5 hops; a 6th redirect fails with `redirect: too
  many`): for 301, 302, 303, 307, 308 with a `Location` header resolved against the current URL —
  - 303, and 301/302 after a POST → next request is GET without a body;
  - 307/308 keep the method and body when the target has the same origin (scheme, host, port); a cross-origin
    307/308 of a request with a body fails with `redirect: body not resent`;
  - from the first hop whose origin differs from the site URL's origin to the end of the chain, the site's
    custom headers (its `User-Agent` included) are not sent; only the built-in `User-Agent` is, even if a later
    hop returns to the first origin;
  - an https → http hop fails with `redirect: insecure`; a non-http(s) or unparsable `Location`, or one with
    userinfo, fails with `redirect: invalid location`;
  - each hop dials through the same probe client, so every target passes the egress check.
  Without `FollowRedirects` a 3xx is the final response and is judged by `ExpectedStatus`.
- **S2-PRB-4** The body is read only when `Keyword` is set, through `io.LimitReader(1 MiB)`, streamed into a
  matcher that keeps at most `len(keyword) − 1` bytes between reads; nothing is stored. Matching is a
  case-sensitive byte comparison after transport decoding over the first 1 048 576 decoded bytes (a keyword
  that ends at byte 1 048 576 counts, one that ends later does not). `contains` passes as soon as the keyword is
  seen and fails with `keyword missing` when EOF or the cap comes first; `not_contains` fails with `keyword
  present` when it is seen and passes only at EOF or the cap. A read error other than EOF before the verdict
  (timeout, reset, bad gzip) fails the check with its normalized error (`S2-PRB-6`; a decoding error is
  `http: body read failed`). Without a keyword the body is closed unread.
- **S2-PRB-5** Failure order: transport error → status outside `ExpectedStatus` (`status <code>`) → keyword rule.
- **S2-PRB-6** Error normalization (exact strings, the first match wins; never a URL, header, host or address):

  | Condition | Error |
  |---|---|
  | context deadline exceeded, or a `net.Error` with `Timeout()` | `timeout` |
  | `errors.Is(err, egress.ErrNotAllowed)` | `egress: address not allowed` |
  | `errors.Is(err, egress.ErrAddressesUnknown)` (`S1-EGR-8`) | `egress: hub addresses unknown` |
  | `*net.DNSError` not found / other | `dns: no such host` / `dns: lookup failed` |
  | `x509.UnknownAuthorityError` | `tls: unknown authority` |
  | `x509.CertificateInvalidError` with `Expired` | `tls: certificate expired or not yet valid` |
  | `x509.HostnameError` | `tls: hostname mismatch` |
  | other TLS handshake error | `tls: handshake failed` |
  | `errors.Is(err, egress.ErrHeadersTooLarge)` (`S1-EGR-9`) | `http: response headers too large` |
  | `ECONNREFUSED` / `ECONNRESET` / `EHOSTUNREACH`, `ENETUNREACH` | `connect: refused` / `connect: reset` / `connect: unreachable` |
  | redirect rule | the `redirect: …` texts of `S2-PRB-3` |
  | anything else | `http: request failed` |

  Only the normalized error is ever logged or stored; the raw error, response text and header values never reach
  a log line, error or response.
- **S2-PRB-7** Status grammar `StatusSet`: comma-separated items, spaces around items ignored; each `NNN` or
  `NNN-NNN` with 100 ≤ n ≤ 599 and lo ≤ hi; 1–10 items; ≤ 100 bytes. `ParseStatusSet` returns a field error with
  the failing item; `String()` is canonical (`200-399`, `200,204`).
- **S2-PRB-8** Probe code passes no header value, body or URL query to a logger, error or probe result (canary
  test: a site whose header value, body and query contain a canary; after a failing and a passing check, no log
  line, `site_checks` row, check response, metric or audit meta holds it; the header canary is also absent from
  every site response, while the stored and returned URL and body are the user's own configuration, the
  body only for those who may edit it, `S2-API-20`).

## TLS probe (`probe`)

```go
type TLSResult struct {
    CheckedMS  int64
    Connected  bool
    Error      string // normalized as S2-PRB-6, "" when Connected
    Issuer, Subject, Serial string
    SANs       []string
    NotBefore, NotAfter time.Time
    ChainValid, HostnameOK bool
}
func (p *TLS) Check(ctx context.Context, workspaceID, host string, port int) TLSResult
```

- **S2-TLS-1** Connect through `egress.InspectTLS` (`S2-EGR-5`) with a 10 s deadline for dial and handshake
  together; the probe never builds a `tls.Config` itself.
- **S2-TLS-2** Verification after the handshake: `ChainValid` = `leaf.Verify` with `RootCAs()`, the peer's other
  certificates as intermediates, `CurrentTime` = the clock's now, and DNS name unset; `HostnameOK` =
  `leaf.VerifyHostname(host)`. A leaf outside its validity window has `ChainValid` false.
- **S2-TLS-3** Recorded fields are cut to their column limits (02-database.md); `Issuer`/`Subject` are the
  `CommonName`, else the first `Organization`, else the RDN string.

## Eligibility and revisions

Every write that changes what a running check should do bumps a revision, and a result whose revision no longer
matches is not allowed to change state. This one rule covers edits, pause and resume, disabling, linking and
workspace lifecycle, whatever order commits and after-commit callbacks arrive in.

- **S2-REV-1** `sites.config_rev` is bumped by every site PATCH, pause and resume, and by the workspace status
  hook (in its transaction) for every site of the workspace on any status change. `ssl_targets.rev` is bumped by
  every target PATCH, by any link or unlink of a site, and by the same workspace status hook.
- **S2-REV-2** A site result is applied to state only when, in the write transaction, the site exists, its
  workspace is `active`, it is not paused, and the result's rev equals `config_rev`. A result whose site or
  workspace fails the first two is dropped (nothing stored); one that fails the last two is stored as not counted
  (`S2-SM-4`). A TLS result is applied only when the target exists, is enabled, its workspace is `active` and its
  rev matches; otherwise it is dropped.
- **S2-REV-3** The scheduler orders control messages per key by revision: `Upsert` and `Remove` carry the rev
  that the committed write produced, and a message with a rev lower than the last one seen for that key is
  ignored, so after-commit callbacks arriving out of order cannot resurrect or drop a key.

## SSL evaluation (`sites`)

Per target, after each TLS check, in the result transaction. `warn` and `crit` are `settings.ssl_warn_d` and
`ssl_crit_d` read in that transaction; `days_left = floor((not_after − now) / 24 h)`. A certificate is
**verified** when `ChainValid` and `HostnameOK` are true and now lies inside its validity window.

- **S2-SSL-0** A connected result whose `Serial` differs from a non-empty stored serial first resolves the
  target's open `ssl_expiry` with reason `certificate replaced`, then evaluates the new certificate (`S2-SSL-1`,
  `S2-SSL-2`); its open `ssl_invalid` is resolved with that reason only when the new certificate is verified. One
  message per level therefore holds per certificate.
- **S2-SSL-1** Connected and not verified → `Open(ssl_invalid, critical)` with reason `expired`, `not yet valid`,
  `untrusted chain` or `hostname mismatch` (the first that applies, in that order). Connected and verified →
  `Resolve(ssl_invalid)`.
- **S2-SSL-2** Connected and verified: `days_left ≤ crit` → `Open(ssl_expiry, critical)`; else `days_left ≤
  warn` → `Open(ssl_expiry, warning)`; else `Resolve(ssl_expiry)`. Reason `expires in N days (<YYYY-MM-DD>)`,
  value `days_left`. Connected and not verified → `ssl_expiry` is neither opened nor resolved.
- **S2-SSL-3** Not connected: certificate fields and both certificate incidents stay as they were; `error`,
  `last_checked_ms` and `consecutive_conn_fails + 1` are written. Only a target with no linked site alerts: when
  `consecutive_conn_fails` is 2 or more → `Open(ssl_unreachable, warning)`. A connected result writes `last_ok_ms`,
  resets the count to 0 and calls `Resolve(ssl_unreachable)`. A failed connect taken while the hub is offline
  (`S2-RUN-3`) writes only `error` = `hub offline` and `last_checked_ms`; one the hub refused because its own
  addresses are unknown (`S2-RUN-7`) writes only that error and `last_checked_ms`.
- **S2-SSL-4** Linking the first site to a target, and disabling a target, reset `consecutive_conn_fails` to 0 and
  resolve its `ssl_unreachable` in the same transaction (reason `linked` / `disabled`).
- **S2-SSL-6** The state shown for a target rests on what is known of its certificate: a check that says nothing
  (`hub offline`, `S2-RUN-7`) leaves it, and is repeated 5 minutes later instead of at the next slot. A failed connect
  shows `error`, unless the known certificate expired (`expired`) or is within the warning threshold (`expiring`); the
  error is shown beside it. Without any known certificate the state is `pending`, after a failed connect `error`.
- **S2-SSL-7** An `ssl_expiry` or `domain_expiry` that ends because the warning threshold was lowered, the certificate or
  the date being the same, resolves with reason `expiry threshold cleared`: the message says that the alert closed, not
  that something was renewed.
- **S2-SSL-5** Every SSL event: `SourceType` `ssl`, `SourceID` the target id, `SourceName` `host:port`, `URL`
  `/w/<slug>/ssl`.

## State machine (`sites`)

Inputs per result: the stored `site_state`, the site's configuration in the transaction, the result, its trigger
and the rev it ran with. A result is **counted** when it passes `S2-REV-2` and is not a failure taken while the hub
is offline (`S2-RUN-3`). A failure is a result with `OK` false; `slow` = OK and `latency_threshold_ms > 0` and
`LatencyMS > latency_threshold_ms`.

- **S2-SM-1** Counters on a counted result: failure → `consecutive_fails + 1`, `consecutive_slow` = 0; slow OK →
  `consecutive_fails` = 0, `consecutive_slow + 1`; other OK → both 0.
- **S2-SM-2** Transitions, evaluated after the counters, with engine calls in the same transaction:

  | From | Condition | To | Engine calls |
  |---|---|---|---|
  | `unknown` | OK | `up` (a slow OK keeps `consecutive_slow` = 1) | — |
  | `unknown`, `up`, `degraded` | `consecutive_fails ≥ fail_threshold` | `down` | `Resolve(site_degraded)`, `Open(site_down)` |
  | `up` | `consecutive_slow ≥ 3` | `degraded` | `Open(site_degraded)` |
  | `degraded` | non-slow OK | `up` | `Resolve(site_degraded)` |
  | `down` | OK | `up` (slow OK: `consecutive_slow` = 1) | `Resolve(site_down)` |
  | any but `paused` | pause route | `paused` | `ResolveAll("site", id, "paused")` |
  | `paused` | resume route | `unknown`, counters 0 | — |

  Every other case keeps the state. `site_down` reason = the result's error, value = 0; `site_degraded` reason
  `latency <ms> ms over <threshold> ms`, value = latency. Resolve reasons `recovered`, `latency normal`.
- **S2-SM-3** A state change writes `status`, `status_since_ms` and one `site_status_log` row with `ts_ms =
  max(transaction time, the site's newest status row + 1)`, so the log stays in order after a backward clock
  step.
- **S2-SM-4** Every stored result (counted or not) writes one `site_checks` row with the site's current
  `interval_s` and the `last_*` fields of `site_state`; a not-counted result is stored with trigger 3 and changes
  no counter or status. `last_counted_ms` is set by counted scheduled checks only.
- **S2-SM-5** Invariant after every transaction: `sites.paused = 1` ⇔ `status = paused`; status `down` ⇔ an open
  `site_down` incident, while the workspace is `active`; status not `degraded` ⇒ no open `site_degraded`. A
  property test drives random sequences (fail, slow, ok, pause, resume, edit, stale-rev result) and checks the
  invariant and that no incident stays open after the site is `up`.
- **S2-SM-6** Site events: `SourceType` `site`, `SourceID` the site id, `SourceName` the site name, `URL`
  `/w/<slug>/sites/<id>`; the slug is read in the transaction.

## Result writer (`sites`)

- **S2-WR-1** One `db.Batcher` named `site_results`, `FlushEvery` 1 s, `MaxRows` 50, `QueueCap` 2000, normal
  priority. Each queued item carries an outcome slot. The write function applies items in queue order: a site
  result runs `S2-REV-2` and the state machine; a TLS result runs `S2-REV-2` and `S2-SSL-*`; it fills the slot
  with `applied`, `stored_uncounted` or `dropped` and the committed row.
- **S2-WR-2** `site_checks.ts_ms` = `StartMS`; on a primary-key conflict the store increments `ts_ms` by 1 ms, at
  most 10 times, then stores nothing and fills the slot `dropped` (the state machine still runs).
- **S2-WR-3** `Add` returning `ErrBusy` or `ErrClosed` drops the result, counts it in
  `watchet_check_results_dropped_total`, and logs at warn at most once per minute.
- **S2-WR-4** The batcher's per-row retry (`S0-DB-15`) applies: an item whose own transaction fails again is
  logged with the site or target id and its waiters get the error.

## Scheduler (`schedule`)

```go
type Key string   // "site:<id>" or "ssl:<id>"
type Trigger int  // 0 scheduled, 1 confirm retry, 2 check-now (the site_checks.trigger values)
type Item struct {
    Key       Key
    Rev       int64
    Interval  time.Duration
    First     time.Time // used when after now
    Immediate bool      // run now (new SSL target, URL change)
}
type Outcome struct{ Trigger Trigger; Value any } // Value: the run's committed outcome
type RunFunc func(ctx context.Context, k Key, t Trigger) (any, error)
func New(c clock.Clock, workers int, run RunFunc, rnd func(n int64) int64) *Scheduler
func (s *Scheduler) Upsert(it Item)
func (s *Scheduler) Remove(k Key, rev int64)
func (s *Scheduler) RunNow(ctx context.Context, k Key) (Outcome, error)
func (s *Scheduler) After(k Key, d time.Duration, t Trigger, token any) // one extra run; token goes to run
func (s *Scheduler) Do(ctx context.Context, f func(context.Context)) error // a pool slot for a draft test
func (s *Scheduler) Start(ctx context.Context)
func (s *Scheduler) Stop(ctx context.Context) error
```

- **S2-SCH-1** One goroutine owns a min-heap of `{key, nextRun, interval}` and a control channel; `Upsert`,
  `Remove`, `After` and `RunNow` only send on it (no DB polling). Due items go to a pool of
  `WATCHET_CHECKS_CONCURRENCY` workers (a new `app.Config` entry: env only, no flag, default 8, integer 1–64,
  else the hub refuses to start; listed in `docs/configuration.md`).
- **S2-SCH-2** First run: now when `Immediate`; `First` when after now; else now + `rnd(min(interval, 30 s))`.
  The sites service sets `First` from the stored cadence on start (`last_counted_ms + interval` for a site,
  `last_checked_ms + 12 h` for a target) and leaves it empty after resume. Next run after a run starts: previous
  planned time + interval × (1 ± 5 %) with the jitter from `rnd`; a planned time more than one interval in the
  past moves to now (no catch-up burst).
- **S2-SCH-3** An in-flight set per key: a key never runs twice at once. A due run of a key still running is
  skipped and planned for the next interval. `RunNow` on a running key waits for that run and returns its
  outcome with that run's trigger; otherwise it starts a check-now run at once on a free worker or waits for one.
  A waiter whose context ends stops waiting; the shared run continues. Runs of an older revision: `S2-SCH-9`.
- **S2-SCH-4** Consecutive starts are at least 25 ms apart (scheduled, retries, check-now and drafts alike); a run
  delayed by this keeps its planned time for drift.
- **S2-SCH-5** Drift = actual start − planned time, sampled for scheduled runs only. The first run of an
  `Immediate` plan (a new SSL target, a changed site URL) is not a sample: it queues behind other new work and has
  no cadence to drift from (owner decision 2026-12-07). The scheduler keeps the samples of the last 10 minutes
  (ring of at most 4096) for `S2-OBS-1`.
- **S2-SCH-6** Keys: one `site:<id>` per site that is not paused and whose workspace is `active`; one `ssl:<id>`
  per target that is `enabled`, has no linked site or at least one linked site not paused, and whose workspace is
  `active`. SSL interval 12 h.
- **S2-SCH-7** Stop runs inside the hub's component deadline (`app.shutdown`: 9 s, of which HTTP shutdown may
  take 5): stop dispatching; let running checks finish until 2 s before the deadline; cancel the rest (their
  results are dropped); then `Stop` the writer with the remaining time, which flushes what is queued. Test:
  SIGTERM with one probe blocked on its target and one result queued → the queued result is committed, the hub
  exits within 10 s.
- **S2-SCH-8** After a site or target write commits, the handler (from `tx.AfterCommit`) calls `Upsert` or
  `Remove` with the rev it committed (`S2-REV-3`); the workspace status hook does the same for all keys of the
  workspace.
- **S2-SCH-9** A run of an older revision (`S2-REV-1`) never stands in for the current one: a plan that comes due
  while such a run holds its key waits for that run to end and then starts, and `RunNow` waits for the run after
  it. So a corrected URL is checked as soon as the check of the old one ends, not one interval later.
- **S2-SCH-10** While the hub has plans of two or more workspaces, the runs of one workspace (scheduled, retries,
  check-now and drafts) take at most half of the workers, rounded up; its other due runs wait and the next run of
  another workspace starts instead. With plans of one workspace only, it uses every worker.

## Check runs (`sites`)

- **S2-RUN-1** A site run reads the site and its decrypted headers through the read pool, runs `probe.HTTP.Check`,
  and adds the result with its trigger and the rev it read to the writer; it returns the committed outcome.
  Trigger: 0 scheduled, 1 confirm retry, 2 check-now; the writer stores 3 for not-counted results.
- **S2-RUN-2** Confirm retry: after a scheduled run's result commits as a counted failure and the new status is
  not `down`, the service calls `After(key, 5 s, retry, rev)`. When the retry is due it runs only if the site's
  `config_rev` still equals that rev and `consecutive_fails` is still above 0; otherwise it is skipped. A retry or
  check-now never schedules one.
- **S2-RUN-3** Before a failed result is added, the run asks `netcheck.Confirm` through one shared call: while a
  confirm is in flight, other runs wait for its answer instead of starting their own, at most 4 s. Offline, a
  wait that times out, or a cancelled context → the result is marked not counted with error `hub offline` (the
  original error is dropped). OK results need no confirm.
- **S2-RUN-4** An SSL run reads the target, runs `probe.TLS.Check`, confirms a failed connect as in `S2-RUN-3`,
  and adds the result to the writer. SSL check-now runs on any enabled target, whether or not its sites are
  paused.
- **S2-RUN-5** Check-now (route) uses `RunNow` and returns the committed outcome: `applied` or
  `stored_uncounted` → 200 with the row; `dropped` because the site is gone → 404; paused meanwhile → 409
  `site_paused`; writer full → 503 `busy`. No outcome within the site's timeout + 7 s → 504 `check_timeout`
  (`httpx` accepts this code for 504 next to `agent_timeout`, with no details).
- **S2-RUN-6** Test draft (route) runs `probe.HTTP.Check` with the draft's fields and the caller's workspace
  policy inside `Scheduler.Do`, so it shares the worker pool and the start spacing; no free slot within 5 s →
  503 `busy`. Nothing is stored and no state changes.
- **S2-RUN-7** A check refused only because the hub's own addresses are unknown (`S1-EGR-8`) says nothing about
  the target: it asks for no confirm, is stored as not counted with the error `egress: hub addresses unknown`, and
  leaves the status, counters and incidents unchanged. A target the policy refuses keeps counting (`S2-A6`). Test:
  a hub whose machine URL does not resolve, a public and a private target, and a webhook channel → the public site
  keeps its status, the private one goes `down`, and the delivery of that alert waits for its retry.
- **S2-RUN-8** A failure that may come from a name lookup (`timeout`, `dns: lookup failed`, `dns: server not found`, and
  for a DNS check through the hub's resolver also `connect: …` and `dns: query refused`) of a target given by name also asks whether the hub can
  resolve names, alongside the confirm of `S2-RUN-3` and within the same 4 s: it looks up the target's name again and,
  after an error or 2 s without an answer, asks every name server of the hub for a random name under `example.com`. Any
  answer to either, "no such name" included, means that it can, so the broken domain of one site still counts. A server
  that only reports failures (SERVFAIL, REFUSED) does not count as an answer: a forwarder says so when the servers
  behind it are silent. No answer → the result is stored as offline (`S2-RUN-3`). The same holds for SSL runs.
- **S2-RUN-10** From the first check of `S2-RUN-8` that got no answer the hub asks its name servers every 30 s for a
  random name under `example.com`; without such a check it asks nothing. Health component `name_servers` fails once they
  have been silent for more than 2 min, so `hub_health` tells the hub admins that checks by name do not count, and is good
  again after 2 min of answers. A hub without any connection is the matter of `network` (S1-NET-3) and ends the count.
- **S2-RUN-9** A run whose workspace is not `active` starts no probe and stores nothing, also in the moment between the
  commit of a suspension and the removal of its plans.

## Uptime maths (`sites`)

One function computes an hour's figures for one site from its status log and raw checks; the rollup job and the
read routes share it.

- **S2-UP-1** Inputs for hour `[H, H+1h)`: the last `site_status_log` row before `H` and those inside the hour;
  counted checks (trigger 0, 1, 2) with `ts_ms` in `[H − 2 × 86 400 s, H + 1h)` limited to those whose window
  reaches `H`; the site's `created`. Each check covers `[ts, ts + 2 × its stored interval_s)`.
- **S2-UP-2** The hour is cut into intervals at status changes, `created` and coverage edges (an interval sweep,
  never per second), each classified: before `created` → unknown; status `paused` → paused; status `unknown`, or
  not covered by any check window → unknown; else status `down` → down; `up` or `degraded` → up. Figures:
  `down_s`, `paused_s`, `unknown_s` (whole seconds, rounded down, sums ≤ 3600), plus `checks` and `fails`
  (counted scheduled checks, trigger 0, in the hour), `avg_ms` (rounded down), `p95_ms` (nearest rank), `max_ms`
  over those checks' latency (0 when none). For the current hour the end is now, and the unseen rest of the hour
  counts as neither known nor unknown (it is left out of every sum).
- **S2-UP-3** Uptime over a set of hours = `1 − Σdown_s / Σknown_s` with `known_s = hour seconds − paused_s −
  unknown_s − maint_s` (downtime inside maintenance windows, S20-UP-1), rounded down to 4 decimals, so that
  downtime never reads as 100 %; `null` when `Σknown_s` is 0. The status pages and reports of Stage 21 show the same figure.
  Windows are hour-aligned: `h24` = the current
  hour plus the 23 before it, `d7`, `d30`, `d90` the same with 168, 720, 2160 hours. A UTC day's `pct` uses its
  hours the same way; `avg_ms` = the checks-weighted mean of its hours (`null` without checks); `partial` =
  `Σknown_s / (day seconds − Σpaused_s − Σmaint_s) < 0.5`, false when the whole day was paused or in maintenance
  (then `pct` is `null`).
- **S2-UP-4** Reads use `site_checks_1h` for hours that have a row; the current hour and closed hours newer than the
  maintenance watermark are computed live with the same function, at most the current hour and the 2 newest
  closed hours per site per request; any other hour without a row counts as fully unknown (never an error).
- **S2-UP-5** (owner, 2026-12-09) An hour also keeps `hist`, the latency histogram of the checks behind its `avg_ms`:
  bucket 0 holds 0 ms, bucket `i ≥ 1` holds latencies in `[1.1^(i−1), 1.1^i)` ms, stored as ascending uvarint pairs
  (bucket, count). A bucket reads back as `round(1.1^(i−0.5))`, so a percentile is off by at most 5 %. `hist` is
  `NULL` for an hour without checks and for hours rolled up before the column existed.
- **S2-UP-6** Route 99 also returns `latency` per window (`h24`, `d7`, `d30`, `d90`): `avg_ms` (checks-weighted
  mean of the hours' `avg_ms`), `p50_ms`, `p95_ms`, `p99_ms` (nearest rank over the merged histograms of the hours
  that have one; `null` when none has) and `coverage` (checks in hours with a histogram ÷ all checks, 2 decimals).
  A window without checks is `null`.
- **S2-UP-7** Each rollup run fills `hist` for at most 500 stored hours with `checks > 0` and no histogram whose raw
  scheduled checks are all still kept (their count equals `checks`); the other old hours stay `NULL`.
- **S2-UP-8** Route 99 answers from a per-site cache for 5 minutes (the hub clock); the site is still read first, so
  a deleted site is 404 at once.
- **S2-UP-9** Overview sites summary rows also carry `avg_ms_24h`: the checks-weighted mean latency of the `h24`
  window, `null` without checks.

## Alert kinds and sources

- **S2-ALR-1** Registered in `Register`: sources `site` and `ssl` with the resolvers below; kinds `site_down`
  (critical, `DefaultOn`), `site_degraded` (warning, off), `ssl_expiry` (warning, `DefaultOn`), `ssl_invalid`
  (critical, `DefaultOn`), `ssl_unreachable` (warning, `DefaultOn`). None is `Point`, `HubLevel` or `Mandatory`.
- **S2-ALR-2** Resolver `site`: `Channels` → nil; `MutedUntil` → `sites.muted_until_ms` (zero time when NULL);
  `Exists` → a site with that id in that workspace.
- **S2-ALR-3** Resolver `ssl`: `Channels` → nil; `MutedUntil` → a target with linked sites is muted until the
  earliest `muted_until_ms` of its sites (zero when any of them is not muted); a target without sites → its own
  `muted_until_ms`; `Exists` → a target with that id in that workspace.
- **S2-ALR-4** Resolvers read through the read pool, like the Block B `server` resolver, so they see committed
  state. Inside one transaction every engine call for a target is made before that transaction changes the
  target's links or the linked sites' mute (`S2-LNK-2`, `S2-SSL-4`), so a resolver never needs to see an
  uncommitted write.

## SSL target linking (`sites`)

- **S2-LNK-1** A site with `check_ssl` is linked to the target `(workspace, host, port)` of its URL (host
  canonicalized by `S2-VAL-1`, port from the URL or 443), created with `auto_created` 1 when missing. A site
  without `check_ssl` has no link.
- **S2-LNK-2** A site edit that changes `check_ssl` or the URL's TLS address (canonical host or effective port),
  and a site delete, unlink the old target in the same transaction; an `auto_created` target left with no site
  gets `ResolveAll("ssl", id, "deleted")` and is then deleted; a target created by a user (`auto_created` 0)
  stays as a standalone target. An edit of only the path, query or an explicit default port keeps the link, the
  target and its incidents, `enabled` flag and certificate history.
- **S2-LNK-3** A user-created target whose host and port a site later uses is linked, not duplicated, and keeps
  `auto_created` 0.
- **S2-LNK-4** A change that leaves a target with paused sites only (a pause, or the removal of its last unpaused site)
  stops its checks, so the same transaction calls `ResolveAll("ssl", id, "paused")` and clears its domain evaluation.
  While one linked site is not paused, its incidents stay. A resumed site brings its target's checks back, and they
  open anew what is still wrong. A certificate checked by hand meanwhile (S2-RUN-4) is stored and opens nothing.

## Maintenance, purge and lifecycle

- **S2-MNT-1** `maintenance.Register(Task{Name: "sites", Rollup, Prune})`. `Rollup(ctx, tx, H)` writes one
  `site_checks_1h` row per site that existed before `H + 1h` (`INSERT OR REPLACE`, so a re-run is idempotent),
  reading each site's inputs with indexed range queries. A result committed after its hour was rolled up stays in
  `site_checks` and does not change that row (the hourly job runs at :05, after any check of the hour has ended).
- **S2-MNT-2** `Prune`: `site_checks` older than `min(now − retention_checks_d, watermark − 2 × 86 400 s)`, so the
  next unrolled hour keeps its lookback; `site_checks_1h` and `site_status_log` older than
  `retention_checks_1h_d`, keeping each site's newest status row before the cutoff. Deletes go per site by primary
  key range, in the chunks and under the watermark rule of `S1-MNT-2`.
- **S2-MNT-3** `maintenance.RegisterPurge("sites", …)` deletes a purged workspace's sites, targets and all their
  rows in chunks of at most 5000 rows, each its own `db.WriteLow`; idempotent.
- **S2-MNT-4** Site delete (route) in one transaction: `ResolveAll("site", id, "deleted")`, unlink (`S2-LNK-2`),
  then delete the site; `site_state`, `site_checks` (at most 7 × 2880 rows by retention and the 30 s minimum
  interval), `site_checks_1h`, `site_status_log` and link rows go by cascade. Target delete: `ResolveAll("ssl", id,
  "deleted")`, then delete.
- **S2-MNT-5** The rollup of one hour for 1000 sites at 30 s commits in ≤ 5 s on the reference Pi 5, measured with a
  seeded database `[pi]`.

## Health and metrics

- **S2-HLT-1** Health component `checks`: fails when at least one site key is scheduled and no scheduled site check
  completed within `max(3 min, 2 × the longest active interval)`; OK with no active site.
- **S2-OBS-1** Self metrics gain a registration hook: `settings/api` `Routes` takes `Extra []func(w io.Writer)`,
  filled from `app.App.Metrics` (registered before freeze) and written after the Stage 0 lines. Sites registers:
  `watchet_check_drift_seconds{quantile="0.5"|"0.99"}` and `watchet_check_drift_seconds_max` over the last
  10 minutes; `watchet_checks_total{result="ok"|"fail"|"uncounted"}`; `watchet_check_results_dropped_total`;
  `watchet_checks_in_flight`. Label values are fixed sets only (`S0-OBS-2`).

## Dashboard keys

- **S2-DSH-1** Key `sites`: `{total, up, down, degraded, unknown, paused, rows:[{id, name, status, uptime_24h}]}`,
  rows ordered down, degraded, unknown, up, paused, then name; at most 100 rows; `uptime_24h` from one bulk
  rollup read for the listed sites plus the live hours of `S2-UP-4`.
- **S2-DSH-2** Key `ssl`: `{total, pending, ok, expiring, expired, invalid, error}`, the count of enabled targets
  per `SSLTarget.state` (03-api.md); the states are disjoint, so the counts sum to `total`.
