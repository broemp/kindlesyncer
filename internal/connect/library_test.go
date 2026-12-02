package connect

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"kindlesyncer/internal/config"
	"kindlesyncer/internal/nativekindle"
	"kindlesyncer/internal/registration"
)

const libraryPath = "/api/connections/registration/library"

type libraryFunc func(context.Context) (*nativekindle.LibraryResult, error)

func (f libraryFunc) ReadLibrary(c context.Context) (*nativekindle.LibraryResult, error) { return f(c) }
func libraryResult() *nativekindle.LibraryResult {
	return &nativekindle.LibraryResult{Source: "amazon_website", Experimental: true, Complete: false, Books: []nativekindle.LibraryBook{}, ObservedAt: "2026-01-01T00:00:00Z"}
}
func librarySetup(t *testing.T) (*Handler, *Manager, *http.Cookie, string) {
	t.Helper()
	h, m, _, _ := testHandler(t)
	c, csrf := login(t, h)
	m.mu.Lock()
	m.creds.Native = &registration.Credentials{RefreshToken: "synthetic-refresh"}
	m.mu.Unlock()
	return h, m, c, csrf
}
func TestLibraryHTTPContract(t *testing.T) {
	h, m, c, csrf := librarySetup(t)
	calls := 0
	m.factories.Library = func(c *registration.Credentials) (LibraryReader, error) {
		calls++
		if c.RefreshToken != "synthetic-refresh" {
			t.Fatal("wrong snapshot")
		}
		return libraryFunc(func(context.Context) (*nativekindle.LibraryResult, error) { return libraryResult(), nil }), nil
	}
	for _, b := range []string{"", `null`, `[]`, `{"x":1}`, `{"x":1,"x":2}`, `{} {}`, `{"tenant":"x"}`, `{"source":"x"}`, strings.Repeat(" ", maxBody) + "{}"} {
		if w := request(h, "POST", libraryPath, b, c, csrf, nil); w.Code != 400 {
			t.Fatalf("body %q code %d", b[:min(len(b), 30)], w.Code)
		}
	}
	if w := request(h, "POST", libraryPath, `{}`, nil, "", nil); w.Code != 401 {
		t.Fatal(w.Code)
	}
	if w := request(h, "POST", libraryPath, `{}`, c, "", nil); w.Code != 403 {
		t.Fatal(w.Code)
	}
	if w := request(h, "POST", libraryPath, `{}`, c, csrf, map[string]string{"Origin": "https://evil.example"}); w.Code != 403 {
		t.Fatal(w.Code)
	}
	if w := request(h, "POST", libraryPath, `{}`, nil, "", map[string]string{"Authorization": "Bearer admin-secret"}); w.Code != 401 {
		t.Fatal(w.Code)
	}
	m.Status()
	m.Poll(context.Background(), config.BookMapping{})
	request(h, "GET", "/api/connections", "", c, "", nil)
	if calls != 0 {
		t.Fatal("automatic call")
	}
	w := request(h, "POST", libraryPath, `{}`, c, csrf, nil)
	var result map[string]any
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || result["source"] != "amazon_website" || result["experimental"] != true || result["complete"] != false || len(result) != 5 {
		t.Fatal(w.Code, w.Body)
	}
	if books, ok := result["books"].([]any); !ok || len(books) != 0 {
		t.Fatal(w.Body)
	}
	if strings.Contains(w.Body.String(), "synthetic-refresh") {
		t.Fatal("credential leak")
	}
	if w = request(h, "POST", libraryPath, `{}`, c, csrf, nil); w.Code != 429 {
		t.Fatal(w.Code)
	}
}
func TestLibraryDiagnosticStage(t *testing.T) {
	for _, tc := range []struct {
		stage         nativekindle.LibraryStage
		factory, want bool
	}{
		{nativekindle.LibraryStageCatalogSchema, false, true}, {"secret-marker", false, false}, {nativekindle.LibraryStageCSRFPage, true, false},
	} {
		h, m, c, csrf := librarySetup(t)
		e := &nativekindle.LibraryError{Code: nativekindle.LibraryUnsupportedResponse, DiagnosticStage: tc.stage}
		m.factories.Library = func(*registration.Credentials) (LibraryReader, error) {
			if tc.factory {
				return nil, e
			}
			return libraryFunc(func(context.Context) (*nativekindle.LibraryResult, error) { return nil, e }), nil
		}
		w := request(h, "POST", libraryPath, `{}`, c, csrf, nil)
		var body map[string]string
		if w.Code != 502 || json.Unmarshal(w.Body.Bytes(), &body) != nil || body["code"] != "native_library_unsupported_response" || body["error"] != "Library read failed." || (body["diagnostic_stage"] != "") != tc.want || strings.Contains(w.Body.String(), "secret-marker") {
			t.Fatal(w.Code, w.Body)
		}
	}
}

func TestLibraryDiagnosticReason(t *testing.T) {
	reasons := []nativekindle.LibraryReason{
		nativekindle.LibraryReasonInvalidJSONObject, nativekindle.LibraryReasonInvalidSuccess, nativekindle.LibraryReasonSuccessFalse,
		nativekindle.LibraryReasonMissingItems, nativekindle.LibraryReasonAmbiguousItems,
		nativekindle.LibraryReasonInvalidWrapper, nativekindle.LibraryReasonInvalidItems,
		nativekindle.LibraryReasonItemsLimit, nativekindle.LibraryReasonInvalidItem,
		nativekindle.LibraryReasonInvalidASIN, nativekindle.LibraryReasonDuplicateASIN, nativekindle.LibraryReasonInvalidTitle,
	}
	for _, reason := range append(reasons, "secret-marker", "missing_items_extra", "") {
		h, m, c, csrf := librarySetup(t)
		m.factories.Library = func(*registration.Credentials) (LibraryReader, error) {
			return libraryFunc(func(context.Context) (*nativekindle.LibraryResult, error) {
				return nil, &nativekindle.LibraryError{Code: nativekindle.LibraryUnsupportedResponse, DiagnosticStage: nativekindle.LibraryStageCatalogSchema, DiagnosticReason: reason}
			}), nil
		}
		w := request(h, "POST", libraryPath, `{}`, c, csrf, nil)
		var body map[string]string
		wantKeys := 3
		if reason.Valid() {
			wantKeys = 4
		}
		if w.Code != 502 || json.Unmarshal(w.Body.Bytes(), &body) != nil || len(body) != wantKeys || body["code"] != "native_library_unsupported_response" || body["error"] != "Library read failed." || body["diagnostic_stage"] != "catalog_schema" || (body["diagnostic_reason"] != "") != reason.Valid() || strings.Contains(w.Body.String(), "secret-marker") {
			t.Fatal(w.Code, w.Body)
		}
		if reason.Valid() && body["diagnostic_reason"] != string(reason) {
			t.Fatal("wrong reason")
		}
	}
	for _, tc := range []struct {
		code    nativekindle.LibraryCode
		stage   nativekindle.LibraryStage
		factory bool
		status  int
	}{
		{nativekindle.LibraryUnsupportedResponse, nativekindle.LibraryStageCatalogSchema, true, 502},
		{nativekindle.LibraryUnsupportedResponse, nativekindle.LibraryStageCookieSchema, false, 502},
		{nativekindle.LibraryUnsupportedResponse, "secret-marker", false, 502},
		{nativekindle.LibraryInvalidCredentials, nativekindle.LibraryStageCatalogSchema, false, 502},
		{nativekindle.LibraryMissingRefreshToken, nativekindle.LibraryStageCatalogSchema, false, 409},
		{nativekindle.LibraryUnauthorized, nativekindle.LibraryStageCatalogSchema, false, 502},
		{"unknown", nativekindle.LibraryStageCatalogSchema, false, 502},
		{nativekindle.LibraryUnsupportedResponse, "", false, 502},
	} {
		h, m, c, csrf := librarySetup(t)
		e := &nativekindle.LibraryError{Code: tc.code, DiagnosticStage: tc.stage, DiagnosticReason: nativekindle.LibraryReasonMissingItems}
		m.factories.Library = func(*registration.Credentials) (LibraryReader, error) {
			if tc.factory {
				return nil, e
			}
			return libraryFunc(func(context.Context) (*nativekindle.LibraryResult, error) { return nil, e }), nil
		}
		w := request(h, "POST", libraryPath, `{}`, c, csrf, nil)
		if w.Code != tc.status || strings.Contains(w.Body.String(), "diagnostic_reason") || strings.Contains(w.Body.String(), "secret-marker") || (tc.factory && strings.Contains(w.Body.String(), "diagnostic_stage")) {
			t.Fatal(w.Code, w.Body)
		}
		if !tc.stage.Valid() || tc.factory || tc.code == "unknown" || tc.code == nativekindle.LibraryMissingRefreshToken {
			var body map[string]string
			if json.Unmarshal(w.Body.Bytes(), &body) != nil || len(body) != 2 {
				t.Fatal("non-diagnostic error shape changed")
			}
		}
	}
}

func TestLibrarySessionErrorOmitsReason(t *testing.T) {
	h, m, c, csrf := librarySetup(t)
	m.factories.Library = func(*registration.Credentials) (LibraryReader, error) {
		return libraryFunc(func(context.Context) (*nativekindle.LibraryResult, error) {
			if w := request(h, "DELETE", "/api/session", "", c, csrf, nil); w.Code != 200 {
				t.Fatal("logout failed")
			}
			return nil, &nativekindle.LibraryError{Code: nativekindle.LibraryUnsupportedResponse, DiagnosticStage: nativekindle.LibraryStageCatalogSchema, DiagnosticReason: nativekindle.LibraryReasonMissingItems}
		}), nil
	}
	w := request(h, "POST", libraryPath, `{}`, c, csrf, nil)
	if w.Code != 401 || strings.Contains(w.Body.String(), "diagnostic_") {
		t.Fatal(w.Code, w.Body)
	}
}

func TestLibraryStaleErrorOmitsStage(t *testing.T) {
	h, m, c, csrf := librarySetup(t)
	m.factories.Library = func(*registration.Credentials) (LibraryReader, error) {
		return libraryFunc(func(context.Context) (*nativekindle.LibraryResult, error) {
			m.mu.Lock()
			m.nativeGeneration++
			m.mu.Unlock()
			return nil, &nativekindle.LibraryError{Code: nativekindle.LibraryUnsupportedResponse, DiagnosticStage: nativekindle.LibraryStageCatalogSchema, DiagnosticReason: nativekindle.LibraryReasonMissingItems}
		}), nil
	}
	w := request(h, "POST", libraryPath, `{}`, c, csrf, nil)
	if w.Code != 409 || !strings.Contains(w.Body.String(), `"native_library_credentials_changed"`) || strings.Contains(w.Body.String(), "diagnostic_") {
		t.Fatal(w.Code, w.Body)
	}
}

func TestLibraryErrors(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{
		{errNativeMissing, 409, "not_registered"}, {&nativekindle.LibraryError{Code: nativekindle.LibraryMissingRefreshToken}, 409, "missing_refresh_token"}, {&nativekindle.LibraryError{Code: nativekindle.LibraryUnauthorized}, 502, "unauthorized"}, {&nativekindle.LibraryError{Code: nativekindle.LibraryForbidden}, 502, "forbidden"}, {&nativekindle.LibraryError{Code: nativekindle.LibraryRateLimited}, 429, "rate_limited"}, {&nativekindle.LibraryError{Code: nativekindle.LibraryChallenge}, 502, "challenge"}, {errors.New("private synthetic"), 502, "unavailable"}} {
		t.Run(tc.code, func(t *testing.T) {
			h, m, c, csrf := librarySetup(t)
			if errors.Is(tc.err, errNativeMissing) {
				m.creds.Native = nil
			} else if e, ok := tc.err.(*nativekindle.LibraryError); ok && e.Code == nativekindle.LibraryMissingRefreshToken {
				m.creds.Native.RefreshToken = ""
			} else {
				m.factories.Library = func(*registration.Credentials) (LibraryReader, error) { return nil, tc.err }
			}
			w := request(h, "POST", libraryPath, `{}`, c, csrf, nil)
			if w.Code != tc.status || !strings.Contains(w.Body.String(), `"native_library_`+tc.code+`"`) || strings.Contains(w.Body.String(), "private synthetic") {
				t.Fatal(w.Code, w.Body)
			}
			if w = request(h, "GET", "/api/session", "", c, "", nil); w.Code != 200 {
				t.Fatal("session invalidated")
			}
		})
	}
}
func TestLibrarySharedSlotSeparateRates(t *testing.T) {
	h, m, c, csrf := librarySetup(t)
	entered, release := make(chan struct{}), make(chan struct{})
	m.factories.Library = func(*registration.Credentials) (LibraryReader, error) {
		return libraryFunc(func(context.Context) (*nativekindle.LibraryResult, error) {
			close(entered)
			<-release
			return libraryResult(), nil
		}), nil
	}
	m.factories.Native = func(*registration.Credentials) (NativeReader, error) {
		return nativeFunc(func(context.Context, string) (*nativekindle.Progress, error) {
			return &nativekindle.Progress{Location: "1"}, nil
		}), nil
	}
	done := make(chan int, 1)
	go func() { done <- request(h, "POST", libraryPath, `{}`, c, csrf, nil).Code }()
	<-entered
	if w := request(h, "POST", probePath, probeBody, c, csrf, nil); w.Code != 429 {
		t.Fatal(w.Code)
	}
	close(release)
	if <-done != 200 {
		t.Fatal("library failed")
	}
	if w := request(h, "POST", probePath, probeBody, c, csrf, nil); w.Code != 200 {
		t.Fatal("separate rate bucket", w.Code, w.Body)
	}
}
func TestLibraryPendingRevocation(t *testing.T) {
	for _, action := range []string{"save", "disconnect", "completion", "delete", "logout"} {
		t.Run(action, func(t *testing.T) {
			h, m, c, csrf := librarySetup(t)
			h.options.Registration = &fakeRegistration{}
			var id string
			if action == "completion" {
				id = startRegistration(t, h, c, csrf)
			}
			entered, release := make(chan struct{}), make(chan struct{})
			m.factories.Library = func(*registration.Credentials) (LibraryReader, error) {
				return libraryFunc(func(ctx context.Context) (*nativekindle.LibraryResult, error) {
					if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > 25*time.Second {
						t.Error("missing deadline")
					}
					close(entered)
					<-release
					return libraryResult(), nil
				}), nil
			}
			done := make(chan int, 1)
			go func() { done <- request(h, "POST", libraryPath, `{}`, c, csrf, nil).Code }()
			<-entered
			switch action {
			case "save":
				if err := m.saveNative(&registration.Credentials{ADPToken: "new", DevicePrivateKey: "key", DeviceSerial: "serial", RefreshToken: "new"}); err != nil {
					t.Fatal(err)
				}
			case "disconnect":
				if err := m.Disconnect("registration"); err != nil {
					t.Fatal(err)
				}
			case "delete":
				if w := request(h, "DELETE", "/api/amazon/registration", "", c, csrf, nil); w.Code != 200 {
					t.Fatal(w.Code)
				}
			case "completion":
				if w := request(h, "POST", "/api/amazon/registration/complete", `{"transaction_id":"`+id+`","landing_url":"x"}`, c, csrf, nil); w.Code != 200 {
					t.Fatal(w.Code, w.Body)
				}
			case "logout":
				if w := request(h, "DELETE", "/api/session", "", c, csrf, nil); w.Code != 200 {
					t.Fatal(w.Code)
				}
			}
			close(release)
			if code := <-done; code == 200 {
				t.Fatal("stale data")
			}
		})
	}
}
func TestLibraryGateCancellation(t *testing.T) {
	_, m, _, _ := librarySetup(t)
	gate := make(chan struct{}, 1)
	gate <- struct{}{}
	m.factories.Gate = gate
	calls := 0
	m.factories.Library = func(*registration.Credentials) (LibraryReader, error) { calls++; return nil, nil }
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := m.readLibrary(ctx, false); err == nil || calls != 0 {
		t.Fatal("gate cancellation", err, calls)
	}
	<-gate
}
func TestLibraryOIDCTenantIsolationAndRotation(t *testing.T) {
	h, p, tenants := oidcFixture(t)
	alice, csrf := completeOIDC(t, h, p, nil)
	p.Mutate(func(c map[string]any) { c["sub"] = "bob" })
	bob, bcsrf := completeOIDC(t, h, p, nil)
	for _, name := range []string{"alice", "bob"} {
		m, _, _ := testManager(t, nil)
		m.creds.Native = &registration.Credentials{RefreshToken: name}
		name := name
		m.factories.Library = func(c *registration.Credentials) (LibraryReader, error) {
			if c.RefreshToken != name {
				t.Error("cross-tenant credentials")
			}
			return libraryFunc(func(context.Context) (*nativekindle.LibraryResult, error) {
				v := libraryResult()
				v.Books = []nativekindle.LibraryBook{{ASIN: "B000000000", Title: name}}
				return v, nil
			}), nil
		}
		tenants[name].manager = m
	}
	for _, v := range []struct {
		c          *http.Cookie
		csrf, name string
	}{{alice, csrf, "alice"}, {bob, bcsrf, "bob"}} {
		w := oidcRequest(h, "POST", libraryPath, `{}`, []*http.Cookie{v.c}, v.csrf, nil)
		if w.Code != 200 || !strings.Contains(w.Body.String(), v.name) {
			t.Fatal(w.Code, w.Body)
		}
	}
}
