package connect

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"kindlesyncer/internal/kosync"
	"kindlesyncer/internal/nativekindle"
	"kindlesyncer/internal/registration"
)

type previewWire struct {
	mu                         sync.Mutex
	calls                      []string
	block                      string
	nativeStatus, targetStatus int
	entered, release           chan struct{}
	server                     *httptest.Server
}
type previewRewrite struct {
	dest   *url.URL
	client *http.Client
}

func (d previewRewrite) Do(r *http.Request) (*http.Response, error) {
	c := r.Clone(r.Context())
	u := *r.URL
	u.Scheme = d.dest.Scheme
	u.Host = d.dest.Host
	c.URL = &u
	c.Host = d.dest.Host
	return d.client.Do(c)
}
func newPreviewWire(t *testing.T) *previewWire {
	t.Helper()
	f := &previewWire{}
	f.server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.calls = append(f.calls, r.Method+" "+r.URL.RequestURI()+" "+r.Header.Get("x-adp-token")+" "+r.Header.Get("x-auth-user")+" "+r.Header.Get("x-auth-key"))
		block := f.block
		nativeStatus, targetStatus := f.nativeStatus, f.targetStatus
		entered, release := f.entered, f.release
		f.mu.Unlock()
		if r.Method != "GET" {
			http.Error(w, "unexpected method", 500)
			return
		}
		switch {
		case r.URL.Path == "/FionaCDEServiceEngine/sidecar":
			if nativeStatus != 0 {
				http.Error(w, "private upstream details", nativeStatus)
				return
			}
			if block == "native" {
				close(entered)
				select {
				case <-release:
				case <-r.Context().Done():
					return
				}
			}
			if r.Header.Get("x-adp-token") == "native-B" {
				fmt.Fprint(w, `{"payload":{"records":[{"type":"kindle.lpr","location":"222"}]}}`)
			} else {
				fmt.Fprint(w, `{"payload":{"records":[{"type":"kindle.lpr","location":"111"}]}}`)
			}
		case strings.HasPrefix(r.URL.Path, "/syncs/progress/"):
			if targetStatus != 0 {
				http.Error(w, "private upstream details", targetStatus)
				return
			}
			if block == "target" {
				close(entered)
				select {
				case <-release:
				case <-r.Context().Done():
					return
				}
			}
			fmt.Fprintf(w, `{"document":%q,"progress":%q,"percentage":0.25}`, strings.TrimPrefix(r.URL.Path, "/syncs/progress/"), "target-"+r.Header.Get("x-auth-user"))
		default:
			http.Error(w, "unexpected endpoint", 500)
		}
	}))
	t.Cleanup(f.server.Close)
	return f
}
func (f *previewWire) snapshot() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}
func (f *previewWire) pause(phase string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.block = phase
	f.entered = make(chan struct{})
	f.release = make(chan struct{})
}
func previewReal(t *testing.T, f *previewWire, who string) (*Handler, *Manager, *http.Cookie, string) {
	t.Helper()
	h, m, _, _ := testHandler(t)
	key, e := rsa.GenerateKey(rand.Reader, 1024)
	if e != nil {
		t.Fatal(e)
	}
	private := string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}))
	dest, e := url.Parse(f.server.URL)
	if e != nil {
		t.Fatal(e)
	}
	m.factories.Native = func(c *registration.Credentials) (NativeReader, error) {
		return nativekindle.New(c, previewRewrite{dest, f.server.Client()}, func() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) })
	}
	k, e := kosync.New(f.server.URL, "user-"+who, "key-"+who, "test", "test", f.server.Client())
	if e != nil {
		t.Fatal(e)
	}
	m.mu.Lock()
	m.creds.Native = &registration.Credentials{ADPToken: "native-" + who, DevicePrivateKey: private, RefreshToken: "synthetic"}
	m.creds.Kosync = &kosyncCredentials{URL: f.server.URL, Username: "user-" + who, Key: "key-" + who}
	m.k = k
	m.reset(&m.ks, true, "")
	m.mu.Unlock()
	cookie, csrf := login(t, h)
	return h, m, cookie, csrf
}

const previewWireBody = `{"native_document_id":"aBcDeFgHiJkLmNoPqRsTuVwXyZ123456","kosync_document":"hash_1"}`

func TestPreviewTLSReadOnlyAndTenantIsolation(t *testing.T) {
	f := newPreviewWire(t)
	ha, _, ca, sa := previewReal(t, f, "A")
	hb, _, cb, sb := previewReal(t, f, "B")
	for _, tc := range []struct {
		h                   *Handler
		c                   *http.Cookie
		s, location, target string
	}{{ha, ca, sa, "111", "target-user-A"}, {hb, cb, sb, "222", "target-user-B"}} {
		w := request(tc.h, "POST", "/api/sync/preview", previewWireBody, tc.c, tc.s, nil)
		if w.Code != 200 || !strings.Contains(w.Body.String(), `"location":"`+tc.location+`"`) || !strings.Contains(w.Body.String(), tc.target) {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
	}
	calls := f.snapshot()
	want := []string{"GET /FionaCDEServiceEngine/sidecar?type=PDOC&key=aBcDeFgHiJkLmNoPqRsTuVwXyZ123456 native-A  ", "GET /syncs/progress/hash_1  user-A key-A", "GET /FionaCDEServiceEngine/sidecar?type=PDOC&key=aBcDeFgHiJkLmNoPqRsTuVwXyZ123456 native-B  ", "GET /syncs/progress/hash_1  user-B key-B"}
	if fmt.Sprint(calls) != fmt.Sprint(want) {
		t.Fatalf("wire calls: %#v", calls)
	}
	if w := request(hb, "POST", "/api/sync/preview", previewWireBody, ca, sa, nil); w.Code != 401 {
		t.Fatalf("cross tenant %d", w.Code)
	}
}
func TestPreviewTLSRejectsBeforeProviderIO(t *testing.T) {
	f := newPreviewWire(t)
	h, m, c, s := previewReal(t, f, "A")
	for _, b := range []string{`{}`, `{`, `[]`, `null`, `{"native_document_id":null,"kosync_document":"x"}`, `{"native_document_id":"AbCd123456","kosync_document":""}`, `{"native_document_id":"AbCd123456","kosync_document":"x/y"}`, `{"native_document_id":"AbCd123456","kosync_document":"x","x":1}`, `{"native_document_id":"AbCd123456","kosync_document":"x","kosync_document":"y"}`, `{"native_document_id":"AbCd123456","kosync_document":"x"} {}`, `{"native_document_id":"` + strings.Repeat("x", 33) + `","kosync_document":"x"}`, `{"native_document_id":"AbCd123456","kosync_document":"` + strings.Repeat("x", 513) + `"}`} {
		if w := request(h, "POST", "/api/sync/preview", b, c, s, nil); w.Code != 400 {
			t.Fatalf("bad input %s: %d", b, w.Code)
		}
	}
	for _, hdr := range []map[string]string{{"Origin": "https://wrong.invalid"}, {"Sec-Fetch-Site": "cross-site"}} {
		if w := request(h, "POST", "/api/sync/preview", previewWireBody, c, s, hdr); w.Code != 403 {
			t.Fatal(w.Code)
		}
	}
	if w := request(h, "POST", "/api/sync/preview", previewWireBody, c, "", nil); w.Code != 403 {
		t.Fatal(w.Code)
	}
	m.mu.Lock()
	n, k := m.creds.Native, m.creds.Kosync
	m.creds.Native = nil
	m.creds.Kosync = nil
	m.mu.Unlock()
	if w := request(h, "POST", "/api/sync/preview", previewWireBody, c, s, nil); w.Code != 409 {
		t.Fatal(w.Code)
	}
	m.mu.Lock()
	m.creds.Native = n
	m.mu.Unlock()
	if w := request(h, "POST", "/api/sync/preview", previewWireBody, c, s, nil); w.Code != 409 {
		t.Fatal(w.Code)
	}
	m.mu.Lock()
	m.creds.Native = nil
	m.creds.Kosync = k
	m.mu.Unlock()
	if w := request(h, "POST", "/api/sync/preview", previewWireBody, c, s, nil); w.Code != 409 {
		t.Fatal(w.Code)
	}
	if calls := f.snapshot(); len(calls) != 0 {
		t.Fatal(calls)
	}
}
func TestPreviewTLSInvalidationAndCancellation(t *testing.T) {
	for _, phase := range []string{"native", "target"} {
		for _, change := range []string{"native", "kosync", "logout", "cancel"} {
			t.Run(phase+"/"+change, func(t *testing.T) {
				f := newPreviewWire(t)
				h, m, c, s := previewReal(t, f, "A")
				f.pause(phase)
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				r := httptest.NewRequest("POST", "/api/sync/preview", strings.NewReader(previewWireBody)).WithContext(ctx)
				r.Header.Set("Content-Type", "application/json")
				r.Header.Set("X-CSRF-Token", s)
				r.AddCookie(c)
				done := make(chan *httptest.ResponseRecorder, 1)
				go func() { w := httptest.NewRecorder(); h.ServeHTTP(w, r); done <- w }()
				<-f.entered
				if len(m.kgate) != 1 {
					t.Fatal("preview did not reserve the KOSync gate")
				}
				switch change {
				case "native":
					if err := m.Disconnect("registration"); err != nil {
						t.Fatal(err)
					}
				case "kosync":
					if err := m.Disconnect("kosync"); err != nil {
						t.Fatal(err)
					}
				case "logout":
					request(h, "DELETE", "/api/session", "", c, s, nil)
				case "cancel":
					cancel()
				}
				close(f.release)
				w := <-done
				if w.Code == 200 || strings.Contains(w.Body.String(), `"source"`) || strings.Contains(w.Body.String(), "target-user-A") {
					t.Fatalf("stale %d %s", w.Code, w.Body)
				}
			})
		}
	}
}
