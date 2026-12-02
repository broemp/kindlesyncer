package connect

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"kindlesyncer/internal/config"
	"kindlesyncer/internal/nativekindle"
	"kindlesyncer/internal/registration"
)

type nativeFunc func(context.Context, string) (*nativekindle.Progress, error)

func (f nativeFunc) ReadProgress(ctx context.Context, asin string) (*nativekindle.Progress, error) {
	return f(ctx, asin)
}

const probePath = "/api/connections/registration/progress"
const probeBody = `{"asin":"B000000000"}`

func TestNativeProbeValidationAndIsolation(t *testing.T) {
	h, m, _, _ := testHandler(t)
	cookie, csrf := login(t, h)
	calls := 0
	m.factories.Native = func(c *registration.Credentials) (NativeReader, error) {
		calls++
		if c.ADPToken != "tenant-one" {
			t.Fatal("wrong tenant")
		}
		return nativeFunc(func(context.Context, string) (*nativekindle.Progress, error) {
			return &nativekindle.Progress{Experimental: true, ReadOnly: true, ContentType: "PDOC", RecordType: "kindle.lpr", Location: "123456789012345678901234567890", LocationKind: "integer", ObservedAt: "2026-01-01T00:00:00Z"}, nil
		}), nil
	}
	if w := request(h, "POST", probePath, probeBody, nil, "", nil); w.Code != 401 {
		t.Fatal(w.Code)
	}
	if w := request(h, "POST", probePath, probeBody, cookie, "", nil); w.Code != 403 {
		t.Fatal(w.Code)
	}
	if w := request(h, "POST", probePath, probeBody, cookie, csrf, map[string]string{"Origin": "https://evil.example"}); w.Code != 403 {
		t.Fatal(w.Code)
	}
	if w := request(h, "POST", probePath, probeBody, nil, "", map[string]string{"Authorization": "Bearer admin-secret"}); w.Code != 401 {
		t.Fatal(w.Code)
	}
	for _, b := range []string{`{}`, `{"asin":"B000000000","asin":"B000000001"}`, `{"asin":"ABCDEFGHIJKLMNOPQRSTUVWXYZ234567","asin":"ABCDEFGHIJKLMNOPQRSTUVWXYZ234567"}`, `{"asin":"B000000000","tenant":"x"}`, `{"asin":"B00000000!"}`, `{"asin":null}`, `[]`, `{"asin":"B000000000"} {}`, `{"asin":"` + strings.Repeat("a", 31) + `"}`, `{"asin":"` + strings.Repeat("a", 33) + `"}`} {
		if w := request(h, "POST", probePath, b, cookie, csrf, nil); w.Code != 400 {
			t.Fatalf("%s: %d", b, w.Code)
		}
	}
	if w := request(h, "POST", probePath, probeBody, cookie, csrf, nil); w.Code != 409 || !strings.Contains(w.Body.String(), "native_not_registered") {
		t.Fatal(w.Code, w.Body)
	}
	m.mu.Lock()
	m.creds.Native = &registration.Credentials{ADPToken: "tenant-one"}
	m.mu.Unlock()
	m.Status()
	m.Poll(context.Background(), config.BookMapping{})
	if calls != 0 {
		t.Fatal("automatic native call")
	}
	if w := request(h, "POST", probePath, probeBody, cookie, csrf, nil); w.Code != 200 || !strings.Contains(w.Body.String(), `"location":"123456789012345678901234567890"`) {
		t.Fatal(w.Code, w.Body)
	}
	if w := request(h, "POST", probePath, probeBody, cookie, csrf, nil); w.Code != 429 {
		t.Fatal(w.Code)
	}
	h2, _, _, _ := testHandler(t)
	c2, s2 := login(t, h2)
	if w := request(h2, "POST", probePath, probeBody, c2, s2, nil); w.Code != 409 {
		t.Fatal(w.Code)
	}
}
func TestNativeProbe32Identifier(t *testing.T) {
	if config.ValidateMappings([]config.BookMapping{{ID: "synthetic", ASIN: "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567", KosyncDocument: "doc"}}) == nil {
		t.Fatal("32-character mapping must remain rejected")
	}
	for _, id := range []string{"ABCDEFGHIJKLMNOPQRSTUVWXYZ234567", "abcdefghijklmnopqrstuvwxyz234567"} {
		h, m, _, _ := testHandler(t)
		cookie, csrf := login(t, h)
		m.mu.Lock()
		m.creds.Native = &registration.Credentials{ADPToken: "synthetic"}
		m.mu.Unlock()
		calls := 0
		m.factories.Native = func(*registration.Credentials) (NativeReader, error) {
			return nativeFunc(func(_ context.Context, got string) (*nativekindle.Progress, error) {
				calls++
				if got != id {
					t.Fatalf("identifier changed: %q", got)
				}
				return &nativekindle.Progress{Location: "1"}, nil
			}), nil
		}
		if w := request(h, "POST", probePath, `{"asin":"`+id+`"}`, cookie, csrf, nil); w.Code != 200 || calls != 1 {
			t.Fatalf("%d calls=%d", w.Code, calls)
		}
	}
}

func TestNativePendingInvalidation(t *testing.T) {
	for _, action := range []string{"delete", "rotate", "logout"} {
		t.Run(action, func(t *testing.T) {
			h, m, _, _ := testHandler(t)
			cookie, csrf := login(t, h)
			m.mu.Lock()
			m.creds.Native = &registration.Credentials{ADPToken: "x"}
			m.mu.Unlock()
			entered, release := make(chan struct{}), make(chan struct{})
			m.factories.Native = func(*registration.Credentials) (NativeReader, error) {
				return nativeFunc(func(context.Context, string) (*nativekindle.Progress, error) {
					close(entered)
					<-release
					return &nativekindle.Progress{Location: "secret"}, nil
				}), nil
			}
			done := make(chan int, 1)
			go func() { done <- request(h, "POST", probePath, probeBody, cookie, csrf, nil).Code }()
			<-entered
			if w := request(h, "POST", probePath, probeBody, cookie, csrf, nil); w.Code != 429 {
				t.Fatal(w.Code)
			}
			switch action {
			case "logout":
				request(h, "DELETE", "/api/session", "", cookie, csrf, nil)
			case "delete":
				if err := m.Disconnect("registration"); err != nil {
					t.Fatal(err)
				}
			case "rotate":
				m.mu.Lock()
				m.nativeGeneration++
				m.mu.Unlock()
			}
			close(release)
			if code := <-done; code == 200 {
				t.Fatal("stale result published")
			}
		})
	}
}
func TestNativeGateAndSafeErrors(t *testing.T) {
	h, m, _, _ := testHandler(t)
	cookie, csrf := login(t, h)
	now := time.Now()
	m.factories.Clock = func() time.Time { return now }
	m.mu.Lock()
	m.creds.Native = &registration.Credentials{ADPToken: "private"}
	m.mu.Unlock()
	gate := make(chan struct{}, 1)
	gate <- struct{}{}
	m.factories.Gate = gate
	calls := 0
	m.factories.Native = func(*registration.Credentials) (NativeReader, error) {
		calls++
		return nativeFunc(func(context.Context, string) (*nativekindle.Progress, error) {
			return nil, errors.New("private unsafe message")
		}), nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := m.readNative(ctx, "B000000000"); err == nil {
		t.Fatal("gate cancellation")
	}
	if calls != 0 {
		t.Fatal("gate bypassed")
	}
	<-gate
	now = now.Add(time.Minute)
	if w := request(h, "POST", probePath, probeBody, cookie, csrf, nil); w.Code != 503 || strings.Contains(w.Body.String(), "private") || !strings.Contains(w.Body.String(), "native_unavailable") {
		t.Fatal(w.Code, w.Body)
	}
}
