package connect

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"kindlesyncer/internal/nativekindle"
	"kindlesyncer/internal/registration"
)

type rawConsentTestKey struct{}
type fakeRawCapture struct {
	enabled atomic.Bool
	calls   atomic.Int32
}

func (f *fakeRawCapture) Active() bool { return f.enabled.Load() }
func (f *fakeRawCapture) WithConsent(ctx context.Context) context.Context {
	f.calls.Add(1)
	return context.WithValue(ctx, rawConsentTestKey{}, true)
}

func TestLibraryRawStrictConsentAndAvailability(t *testing.T) {
	for _, body := range []string{`{"debug_raw":null}`, `{"debug_raw":1}`, `{"debug_raw":"true"}`, `{"debug_raw":[]}`, `{"debug_raw":{}}`, `{"debug_raw":true,"debug_raw":false}`, `{"debug_raw":false,"x":1}`, `{"x":true}`, `{"debug_raw":true} {}`, `null`} {
		h, m, c, csrf := librarySetup(t)
		called := false
		m.factories.Library = func(*registration.Credentials) (LibraryReader, error) { called = true; return nil, nil }
		w := request(h, "POST", libraryPath, body, c, csrf, nil)
		if w.Code != 400 || called || strings.Contains(w.Body.String(), "diagnostic_") {
			t.Fatal("invalid raw schema accepted", w.Code)
		}
	}
	for _, body := range []string{`{}`, `{"debug_raw":false}`, `{"debug_raw":true}`} {
		h, m, c, csrf := librarySetup(t)
		capture := &fakeRawCapture{}
		capture.enabled.Store(true)
		m.factories.LibraryRaw = capture
		want := strings.Contains(body, "true")
		reads := 0
		m.factories.Library = func(*registration.Credentials) (LibraryReader, error) {
			return libraryFunc(func(ctx context.Context) (*nativekindle.LibraryResult, error) {
				reads++
				if (ctx.Value(rawConsentTestKey{}) == true) != want {
					t.Error("consent not per-request")
				}
				return libraryResult(), nil
			}), nil
		}
		w := request(h, "POST", libraryPath, body, c, csrf, nil)
		var result map[string]any
		if w.Code != 200 || reads != 1 || json.Unmarshal(w.Body.Bytes(), &result) != nil || len(result) != 5 || capture.calls.Load() != int32(boolInt(want)) {
			t.Fatal("consent/success shape changed", w.Code)
		}
	}
	h, m, c, csrf := librarySetup(t)
	reads := 0
	m.factories.Library = func(*registration.Credentials) (LibraryReader, error) {
		reads++
		return libraryFunc(func(context.Context) (*nativekindle.LibraryResult, error) { return libraryResult(), nil }), nil
	}
	w := request(h, "POST", libraryPath, `{"debug_raw":true}`, c, csrf, nil)
	if w.Code != 409 || reads != 0 || !strings.Contains(w.Body.String(), `"code":"native_library_raw_capture_unavailable"`) || strings.Contains(w.Body.String(), "diagnostic_") {
		t.Fatal("raw-off request not rejected locally", w.Code, w.Body)
	}
	if w := request(h, "POST", libraryPath, `{}`, c, csrf, nil); w.Code != 200 {
		t.Fatal("unavailable raw attempt consumed ordinary read slot")
	}
}
func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func TestLibraryRawExpiryAndPublicationGuards(t *testing.T) {
	for _, mode := range []string{"expires", "generation", "logout"} {
		h, m, c, csrf := librarySetup(t)
		capture := &fakeRawCapture{}
		capture.enabled.Store(true)
		m.factories.LibraryRaw = capture
		reads := 0
		m.factories.Library = func(*registration.Credentials) (LibraryReader, error) {
			if mode == "expires" {
				capture.enabled.Store(false)
			}
			return libraryFunc(func(ctx context.Context) (*nativekindle.LibraryResult, error) {
				reads++
				if ctx.Value(rawConsentTestKey{}) != true {
					t.Error("consent lost")
				}
				if mode == "generation" {
					m.mu.Lock()
					m.nativeGeneration++
					m.mu.Unlock()
				}
				if mode == "logout" {
					request(h, "DELETE", "/api/session", "", c, csrf, nil)
				}
				return libraryResult(), nil
			}), nil
		}
		w := request(h, "POST", libraryPath, `{"debug_raw":true}`, c, csrf, nil)
		want := 409
		if mode == "logout" {
			want = 401
		}
		if w.Code != want || strings.Contains(w.Body.String(), "diagnostic_") || strings.Contains(w.Body.String(), "books") || (mode == "expires" && reads != 0) {
			t.Fatal("expired/stale raw result published", mode, w.Code, w.Body)
		}
	}
}

func TestLibraryRawConsentDoesNotCrossOIDCUsers(t *testing.T) {
	h, p, tenants := oidcFixture(t)
	alice, csrf := completeOIDC(t, h, p, nil)
	p.Mutate(func(c map[string]any) { c["sub"] = "bob" })
	bob, bcsrf := completeOIDC(t, h, p, nil)
	capture := &fakeRawCapture{}
	capture.enabled.Store(true)
	for _, name := range []string{"alice", "bob"} {
		m, _, _ := testManager(t, nil)
		m.creds.Native = &registration.Credentials{RefreshToken: name}
		m.factories.LibraryRaw = capture
		name := name
		m.factories.Library = func(c *registration.Credentials) (LibraryReader, error) {
			if c.RefreshToken != name {
				t.Error("cross-user snapshot")
			}
			return libraryFunc(func(ctx context.Context) (*nativekindle.LibraryResult, error) {
				if (ctx.Value(rawConsentTestKey{}) == true) != (name == "alice") {
					t.Error("raw consent crossed users")
				}
				return libraryResult(), nil
			}), nil
		}
		tenants[name].manager = m
	}
	for _, v := range []struct {
		cookie     *http.Cookie
		csrf, body string
	}{{alice, csrf, `{"debug_raw":true}`}, {bob, bcsrf, `{}`}} {
		if w := oidcRequest(h, "POST", libraryPath, v.body, []*http.Cookie{v.cookie}, v.csrf, nil); w.Code != 200 {
			t.Fatal(w.Code, w.Body)
		}
	}
	if capture.calls.Load() != 1 {
		t.Fatal("process opt-in became global consent")
	}
}
