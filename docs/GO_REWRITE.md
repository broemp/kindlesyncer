# Go rewrite plan and integration contract

## Goal and specification

Replace the Python implementation with Go, using its source, tests and documented behavior as the functional specification. Keep the read-only observer scope and all existing live-validation limitations. This is a language migration, not authorization to enable provider writes or start phase-2 UI work.

Use Go >=1.24 with module `kindlesyncer`. Use standard library HTTP/JSON and `modernc.org/sqlite` v1.40.1 (pure Go SQLite driver). Preserve the existing SQLite observations table, configuration JSON keys, environment variable names, and HTTP JSON field names. Existing Python databases should open without conversion. Never modify a user's live state to test migration; use synthetic fixtures.

## Package ownership and public integration contracts

These contracts coordinate parallel work; implementations may add helpers but must keep these signatures. Context cancellation must reach outgoing requests and stop polling cleanly.

### `internal/amazon` and `internal/kosync`: provider assignment

Both packages export `type Doer interface { Do(*http.Request) (*http.Response, error) }`. Nil Doer selects a safe default client (10-second total timeout, redirects rejected, TLS verified). Injectable Doers are for tests; credentials must never cross a redirect.

Amazon:

```go
type Progress struct { ASIN string `json:"asin"`; Position any `json:"position"`; SyncTime any `json:"sync_time"`; DeviceName *string `json:"device_name"` }
func New(cookie, deviceSessionToken string, client Doer) (*Client, error)
func (c *Client) ReadProgress(ctx context.Context, asin string) (*Progress, error)
```

Preserve string or integer raw positions (use json.Number for exact integer preservation). SyncTime is null/nonempty string/integer according to the original parser; fractional JSON values such as `1.0` or `1.5` are rejected. Use exported sentinel errors with `errors.Is`: `ErrAuthentication`, `ErrChallenge`, `ErrRateLimit`, `ErrNetwork`, `ErrSchema`, `ErrRedirect`.

kosync:

```go
type Progress struct { Document string `json:"document"`; Progress string `json:"progress"`; Percentage float64 `json:"percentage"`; Device *string `json:"device"`; DeviceID *string `json:"device_id"`; Timestamp *float64 `json:"timestamp"` }
type WriteResult struct { Document string `json:"document"`; Timestamp float64 `json:"timestamp"` }
func New(baseURL, username, key, device, deviceID string, client Doer) (*Client, error)
func (c *Client) Health(ctx context.Context) (bool, error)
func (c *Client) Auth(ctx context.Context) (bool, error)
func (c *Client) ReadProgress(ctx context.Context, document string) (*Progress, error)
func (c *Client) WriteProgress(ctx context.Context, document, progress string, percentage float64) (*WriteResult, error)
func PasswordKey(password string) string
```

Use sentinel errors `ErrAuthentication`, `ErrTransient`, `ErrProtocol`. Default URL policy HTTPS only (an explicit testing option may be added separately). No automatic provider write retries. Body cap 1MiB in both packages, including injected responses, malformed/deep JSON rejected. Only kosync exposes explicit-position writes; application never calls these.

### `internal/config` and `internal/observer`: observer assignment

```go
// config package, JSON tags match Python configuration.
type BookMapping struct { ID, ASIN, KosyncDocument string }
type Config struct {
 Books []BookMapping; Database, Host string; Port, IntervalSeconds int
 APITokenEnv, AmazonCookieEnv, AmazonTokenEnv, KosyncURLEnv, KosyncUserEnv, KosyncKeyEnv string
}
type Credentials struct { APIToken, AmazonCookie, AmazonToken, KosyncURL, KosyncUser, KosyncKey string }
func Load(path string) (Config, error)
func (c Config) Credentials(lookup func(string) (string, bool)) (Credentials, error)
```

Bounded strict config decoder, books required but empty allowed, unique IDs, syntax restrictions and defaults as Python. Default loopback IPv4 only, interval 30..86400, max100 books.

```go
// observer package
type PollFunc func(context.Context, config.BookMapping) map[string]any
func New(cfg config.Config, poll PollFunc) (*Observer, error)
func (o *Observer) PollOnce(ctx context.Context) (bool, error)
func (o *Observer) Books(ctx context.Context) ([]Book, error)
func (o *Observer) Status() Status
func (o *Observer) Start(ctx context.Context) error
func (o *Observer) Stop()
func (o *Observer) Close() error
func NewServer(o *Observer, apiToken string) (*http.Server, error)
```

Book and Status types marshal exactly Python endpoint shapes. Missing source key means stale retaining last good value; present nil means successful null. SQLite schema remains Python-compatible. Sequential non-overlap polls, storage errors sanitized/recoverable; status fields book_count, polling, poller_alive, last_poll_error. Server exact paths/no queries, bearer constant-time auth for /api/*, no-store responses, no CORS or request logs, bounded HTTP read/write/idle timeouts and loopback validation. Handle storage API errors with sanitized 503, not panic.

### `internal/app` and `cmd/kindlesyncer`: composition assignment

Will compose above contracts and own provider cooldowns, pause policy, private file creation, CLI and cancellation. CLI `kindlesyncer --config config.local.json [--once]`; `--help` requires no credentials. Dependencies injected for tests; environment lookup must not access live credentials in offline tests. Graceful SIGINT/SIGTERM, nonzero sanitized failures. Pure read-only.

## Acceptance

- Port synthetic fixture cases and add Go-appropriate cancellation/concurrency checks.
- `gofmt`, `go test ./...`, `go test -race ./...`, `go vet ./...`, and `go build ./cmd/kindlesyncer`.
- Exercise binary help, config validation, fake-provider one-shot persistence and loopback API; no live provider calls.
- Prove existing SQLite schema/data compatibility with a synthetic old-format database.
- Update README, operations, architecture, protocol contracts, status and validation documentation.
- Retire Python code/tests/packaging only after Go acceptance, preserving research findings and historical validation evidence.

## Status

Complete. Provider, observer and application ports are accepted after fixes, closure reviews and fresh full validation (29 top-level tests, 45 passes with named subtests). Builds, race tests, vet, formatting and offline persistence/API smoke all passed. Python code, tests and packaging were retired after acceptance. See VALIDATION.md for evidence and remaining live-provider limitations.

## Accepted migration differences

- Go uses native JSON number formatting (for example a float may serialize as `1` instead of Python's `1.0`). Numeric meaning is unchanged, and raw Amazon integer positions retain exact decimal precision. Observations use compact ASCII escaping for the 64KiB size cap, but numeric-format differences can change acceptance of values exactly at that boundary. Exact reproduction of Python's float serializer is not required.
- Default provider timeout remains 10 seconds. Optional Python-only constructor knobs (Amazon session ID, timeout override and insecure kosync URL) are not exposed by the Go constructors. Production configuration never exposed those knobs. HTTPS remains mandatory for kosync; injected transports are trusted test/integration components.
- Runtime is Go-only with a pure-Go SQLite module dependency, rather than a dependency-free Python runtime. The built binary needs neither Python nor CGO. Race testing requires a supported development toolchain with CGO enabled.
