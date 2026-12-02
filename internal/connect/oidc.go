package connect

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
	"kindlesyncer/internal/config"
)

const flowCookieName = "__Host-kindlesyncer_oidc"
const flowLife = 5 * time.Minute
const maxAuthEntries = 128

type Principal struct {
	Issuer  string `json:"issuer"`
	Subject string `json:"subject"`
}
type TenantResolver func(Principal) (*Handler, error)
type OIDCOptions struct {
	Auth         config.Auth
	PublicOrigin string
	Static       http.Handler
	Resolve      TenantResolver
	HTTPClient   *http.Client  // offline TLS fixtures; nil uses the system trust store
	ProviderGate chan struct{} // optional shared application-wide provider bound
	Clock        func() time.Time
}
type loginFlow struct {
	binding, nonce, verifier string
	oldSession               string
	expires                  time.Time
}
type oidcSession struct {
	tenant    *Handler
	principal Principal
	expires   time.Time
}
type OIDCHandler struct {
	options  OIDCOptions
	oauth    oauth2.Config
	verifier *oidc.IDTokenVerifier
	client   *http.Client
	guard    *Handler
	mu       sync.Mutex
	flows    map[string]loginFlow
	sessions map[string]oidcSession
	window   time.Time
	attempts int
}

func secureEndpoint(raw string) bool {
	u, e := url.Parse(raw)
	return e == nil && u.Scheme == "https" && u.Host != "" && u.User == nil && u.Fragment == "" && !strings.Contains(raw, "#") && u.Opaque == ""
}

func NewOIDCHandler(ctx context.Context, opts OIDCOptions) (*OIDCHandler, error) {
	origin, e := config.NormalizePublicOrigin(opts.PublicOrigin)
	if e != nil || origin == "" || opts.Auth.Mode != "oidc" || !secureEndpoint(opts.Auth.Issuer) || opts.Auth.ClientID == "" || opts.Resolve == nil {
		return nil, errors.New("invalid OIDC configuration")
	}
	opts.PublicOrigin = origin
	if opts.Clock == nil {
		opts.Clock = time.Now
	}
	secret, e := readPrivate(opts.Auth.ClientSecretFile, 4096)
	if e != nil || len(strings.TrimSpace(string(secret))) == 0 {
		clear(secret)
		return nil, errors.New("OIDC client secret unavailable")
	}
	defer clear(secret)
	client := &http.Client{}
	if opts.HTTPClient != nil {
		*client = *opts.HTTPClient
	}
	gate := opts.ProviderGate
	if gate == nil {
		n := opts.Auth.ProviderParallelism
		if n < 1 || n > 32 {
			n = 4
		}
		gate = make(chan struct{}, n)
	}
	base := client.Transport
	if base == nil {
		base = http.DefaultTransport
	}
	client.Transport = oidcTransport{base: base, gate: gate}
	client.Timeout = 15 * time.Second
	client.CheckRedirect = func(r *http.Request, via []*http.Request) error {
		if len(via) >= 5 || !secureEndpoint(r.URL.String()) {
			return errors.New("invalid provider redirect")
		}
		return nil
	}
	discoveryCtx, cancel := context.WithTimeout(oidc.ClientContext(ctx, client), 15*time.Second)
	defer cancel()
	provider, e := oidc.NewProvider(discoveryCtx, opts.Auth.Issuer)
	if e != nil {
		return nil, errors.New("OIDC discovery unavailable")
	}
	endpoint := provider.Endpoint()
	var metadata struct {
		JWKS string `json:"jwks_uri"`
	}
	if provider.Claims(&metadata) != nil || !secureEndpoint(endpoint.AuthURL) || !secureEndpoint(endpoint.TokenURL) || !secureEndpoint(metadata.JWKS) {
		return nil, errors.New("invalid OIDC endpoints")
	}
	endpoint.AuthStyle = oauth2.AuthStyleInHeader
	guard, e := NewHandler("", nil, HTTPOptions{OIDC: true, PublicOrigin: origin, Static: opts.Static, Clock: opts.Clock})
	if e != nil {
		return nil, e
	}
	return &OIDCHandler{options: opts, client: client, guard: guard, oauth: oauth2.Config{ClientID: opts.Auth.ClientID, ClientSecret: strings.TrimSpace(string(secret)), Endpoint: endpoint, RedirectURL: origin + "/auth/oidc/callback", Scopes: []string{oidc.ScopeOpenID}}, verifier: provider.VerifierContext(oidc.ClientContext(ctx, client), &oidc.Config{ClientID: opts.Auth.ClientID, Now: opts.Clock}), flows: map[string]loginFlow{}, sessions: map[string]oidcSession{}}, nil
}
func (h *Handler) revokeSession(id string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.sessions, id)
	h.revokeTransactionsLocked(id)
}
func (h *OIDCHandler) cleanupLocked() {
	now := h.options.Clock()
	for id, f := range h.flows {
		if !now.Before(f.expires) {
			delete(h.flows, id)
		}
	}
	for id, s := range h.sessions {
		if !now.Before(s.expires) {
			delete(h.sessions, id)
			s.tenant.revokeSession(id)
		}
	}
}
func flowCookie(value string, age int) *http.Cookie {
	return &http.Cookie{Name: flowCookieName, Value: value, MaxAge: age, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode}
}
func (h *OIDCHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	path := r.URL.Path
	if path == "/auth/oidc/login" || path == "/auth/oidc/callback" {
		if r.Method != "GET" {
			fail(w, 405, "method not allowed")
			return
		}
		if r.Host != strings.TrimPrefix(h.options.PublicOrigin, "https://") || r.URL.EscapedPath() != path || !strings.HasPrefix(r.RequestURI, "/") {
			fail(w, 400, "invalid login request")
			return
		}
		if path == "/auth/oidc/login" {
			if r.RequestURI != path || !h.guard.sameOrigin(r) {
				fail(w, 400, "invalid login request")
				return
			}
			h.login(w, r)
		} else {
			h.callback(w, r)
		}
		return
	}
	if path == "/api/auth" || path == "/health" || path == "/" || strings.HasPrefix(path, "/assets/") || path == "/api/login" {
		h.guard.ServeHTTP(w, r)
		return
	}
	unauthorized := func() {
		if path == "/api/connections/registration/library" {
			libraryFailure(w, 401, "session_required", "Browser session required.")
		} else {
			fail(w, 401, "unauthorized")
		}
	}
	if r.Header.Get("Authorization") != "" {
		unauthorized()
		return
	}
	cookie, e := r.Cookie(cookieName)
	if e != nil {
		unauthorized()
		return
	}
	h.mu.Lock()
	h.cleanupLocked()
	s, ok := h.sessions[cookie.Value]
	h.mu.Unlock()
	if !ok {
		unauthorized()
		return
	}
	if path == "/api/session" && r.Method == "GET" && r.RequestURI == path {
		_, local, valid, _ := s.tenant.authentication(r)
		if !valid {
			fail(w, 401, "unauthorized")
			return
		}
		send(w, 200, map[string]any{"csrf_token": local.csrf, "mode": "oidc", "identity": s.principal})
		return
	}
	if path == "/api/session" && r.Method == "DELETE" {
		// Let the tenant handler enforce exact-path, CSRF and Origin and revoke
		// registration transactions atomically with its session. Then drop routing.
		s.tenant.ServeHTTP(w, r)
		s.tenant.mu.Lock()
		_, exists := s.tenant.sessions[cookie.Value]
		s.tenant.mu.Unlock()
		if !exists {
			h.mu.Lock()
			delete(h.sessions, cookie.Value)
			for id, f := range h.flows {
				if f.oldSession == cookie.Value {
					delete(h.flows, id)
				}
			}
			h.mu.Unlock()
		}
		return
	}
	s.tenant.ServeHTTP(w, r)
}
func (h *OIDCHandler) login(w http.ResponseWriter, r *http.Request) {
	state, e := randomToken()
	if e != nil {
		fail(w, 503, "login unavailable")
		return
	}
	binding, e := randomToken()
	if e != nil {
		fail(w, 503, "login unavailable")
		return
	}
	nonce, e := randomToken()
	if e != nil {
		fail(w, 503, "login unavailable")
		return
	}
	verifier := oauth2.GenerateVerifier()
	h.mu.Lock()
	h.cleanupLocked()
	now := h.options.Clock()
	if h.window.IsZero() || !now.Before(h.window.Add(time.Minute)) {
		h.window = now
		h.attempts = 0
	}
	h.attempts++
	if h.attempts > 60 || len(h.flows) >= maxAuthEntries {
		h.mu.Unlock()
		fail(w, 429, "login capacity reached")
		return
	}
	if old, e := r.Cookie(flowCookieName); e == nil {
		for id, f := range h.flows {
			if same(old.Value, f.binding) {
				delete(h.flows, id)
			}
		}
	}
	oldSession := ""
	if old, e := r.Cookie(cookieName); e == nil {
		if _, ok := h.sessions[old.Value]; ok {
			oldSession = old.Value
		}
	}
	h.flows[state] = loginFlow{binding: binding, nonce: nonce, verifier: verifier, oldSession: oldSession, expires: now.Add(flowLife)}
	h.mu.Unlock()
	http.SetCookie(w, flowCookie(binding, int(flowLife/time.Second)))
	http.Redirect(w, r, h.oauth.AuthCodeURL(state, oidc.Nonce(nonce), oauth2.S256ChallengeOption(verifier), oauth2.SetAuthURLParam("response_mode", "query")), http.StatusFound)
}
func (h *OIDCHandler) callback(w http.ResponseWriter, r *http.Request) {
	bad := func() { fail(w, 400, "OIDC login failed; begin again") }
	if len(r.URL.RawQuery) > 16384 {
		bad()
		return
	}
	q, queryErr := url.ParseQuery(r.URL.RawQuery)
	state := ""
	if len(q["state"]) == 1 {
		state = q.Get("state")
	}
	h.mu.Lock()
	h.cleanupLocked()
	f, ok := h.flows[state]
	delete(h.flows, state)
	h.mu.Unlock()
	http.SetCookie(w, flowCookie("", -1))
	if queryErr != nil {
		bad()
		return
	}
	// scope is ignored ancillary response metadata, never identity or authority.
	for k, v := range q {
		if len(v) != 1 || (k != "state" && k != "code" && k != "error" && k != "error_description" && k != "error_uri" && k != "iss" && k != "scope") {
			bad()
			return
		}
	}
	binding, e := r.Cookie(flowCookieName)
	if !ok || e != nil || !same(binding.Value, f.binding) || q.Get("error") != "" || q.Get("code") == "" || len(q.Get("code")) > 4096 || (q.Has("iss") && q.Get("iss") != h.options.Auth.Issuer) {
		bad()
		return
	}
	ctx, cancel := context.WithTimeout(oidc.ClientContext(r.Context(), h.client), 15*time.Second)
	defer cancel()
	token, e := h.oauth.Exchange(ctx, q.Get("code"), oauth2.VerifierOption(f.verifier))
	if e != nil {
		bad()
		return
	}
	raw, ok := token.Extra("id_token").(string)
	if !ok || len(raw) > 65536 {
		bad()
		return
	}
	id, e := h.verifier.Verify(ctx, raw)
	if e != nil || id.Issuer != h.options.Auth.Issuer || id.Subject == "" || len(id.Subject) > 4096 || !same(id.Nonce, f.nonce) {
		bad()
		return
	}
	var claims struct {
		AZP json.RawMessage `json:"azp"`
	}
	if id.Claims(&claims) != nil {
		bad()
		return
	}
	azp := ""
	if len(claims.AZP) > 0 && (json.Unmarshal(claims.AZP, &azp) != nil || azp != h.options.Auth.ClientID) {
		bad()
		return
	}
	if len(id.Audience) > 1 && azp != h.options.Auth.ClientID {
		bad()
		return
	}
	principal := Principal{id.Issuer, id.Subject}
	sessionID, e := randomToken()
	if e != nil {
		fail(w, 503, "session unavailable")
		return
	}
	csrf, e := randomToken()
	if e != nil {
		fail(w, 503, "session unavailable")
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.cleanupLocked()
	_, rotating := h.sessions[f.oldSession]
	if len(h.sessions) >= maxAuthEntries && !rotating {
		fail(w, 503, "session capacity reached")
		return
	}
	tenant, e := h.options.Resolve(principal)
	if e != nil || tenant == nil || !tenant.options.OIDC {
		fail(w, 503, "user capacity or storage unavailable")
		return
	}
	// The Strict app cookie is deliberately absent on the cross-site callback.
	// Rotate the session captured by the same-origin login request instead.
	if s, ok := h.sessions[f.oldSession]; ok {
		s.tenant.revokeSession(f.oldSession)
		delete(h.sessions, f.oldSession)
	}
	expires := h.options.Clock().Add(sessionLife)
	tenant.mu.Lock()
	tenant.cleanupLocked(h.options.Clock())
	tenant.sessions[sessionID] = session{csrf, expires}
	tenant.mu.Unlock()
	h.sessions[sessionID] = oidcSession{tenant, principal, expires}
	http.SetCookie(w, h.guard.sessionCookie(r, sessionID, int(sessionLife/time.Second)))
	http.Redirect(w, r, "/", http.StatusSeeOther)
}
