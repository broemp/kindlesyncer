package nativekindle

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type memoryRawFile struct {
	mu sync.Mutex
	bytes.Buffer
	closed  bool
	partial bool
}

func (f *memoryRawFile) Write(b []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return 0, errors.New("RAW-SINK-SECRET")
	}
	if f.partial {
		n, _ := f.Buffer.Write(b[:min(3, len(b))])
		return n, errors.New("RAW-SINK-SECRET")
	}
	return f.Buffer.Write(b)
}
func (f *memoryRawFile) Close() error { f.mu.Lock(); defer f.mu.Unlock(); f.closed = true; return nil }
func (f *memoryRawFile) data() []byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	return bytes.Clone(f.Buffer.Bytes())
}

type memoryRawDirectory struct {
	mu         sync.Mutex
	files      map[string]*memoryRawFile
	identities map[string]int
	next       int
	fail       bool
	partial    bool
	closed     chan struct{}
}

func (d *memoryRawDirectory) create(name string) (io.WriteCloser, any, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.fail {
		return nil, nil, errors.New("RAW-SINK-SECRET")
	}
	if _, exists := d.files[name]; exists {
		return nil, nil, errors.New("exists")
	}
	d.next++
	f := &memoryRawFile{partial: d.partial}
	d.files[name] = f
	d.identities[name] = d.next
	return f, d.next, nil
}
func (d *memoryRawDirectory) private(io.WriteCloser, any) error { return nil }
func (d *memoryRawDirectory) remove(name string, id any) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.identities[name] != id {
		return errors.New("identity")
	}
	delete(d.files, name)
	delete(d.identities, name)
	return nil
}
func (d *memoryRawDirectory) close() error { close(d.closed); return nil }
func (d *memoryRawDirectory) snapshots() map[string][]byte {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := map[string][]byte{}
	for name, f := range d.files {
		out[name] = f.data()
	}
	return out
}
func rawFixture(t *testing.T) (*LibraryRawCapture, *memoryRawDirectory, *atomic.Int64, chan time.Time, *bytes.Buffer) {
	t.Helper()
	d := &memoryRawDirectory{files: map[string]*memoryRawFile{}, identities: map[string]int{}, closed: make(chan struct{})}
	now := &atomic.Int64{}
	now.Store(debugNow.UnixNano())
	expiry := make(chan time.Time, 1)
	logs := &bytes.Buffer{}
	s := newLibraryRawCapture(d, debugNow.Add(time.Minute), func() time.Time { return time.Unix(0, now.Load()) }, log.New(logs, "", 0).Printf, expiry, func() bool { return true })
	t.Cleanup(s.Close)
	return s, d, now, expiry, logs
}
func rawRecords(t *testing.T, b []byte) []libraryRawRecord {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(b))
	var out []libraryRawRecord
	for {
		var r libraryRawRecord
		err := dec.Decode(&r)
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal("invalid private JSONL")
		}
		out = append(out, r)
	}
	return out
}

const rawExchange = `{"response":{"tokens":{"cookies":{".amazon.com":[{"Name":"session-id","Value":"COOKIE-MARKER"},{"Name":"at-main","Value":"AUTH-COOKIE-MARKER"}]}}}}`
const rawCatalog = `{"success":false,"error":"RAW-ROOT-ERROR-MARKER"}`

func rawDoer(calls *int) Doer {
	return doerFunc(func(r *http.Request) (*http.Response, error) {
		*calls++
		var body string
		switch r.URL.Path {
		case "/ap/exchangetoken/cookies":
			body = rawExchange
		case libraryPdocs:
			body = debugHTML
		default:
			body = rawCatalog
		}
		resp := response(200, body)
		resp.Header.Set("Content-Type", "application/json")
		resp.Header.Set("Set-Cookie", "private=SET-COOKIE-MARKER; Path=/")
		resp.Header.Set("X-Private", "HEADER-RAW-MARKER")
		return resp, nil
	})
}

func TestLibraryRawPrivateFullSnapshotsAndConsent(t *testing.T) {
	s, d, _, _, fixedLogs := rawFixture(t)
	var redacted bytes.Buffer
	calls := 0
	c, _ := NewLibrary(debugCreds(), rawDoer(&calls), func() time.Time { return debugNow }, debugOptions(&redacted, debugNow.Add(time.Minute)))
	// The environment/store alone is not consent, including a reused client.
	_, _ = c.ReadLibrary(context.Background())
	if len(d.snapshots()) != 0 {
		t.Fatal("captured without consent")
	}
	ctx := WithLibraryRawCapture(context.Background(), s)
	_, err := c.ReadLibrary(ctx)
	if e, ok := err.(*LibraryError); !ok || e.CatalogReason() != LibraryReasonSuccessFalse {
		t.Fatal("raw changed public rejection")
	}
	files := d.snapshots()
	if len(files) != 1 || calls != 6 {
		t.Fatal("wrong action/request count")
	}
	for name, data := range files {
		if !strings.HasPrefix(name, "library-") || len(name) != 46 {
			t.Fatal("non-random private path")
		}
		records := rawRecords(t, data)
		if len(records) != 6 {
			t.Fatal("missing private request/response pairs")
		}
		if !bytes.Contains(records[0].Body, []byte("REFRESH-MARKER")) || !bytes.Equal(records[1].Body, []byte(rawExchange)) || !bytes.Equal(records[3].Body, []byte(debugHTML)) || !bytes.Equal(records[5].Body, []byte(rawCatalog)) {
			t.Fatal("raw bodies missing")
		}
		if !strings.Contains(records[4].Headers.Get("Cookie"), "COOKIE-MARKER") || !bytes.Contains(records[4].Body, []byte("CSRF-MARKER")) || records[5].Headers.Get("Set-Cookie") == "" {
			t.Fatal("secret-bearing HTTP data not captured privately")
		}
		for i, r := range records {
			if r.Sequence != i+1 || r.Action != records[0].Action || r.Version != 1 || r.CaptureTruncated || r.HeadersTruncated {
				t.Fatal("raw envelope mismatch")
			}
		}
		if bytes.Contains(data, []byte("PRIVATE-KEY-MARKER")) || bytes.Contains(data, []byte("SERIAL-MARKER")) || bytes.Contains(data, []byte("ADP-MARKER")) || bytes.Contains(data, []byte("ACCESS-MARKER")) {
			t.Fatal("captured saved object rather than HTTP")
		}
	}
	noDebugSecrets(t, redacted.Bytes())
	if bytes.Contains(redacted.Bytes(), []byte("RAW-ROOT-ERROR-MARKER")) || fixedLogs.Len() != 0 {
		t.Fatal("raw reached public logger")
	}
	public, _ := json.Marshal(err)
	noDebugSecrets(t, public)
	for _, v := range []any{s, *s} {
		b, _ := json.Marshal(v)
		if string(b) != "{}" || fmt.Sprintf("%#v", v) != "[private library capture]" {
			t.Fatal("capture formatting exposed internals")
		}
	}
	_, _ = c.ReadLibrary(context.Background())
	if len(d.snapshots()) != 1 {
		t.Fatal("consent persisted to next action")
	}
	s.Close()
	if len(d.snapshots()) != 0 {
		t.Fatal("shutdown retained private captures")
	}
}

func TestLibraryRawTimerDeletesWithoutNextRequest(t *testing.T) {
	s, d, now, expiry, _ := rawFixture(t)
	a := beginLibraryRaw(s.WithConsent(context.Background()))
	req, _ := http.NewRequest("POST", "https://www.amazon.com/hz/mycd/digital-console/ajax", nil)
	req.Header.Set("Authorization", "AUTHORIZATION-RAW-MARKER")
	a.request(req, "/hz/mycd/digital-console/ajax", "CSRF-RAW-MARKER")
	a.close()
	if len(d.snapshots()) != 1 {
		t.Fatal("missing capture")
	}
	// An unrelated entry must survive both expiry and shutdown cleanup.
	d.mu.Lock()
	d.files["unknown-file"] = &memoryRawFile{}
	d.identities["unknown-file"] = 99
	d.mu.Unlock()
	now.Store(debugNow.Add(time.Minute).UnixNano())
	expiry <- debugNow.Add(time.Minute)
	select {
	case <-d.closed:
	case <-time.After(time.Second):
		t.Fatal("expiry cleanup requires another provider request")
	}
	_, unknownRemains := d.snapshots()["unknown-file"]
	if s.Active() || len(d.snapshots()) != 1 || !unknownRemains {
		t.Fatal("cleanup removed unknown file or retained own capture")
	}
	a.request(req, "/hz/mycd/digital-console/ajax", "AFTER-EXPIRY-MARKER")
	if beginLibraryRaw(s.WithConsent(context.Background())) != nil {
		t.Fatal("capture after expiry")
	}
}

func TestLibraryRawClockExpiryNeedsNoEmission(t *testing.T) {
	s, d, now, _, _ := rawFixture(t)
	a := beginLibraryRaw(s.WithConsent(context.Background()))
	a.write(libraryRawRecord{Direction: "request", Endpoint: "catalog"}, []byte("PRIVATE-MARKER"))
	a.close()
	now.Store(debugNow.Add(time.Hour).UnixNano())
	select {
	case <-d.closed:
	case <-time.After(2 * time.Second):
		t.Fatal("clock expiry did not independently delete captures")
	}
	if len(d.snapshots()) != 0 {
		t.Fatal("expired files remain")
	}
}

func waitRawFailure(t *testing.T, s *LibraryRawCapture) {
	t.Helper()
	select {
	case <-s.failureLogDone:
	case <-time.After(time.Second):
		t.Fatal("fixed failure record missing")
	}
}

func TestLibraryRawBlockedFailureLogCannotBlockCleanup(t *testing.T) {
	s, d, _, expiry, _ := rawFixture(t)
	release := make(chan struct{})
	defer close(release)
	s.printf = func(string, ...any) { <-release }
	a := beginLibraryRaw(s.WithConsent(context.Background()))
	a.write(libraryRawRecord{Direction: "request", Endpoint: "catalog"}, []byte("PRIVATE-MARKER"))
	s.mu.Lock()
	s.failure()
	s.mu.Unlock()
	expiry <- debugNow.Add(time.Minute)
	select {
	case <-d.closed:
	case <-time.After(time.Second):
		t.Fatal("blocked status logger prevented expiry cleanup")
	}
	if len(d.snapshots()) != 0 {
		t.Fatal("blocked status logger retained captures")
	}
}

func TestLibraryRawCapsAndSinkIsolation(t *testing.T) {
	s, d, _, _, logs := rawFixture(t)
	ctx := s.WithConsent(context.Background())
	for action := 0; action < 12; action++ {
		a := beginLibraryRaw(ctx)
		if a == nil {
			continue
		}
		for i := 0; i < 5; i++ {
			a.write(libraryRawRecord{Direction: "response", Endpoint: "catalog", BodyRead: true}, bytes.Repeat([]byte("RAW-BUDGET-MARKER"), 300000))
		}
		a.close()
	}
	total := 0
	capped := false
	for _, data := range d.snapshots() {
		total += len(data)
		if len(data) > rawActionLimit {
			t.Fatal("action budget exceeded")
		}
		for _, r := range rawRecords(t, data) {
			capped = capped || r.CaptureTruncated
		}
	}
	if total > rawGlobalLimit || len(d.snapshots()) > rawFileLimit || !capped {
		t.Fatal("global budget/file cap failed")
	}
	waitRawFailure(t, s)
	if strings.Contains(logs.String(), "RAW-BUDGET-MARKER") || logs.String() != "event=amazon_library_raw_capture outcome=capture_unavailable\n" {
		t.Fatal("unsafe failure logging")
	}
	for _, partial := range []bool{false, true} {
		bad, dir, _, _, failureLogs := rawFixture(t)
		dir.fail = !partial
		dir.partial = partial
		calls := 0
		c, _ := NewLibrary(debugCreds(), rawDoer(&calls), func() time.Time { return debugNow })
		_, err := c.ReadLibrary(bad.WithConsent(context.Background()))
		if e, ok := err.(*LibraryError); !ok || e.CatalogReason() != LibraryReasonSuccessFalse || calls != 3 {
			t.Fatal("sink failure changed provider reader")
		}
		waitRawFailure(t, bad)
		if len(dir.snapshots()) != 0 || strings.Contains(failureLogs.String(), "RAW-SINK-SECRET") {
			t.Fatal("retained partial file or leaked sink error")
		}
	}
}

func TestLibraryRawNoExtraReadsAndHeaderLimits(t *testing.T) {
	for _, status := range []int{200, 302, 401} {
		s, d, _, _, _ := rawFixture(t)
		reads := 0
		calls := 0
		c, _ := NewLibrary(debugCreds(), doerFunc(func(r *http.Request) (*http.Response, error) {
			calls++
			if calls == 1 {
				return response(200, rawExchange), nil
			}
			if calls == 2 {
				return response(200, debugHTML), nil
			}
			return &http.Response{StatusCode: status, Header: http.Header{"X-Raw-Huge": {strings.Repeat("HEADER-RAW-MARKER", 20000)}}, Body: io.NopCloser(&rawCountingReader{remaining: (4 << 20) + 100, read: &reads})}, nil
		}), func() time.Time { return debugNow })
		_, _ = c.ReadLibrary(s.WithConsent(context.Background()))
		for _, data := range d.snapshots() {
			records := rawRecords(t, data)
			last := records[len(records)-1]
			if !last.HeadersTruncated {
				t.Fatal("header cap missing")
			}
			if status == 200 {
				if reads != (4<<20)+1 || !last.BodyLimitReached || last.BodyBytesObserved != (4<<20)+1 {
					t.Fatal("response read limits changed")
				}
			} else if reads != 0 || last.BodyRead || len(last.Body) != 0 {
				t.Fatal("read a body business logic would not consume")
			}
		}
	}
}

type rawFailingBody struct{}

func (rawFailingBody) Read(b []byte) (int, error) {
	n := copy(b, []byte(`{"success":false}`))
	return n, errors.New("READ-ERROR-SECRET-MARKER")
}
func TestLibraryRawPartialReadIsMarkedWithoutExtraRead(t *testing.T) {
	s, d, _, _, logs := rawFixture(t)
	calls := 0
	client, _ := NewLibrary(debugCreds(), doerFunc(func(*http.Request) (*http.Response, error) {
		calls++
		if calls == 1 {
			return response(200, rawExchange), nil
		}
		if calls == 2 {
			return response(200, debugHTML), nil
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(rawFailingBody{})}, nil
	}), func() time.Time { return debugNow })
	_, err := client.ReadLibrary(s.WithConsent(context.Background()))
	if e, ok := err.(*LibraryError); !ok || e.DiagnosticStage != LibraryStageCatalogRequest {
		t.Fatal("read failure business outcome changed")
	}
	for _, data := range d.snapshots() {
		records := rawRecords(t, data)
		last := records[len(records)-1]
		if !last.BodyRead || !last.BodyReadError || last.BodyLimitReached || len(last.Body) == 0 {
			t.Fatal("partial body incorrectly marked complete")
		}
	}
	if logs.Len() != 0 {
		t.Fatal("raw reader error reached stdout")
	}
}

type rawCountingReader struct {
	remaining int
	read      *int
}

func (r *rawCountingReader) Read(b []byte) (int, error) {
	if r.remaining == 0 {
		return 0, io.EOF
	}
	n := min(len(b), r.remaining)
	for i := 0; i < n; i++ {
		b[i] = 'x'
	}
	r.remaining -= n
	*r.read += n
	return n, nil
}
