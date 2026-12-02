package connect

import (
	"bytes"
	"encoding/json"
	"log"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestOIDCCallbackScopeMetadataCompatibility(t *testing.T) {
	for _, variant := range []string{"provider-shape", "legacy-absent", "tampered-scope"} {
		t.Run(variant, func(t *testing.T) {
			var logs bytes.Buffer
			previous := log.Writer()
			log.SetOutput(&logs)
			defer log.SetOutput(previous)
			h, p, tenants := oidcFixture(t)
			callback, flow := beginOIDC(t, h, p, nil)
			u, e := url.Parse(callback)
			if e != nil {
				t.Fatal(e)
			}
			q := u.Query()
			// The shared TLS IdP must emit the actual observed singleton key shape
			// by default, not silently regress to the old code/state-only fixture.
			if len(q) != 4 || q.Get("iss") != p.Server.URL || q.Get("scope") != "openid" || q.Get("code") == "" || q.Get("state") == "" {
				t.Fatal("unrealistic TLS authorization response")
			}
			for _, key := range []string{"code", "iss", "scope", "state"} {
				if len(q[key]) != 1 {
					t.Fatal("non-singleton fixture", key)
				}
			}
			const marker = "ignored-scope-marker admin tenant:bob write:all <script>"
			switch variant {
			case "legacy-absent":
				q.Del("scope")
				q.Del("iss")
			case "tampered-scope":
				q.Set("scope", marker)
			}
			u.RawQuery = q.Encode()
			calls := p.TokenCalls()
			// A cross-site top-level callback carries Lax flow binding only, never
			// an old Strict application cookie. Exchange still checks PKCE + Basic.
			w := oidcRequest(h, "GET", u.RequestURI(), "", []*http.Cookie{flow}, "", map[string]string{"Sec-Fetch-Site": "cross-site"})
			if w.Code != 303 || w.Header().Get("Location") != "/" || p.TokenCalls() != calls+1 {
				t.Fatalf("callback status=%d token exchanges=%d, want 303 and exactly one", w.Code, p.TokenCalls()-calls)
			}
			var cookie *http.Cookie
			for _, c := range w.Result().Cookies() {
				if c.Name == cookieName {
					cookie = c
				}
			}
			if cookie == nil || !cookie.Secure || !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode {
				t.Fatal("missing Strict application session")
			}
			sessionResponse := oidcRequest(h, "GET", "/api/session", "", []*http.Cookie{cookie}, "", nil)
			var sessionBody struct {
				Identity Principal `json:"identity"`
				CSRF     string    `json:"csrf_token"`
			}
			if sessionResponse.Code != 200 || json.Unmarshal(sessionResponse.Body.Bytes(), &sessionBody) != nil || sessionBody.Identity != (Principal{Issuer: p.Server.URL, Subject: "alice"}) || sessionBody.CSRF == "" {
				t.Fatal("scope changed verified identity/session")
			}
			data := oidcRequest(h, "GET", "/api/books", "", []*http.Cookie{cookie}, "", nil)
			if data.Code != 200 || strings.TrimSpace(data.Body.String()) != `{"owner":"alice"}` || len(tenants) != 1 || tenants["alice"] == nil {
				t.Fatal("scope changed tenant selection")
			}
			if len(h.oauth.Scopes) != 1 || h.oauth.Scopes[0] != "openid" {
				t.Fatal("callback scope changed requested scopes")
			}
			if r := oidcRequest(h, "DELETE", "/api/session", "", []*http.Cookie{cookie}, "", nil); r.Code != 403 {
				t.Fatal("scope bypassed CSRF")
			}
			if r := oidcRequest(h, "GET", "/api/books", "", []*http.Cookie{cookie}, "", map[string]string{"Authorization": "Bearer admin"}); r.Code != 401 {
				t.Fatal("scope enabled global bearer authority")
			}
			if strings.Contains(w.Body.String(), marker) || strings.Contains(sessionResponse.Body.String(), marker) || strings.Contains(data.Body.String(), marker) {
				t.Fatal("ancillary scope was reflected")
			}
			for _, sensitive := range []string{marker, q.Get("state"), q.Get("code"), flow.Value, "fixture-secret", "discard-this-fixture-token"} {
				if strings.Contains(logs.String(), sensitive) {
					t.Fatal("sensitive callback data logged")
				}
			}
			replay := oidcRequest(h, "GET", u.RequestURI(), "", []*http.Cookie{flow}, "", nil)
			if replay.Code != 400 || p.TokenCalls() != calls+1 {
				t.Fatal("scope changed single-use callback behavior")
			}
		})
	}
}

func TestOIDCCallbackScopeKeepsPreExchangeGuards(t *testing.T) {
	for _, variant := range []string{
		"duplicate-scope-identical", "duplicate-scope-different", "decoded-duplicate-scope", "decoded-duplicate-state", "duplicate-code", "duplicate-issuer",
		"unknown", "malformed-escape", "malformed-semicolon", "oversized-query", "wrong-issuer", "missing-state", "wrong-state", "expired-state", "missing-cookie", "wrong-cookie", "provider-error",
	} {
		t.Run(variant, func(t *testing.T) {
			h, p, tenants := oidcFixture(t)
			callback, flow := beginOIDC(t, h, p, nil)
			u, e := url.Parse(callback)
			if e != nil {
				t.Fatal(e)
			}
			q := u.Query()
			state := q.Get("state")
			cookies := []*http.Cookie{flow}
			suffix := ""
			switch variant {
			case "duplicate-scope-identical":
				q.Add("scope", q.Get("scope"))
			case "duplicate-scope-different":
				q.Add("scope", "admin")
			case "decoded-duplicate-scope":
				suffix = "&sc%6fpe=openid"
			case "decoded-duplicate-state":
				suffix = "&st%61te=" + url.QueryEscape(state)
			case "duplicate-code":
				q.Add("code", q.Get("code"))
			case "duplicate-issuer":
				q.Add("iss", q.Get("iss"))
			case "unknown":
				q.Set("session_state", "not-allowlisted")
			case "malformed-escape":
				suffix = "&scope=%zz"
			case "malformed-semicolon":
				suffix = "&scope=openid;admin"
			case "oversized-query":
				q.Set("scope", strings.Repeat("x", 16385))
			case "wrong-issuer":
				q.Set("iss", "https://wrong-issuer.example")
			case "missing-state":
				q.Del("state")
			case "wrong-state":
				q.Set("state", "wrong")
			case "expired-state":
				h.mu.Lock()
				f := h.flows[state]
				f.expires = time.Now().Add(-time.Second)
				h.flows[state] = f
				h.mu.Unlock()
			case "missing-cookie":
				cookies = nil
			case "wrong-cookie":
				cookies = []*http.Cookie{{Name: flowCookieName, Value: "wrong"}}
			case "provider-error":
				q.Set("error", "access_denied")
			}
			u.RawQuery = q.Encode() + suffix
			calls := p.TokenCalls()
			w := oidcRequest(h, "GET", u.RequestURI(), "", cookies, "", map[string]string{"Sec-Fetch-Site": "cross-site"})
			if w.Code != 400 || strings.TrimSpace(w.Body.String()) != `{"error":"OIDC login failed; begin again"}` || p.TokenCalls() != calls || len(tenants) != 0 || len(h.sessions) != 0 {
				t.Fatalf("guard %s: status=%d exchanges=%d tenants=%d sessions=%d", variant, w.Code, p.TokenCalls()-calls, len(tenants), len(h.sessions))
			}
			// Preserve existing consume rules: a uniquely identified state is consumed
			// on parsed failures, but oversize and ambiguous/missing states are not.
			if variant != "oversized-query" && variant != "decoded-duplicate-state" && variant != "missing-state" && variant != "wrong-state" {
				retry := oidcRequest(h, "GET", callback, "", []*http.Cookie{flow}, "", nil)
				if retry.Code != 400 || p.TokenCalls() != calls {
					t.Fatal("failed callback state was reusable")
				}
			}
		})
	}
}
