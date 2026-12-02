// Package testoidc provides a TLS-only, offline OIDC fixture for backend tests.
package testoidc

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"sync"
	"testing"
	"time"

	jose "github.com/go-jose/go-jose/v4"
)

type grant struct{ nonce, challenge, redirect string }
type Provider struct {
	Server       *httptest.Server
	mu           sync.Mutex
	key          *rsa.PrivateKey
	kid          string
	codes        map[string]grant
	counter      int
	mutate       func(map[string]any)
	badSignature bool
	tokenCalls   int
}

func New(t testing.TB) *Provider {
	t.Helper()
	p := &Provider{codes: map[string]grant{}}
	p.Rotate(t)
	p.Server = httptest.NewTLSServer(http.HandlerFunc(p.serve))
	t.Cleanup(p.Server.Close)
	return p
}
func (p *Provider) Rotate(t testing.TB) {
	t.Helper()
	key, e := rsa.GenerateKey(rand.Reader, 2048)
	if e != nil {
		t.Fatal(e)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.key = key
	p.kid = strconv.FormatInt(time.Now().UnixNano(), 10)
}
func (p *Provider) Mutate(f func(map[string]any)) { p.mu.Lock(); defer p.mu.Unlock(); p.mutate = f }
func (p *Provider) BadSignature(b bool)           { p.mu.Lock(); defer p.mu.Unlock(); p.badSignature = b }
func (p *Provider) TokenCalls() int               { p.mu.Lock(); defer p.mu.Unlock(); return p.tokenCalls }
func (p *Provider) serve(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	defer p.mu.Unlock()
	send := func(v any) { w.Header().Set("Content-Type", "application/json"); json.NewEncoder(w).Encode(v) }
	switch r.URL.Path {
	case "/.well-known/openid-configuration":
		base := p.Server.URL
		send(map[string]any{"issuer": base, "authorization_endpoint": base + "/authorize", "token_endpoint": base + "/token", "jwks_uri": base + "/keys", "response_types_supported": []string{"code"}, "subject_types_supported": []string{"public"}, "id_token_signing_alg_values_supported": []string{"RS256"}})
	case "/keys":
		send(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &p.key.PublicKey, KeyID: p.kid, Algorithm: "RS256", Use: "sig"}}})
	case "/authorize":
		q := r.URL.Query()
		if q.Get("client_id") != "fixture-client" || q.Get("response_type") != "code" || q.Get("code_challenge_method") != "S256" || q.Get("nonce") == "" || q.Get("state") == "" || q.Get("response_mode") != "query" {
			http.Error(w, "invalid authorization", 400)
			return
		}
		p.counter++
		code := "offline-code-" + strconv.Itoa(p.counter)
		p.codes[code] = grant{q.Get("nonce"), q.Get("code_challenge"), q.Get("redirect_uri")}
		// Match real authorization responses so every default TLS flow exercises
		// ancillary scope metadata as well as the authorization-response issuer.
		response := url.Values{"code": {code}, "iss": {p.Server.URL}, "scope": {q.Get("scope")}, "state": {q.Get("state")}}
		http.Redirect(w, r, q.Get("redirect_uri")+"?"+response.Encode(), 302)
	case "/token":
		p.tokenCalls++
		user, pass, ok := r.BasicAuth()
		r.ParseForm()
		g, found := p.codes[r.Form.Get("code")]
		delete(p.codes, r.Form.Get("code"))
		sum := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
		if !ok || user != "fixture-client" || pass != "fixture-secret" || !found || r.Form.Get("grant_type") != "authorization_code" || r.Form.Get("redirect_uri") != g.redirect || base64.RawURLEncoding.EncodeToString(sum[:]) != g.challenge {
			w.WriteHeader(400)
			send(map[string]string{"error": "invalid_grant"})
			return
		}
		claims := map[string]any{"iss": p.Server.URL, "sub": "alice", "aud": "fixture-client", "exp": time.Now().Add(time.Hour).Unix(), "iat": time.Now().Unix(), "nonce": g.nonce}
		if p.mutate != nil {
			p.mutate(claims)
		}
		b, _ := json.Marshal(claims)
		key := p.key
		if p.badSignature {
			key, _ = rsa.GenerateKey(rand.Reader, 2048)
		}
		signer, e := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: jose.JSONWebKey{Key: key, KeyID: p.kid}}, nil)
		if e != nil {
			http.Error(w, "fixture signing", 500)
			return
		}
		signed, e := signer.Sign(b)
		if e != nil {
			http.Error(w, "fixture signing", 500)
			return
		}
		raw, _ := signed.CompactSerialize()
		send(map[string]any{"id_token": raw, "access_token": "discard-this-fixture-token", "token_type": "Bearer", "expires_in": 3600})
	default:
		http.NotFound(w, r)
	}
}
