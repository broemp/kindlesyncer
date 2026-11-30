package connect

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kindlesyncer/internal/config"
	"kindlesyncer/internal/testoidc"
)

func oidcRequest(h http.Handler, method, path, body string, cookies []*http.Cookie, csrf string, headers map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Host = "app.example"
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	for _, c := range cookies {
		r.AddCookie(c)
	}
	if csrf != "" {
		r.Header.Set("X-CSRF-Token", csrf)
	}
	for k, v := range headers {
		if k == "Host" {
			r.Host = v
		} else {
			r.Header.Set(k, v)
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}
func oidcFixture(t *testing.T) (*OIDCHandler, *testoidc.Provider, map[string]*Handler) {
	t.Helper()
	p := testoidc.New(t)
	secret := filepath.Join(t.TempDir(), "secret")
	if e := os.WriteFile(secret, []byte("fixture-secret\n"), 0600); e != nil {
		t.Fatal(e)
	}
	tenants := map[string]*Handler{}
	h, e := NewOIDCHandler(context.Background(), OIDCOptions{Auth: config.Auth{Mode: "oidc", Issuer: p.Server.URL, ClientID: "fixture-client", ClientSecretFile: secret}, PublicOrigin: "https://app.example", HTTPClient: p.Server.Client(), Resolve: func(pr Principal) (*Handler, error) {
		if h := tenants[pr.Subject]; h != nil {
			return h, nil
		}
		h, e := NewHandler("", nil, HTTPOptions{OIDC: true, PublicOrigin: "https://app.example", Data: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { send(w, 200, map[string]string{"owner": pr.Subject}) })})
		tenants[pr.Subject] = h
		return h, e
	}})
	if e != nil {
		t.Fatal(e)
	}
	return h, p, tenants
}
func beginOIDC(t *testing.T, h *OIDCHandler, p *testoidc.Provider, old *http.Cookie) (string, *http.Cookie) {
	t.Helper()
	var cookies []*http.Cookie
	if old != nil {
		cookies = append(cookies, old)
	}
	w := oidcRequest(h, "GET", "/auth/oidc/login", "", cookies, "", nil)
	if w.Code != 302 {
		t.Fatalf("begin %d %s", w.Code, w.Body)
	}
	flow := w.Result().Cookies()[0]
	if !flow.Secure || !flow.HttpOnly || flow.SameSite != http.SameSiteLaxMode || flow.Path != "/" {
		t.Fatal("cross-site flow cookie", flow)
	}
	auth, e := url.Parse(w.Header().Get("Location"))
	if e != nil {
		t.Fatal(e)
	}
	if auth.Query().Get("redirect_uri") != "https://app.example/auth/oidc/callback" || auth.Query().Get("state") == auth.Query().Get("nonce") {
		t.Fatal("callback or randomness")
	}
	client := p.Server.Client()
	copyClient := *client
	copyClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, e := copyClient.Get(auth.String())
	if e != nil {
		t.Fatal(e)
	}
	resp.Body.Close()
	callback, e := url.Parse(resp.Header.Get("Location"))
	if e != nil {
		t.Fatal(e)
	}
	return callback.RequestURI(), flow
}
func completeOIDC(t *testing.T, h *OIDCHandler, p *testoidc.Provider, old *http.Cookie) (*http.Cookie, string) {
	t.Helper()
	callback, flow := beginOIDC(t, h, p, old)
	// Simulate the browser's top-level cross-site GET: Lax flow cookie is
	// present, Strict application cookie is NOT sent, even during rotation.
	w := oidcRequest(h, "GET", callback, "", []*http.Cookie{flow}, "", map[string]string{"Sec-Fetch-Site": "cross-site"})
	if w.Code != 303 || w.Header().Get("Location") != "/" {
		t.Fatalf("callback %d %s", w.Code, w.Body)
	}
	var sessionCookie *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == cookieName {
			sessionCookie = c
		}
	}
	if sessionCookie == nil || !sessionCookie.Secure || !sessionCookie.HttpOnly || sessionCookie.SameSite != http.SameSiteStrictMode {
		t.Fatal("strict app cookie")
	}
	w = oidcRequest(h, "GET", "/api/session", "", []*http.Cookie{sessionCookie}, "", nil)
	var b struct {
		CSRF string `json:"csrf_token"`
		Mode string `json:"mode"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &b) != nil || b.CSRF == "" || b.Mode != "oidc" {
		t.Fatal("session", w.Code, w.Body)
	}
	return sessionCookie, b.CSRF
}
func TestOIDCBrowserFlowIsolationRotationOriginAndLogout(t *testing.T) {
	h, p, tenants := oidcFixture(t)
	w := oidcRequest(h, "GET", "/api/auth", "", nil, "", nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"mapping_management":true`) {
		t.Fatal(w.Body)
	}
	for _, path := range []string{"/api/books", "/api/session", "/api/connections"} {
		if w := oidcRequest(h, "GET", path, "", nil, "", nil); w.Code != 401 {
			t.Fatal(path, w.Code)
		}
	}
	alice, csrf := completeOIDC(t, h, p, nil)
	p.Mutate(func(c map[string]any) { c["sub"] = "bob" })
	bob, _ := completeOIDC(t, h, p, nil)
	for _, x := range []struct {
		cookie *http.Cookie
		owner  string
	}{{alice, "alice"}, {bob, "bob"}} {
		w := oidcRequest(h, "GET", "/api/books", "", []*http.Cookie{x.cookie}, "", map[string]string{"Remote-User": "other", "X-Forwarded-User": "other"})
		if w.Code != 200 || !strings.Contains(w.Body.String(), x.owner) {
			t.Fatal(w.Code, w.Body)
		}
	}
	if w := oidcRequest(h, "GET", "/api/books", "", []*http.Cookie{alice}, "", map[string]string{"Authorization": "Bearer ignored"}); w.Code != 401 {
		t.Fatal("global bearer", w.Code)
	}
	if w := oidcRequest(h, "POST", "/api/login", `{"token":"anything"}`, nil, "", nil); w.Code != 401 {
		t.Fatal("legacy login", w.Code)
	}
	for _, headers := range []map[string]string{{"Origin": "https://evil.example"}, {"Host": "evil.example", "Origin": "https://app.example", "X-Forwarded-Host": "app.example"}, {"Sec-Fetch-Site": "cross-site", "Origin": "https://app.example"}} {
		if w := oidcRequest(h, "DELETE", "/api/session", "", []*http.Cookie{alice}, csrf, headers); w.Code != 403 {
			t.Fatal("origin", w.Code)
		}
	}
	p.Mutate(nil)
	// A synthetic pending registration transaction is revoked during rotation.
	tenants["alice"].mu.Lock()
	tenants["alice"].transactions["pending"] = registrationTransaction{sessionID: alice.Value, expires: time.Now().Add(time.Hour)}
	tenants["alice"].mu.Unlock()
	rotated, newCSRF := completeOIDC(t, h, p, alice)
	if rotated.Value == alice.Value {
		t.Fatal("session fixation")
	}
	if w := oidcRequest(h, "GET", "/api/books", "", []*http.Cookie{alice}, "", nil); w.Code != 401 {
		t.Fatal("old session survived callback without Strict cookie")
	}
	if len(tenants["alice"].transactions) != 0 {
		t.Fatal("registration not revoked")
	}
	if w := oidcRequest(h, "DELETE", "/api/session", "", []*http.Cookie{rotated}, newCSRF, map[string]string{"Origin": "https://app.example"}); w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	if w := oidcRequest(h, "GET", "/api/books", "", []*http.Cookie{rotated}, "", nil); w.Code != 401 {
		t.Fatal("logout")
	}
	if w := oidcRequest(h, "GET", "/api/books", "", []*http.Cookie{bob}, "", nil); w.Code != 200 {
		t.Fatal("logout affected bob")
	}
}
func TestOIDCRejectsInvalidIDTokens(t *testing.T) {
	cases := map[string]func(map[string]any){
		"issuer":                func(c map[string]any) { c["iss"] = "https://evil.example" },
		"audience":              func(c map[string]any) { c["aud"] = "other" },
		"expiry":                func(c map[string]any) { c["exp"] = time.Now().Add(-time.Hour).Unix() },
		"nonce":                 func(c map[string]any) { c["nonce"] = "wrong" },
		"empty-subject":         func(c map[string]any) { c["sub"] = "" },
		"missing-subject":       func(c map[string]any) { delete(c, "sub") },
		"azp":                   func(c map[string]any) { c["azp"] = "other" },
		"empty-azp":             func(c map[string]any) { c["azp"] = "" },
		"null-azp":              func(c map[string]any) { c["azp"] = nil },
		"nonstring-azp":         func(c map[string]any) { c["azp"] = 42 },
		"multi-aud-missing-azp": func(c map[string]any) { c["aud"] = []string{"fixture-client", "other"} },
		"multi-aud-wrong-azp":   func(c map[string]any) { c["aud"] = []string{"fixture-client", "other"}; c["azp"] = "other" },
	}
	h, p, _ := oidcFixture(t)
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			p.Mutate(mutate)
			callback, flow := beginOIDC(t, h, p, nil)
			w := oidcRequest(h, "GET", callback, "", []*http.Cookie{flow}, "", nil)
			if w.Code != 400 {
				t.Fatal(w.Code, w.Body)
			}
			if strings.Contains(w.Body.String(), "offline-code") || strings.Contains(w.Body.String(), "discard-this") {
				t.Fatal("leak")
			}
		})
	}
	p.Mutate(nil)
	p.BadSignature(true)
	callback, flow := beginOIDC(t, h, p, nil)
	if w := oidcRequest(h, "GET", callback, "", []*http.Cookie{flow}, "", nil); w.Code != 400 {
		t.Fatal("bad signature", w.Code)
	}
	p.BadSignature(false)
	p.Mutate(func(c map[string]any) { c["aud"] = []string{"fixture-client", "other"}; c["azp"] = "fixture-client" })
	completeOIDC(t, h, p, nil)
	p.Rotate(t)
	completeOIDC(t, h, p, nil)
}
func TestOIDCStateBindingExpiryReplayPKCEAndFixedOrigin(t *testing.T) {
	h, p, _ := oidcFixture(t)
	for _, name := range []string{"missing-cookie", "wrong-cookie", "missing-state", "wrong-state", "expired", "pkce", "provider-error", "duplicate-state"} {
		t.Run(name, func(t *testing.T) {
			callback, flow := beginOIDC(t, h, p, nil)
			cookies := []*http.Cookie{flow}
			u, _ := url.Parse(callback)
			q := u.Query()
			state := q.Get("state")
			switch name {
			case "missing-cookie":
				cookies = nil
			case "wrong-cookie":
				cookies = []*http.Cookie{{Name: flowCookieName, Value: "wrong"}}
			case "missing-state":
				q.Del("state")
			case "wrong-state":
				q.Set("state", "wrong")
			case "expired":
				h.mu.Lock()
				f := h.flows[state]
				f.expires = time.Now().Add(-time.Second)
				h.flows[state] = f
				h.mu.Unlock()
			case "pkce":
				h.mu.Lock()
				f := h.flows[state]
				f.verifier = "wrong"
				h.flows[state] = f
				h.mu.Unlock()
			case "provider-error":
				q.Set("error", "access_denied")
			case "duplicate-state":
				q.Add("state", state)
			}
			u.RawQuery = q.Encode()
			w := oidcRequest(h, "GET", u.RequestURI(), "", cookies, "", map[string]string{"Sec-Fetch-Site": "cross-site"})
			if w.Code != 400 {
				t.Fatal(w.Code, w.Body)
			}
		})
	}
	callback, flow := beginOIDC(t, h, p, nil)
	if w := oidcRequest(h, "GET", callback, "", []*http.Cookie{flow}, "", nil); w.Code != 303 {
		t.Fatal(w.Code, w.Body)
	}
	calls := p.TokenCalls()
	if w := oidcRequest(h, "GET", callback, "", []*http.Cookie{flow}, "", nil); w.Code != 400 || p.TokenCalls() != calls {
		t.Fatal("replay")
	}
	for _, path := range []string{"/auth/oidc/login?return=https://evil.example", "/auth/oidc/login?issuer=https://evil.example"} {
		if w := oidcRequest(h, "GET", path, "", nil, "", nil); w.Code != 400 {
			t.Fatal("return selector", w.Code)
		}
	}
	if w := oidcRequest(h, "GET", "/auth/oidc/login", "", nil, "", map[string]string{"Host": "evil.example", "X-Forwarded-Host": "app.example", "X-Forwarded-Proto": "https"}); w.Code != 400 {
		t.Fatal("forwarded headers", w.Code)
	}
}

func TestOIDCNoSensitiveProviderLogs(t *testing.T) {
	var logs bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&logs)
	defer log.SetOutput(previous)
	h, p, _ := oidcFixture(t)
	p.Mutate(func(c map[string]any) { c["nonce"] = "private-nonce-marker"; c["email"] = "private-claim-marker" })
	callback, flow := beginOIDC(t, h, p, nil)
	w := oidcRequest(h, "GET", callback, "", []*http.Cookie{flow}, "", nil)
	if w.Code != 400 {
		t.Fatal(w.Code)
	}
	callback, flow = beginOIDC(t, h, p, nil)
	u, _ := url.Parse(callback)
	q := u.Query()
	q.Set("error", "private-provider-error")
	q.Set("error_description", "private-error-details")
	u.RawQuery = q.Encode()
	w = oidcRequest(h, "GET", u.RequestURI(), "", []*http.Cookie{flow}, "", nil)
	if w.Code != 400 {
		t.Fatal(w.Code)
	}
	for _, marker := range []string{"private-", "offline-code-", "fixture-secret", "discard-this-fixture-token", flow.Value, q.Get("state")} {
		if strings.Contains(logs.String(), marker) || strings.Contains(w.Body.String(), marker) {
			t.Fatal("sensitive OIDC output")
		}
	}
}
func TestOIDCRejectsUnsafeDiscoveryMetadata(t *testing.T) {
	for _, bad := range []string{"issuer", "authorization_endpoint", "token_endpoint", "jwks_uri"} {
		t.Run(bad, func(t *testing.T) {
			var server *httptest.Server
			server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				metadata := map[string]any{"issuer": server.URL, "authorization_endpoint": server.URL + "/authorize", "token_endpoint": server.URL + "/token", "jwks_uri": server.URL + "/keys", "id_token_signing_alg_values_supported": []string{"RS256"}}
				if bad == "issuer" {
					metadata[bad] = "https://wrong-issuer.example"
				} else {
					metadata[bad] = "http://unsafe.example/endpoint"
				}
				w.Header().Set("Content-Type", "application/json")
				json.NewEncoder(w).Encode(metadata)
			}))
			defer server.Close()
			secret := filepath.Join(t.TempDir(), "secret")
			os.WriteFile(secret, []byte("fixture-secret"), 0600)
			_, e := NewOIDCHandler(context.Background(), OIDCOptions{Auth: config.Auth{Mode: "oidc", Issuer: server.URL, ClientID: "fixture-client", ClientSecretFile: secret}, PublicOrigin: "https://app.example", HTTPClient: server.Client(), Resolve: func(Principal) (*Handler, error) { return nil, nil }})
			if e == nil || strings.Contains(e.Error(), "unsafe.example") || strings.Contains(e.Error(), "fixture-secret") {
				t.Fatal("unsafe discovery", e)
			}
		})
	}
}
