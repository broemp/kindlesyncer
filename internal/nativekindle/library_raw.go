package nativekindle

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sync"
	"time"
)

const LibraryRawDirectory = "/run/kindlesyncer-debug"
const rawActionLimit = 8 << 20
const rawGlobalLimit = 16 << 20
const rawFileLimit = 8
const rawHeaderLimit = 128 << 10

var ErrLibraryRawUnavailable = errors.New("raw library capture unavailable")

type rawDirectory interface {
	create(string) (io.WriteCloser, any, error)
	private(io.WriteCloser, any) error
	remove(string, any) error
	close() error
}

type rawOwnedFile struct {
	name     string
	identity any
	writer   io.WriteCloser
	bytes    int
	sequence int
	stopped  bool
	removed  bool
}

// LibraryRawCapture is a temporary process-owned sink, not a credential store.
// Only explicit per-request consent reaches it. Expiry has its OWN timer: it
// stops capture and unlinks owned files even if no subsequent request occurs.
// Close performs the same cleanup at application shutdown. OS cleanup failures
// are reported without values; no promise of forensic erasure is possible.
type LibraryRawCapture struct {
	mu             *sync.Mutex
	until          time.Time
	clock          func() time.Time
	dir            rawDirectory
	files          []*rawOwnedFile
	used           int
	attempts       int
	closed         bool
	failed         bool
	failureLogDone chan struct{}
	printf         func(string, ...any)
	done           chan struct{}
	stopTimer      func() bool
}

func (LibraryRawCapture) String() string               { return "[private library capture]" }
func (LibraryRawCapture) GoString() string             { return "[private library capture]" }
func (LibraryRawCapture) MarshalJSON() ([]byte, error) { return []byte(`{}`), nil }

// NewLibraryRawCapture never creates the directory or changes its permissions.
// The only production destination is a pre-provisioned 0700, uid/gid10001 tmpfs.
func NewLibraryRawCapture(until time.Time, clock func() time.Time, printf func(string, ...any)) (*LibraryRawCapture, error) {
	if clock == nil {
		clock = time.Now
	}
	now := clock()
	if until.IsZero() || !now.Before(until) {
		return nil, nil
	}
	if until.Sub(now) > 15*time.Minute {
		return nil, ErrLibraryRawUnavailable
	}
	dir, err := openRawDirectory()
	if err != nil {
		return nil, ErrLibraryRawUnavailable
	}
	timer := time.NewTimer(until.Sub(now))
	return newLibraryRawCapture(dir, until, clock, printf, timer.C, timer.Stop), nil
}

func newLibraryRawCapture(dir rawDirectory, until time.Time, clock func() time.Time, printf func(string, ...any), expiry <-chan time.Time, stop func() bool) *LibraryRawCapture {
	s := &LibraryRawCapture{mu: &sync.Mutex{}, dir: dir, until: until, clock: clock, printf: printf, done: make(chan struct{}), failureLogDone: make(chan struct{}), stopTimer: stop}
	go func() {
		// The exact timer enforces the physical maximum even after a backward
		// clock jump. The ticker notices an earlier wall-clock expiry without
		// requiring any subsequent HTTP request or capture emission.
		ticker := time.NewTicker(100 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-expiry:
				s.Close()
				return
			case <-ticker.C:
				if !s.Active() {
					s.Close()
					return
				}
			case <-s.done:
				return
			}
		}
	}()
	return s
}

func (s *LibraryRawCapture) Active() bool {
	if s == nil || s.mu == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.closed && s.clock().Before(s.until)
}

func (s *LibraryRawCapture) failure() {
	if s.failed {
		return
	}
	s.failed = true
	// At most one fixed failure record per store. A blocked stdout sink must
	// never hold the capture mutex, prevent expiry deletion, or delay HTTP.
	go func() {
		defer close(s.failureLogDone)
		defer func() { _ = recover() }()
		if s.printf != nil {
			s.printf("event=amazon_library_raw_capture outcome=capture_unavailable")
		}
	}()
}

// Close removes ONLY names created by this instance whose identities still
// match. Unknown directory entries are never listed, opened, read or removed.
func (s *LibraryRawCapture) Close() {
	if s == nil || s.mu == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	s.closed = true
	close(s.done)
	if s.stopTimer != nil {
		s.stopTimer()
	}
	for _, f := range s.files {
		if f.writer != nil {
			if err := f.writer.Close(); err != nil {
				s.failure()
			}
			f.writer = nil
		}
		if !f.removed {
			if err := s.dir.remove(f.name, f.identity); err != nil {
				s.failure()
			}
		}
	}
	if err := s.dir.close(); err != nil {
		s.failure()
	}
}

type libraryRawContextKey struct{}

func (s *LibraryRawCapture) WithConsent(ctx context.Context) context.Context {
	return WithLibraryRawCapture(ctx, s)
}

// WithLibraryRawCapture is a request capability, not a process-wide consent
// switch. Only the authenticated library handler's explicit debug_raw request
// may arrange this context. No constructor, poller or other client consumes it.
func WithLibraryRawCapture(ctx context.Context, capture *LibraryRawCapture) context.Context {
	return context.WithValue(ctx, libraryRawContextKey{}, capture)
}

type libraryRawAction struct {
	store *LibraryRawCapture
	file  *rawOwnedFile
	id    string
}

func (libraryRawAction) String() string               { return "[private library action]" }
func (libraryRawAction) GoString() string             { return "[private library action]" }
func (libraryRawAction) MarshalJSON() ([]byte, error) { return []byte(`{}`), nil }

func beginLibraryRaw(ctx context.Context) *libraryRawAction {
	s, _ := ctx.Value(libraryRawContextKey{}).(*LibraryRawCapture)
	if s == nil || s.mu == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || !s.clock().Before(s.until) {
		return nil
	}
	if s.attempts >= rawFileLimit || s.used >= rawGlobalLimit {
		s.failure()
		return nil
	}
	s.attempts++
	var entropy [16]byte
	if _, err := rand.Read(entropy[:]); err != nil {
		s.failure()
		return nil
	}
	id := hex.EncodeToString(entropy[:])
	name := "library-" + id + ".jsonl"
	writer, identity, err := s.dir.create(name)
	if err != nil {
		s.failure()
		return nil
	}
	f := &rawOwnedFile{name: name, identity: identity, writer: writer}
	s.files = append(s.files, f)
	return &libraryRawAction{store: s, file: f, id: id}
}

func (a *libraryRawAction) close() {
	if a == nil {
		return
	}
	a.store.mu.Lock()
	defer a.store.mu.Unlock()
	if a.file.writer != nil {
		if err := a.file.writer.Close(); err != nil {
			a.store.failure()
		}
		a.file.writer = nil
	}
}

// This is an application-level snapshot, NOT wire-exact HTTP. It contains only
// the constructed headers/body and response bytes the reader already consumed.
// Transport-added headers, unread bodies, and later trailers cannot be invented.
// Body is base64 in JSONL, allowing arbitrary bytes without log-line injection.
type libraryRawRecord struct {
	Version           int         `json:"version"`
	Action            string      `json:"action"`
	Sequence          int         `json:"sequence"`
	Direction         string      `json:"direction"`
	Endpoint          string      `json:"endpoint"`
	Method            string      `json:"method"`
	URL               string      `json:"url,omitempty"`
	Host              string      `json:"host,omitempty"`
	Status            int         `json:"status,omitempty"`
	Headers           http.Header `json:"headers"`
	Trailers          http.Header `json:"trailers,omitempty"`
	HeadersTruncated  bool        `json:"headers_truncated"`
	Body              []byte      `json:"body_base64"`
	BodyBytesObserved int         `json:"body_bytes_observed"`
	BodyRead          bool        `json:"body_read"`
	BodyReadError     bool        `json:"body_read_error"`
	BodyLimitReached  bool        `json:"body_limit_reached"`
	CaptureTruncated  bool        `json:"capture_truncated"`
}

// Header snapshots have their own bounded input-copy allowance. Both keys and
// values are raw PRIVATE data. Nothing here is ever used by the redacted logger.
func rawHeaders(headers http.Header, remaining *int) (http.Header, bool) {
	out := make(http.Header)
	truncated := false
	entries := 0
	for key, values := range headers {
		if entries >= 1024 || len(key) > *remaining || len(key) > 8192 {
			truncated = true
			break
		}
		*remaining -= len(key)
		entries++
		for _, value := range values {
			if entries >= 1024 || len(value) > *remaining {
				truncated = true
				break
			}
			*remaining -= len(value)
			entries++
			out[key] = append(out[key], value)
		}
		if truncated {
			break
		}
	}
	return out, truncated
}

func (a *libraryRawAction) write(r libraryRawRecord, body []byte) {
	if a == nil {
		return
	}
	s, f := a.store, a.file
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || !s.clock().Before(s.until) || f.stopped || f.writer == nil {
		return
	}
	if s.dir.private(f.writer, f.identity) != nil {
		f.stopped = true
		s.failure()
		return
	}
	remaining := min(rawActionLimit-f.bytes, rawGlobalLimit-s.used)
	r.Version, r.Action, r.Sequence = 1, a.id, f.sequence+1
	r.BodyBytesObserved = len(body)
	base, err := json.Marshal(r)
	if err != nil {
		f.stopped = true
		s.failure()
		return
	}
	if len(base)+64 > remaining {
		r.Headers, r.Trailers, r.HeadersTruncated = nil, nil, true
		base, err = json.Marshal(r)
	}
	if err != nil || len(base)+64 > remaining {
		f.stopped = true
		s.failure()
		return
	}
	allow := (remaining - len(base) - 64) / 4 * 3
	if len(body) > allow {
		body = body[:allow]
		r.CaptureTruncated = true
	}
	r.Body = body
	encoded, err := json.Marshal(r)
	if err != nil || len(encoded)+1 > remaining {
		f.stopped = true
		s.failure()
		return
	}
	encoded = append(encoded, '\n')
	if !s.clock().Before(s.until) {
		return
	}
	n, err := f.writer.Write(encoded)
	f.bytes += n
	s.used += n
	if err != nil || n != len(encoded) {
		f.stopped = true
		_ = f.writer.Close()
		f.writer = nil
		// Never retain a partial JSONL record as an apparently valid capture.
		if s.dir.remove(f.name, f.identity) == nil {
			f.removed = true
			s.used -= f.bytes
			f.bytes = 0
		}
		s.failure()
		return
	}
	f.sequence++
	if r.CaptureTruncated || r.HeadersTruncated {
		s.failure()
	}
}

func (a *libraryRawAction) request(req *http.Request, path, body string) {
	if a == nil || !a.store.Active() {
		return
	}
	label, method, _, _ := traceEndpoint(path)
	if label == "" {
		return
	}
	budget := rawHeaderLimit
	headers, truncated := rawHeaders(req.Header, &budget)
	a.write(libraryRawRecord{Direction: "request", Endpoint: label, Method: method, URL: req.URL.String(), Host: req.Host, Headers: headers, HeadersTruncated: truncated, BodyRead: true}, []byte(body))
}

func (a *libraryRawAction) response(resp *http.Response, path string, body []byte, read, readFailed bool, limit int) {
	if a == nil || !a.store.Active() {
		return
	}
	label, method, _, _ := traceEndpoint(path)
	if label == "" {
		return
	}
	r := libraryRawRecord{Direction: "response", Endpoint: label, Method: method, BodyRead: read, BodyReadError: readFailed, BodyLimitReached: len(body) > limit}
	if resp != nil {
		r.Status = resp.StatusCode
		budget := rawHeaderLimit
		var truncated bool
		r.Headers, r.HeadersTruncated = rawHeaders(resp.Header, &budget)
		if read {
			r.Trailers, truncated = rawHeaders(resp.Trailer, &budget)
			r.HeadersTruncated = r.HeadersTruncated || truncated
		}
	}
	a.write(r, body)
}
