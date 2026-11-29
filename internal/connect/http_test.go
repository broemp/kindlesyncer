package connect

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"kindlesyncer/internal/amazon"
	"kindlesyncer/internal/config"
	"kindlesyncer/internal/kosync"
	"kindlesyncer/internal/registration"
)

func request(h http.Handler, method, path, body string, cookie *http.Cookie, csrf string, headers map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	if cookie != nil {
		r.AddCookie(cookie)
	}
	if csrf != "" {
		r.Header.Set("X-CSRF-Token", csrf)
	}
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}
func login(t *testing.T, h http.Handler) (*http.Cookie, string) {
	t.Helper()
	w := request(h, "POST", "/api/login", `{"token":"admin-secret"}`, nil, "", nil)
	if w.Code != 200 {
		t.Fatalf("login: %d %s", w.Code, w.Body)
	}
	var b struct {
		CSRF string `json:"csrf_token"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &b); err != nil || b.CSRF == "" {
		t.Fatal("csrf missing", err)
	}
	cookies := w.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatal("cookie missing")
	}
	return cookies[0], b.CSRF
}
func testHandler(t *testing.T) (*Handler, *Manager, *fakeAmazon, *fakeKosync) {
	t.Helper()
	m, a, k := testManager(t, nil)
	h, err := NewHandler("admin-secret", m, HTTPOptions{Data: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { send(w, 200, map[string]bool{"private": true}) }), Static: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("static login")) })})
	if err != nil {
		t.Fatal(err)
	}
	return h, m, a, k
}
func TestSessionAuthenticationCSRFAndOrigins(t *testing.T) {
	h, _, _, _ := testHandler(t)
	for _, path := range []string{"/api/session", "/api/status", "/api/books", "/api/connections"} {
		w := request(h, "GET", path, "", nil, "", nil)
		if w.Code != 401 || strings.Contains(w.Body.String(), "csrf_token") {
			t.Fatal(path, w.Code, w.Body)
		}
	}
	for _, path := range []string{"/", "/assets/app.js", "/assets/app.css", "/health"} {
		if w := request(h, "GET", path, "", nil, "", nil); w.Code != 200 {
			t.Fatal(path, w.Code)
		}
	}
	cookie, csrf := login(t, h)
	if !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode || cookie.MaxAge <= 0 || cookie.Path != "/" || cookie.Secure {
		t.Fatal("unsafe session cookie")
	}
	if w := request(h, "GET", "/api/session", "", cookie, "", nil); w.Code != 200 || !strings.Contains(w.Body.String(), csrf) {
		t.Fatal(w.Code, w.Body)
	}
	for _, path := range []string{"/api/status", "/api/books", "/api/connections"} {
		if w := request(h, "GET", path, "", cookie, "", nil); w.Code != 200 {
			t.Fatal(path, w.Code)
		}
	}
	body := `{"cookie":"private-cookie","device_session_token":"private-token"}`
	for _, tc := range []struct {
		csrf    string
		headers map[string]string
	}{
		{"", nil}, {"bad-csrf", nil}, {csrf, map[string]string{"Origin": "https://evil.example"}}, {csrf, map[string]string{"Origin": "null"}}, {csrf, map[string]string{"Sec-Fetch-Site": "cross-site"}}, {csrf, map[string]string{"Sec-Fetch-Site": "same-site"}},
	} {
		w := request(h, "PUT", "/api/connections/amazon", body, cookie, tc.csrf, tc.headers)
		if w.Code != 403 {
			t.Fatal(w.Code, w.Body)
		}
	}
	if w := request(h, "PUT", "/api/connections/amazon", body, cookie, csrf, map[string]string{"Origin": "http://example.com", "Sec-Fetch-Site": "same-origin"}); w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	// Explicit bearer clients remain supported without browser CSRF. Invalid
	// Authorization must never silently downgrade to a valid ambient cookie.
	if w := request(h, "PUT", "/api/connections/amazon", body, nil, "", map[string]string{"Authorization": "Bearer admin-secret", "Origin": "https://other.example"}); w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	if w := request(h, "GET", "/api/status", "", cookie, "", map[string]string{"Authorization": "Bearer wrong"}); w.Code != 401 {
		t.Fatal(w.Code)
	}
	if w := request(h, "DELETE", "/api/session", "", cookie, "", nil); w.Code != 403 {
		t.Fatal(w.Code)
	}
	w := request(h, "DELETE", "/api/session", "", cookie, csrf, nil)
	if w.Code != 200 || w.Result().Cookies()[0].MaxAge != -1 {
		t.Fatal(w.Code, w.Body)
	}
	if w := request(h, "GET", "/api/session", "", cookie, "", nil); w.Code != 401 {
		t.Fatal("logout did not revoke", w.Code)
	}
}
func TestSessionExpiryTLSRateLimitAndCapacity(t *testing.T) {
	now := time.Unix(1000, 0)
	h, _, _, _ := testHandler(t)
	h.options.Clock = func() time.Time { return now }
	cookie, _ := login(t, h)
	now = now.Add(sessionLife)
	if w := request(h, "GET", "/api/session", "", cookie, "", nil); w.Code != 401 {
		t.Fatal("expired session accepted")
	}
	w := request(h, "POST", "https://example.com/api/login", `{"token":"admin-secret"}`, nil, "", nil)
	// Absolute-form requests are deliberately rejected. TLS cookie uses an
	// origin-form request target, as a real TLS HTTP server would see.
	if w.Code != 404 {
		t.Fatal("absolute request target accepted")
	}
	r := httptest.NewRequest("POST", "https://example.com/api/login", strings.NewReader(`{"token":"admin-secret"}`))
	r.RequestURI = "/api/login"
	r.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 200 || !w.Result().Cookies()[0].Secure {
		t.Fatal("TLS session not Secure", w.Code)
	}
	now = now.Add(time.Minute)
	for i := 0; i < 10; i++ {
		w = request(h, "POST", "/api/login", `{"token":"wrong-secret"}`, nil, "", nil)
		if w.Code != 401 {
			t.Fatal(i, w.Code)
		}
	}
	for i := 0; i < 20; i++ {
		w = request(h, "POST", "/api/login", `{"token":"admin-secret"}`, nil, "", nil)
		if w.Code != 429 {
			t.Fatal("unbounded login", w.Code)
		}
	}
	if h.attempts != 11 {
		t.Fatal("rate state unbounded")
	}
	now = now.Add(time.Minute)
	login(t, h)
	// Session memory is globally bounded, independent of client IP headers.
	h.mu.Lock()
	for len(h.sessions) < 128 {
		id, _ := randomToken()
		h.sessions[id] = session{"csrf", now.Add(time.Hour)}
	}
	h.mu.Unlock()
	w = request(h, "POST", "/api/login", `{"token":"admin-secret"}`, nil, "", nil)
	if w.Code != 503 || len(h.sessions) != 128 {
		t.Fatal("session capacity unbounded", w.Code)
	}
}
func TestHTTPBoundsPathsHeadersAndNoSecretExposure(t *testing.T) {
	h, m, a, k := testHandler(t)
	cookie, csrf := login(t, h)
	for _, path := range []string{"/api/status?x=1", "/api/status?", "/api/%73tatus", "//api/status", "/api/connections/amazon/", "/api/../api/status", "/unknown"} {
		w := request(h, "GET", path, "", cookie, "", nil)
		if w.Code != 404 {
			t.Fatal(path, w.Code)
		}
	}
	if w := request(h, "POST", "/api/status", `{}`, cookie, csrf, nil); w.Code != 405 {
		t.Fatal(w.Code)
	}
	for _, body := range []string{`{"token":"wrong","extra":true}`, `{"token":"admin-secret"} {}`, `{`} {
		w := request(h, "POST", "/api/login", body, nil, "", nil)
		if w.Code != 400 {
			t.Fatal(body, w.Code)
		}
	}
	if w := request(h, "POST", "/api/login", `{"token":"admin-secret"}`, nil, "", map[string]string{"Content-Type": "text/plain"}); w.Code != 415 {
		t.Fatal(w.Code)
	}
	large := `{"cookie":"` + strings.Repeat("s", maxBody) + `","device_session_token":"secret"}`
	if w := request(h, "PUT", "/api/connections/amazon", large, cookie, csrf, nil); w.Code != 413 {
		t.Fatal("oversize accepted", w.Code)
	}
	r := httptest.NewRequest("DELETE", "/api/connections/amazon", strings.NewReader(strings.Repeat("s", maxBody+1)))
	r.ContentLength = -1
	r.AddCookie(cookie)
	r.Header.Set("X-CSRF-Token", csrf)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 413 {
		t.Fatal("streamed delete unbounded", w.Code)
	}
	r = httptest.NewRequest("PUT", "/api/connections/amazon", strings.NewReader(large))
	r.ContentLength = -1
	r.AddCookie(cookie)
	r.Header.Set("X-CSRF-Token", csrf)
	r.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 413 {
		t.Fatal("streamed JSON unbounded", w.Code)
	}
	if w := request(h, "PUT", "/api/connections/amazon", `{"password":"amazon-password"}`, cookie, csrf, nil); w.Code != 400 {
		t.Fatal("amazon password accepted", w.Code)
	}
	w = request(h, "PUT", "/api/connections/amazon", `{"cookie":"secret-cookie","device_session_token":"secret-token"}`, cookie, csrf, nil)
	if w.Code != 200 || m.Status().Amazon.State != "configured" {
		t.Fatal(w.Code, w.Body)
	}
	a.err = errors.New("provider raw secret-cookie secret-token")
	w = request(h, "POST", "/api/connections/amazon/test", `{"asin":"B000000000"}`, cookie, csrf, nil)
	if w.Code != 200 || m.Status().Amazon.State != "configured" {
		t.Fatal(w.Code, w.Body)
	}
	if w := request(h, "POST", "/api/connections/amazon/test", `{"asin":"bad"}`, cookie, csrf, nil); w.Code != 400 {
		t.Fatal(w.Code)
	}
	for _, url := range []string{"http://example.org", "https://user:pass@example.org", "https://example.org?x=1"} {
		body, _ := json.Marshal(map[string]string{"url": url, "username": "user", "password": "secret-password"})
		if w := request(h, "PUT", "/api/connections/kosync", string(body), cookie, csrf, nil); w.Code != 400 {
			t.Fatal(url, w.Code)
		}
	}
	w = request(h, "PUT", "/api/connections/kosync", `{"url":"https://example.org","username":"secret-user","password":"secret-password"}`, cookie, csrf, nil)
	if w.Code != 200 || m.creds.Kosync.Key != kosync.PasswordKey("secret-password") {
		t.Fatal("password not transformed", w.Code)
	}
	w = request(h, "POST", "/api/connections/kosync/test", `{}`, cookie, csrf, nil)
	if w.Code != 200 || k.authCalls != 1 {
		t.Fatal("test did not verify auth")
	}
	a.err = amazon.ErrChallenge
	w = request(h, "POST", "/api/connections/amazon/test", `{"asin":"B000000000"}`, cookie, csrf, nil)
	if w.Code != 200 || m.Status().Amazon.State != "challenge" {
		t.Fatal(w.Code, w.Body)
	}
	w = request(h, "GET", "/api/connections", "", cookie, "", nil)
	for _, secret := range []string{"secret-cookie", "secret-token", "secret-user", "secret-password", kosync.PasswordKey("secret-password"), "admin-secret"} {
		if strings.Contains(w.Body.String(), secret) {
			t.Fatal("secret response leak")
		}
	}
	for _, header := range []string{"Content-Security-Policy", "X-Frame-Options", "X-Content-Type-Options", "Referrer-Policy"} {
		if w.Header().Get(header) == "" {
			t.Fatal(header, "missing")
		}
	}
	if w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("CORS enabled")
	}
}
func TestMissingKeyLegacyAndMutations(t *testing.T) {
	v, err := NewVault(t.TempDir()+"/credentials", "")
	if err != nil {
		t.Fatal(err)
	}
	a := &fakeAmazon{}
	m, err := NewManager(v, config.Credentials{AmazonCookie: "cookie", AmazonToken: "token"}, Factories{Amazon: func(config.Credentials) (AmazonReader, error) { return a, nil }})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = m.ReadAmazon(context.Background(), "B000000000"); err != nil {
		t.Fatal("legacy environment read failed", err)
	}
	h, err := NewHandler("admin-secret", m, HTTPOptions{})
	if err != nil {
		t.Fatal(err)
	}
	cookie, csrf := login(t, h)
	for _, tc := range []struct{ method, path, body string }{{"PUT", "/api/connections/amazon", `{"cookie":"cookie","device_session_token":"token"}`}, {"DELETE", "/api/connections/amazon", ""}, {"POST", "/api/amazon/registration/start", `{"confirm_device_registration":true}`}} {
		w := request(h, tc.method, tc.path, tc.body, cookie, csrf, nil)
		if w.Code != 503 || !strings.Contains(w.Body.String(), "master key") {
			t.Fatal(tc, w.Code, w.Body)
		}
	}
	if m.Status().Amazon.State != "connected" {
		t.Fatal("failed mutation changed state")
	}
}

type fakeRegistration struct {
	calls    int
	err      error
	complete func(context.Context) (*registration.Credentials, error)
}

func (f *fakeRegistration) BeginForMarketplace(value string) (*registration.Transaction, string, error) {
	return registration.New(nil).BeginForMarketplace(value)
}
func (f *fakeRegistration) Complete(ctx context.Context, tx *registration.Transaction, _ string) (*registration.Credentials, error) {
	f.calls++
	if f.complete != nil {
		return f.complete(ctx)
	}
	if f.err != nil {
		return nil, f.err
	}
	return &registration.Credentials{ADPToken: "native-secret-adp", DevicePrivateKey: "native-secret-private-key", AccessToken: "native-secret-access", RefreshToken: "native-secret-refresh", DeviceSerial: "native-secret-serial", Marketplace: tx.Marketplace()}, nil
}
func startRegistration(t *testing.T, h http.Handler, cookie *http.Cookie, csrf string) string {
	t.Helper()
	w := request(h, "POST", "/api/amazon/registration/start", `{"confirm_device_registration":true}`, cookie, csrf, nil)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	var b struct {
		ID      string `json:"transaction_id"`
		URL     string `json:"login_url"`
		Expires int    `json:"expires_in"`
	}
	if json.Unmarshal(w.Body.Bytes(), &b) != nil || b.ID == "" || b.Expires != 600 || !strings.HasPrefix(b.URL, "https://www.amazon.com/") {
		t.Fatal(w.Body)
	}
	return b.ID
}
func TestRegistrationSessionExpiryReplayAndEncryptedPersistence(t *testing.T) {
	h, m, _, _ := testHandler(t)
	now := time.Unix(1000, 0)
	h.options.Clock = func() time.Time { return now }
	f := &fakeRegistration{}
	h.options.Registration = f
	c1, csrf1 := login(t, h)
	c2, csrf2 := login(t, h)
	if w := request(h, "POST", "/api/amazon/registration/start", `{"confirm_device_registration":true}`, nil, "", map[string]string{"Authorization": "Bearer admin-secret"}); w.Code != 401 {
		t.Fatal("bearer registration allowed", w.Code)
	}
	if w := request(h, "POST", "/api/amazon/registration/start", `{"confirm_device_registration":false}`, c1, csrf1, nil); w.Code != 400 {
		t.Fatal("missing consent")
	}
	id := startRegistration(t, h, c1, csrf1)
	body := `{"transaction_id":"` + id + `","landing_url":"https://www.amazon.com/ap/maplanding?openid.oa2.authorization_code=secret-code"}`
	if w := request(h, "POST", "/api/amazon/registration/complete", body, c2, csrf2, nil); w.Code != 400 || f.calls != 0 {
		t.Fatal("cross-session exchange")
	}
	w := request(h, "POST", "/api/amazon/registration/complete", body, c1, csrf1, nil)
	if w.Code != 200 || m.Status().Registration.State != "registered_unverified" || m.Status().Amazon.State != "not_configured" {
		t.Fatal(w.Code, w.Body)
	}
	if w := request(h, "POST", "/api/amazon/registration/complete", body, c1, csrf1, nil); w.Code != 400 || f.calls != 1 {
		t.Fatal("registration replay")
	}
	disk, _ := os.ReadFile(m.vault.path)
	status := request(h, "GET", "/api/connections", "", c1, "", nil)
	for _, secret := range []string{"native-secret-adp", "native-secret-private-key", "native-secret-access", "native-secret-refresh", "native-secret-serial", "secret-code"} {
		if strings.Contains(string(disk), secret) || strings.Contains(status.Body.String(), secret) || strings.Contains(w.Body.String(), secret) {
			t.Fatal("native secret leak")
		}
	}
	restarted, err := NewManager(m.vault, config.Credentials{}, m.factories)
	if err != nil || restarted.Status().Registration.State != "registered_unverified" {
		t.Fatal("native restart", err)
	}
	id = startRegistration(t, h, c1, csrf1)
	now = now.Add(10 * time.Minute)
	body = `{"transaction_id":"` + id + `","landing_url":"secret"}`
	if w := request(h, "POST", "/api/amazon/registration/complete", body, c1, csrf1, nil); w.Code != 400 || f.calls != 1 {
		t.Fatal("expired transaction")
	}
	id = startRegistration(t, h, c1, csrf1)
	f.err = errors.New("secret-code raw private response")
	body = `{"transaction_id":"` + id + `","landing_url":"secret"}`
	w = request(h, "POST", "/api/amazon/registration/complete", body, c1, csrf1, nil)
	if w.Code != 502 || strings.Contains(w.Body.String(), "secret-code") {
		t.Fatal(w.Code, w.Body)
	}
	if w := request(h, "POST", "/api/amazon/registration/complete", body, c1, csrf1, nil); w.Code != 400 || f.calls != 2 {
		t.Fatal("failed exchange replayed")
	}
	id = startRegistration(t, h, c1, csrf1)
	if w := request(h, "DELETE", "/api/session", "", c1, csrf1, nil); w.Code != 200 {
		t.Fatal(w.Code)
	}
	if _, ok := h.transactions[id]; ok {
		t.Fatal("logout retained transaction")
	}
	w = request(h, "DELETE", "/api/amazon/registration", "", c2, csrf2, nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Amazon account device management") || m.Status().Registration.State != "not_registered" {
		t.Fatal(w.Code, w.Body)
	}
}
func TestRegistrationLogoutDuringExchangeDiscardsSecrets(t *testing.T) {
	h, m, _, _ := testHandler(t)
	entered, release := make(chan struct{}), make(chan struct{})
	h.options.Registration = &fakeRegistration{complete: func(ctx context.Context) (*registration.Credentials, error) {
		if _, ok := ctx.Deadline(); !ok {
			t.Error("missing registration deadline")
		}
		close(entered)
		<-release
		return &registration.Credentials{ADPToken: "secret", DevicePrivateKey: "secret", DeviceSerial: "secret"}, nil
	}}
	cookie, csrf := login(t, h)
	id := startRegistration(t, h, cookie, csrf)
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		done <- request(h, "POST", "/api/amazon/registration/complete", `{"transaction_id":"`+id+`","landing_url":"secret"}`, cookie, csrf, nil)
	}()
	<-entered
	if w := request(h, "DELETE", "/api/session", "", cookie, csrf, nil); w.Code != 200 {
		t.Fatal(w.Code)
	}
	close(release)
	w := <-done
	if w.Code != 400 || m.Status().Registration.State != "not_registered" {
		t.Fatal("exchange survived logout", w.Code, w.Body)
	}
}
