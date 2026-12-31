# Stage 0 — Architecture, packages, config, runtime

## Repo layout

Only what Stage 0 creates. `web/` holds only the embed contract (the SPA is out of scope).

```
watchet/
├─ go.mod                       module github.com/watchet-dev/watchet; `go` = 1.25 minimum, `toolchain` pinned
├─ Makefile                     targets listed in 05-operations.md § Make targets
├─ .golangci.yml  .gitignore  .dockerignore  compose.yaml  CHANGELOG.md  README.md
├─ cmd/hub/main.go              binary `watchet`: serve, user, backup, key, healthcheck, version
├─ cmd/agent/main.go            stub binary `watchet-agent`: `version` only (Stage 1 fills it)
├─ internal/
│  ├─ version/                  Version, Commit, Date (set by -ldflags), String()
│  ├─ clock/                    Clock interface, Real, Fake
│  ├─ redact/                   redaction contract (04-security.md § Redaction); used by hub and, later, agent
│  ├─ proto/                    empty package with doc.go (shared hub/agent types, Stage 1 Block B)
│  ├─ archtest/                 architecture tests (this file, § Architecture rules); test files only
│  └─ hub/
│     ├─ app/                   config.go (the only env reader), app.go (App, bootstrap), module.go, registry.go
│     ├─ cli/                   CLI commands other than serve (user, backup, key, healthcheck, version)
│     ├─ db/                    open, pragmas, writer, read pool, Tx, batcher, migrations runner, disk guard
│     │  └─ migrations/         0001_users_sessions.sql … 0004_audit_log.sql (embedded)
│     ├─ ratelimit/             keyed token buckets
│     ├─ httpx/                 router, policies wiring, host check, client IP, decode, errors, paging, headers
│     ├─ auth/                  passwords, sessions, cookies, CSRF, throttling, confirm tokens; store.go
│     ├─ access/                policies, action table, Require, RequireConfirm, audit writer; store.go
│     ├─ jobs/                  periodic job runner
│     ├─ health/                health registry, DB prober, /api/watchet/health
│     ├─ secrets/               keyring, envelope v1, field registry, key check, Mask
│     ├─ account/               /me, /account, /account/password, /auth/* routes
│     ├─ workspaces/            workspaces, members, invites, join, audit routes, lifecycle hooks; store.go
│     ├─ users/                 admin user routes; store.go
│     ├─ settings/              settings store and routes, system route, self metrics
│     ├─ heartbeat/             dead-man's switch loop (the only outbound HTTP client in Stage 0)
│     ├─ selfbackup/            VACUUM INTO + manifest, schedule, keep, restore, OnRestore hooks
│     ├─ webui/                 SPA handler (cache, compression, CSP with script hashes)
│     └─ apptest/               test harness: full app in-process on a temp dir with a fake clock (test-only code)
├─ web/embed.go  web/build/.gitkeep
├─ test/acceptance/             acceptance scenarios against the real binary (build tag `itest`)
├─ test/proxy/                  compose file, Caddy fixtures and the test for single- and split-origin proxies (tag `proxytest`)
├─ tools/trace/                 requirement traceability and docs link check
├─ tools/memtest/               RSS measurement as Go tests (build tag `memtest`)
├─ tools/size/                  binary size gates as Go tests (build tag `size`)
├─ deploy/Dockerfile            the image `compose.yaml` builds (05-operations.md § Deployment)
├─ docs/deps.md  docs/install.md  docs/evidence/stage-0.md
└─ .github/workflows/ci.yml
```

A store file is any file named `store.go` or `store_<topic>.go`. Every package that owns tables has one.

## Dependencies

Third-party Go modules allowed in Stage 0, nothing else (each gets a line with its reason in `docs/deps.md`):

| Module | Used for | Where |
|---|---|---|
| `modernc.org/sqlite` | CGO-free SQLite driver | `internal/hub/db` only |
| `github.com/pressly/goose/v3` | migrations (Provider API, embedded SQL) | `internal/hub/db` only |
| `golang.org/x/crypto` (`argon2`) | password hashing | `internal/hub/auth` only |
| `golang.org/x/time` (`rate`) | token buckets | `internal/hub/ratelimit` only |
| `github.com/oklog/ulid/v2` | IDs | anywhere in the hub |
| `github.com/robfig/cron/v3` | cron expression parser only | `internal/hub/jobs` only |

Standard library covers the rest: `net/http` (`ServeMux` patterns, `CrossOriginProtection`), `crypto/hkdf`,
`crypto/aes`, `crypto/cipher`, `crypto/rand`, `crypto/subtle`, `log/slog`, `archive/tar`, `compress/gzip`,
`net/netip`, `time/tzdata`, `testing/fstest`. Tools may use the standard library only. Tools pinned with the
`tool` directive in `go.mod`: `govulncheck`, `gofumpt` (or `golangci-lint fmt`), `deadcode`. golangci-lint is a
pinned binary (`~/.local/bin` on the Pi), not a module dependency. Brotli is not produced by Go code: `.br` files come from the
frontend build; the handler only serves them.

## Shared package APIs

Signatures are binding (names, parameters, results). Unexported helpers are free.

### `internal/clock`

```go
type Clock interface {
    Now() time.Time
    NewTimer(d time.Duration) Timer
    NewTicker(d time.Duration) Ticker
    Sleep(ctx context.Context, d time.Duration) error // ctx.Err() when cancelled first
}
type Timer interface { C() <-chan time.Time; Stop() bool; Reset(d time.Duration) bool }
type Ticker interface { C() <-chan time.Time; Stop(); Reset(d time.Duration) }

func Real() Clock
func NewFake(start time.Time) *Fake  // implements Clock
func (f *Fake) Advance(d time.Duration) // fires due timers and tickers in time order
func (f *Fake) Set(t time.Time)          // only forward; panics on going back
func (f *Fake) Waiters() int             // timers/tickers/sleeps currently waiting, for test sync
```

- **S0-CLK-1** `Fake.Advance` fires every timer, ticker and `Sleep` whose deadline is ≤ the new time, in deadline
  order, and never fires one early; a ticker advanced by k periods delivers at most one tick per `C()` read (it
  behaves like `time.Ticker`, dropping ticks a slow reader missed).
- **S0-CLK-2** `Real()` and `Fake` both return times whose location is UTC; only `Real` carries a monotonic
  reading. `cmd/hub` and `cmd/agent` set `time.Local = time.UTC` before anything else, and `Real().Now()` is
  `time.Now()` (UTC location, monotonic reading kept), so durations stay correct when the wall clock jumps (a Pi
  without RTC). Stored times use `UnixMilli`/`Unix`, which are location-independent.

### `internal/hub/ratelimit`

```go
type Rule struct {
    Name   string        // metrics label, e.g. "login_email_ip"
    Events int           // tokens refilled per window
    Per    time.Duration // window
    Burst  int           // bucket size; 0 = Events
}
func New(c clock.Clock, r Rule, maxKeys int) *Limiter
func (l *Limiter) Allow(key string) (ok bool, retryAfter time.Duration) // takes a token if available
func (l *Limiter) Check(key string) (ok bool, retryAfter time.Duration) // would Allow succeed; takes nothing
func (l *Limiter) Charge(key string)                                    // takes a token; floor 0
func (l *Limiter) Refund(key string)                                    // returns a token taken by Allow; ceiling Burst
func (l *Limiter) Reset(key string)
func IPKey(ip netip.Addr) string // IPv4 as is; IPv6 as its /64 prefix; IPv4-mapped IPv6 as IPv4
```

- **S0-RL-1** Buckets refill continuously at `Events/Per` up to `Burst`, using the injected clock (tests advance a
  fake clock; no real sleeping). `retryAfter` is the exact time until one token is available, rounded up to
  whole seconds by the HTTP layer. `Refund` returns one token without losing refill progress, never above
  `Burst`.
- **S0-RL-2** Memory is bounded: a key whose bucket is full is dropped by a sweep at most once per minute; when
  `maxKeys` is reached a new key first triggers that sweep, then evicts the least recently used key. A test adds
  `10 × maxKeys` distinct keys and checks the key count never exceeds `maxKeys`.
- **S0-RL-3** Safe for concurrent use (`-race` test with 100 goroutines on 10 keys; the total of allowed calls
  equals the bucket arithmetic exactly).
- **S0-RL-4** `IPKey` maps all addresses of one IPv6 /64 to one key and `::ffff:1.2.3.4` to `1.2.3.4`.

### `internal/redact`

Behaviour in [04-security.md § Redaction](04-security.md#redaction).

```go
func String(s string) string                 // token patterns and registered secrets → masked
func URL(u *url.URL) string                  // userinfo dropped, non-empty query → "?***", fragment dropped
func Secret(values ...string)                // registers exact values (≥ 8 bytes) to mask anywhere
func NewHandler(next slog.Handler) slog.Handler
type Allowed struct{ V string }               // passes the handler unchanged; see S0-ARCH-9
func Allow(v string) Allowed
```

### `internal/hub/app`

```go
type Config struct { /* fields of the config table below, plus Source map[string]string ("flag"|"env"|"default"|"settings") */ }
func LoadConfig(args []string, env func(string) (string, bool)) (Config, error) // pure: no os.Getenv inside

type App struct {
    Config     Config
    Clock      clock.Clock
    Log        *slog.Logger
    DB         *db.DB
    Keys       *secrets.Keyring
    Jobs       *jobs.Runner
    Health     *health.Registry
    Auth       *auth.Service
    Access     *access.Service
    Workspaces *workspaces.Service // lifecycle hooks live here
    SelfBackup *selfbackup.Service // OnRestore lives here
    Started    time.Time
}

type Module interface {
    Name() string
    Register(a *App, r *httpx.Router) error // routes, jobs, health checks, hooks; no I/O
    Start(ctx context.Context) error        // background work; return quickly
    Stop(ctx context.Context) error         // must return before ctx is done
}

func Modules() []Module // registry.go: the ordered list; Stage 0 entries then later stages append
```

- **S0-RUN-1** Modules start in registration order and stop in reverse order; a `Start` error stops the modules
  already started (reverse order) and exits 1. A test with three fake modules checks both orders and the failure
  path.
- **S0-RUN-2** `Register` of every module runs before any `Start`; a module that registers a route, job or hook
  after the first `Start` gets an error (registries are frozen at start).

## Config

Precedence: flag > env > settings row (for the two URL fields only) > default. Unknown `WATCHET_*` variables are
ignored with one warning listing them. `LoadConfig` is pure and table-tested.

| Env | Flag | Default | Validation |
|---|---|---|---|
| `WATCHET_HTTP` | `--http` | `127.0.0.1:8090` (the Docker image sets `0.0.0.0:8090`) | `host:port`, port 1–65535 |
| `WATCHET_DATA_DIR` | `--dir` | `./wt_data` (Docker `/data`) | any path; created `0700` if missing |
| `WATCHET_PUBLIC_URL` | `--public-url` | empty → `settings.public_url` | origin rule below |
| `WATCHET_MACHINE_URL` | `--machine-url` | empty → `settings.machine_url` → public URL | origin rule below |
| `WATCHET_ENCRYPTION_KEY` | — | empty → key file (04-security.md § Keys) | exactly 64 hex chars |
| `WATCHET_ENCRYPTION_KEYS_OLD` | — | empty | comma-separated 64-hex keys, ≤ 15, none equal to the active key |
| `WATCHET_LOG_LEVEL` | `--log-level` | `info` | `debug|info|warn|error` |
| `WATCHET_LOG_FORMAT` | `--log-format` | `text` | `text|json` |
| `WATCHET_TRUSTED_PROXIES` | — | `127.0.0.1/32,::1/128` | comma-separated IPs or CIDRs; the word `none` = empty list |
| `WATCHET_DEV` | `--dev` | `false` | `strconv.ParseBool` |
| `WATCHET_METRICS_TOKEN` | — | empty (route off) | ≥ 32 chars, printable ASCII without spaces |
| `WATCHET_HEARTBEAT_URL` | — | empty (off) | absolute `https://` URL (`http://` only with `--dev`) |
| `WATCHET_MIN_FREE_MB` | — | `512` | integer 0–1048576 |
| `GOMEMLIMIT` / `GOGC` | — | `80MiB` / `50` | applied with `debug.SetMemoryLimit` / `SetGCPercent` only when the env var is unset |

**Origin rule** (public and machine URL, from any source): absolute URL, scheme `http` or `https`, host present,
optional port, path empty or `/`, no userinfo, query or fragment. Normalized to `scheme://host[:port]` with the
host lower-cased and a default port removed. `http` is allowed only when the host is `localhost`, `127.0.0.0/8`
or `::1`, or with `--dev`. Sub-path deployments are not supported.

- **S0-CFG-1** Precedence flag > env > default holds for every key (table test over all keys).
- **S0-CFG-2** An invalid value exits with code 2 and one line naming the key (flag or env name) and the rule;
  the value itself is not printed for `WATCHET_ENCRYPTION_KEY*` and `WATCHET_METRICS_TOKEN`.
- **S0-CFG-3** The origin rule accepts and normalizes `https://Hub.Example.com:443/` to
  `https://hub.example.com`, and rejects userinfo, query, fragment, a non-root path, other schemes and
  `http://` on a public host without `--dev`. `http://` is accepted for `localhost`, loopback, private
  (10/8, 172.16/12, 192.168/16, fc00::/7), Tailscale (100.64.0.0/10) addresses and `*.ts.net` names (table
  test).
- **S0-CFG-4** `GOMEMLIMIT`/`GOGC` defaults are applied only when the variables are unset (test through an
  injected setter).
- **S0-CFG-5** No package other than `internal/hub/app/config.go` and `cmd/` reads the environment
  (`S0-ARCH-4`).

## Startup and shutdown (`watchet serve`)

Startup, in this order; any failure logs one error line and exits with the code shown:

1. Parse config (2). Set `umask 077` for the process. Apply memory defaults.
2. Create the data dir if missing (`0700`); refuse a data dir writable by group or others (1).
3. Take an exclusive `flock` on `<dir>/watchet.lock` (non-blocking); held → "another Watchet process uses this
   data dir" (1).
4. Load the keyring (04-security.md § Keys) (1).
5. Open the DB; refuse a schema newer than the binary; pre-migration snapshot if migrations are pending; migrate;
   `PRAGMA foreign_key_check` must return no rows (1).
6. Key check against the DB (1).
7. Build `App`; `Register` every module; freeze registries.
8. `Start` modules, the job runner and the health prober.
9. If `users` is empty: log the `create-admin` hint (04-security.md § First admin).
10. Listen on `WATCHET_HTTP`; log `listening` with the address, version and the data dir.

- **S0-RUN-3** Each numbered failure above exits with its code and leaves no partial state: a failure in steps
  2–6 leaves the DB file byte-identical or not created (acceptance test per step where the step can be forced:
  lock held, bad key file, newer schema). A failing migration is the one exception: the DB stays at the last
  migration that succeeded and the pre-migration snapshot holds the original (S0-MIG-2, S0-MIG-3). Each part of the
  start has 5 minutes; the snapshot and the migrations of step 5 have no limit, only a stop signal ends them, and one log
  line names the versions and the size before they begin.
- **S0-RUN-4** All files the hub creates in the data dir are mode `0600` and directories `0700` (acceptance
  test walks the dir after the first admin, a sign-in, a self-backup and a key file generation).

Shutdown on SIGTERM or SIGINT, total budget 10 s:

1. Stop accepting connections; `http.Server.Shutdown` with 5 s for in-flight requests.
2. Stop modules in reverse order (their `ctx` ends at the 9 s mark), stop the job runner (running jobs get their
  context cancelled), stop the health prober and the heartbeat.
3. Flush every batcher, drain the writer queue (queued writes run; new ones get `db.ErrClosed`).
4. `PRAGMA wal_checkpoint(TRUNCATE)`, close the DB, release the lock, exit 0.

- **S0-RUN-5** SIGTERM → exit 0 within 10 s, the `-wal` file is empty or absent afterwards, and a write acknowledged
  before the signal is present after restart (acceptance; NFR S0-5).
- **S0-RUN-6** A second SIGTERM/SIGINT during shutdown exits 1 immediately, without corrupting the DB
  (acceptance: `PRAGMA integrity_check` = ok after restart).
- **S0-RUN-7** A shutdown exceeding the budget logs which component was still running and exits 1.

## Logging

- **S0-LOG-1** One `slog` logger, text or JSON per config, to stdout; every handler is wrapped by
  `redact.NewHandler` (no other path writes logs; `S0-ARCH-5`). It is also the `slog` default of the process, for
  packages without a logger of their own.
- **S0-LOG-2** HTTP request lines are written only for 5xx responses and requests slower than 1 s, with the
  fields `method`, `route` (the registered pattern, never the raw path), `status`, `duration_ms`, `request_id`,
  `ip`. Query strings, bodies, cookies and headers other than `User-Agent` (truncated to 128 bytes) are never
  logged.
- **S0-LOG-3** A panic in a handler or job is recovered, logged at error level with the stack and the request id
  or job name, and answered with 500 `internal` when no response header was written yet; after that the
  connection is aborted (`http.ErrAbortHandler`) so the client sees a broken response, not a truncated success.
  The process keeps running.
- **S0-LOG-4** At startup the effective config is logged once at info level with secrets reduced to `set` /
  `unset` and the heartbeat URL reduced to its host.

## Architecture rules

`internal/archtest` parses the Go sources (`go/parser`, `go/ast`; no type checking needed) and fails on each
violation with file and line. Test files (`_test.go`), `internal/hub/apptest`, `tools/` and `test/` (black-box
suites built only with their test tags) are exempt unless a rule says otherwise.

- **S0-ARCH-1** `time.Now`, `time.Since`, `time.Until`, `time.Sleep`, `time.After`, `time.AfterFunc`,
  `time.Tick`, `time.NewTimer`, `time.NewTicker` appear only in `internal/clock`.
- **S0-ARCH-2** `database/sql`, `modernc.org/sqlite` and `github.com/pressly/goose/v3` are imported only in
  `internal/hub/db/**`, store files and `internal/hub/apptest`. Calls named `Exec`, `ExecContext`,
  `QueryContext`, `QueryRow`, `QueryRowContext`, and `Query` with at least one argument (so `r.URL.Query()` is
  not caught), appear only in those files too.
- **S0-ARCH-3** `math/rand` and `math/rand/v2` are not imported outside tests (all randomness in Stage 0 is
  `crypto/rand`; a later stage that needs cheap jitter changes this rule in its own spec).
- **S0-ARCH-4** `os.Getenv`, `os.LookupEnv`, `os.Environ` appear only in `internal/hub/app/config.go` and `cmd/`.
- **S0-ARCH-5** The standard `log` package is not imported; `fmt.Print*` and `os.Stdout`/`os.Stderr` writes
  appear only in `cmd/`, `internal/hub/cli` and the logger setup in `internal/hub/app`.
- **S0-ARCH-6** `http.Handle`, `http.HandleFunc`, `http.DefaultServeMux` and `(*http.ServeMux).Handle*` appear
  only in `internal/hub/httpx`.
- **S0-ARCH-7** `http.Client{`, `http.Get`, `http.Post`, `http.Head`, `http.DefaultClient`,
  `http.DefaultTransport`, `net.Dial*` appear only in `internal/hub/heartbeat`, `internal/hub/cli`
  (healthcheck) and tests (NFR S0-6: no other outbound connections in Stage 0; Stage 1 adds the egress guard as
  the only other place; Stage 1 Block B adds the agent's own connections in `internal/agent/conn` and
  `internal/agent/enroll`; Stage 7 adds the release download in `internal/agent/update`).
- **S0-ARCH-8** `InsecureSkipVerify`, `os/exec`, `unsafe` and `plugin` are not used outside tests and tools; the one
  exception is `os/exec` in `cmd/agent/uninstall.go` (Stage 1 Block B, fixed `systemctl` and `userdel` commands).
  Stage 2 adds two `InsecureSkipVerify` exceptions, both in `internal/hub/egress`: the insecure probe client
  variant (`S2-EGR-2`, a site's `tls_skip_verify`) and the TLS-inspection dial config used by the TLS probe
  (`S2-TLS-1`, which verifies chain and host itself, `S2-TLS-2`). The architecture test allows exactly these two
  call sites by file and function name.
- **S0-ARCH-9** `redact.Allow` is not called outside `internal/redact`: no Stage 0 log line carries a secret on
  purpose. A later use needs a spec line that names its package.
- **S0-ARCH-10** The agent never depends on hub code: `go list -deps ./cmd/agent` contains no
  `internal/hub/`, `database/sql` or `modernc.org/sqlite` (test runs `go list`; also a golangci `depguard` rule).
- **S0-ARCH-11** `crypto/subtle.ConstantTimeCompare` is the only comparison used for the metrics token `[review]`.
- **S0-ARCH-12** The agent binary stays MIT-only: every package of this module in `go list -deps ./cmd/agent` lives
  in one of the MIT-licensed folders `cmd/agent`, `internal/agent`, `internal/proto`, `internal/clock`,
  `internal/redact` and `internal/version` (owner, 2026-12-10: hub AGPL-3.0, agent MIT).
