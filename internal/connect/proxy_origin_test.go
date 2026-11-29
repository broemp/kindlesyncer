package connect

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestProxyOrigin(t *testing.T) {
	h, err := NewHandler("token", nil, HTTPOptions{PublicOrigin: "https://example.test"})
	if err != nil {
		t.Fatal(err)
	}
	request := func(handler http.Handler, method, path, host, origin, site string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://backend"+path, strings.NewReader(`{"token":"token"}`))
		r.Host = host
		r.RequestURI = path
		r.Header.Set("Content-Type", "application/json")
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if site != "" {
			r.Header.Set("Sec-Fetch-Site", site)
		}
		r.Header.Set("X-Forwarded-Proto", "https")
		r.Header.Set("X-Forwarded-Host", "example.test")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	for _, tc := range []struct {
		host, origin, site string
		code               int
	}{
		{"example.test", "https://example.test", "same-origin", 200}, {"example.test", "", "", 200}, {"evil.test", "https://example.test", "", 403}, {"example.test", "https://evil.test", "", 403}, {"example.test", "http://example.test", "", 403}, {"example.test", "https://example.test", "cross-site", 403},
	} {
		w := request(h, "POST", "/api/login", tc.host, tc.origin, tc.site)
		if w.Code != tc.code {
			t.Fatalf("%+v: %d", tc, w.Code)
		}
	}
	w := request(h, "POST", "/api/login", "example.test", "https://example.test", "")
	cookie := w.Result().Cookies()[0]
	if !cookie.Secure || !cookie.HttpOnly {
		t.Fatal(cookie)
	}
	var body map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ host, origin, csrf string }{
		{"evil.test", "https://example.test", body["csrf_token"]},
		{"example.test", "https://evil.test", body["csrf_token"]},
		{"example.test", "https://example.test", "wrong"},
	} {
		r := httptest.NewRequest("DELETE", "/api/session", nil)
		r.Host = tc.host
		r.Header.Set("Origin", tc.origin)
		r.Header.Set("X-CSRF-Token", tc.csrf)
		r.AddCookie(cookie)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 403 {
			t.Fatalf("mutation %+v: %d", tc, w.Code)
		}
	}
	r := httptest.NewRequest("DELETE", "http://backend/api/session", nil)
	r.Host = "example.test"
	r.RequestURI = "/api/session"
	r.Header.Set("Origin", "https://example.test")
	r.Header.Set("X-CSRF-Token", body["csrf_token"])
	r.AddCookie(cookie)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 200 || !w.Result().Cookies()[0].Secure || w.Result().Cookies()[0].MaxAge >= 0 {
		t.Fatalf("logout: %d %v", w.Code, w.Result().Cookies())
	}
	legacy, err := NewHandler("token", nil, HTTPOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if w = request(legacy, "POST", "/api/login", "example.test", "https://example.test", ""); w.Code != 403 {
		t.Fatalf("spoof accepted: %d", w.Code)
	}
	if w = request(h, "GET", "/health", "127.0.0.1:8765", "", ""); w.Code != 200 {
		t.Fatal(w.Code)
	}
	if _, err = NewHandler("token", nil, HTTPOptions{PublicOrigin: "http://bad"}); err == nil {
		t.Fatal("invalid origin accepted")
	}
}
