package webui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHandler(t *testing.T) {
	for _, tc := range []struct {
		path        string
		status      int
		contentType string
	}{
		{"/", 200, "text/html"}, {"/assets/app.css", 200, "text/css"}, {"/assets/app.js", 200, "text/javascript"},
		{"/missing", 404, ""}, {"/assets/", 404, ""}, {"/assets/../index.html", 404, ""}, {"/assets/%2e%2e/index.html", 404, ""}, {"/assets/app.css?x=1", 404, ""},
	} {
		t.Run(tc.path, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			w := httptest.NewRecorder()
			Handler().ServeHTTP(w, req)
			if w.Code != tc.status {
				t.Fatalf("status = %d, want %d", w.Code, tc.status)
			}
			if tc.contentType != "" && (!strings.HasPrefix(w.Header().Get("Content-Type"), tc.contentType) || w.Body.Len() == 0) {
				t.Fatalf("invalid content type or empty body: %q", w.Header().Get("Content-Type"))
			}
		})
	}
}

// Verify the served embed is the new UI, not just a nonempty static asset.
func TestAuthAndMappingsEmbedded(t *testing.T) {
	for path, fragments := range map[string][]string{
		"/":               {`id="login-form" hidden`, `id="sso-login" type="button" hidden`, `id="identity-subject"`, `id="mapping-form"`, `id="mapping-save"`, `id="mappings-current"`, `id="registration-consent" type="checkbox" required`, `id="native-probe-form"`, `id="native-asin"`, `Read native progress (experimental)`, `id="native-location"`, `not a percentage or KOReader position`, `id="native-library-load"`, `id="native-book"`, `id="native-library-books"`, `on the server`, `not your complete library`, `id="nav-settings"`, `id="diagnostics"`},
		"/assets/app.js":  {`"/api/auth"`, `data.login_path === "/auth/oidc/login"`, `class StaleRequest`, `function boundary()`, `function syncSession()`, `"/api/mappings"`, `mappingUncertain = true`, `init.headers["X-CSRF-Token"] = token`, `init.headers.Origin = window.location.origin`, `"/api/connections/registration/progress"`, `n === nativeGeneration`, `function clearNativeProbe(`, `"/api/connections/registration/library"`, `data.complete !== false`, `confirmedNativeMappings`, `option.disabled = !supported`},
		"/assets/app.css": {`.settings-panel`, `.mapping-row`, `overflow-wrap: anywhere`, `:focus-visible`},
	} {
		w := httptest.NewRecorder()
		Handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != http.StatusOK {
			t.Fatalf("%s status: %d", path, w.Code)
		}
		for _, fragment := range fragments {
			if !strings.Contains(w.Body.String(), fragment) {
				t.Errorf("%s missing embedded UI contract %q", path, fragment)
			}
		}
	}
}

func TestMethods(t *testing.T) {
	for _, method := range []string{http.MethodHead, http.MethodPost} {
		w := httptest.NewRecorder()
		Handler().ServeHTTP(w, httptest.NewRequest(method, "/", nil))
		if method == http.MethodHead && (w.Code != 200 || w.Body.Len() != 0) {
			t.Fatalf("HEAD: %d, %q", w.Code, w.Body.String())
		}
		if method == http.MethodPost && w.Code != 405 {
			t.Fatalf("POST: %d", w.Code)
		}
	}
}
