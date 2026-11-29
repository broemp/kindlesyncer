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
