package connect

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"kindlesyncer/internal/config"
	"kindlesyncer/internal/kosync"
	"kindlesyncer/internal/registration"
)

const manualPrepareBody = `{"document":"ExampleDoc_1","progress":"/body/p[2].0","percentage":0.42}`

type manualTestClient struct {
	reads, writes, auths atomic.Int32
	read                 func(context.Context, int, string) (*kosync.Progress, error)
	write                func(context.Context, string, string, float64) (*kosync.WriteResult, error)
}

func manualBaseline() *kosync.Progress {
	device, id, stamp := "ExampleDevice", "ExampleID", 123.0
	return &kosync.Progress{Document: "ExampleDoc_1", Progress: "/body/p[1].0", Percentage: .25, Device: &device, DeviceID: &id, Timestamp: &stamp}
}
func manualDesired() *kosync.Progress {
	p := manualBaseline()
	p.Progress, p.Percentage = "/body/p[2].0", .42
	return p
}
func (k *manualTestClient) ReadProgress(ctx context.Context, document string) (*kosync.Progress, error) {
	n := int(k.reads.Add(1))
	if k.read != nil {
		return k.read(ctx, n, document)
	}
	if n >= 3 {
		return manualDesired(), nil
	}
	return manualBaseline(), nil
}
func (k *manualTestClient) Auth(context.Context) (bool, error) {
	k.auths.Add(1)
	return true, nil
}
func (k *manualTestClient) WriteProgress(ctx context.Context, document, progress string, percentage float64) (*kosync.WriteResult, error) {
	k.writes.Add(1)
	if k.write != nil {
		return k.write(ctx, document, progress, percentage)
	}
	stamp := 124.0
	return &kosync.WriteResult{Document: document, Timestamp: &stamp, Acknowledgement: "standard"}, nil
}

func manualHandler(t *testing.T, k manualWriter) (*Handler, *Manager, *http.Cookie, string) {
	t.Helper()
	m, err := NewManager(testVault(t), config.Credentials{}, Factories{
		Kosync: func(config.Credentials) (KosyncReader, error) { return k, nil },
		Native: func(*registration.Credentials) (NativeReader, error) {
			t.Error("manual local-position writes must not construct a native reader")
			return nil, ErrUnavailable
		},
		Library: func(*registration.Credentials) (LibraryReader, error) {
			t.Error("manual local-position writes must not construct a catalog reader")
			return nil, ErrUnavailable
		},
		Amazon: func(config.Credentials) (AmazonReader, error) {
			t.Error("manual local-position writes must not construct a Cloud Reader client")
			return nil, ErrUnavailable
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = m.SaveKosync("https://library.example.com/api/koreader", "ExampleReader", "synthetic-key"); err != nil {
		t.Fatal(err)
	}
	h, err := NewHandler("admin-secret", m, HTTPOptions{})
	if err != nil {
		t.Fatal(err)
	}
	c, s := login(t, h)
	return h, m, c, s
}

type manualPrepared struct {
	Token      string           `json:"plan_token"`
	Expires    time.Time        `json:"expires_at"`
	Source     string           `json:"source_kind"`
	Document   string           `json:"document"`
	Progress   string           `json:"progress"`
	Percentage float64          `json:"percentage"`
	State      string           `json:"target_state"`
	Initialize bool             `json:"requires_initialize"`
	Before     *kosync.Progress `json:"before"`
	Warnings   []string         `json:"warnings"`
}

type manualResult struct {
	State          string   `json:"state"`
	Code           string   `json:"code"`
	Attempted      bool     `json:"write_attempted"`
	Verified       bool     `json:"readback_verified"`
	Acknowledgment string   `json:"acknowledgement"`
	Uncertain      bool     `json:"uncertain_write_ack"`
	Warnings       []string `json:"warnings"`
}

func prepareManual(t *testing.T, h *Handler, c *http.Cookie, s string) manualPrepared {
	t.Helper()
	w := request(h, "POST", "/api/sync/manual/prepare", manualPrepareBody, c, s, nil)
	var p manualPrepared
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &p) != nil || len(p.Token) != 43 || p.Source != manualSource || p.Document != "ExampleDoc_1" || p.Progress != "/body/p[2].0" || p.Percentage != .42 || len(p.Warnings) == 0 {
		t.Fatalf("invalid prepare response, HTTP %d", w.Code)
	}
	return p
}
func manualCommitBody(token string, allow bool) string {
	b, _ := json.Marshal(map[string]any{"plan_token": token, "allow_initialize": allow})
	return string(b)
}
func commitManual(h *Handler, c *http.Cookie, s, token string, allow bool) *httptest.ResponseRecorder {
	return request(h, "POST", "/api/sync/manual/commit", manualCommitBody(token, allow), c, s, nil)
}
func checkManualResult(t *testing.T, w *httptest.ResponseRecorder, status int, state string, attempted, verified bool) manualResult {
	t.Helper()
	var r manualResult
	if w.Code != status || json.Unmarshal(w.Body.Bytes(), &r) != nil || r.State != state || r.Attempted != attempted || r.Verified != verified {
		t.Fatalf("manual result HTTP %d state %q attempted %v verified %v; wanted %d %q %v %v", w.Code, r.State, r.Attempted, r.Verified, status, state, attempted, verified)
	}
	return r
}

func TestManualPrepareAndCommitOutcomes(t *testing.T) {
	for _, tc := range []struct {
		name, ack, state string
		putErr, readErr  error
		matches          bool
	}{
		{"standard", "standard", "verified", nil, nil, true},
		{"grimmory", "grimmory_status", "verified", nil, nil, true},
		{"applied-bad-ack", "none", "verified", kosync.ErrProtocol, nil, true},
		{"applied-transport-error", "none", "verified", kosync.ErrTransient, nil, true},
		{"unknown-transport-error", "none", "outcome_unknown", kosync.ErrTransient, kosync.ErrTransient, false},
		{"readback-mismatch", "standard", "outcome_unknown", nil, nil, false},
		{"readback-401", "standard", "outcome_unknown", nil, kosync.ErrAuthentication, false},
		{"put-404-readback-404", "none", "outcome_unknown", kosync.ErrProtocol, kosync.ErrNotFound, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			k := &manualTestClient{}
			k.read = func(_ context.Context, n int, doc string) (*kosync.Progress, error) {
				if doc != "ExampleDoc_1" {
					t.Error("wrong target")
				}
				if n < 3 {
					return manualBaseline(), nil
				}
				if tc.readErr != nil {
					return nil, tc.readErr
				}
				if tc.matches {
					p := manualDesired()
					p.Percentage = float64(float32(p.Percentage))
					return p, nil
				}
				return manualBaseline(), nil
			}
			k.write = func(_ context.Context, doc, progress string, percentage float64) (*kosync.WriteResult, error) {
				if doc != "ExampleDoc_1" || progress != "/body/p[2].0" || percentage != .42 {
					t.Error("desired local input changed")
				}
				if tc.putErr != nil {
					return nil, tc.putErr
				}
				return &kosync.WriteResult{Document: doc, Acknowledgement: tc.ack}, nil
			}
			h, _, c, s := manualHandler(t, k)
			p := prepareManual(t, h, c, s)
			if p.State != "present" || p.Initialize || p.Before == nil || k.reads.Load() != 1 || k.writes.Load() != 0 || k.auths.Load() != 0 {
				t.Fatal("prepare must only observe the target once")
			}
			w := commitManual(h, c, s, p.Token, false)
			r := checkManualResult(t, w, 200, tc.state, true, tc.matches && tc.readErr == nil)
			if r.Acknowledgment != tc.ack || r.Uncertain != (tc.putErr != nil) || k.reads.Load() != 3 || k.writes.Load() != 1 || k.auths.Load() != 0 {
				t.Fatal("acknowledgement, readback or single-write semantics changed")
			}
			if tc.state == "outcome_unknown" && !strings.Contains(strings.Join(r.Warnings, " "), "do not retry blindly") {
				t.Fatal("uncertain outcome needs a fixed safety warning")
			}
			if strings.Contains(w.Body.String(), p.Token) || strings.Contains(w.Body.String(), "synthetic-key") {
				t.Fatal("plan token or credential leaked into outcome")
			}
			checkManualResult(t, commitManual(h, c, s, p.Token, false), 409, "", false, false)
			if k.writes.Load() != 1 || k.reads.Load() != 3 {
				t.Fatal("used plan performed provider I/O")
			}
		})
	}
}

func TestManualStrictInputAndHTTPBoundaries(t *testing.T) {
	k := &manualTestClient{}
	h, m, c, s := manualHandler(t, k)
	for _, body := range []string{
		`{}`, `null`, `[]`, manualPrepareBody + `{}`, `{"document":"bad/path","progress":"p","percentage":0.2}`,
		`{"document":"ExampleDoc_1","progress":"p","percentage":null}`,
		`{"document":"ExampleDoc_1","progress":"p","percentage":"0.2"}`,
		`{"document":"ExampleDoc_1","progress":"p","percentage":-0.1}`,
		`{"document":"ExampleDoc_1","progress":"p","percentage":1.1}`,
		`{"document":"ExampleDoc_1","progress":"p","percentage":1e999}`,
		`{"document":"ExampleDoc_1","progress":"","percentage":0.2}`,
		`{"document":"ExampleDoc_1","progress":" ","percentage":0.2}`,
		`{"document":"ExampleDoc_1","progress":"p\u0000","percentage":0.2}`,
		`{"document":"ExampleDoc_1","progress":"p\n","percentage":0.2}`,
		`{"document":"ExampleDoc_1","progress":"p\u007f","percentage":0.2}`,
		`{"document":"ExampleDoc_1","progress":"p","percentage":0.2,"extra":true}`,
		`{"document":"ExampleDoc_1","document":"ExampleDoc_1","progress":"p","percentage":0.2}`,
		`{"document":"ExampleDoc_1","docu\u006dent":"ExampleDoc_1","progress":"p","percentage":0.2}`,
		`{"document":"` + strings.Repeat("a", 257) + `","progress":"p","percentage":0.2}`,
		`{"document":"ExampleDoc_1","progress":"` + strings.Repeat("a", 16385) + `","percentage":0.2}`,
		"{\"document\":\"ExampleDoc_1\",\"progress\":\"\xff\",\"percentage\":0.2}",
	} {
		if w := request(h, "POST", "/api/sync/manual/prepare", body, c, s, nil); w.Code != 400 {
			t.Fatalf("invalid prepare accepted, status %d", w.Code)
		}
	}
	for _, path := range []string{"/api/sync/manual/prepare", "/api/sync/manual/commit"} {
		if w := request(h, "GET", path, "", c, s, nil); w.Code != 405 {
			t.Fatal("manual endpoint must require POST")
		}
		if w := request(h, "POST", path, manualPrepareBody, nil, "", nil); w.Code != 401 {
			t.Fatal("missing session allowed")
		}
		if w := request(h, "POST", path, manualPrepareBody, c, "", nil); w.Code != 403 {
			t.Fatal("missing CSRF allowed")
		}
		if w := request(h, "POST", path, manualPrepareBody, c, s, map[string]string{"Origin": "https://evil.example"}); w.Code != 403 {
			t.Fatal("cross-origin request allowed")
		}
		if w := request(h, "POST", path, manualPrepareBody, nil, "", map[string]string{"Authorization": "Bearer admin-secret"}); w.Code != 401 {
			t.Fatal("bearer request must not prepare or commit")
		}
	}
	if k.reads.Load() != 0 || k.writes.Load() != 0 {
		t.Fatal("invalid requests performed provider I/O")
	}
	if err := m.Disconnect("kosync"); err != nil {
		t.Fatal(err)
	}
	if w := request(h, "POST", "/api/sync/manual/prepare", manualPrepareBody, c, s, nil); w.Code != 409 || k.reads.Load() != 0 {
		t.Fatal("missing credentials must block before I/O")
	}
}

func TestManualCommitStrictInputAndSessionBinding(t *testing.T) {
	k := &manualTestClient{}
	h, _, c, s := manualHandler(t, k)
	p := prepareManual(t, h, c, s)
	for _, body := range []string{`{}`, `null`, `{"plan_token":null}`, `{"plan_token":"bad"}`, manualCommitBody(p.Token, false) + `{}`, `{"plan_token":"` + p.Token + `","extra":true}`, `{"plan_token":"` + p.Token + `","allow_initialize":null}`, `{"plan_token":"` + p.Token + `","allow_initialize":"true"}`, `{"plan_token":"` + p.Token + `","plan_token":"` + p.Token + `"}`} {
		if w := request(h, "POST", "/api/sync/manual/commit", body, c, s, nil); w.Code != 400 {
			t.Fatalf("invalid commit accepted, status %d", w.Code)
		}
	}
	c2, s2 := login(t, h)
	checkManualResult(t, commitManual(h, c2, s2, p.Token, false), 409, "", false, false)
	other, _, oc, os := manualHandler(t, &manualTestClient{})
	checkManualResult(t, commitManual(other, oc, os, p.Token, false), 409, "", false, false)
	if w := commitManual(other, c, s, p.Token, false); w.Code != 401 {
		t.Fatal("another tenant accepted the session")
	}
	if k.reads.Load() != 1 || k.writes.Load() != 0 {
		t.Fatal("invalid commit or other session performed I/O")
	}
	checkManualResult(t, commitManual(h, c, s, p.Token, false), 200, "verified", true, true)
}

func TestManualInitialization(t *testing.T) {
	for _, initial := range []string{"404", "empty"} {
		t.Run(initial, func(t *testing.T) {
			k := &manualTestClient{}
			k.read = func(_ context.Context, n int, _ string) (*kosync.Progress, error) {
				if n == 3 {
					return manualDesired(), nil
				}
				if initial == "404" {
					return nil, kosync.ErrNotFound
				}
				return nil, nil
			}
			h, _, c, s := manualHandler(t, k)
			p := prepareManual(t, h, c, s)
			if p.State != "not_found" || !p.Initialize || p.Before != nil || len(p.Warnings) < 2 {
				t.Fatal("initialization is not an implicit book-identity claim")
			}
			w := commitManual(h, c, s, p.Token, false)
			r := checkManualResult(t, w, 409, "", false, false)
			if r.Code != "manual_initialize_confirmation_required" || k.reads.Load() != 1 || k.writes.Load() != 0 {
				t.Fatal("initialization needs consent before I/O")
			}
			checkManualResult(t, commitManual(h, c, s, p.Token, true), 200, "verified", true, true)
		})
	}
	for _, providerErr := range []error{kosync.ErrProtocol, kosync.ErrAuthentication, kosync.ErrTransient, errors.New("synthetic-private-provider-body")} {
		k := &manualTestClient{read: func(context.Context, int, string) (*kosync.Progress, error) { return nil, providerErr }}
		h, _, c, s := manualHandler(t, k)
		w := request(h, "POST", "/api/sync/manual/prepare", manualPrepareBody, c, s, nil)
		if w.Code != 502 || strings.Contains(w.Body.String(), providerErr.Error()) || strings.Contains(w.Body.String(), "plan_token") || k.writes.Load() != 0 {
			t.Fatal("provider errors must not become initializable plans or app logout")
		}
	}
}

func TestManualConflictAndAlreadyCurrent(t *testing.T) {
	for _, change := range []string{"document", "progress", "percentage", "device", "device_id", "timestamp", "timestamp-nil", "404-to-empty", "404-to-present", "already-current", "float32-tolerance"} {
		t.Run(change, func(t *testing.T) {
			k := &manualTestClient{}
			k.read = func(_ context.Context, n int, _ string) (*kosync.Progress, error) {
				if strings.HasPrefix(change, "404-") && n == 1 {
					return nil, kosync.ErrNotFound
				}
				if change == "404-to-empty" {
					return nil, nil
				}
				if change == "already-current" || n == 3 {
					return manualDesired(), nil
				}
				p := manualBaseline()
				if n > 1 {
					switch change {
					case "document":
						p.Document = "OtherDoc"
					case "progress":
						p.Progress = "/body/p[9].0"
					case "percentage":
						p.Percentage += .01
					case "device":
						*p.Device = "OtherDevice"
					case "device_id":
						*p.DeviceID = "OtherID"
					case "timestamp":
						*p.Timestamp++
					case "timestamp-nil":
						p.Timestamp = nil
					case "float32-tolerance":
						p.Percentage += 0.0000005
					}
				}
				return p, nil
			}
			h, _, c, s := manualHandler(t, k)
			p := prepareManual(t, h, c, s)
			w := commitManual(h, c, s, p.Token, true)
			switch change {
			case "already-current":
				checkManualResult(t, w, 200, "already_current", false, false)
			case "float32-tolerance":
				checkManualResult(t, w, 200, "verified", true, true)
			default:
				r := checkManualResult(t, w, 409, "", false, false)
				if r.Code != "manual_target_changed" {
					t.Fatal("changed snapshot must conflict")
				}
			}
			if change != "float32-tolerance" && (k.writes.Load() != 0 || k.reads.Load() != 2) {
				t.Fatal("conflict/no-op made an unnecessary write or readback")
			}
		})
	}
}

func TestManualPlanTTLAndCapacity(t *testing.T) {
	k := &manualTestClient{read: func(context.Context, int, string) (*kosync.Progress, error) { return manualBaseline(), nil }}
	h, m, c, s := manualHandler(t, k)
	now := time.Now()
	h.options.Clock = func() time.Time { return now }
	m.factories.Clock = func() time.Time { return now }
	var first manualPrepared
	for i := 0; i < 16; i++ {
		p := prepareManual(t, h, c, s)
		if p.Expires.Sub(now) != 2*time.Minute {
			t.Fatal("plan TTL must be two minutes")
		}
		if i == 0 {
			first = p
		}
	}
	if w := request(h, "POST", "/api/sync/manual/prepare", manualPrepareBody, c, s, nil); w.Code != 429 || k.reads.Load() != 16 {
		t.Fatal("plan capacity must block before I/O")
	}
	now = now.Add(2 * time.Minute)
	checkManualResult(t, commitManual(h, c, s, first.Token, false), 409, "", false, false)
	prepareManual(t, h, c, s)
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.manualPlans) != 1 || k.writes.Load() != 0 {
		t.Fatal("expired plans must be removed and never written")
	}
}

func TestManualCredentialChangeBeforeCommit(t *testing.T) {
	k := &manualTestClient{}
	h, m, c, s := manualHandler(t, k)
	p := prepareManual(t, h, c, s)
	if err := m.SaveKosync("https://other.example.com/api/koreader", "OtherReader", "other-synthetic-key"); err != nil {
		t.Fatal(err)
	}
	checkManualResult(t, commitManual(h, c, s, p.Token, false), 409, "", false, false)
	if k.reads.Load() != 1 || k.writes.Load() != 0 {
		t.Fatal("stale plan used replacement credentials")
	}
}
