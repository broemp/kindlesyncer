package connect

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"kindlesyncer/internal/config"
	"kindlesyncer/internal/kosync"
)

const cookieName = "kindlesyncer_session"
const maxBody = 64 * 1024
const sessionLife = 12 * time.Hour

var asinRE = regexp.MustCompile(`^[A-Za-z0-9]{10}$`)
var nativeProbeIDRE = regexp.MustCompile(`^(?:[A-Za-z0-9]{10}|[A-Za-z0-9]{32})$`)

type session struct {
	csrf    string
	expires time.Time
}
type HTTPOptions struct {
	Static       http.Handler
	Data         http.Handler
	Clock        func() time.Time
	Registration RegistrationClient
	PublicOrigin string
	// OIDC disables every legacy login/bearer path. Sessions are created only by OIDCHandler.
	OIDC        bool
	Mappings    func() []config.BookMapping
	SetMappings func([]config.BookMapping) error
}
type Handler struct {
	manager           *Manager
	token             [32]byte
	options           HTTPOptions
	mu                sync.Mutex
	sessions          map[string]session
	attempts          int
	window            time.Time
	transactions      map[string]registrationTransaction
	registrationEpoch uint64
}

func NewHandler(token string, m *Manager, opts HTTPOptions) (*Handler, error) {
	if token == "" && !opts.OIDC {
		return nil, errors.New("invalid API token")
	}
	for _, c := range token {
		if c < 33 || c > 126 {
			return nil, errors.New("invalid API token")
		}
	}
	origin, err := config.NormalizePublicOrigin(opts.PublicOrigin)
	if err != nil {
		return nil, err
	}
	opts.PublicOrigin = origin
	if opts.Clock == nil {
		opts.Clock = time.Now
	}
	if opts.Registration == nil {
		opts.Registration = defaultRegistrationClient()
	}
	return &Handler{manager: m, token: sha256.Sum256([]byte(token)), options: opts, sessions: make(map[string]session), transactions: make(map[string]registrationTransaction)}, nil
}
func randomToken() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}
func same(a, b string) bool {
	aa, bb := sha256.Sum256([]byte(a)), sha256.Sum256([]byte(b))
	return subtle.ConstantTimeCompare(aa[:], bb[:]) == 1
}
func send(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
func fail(w http.ResponseWriter, code int, message string) {
	send(w, code, map[string]string{"error": message})
}
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		fail(w, 415, "JSON content type required")
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err = d.Decode(v); err == nil {
		var extra any
		err = d.Decode(&extra)
		if err == io.EOF {
			return true
		}
	}
	var max *http.MaxBytesError
	if errors.As(err, &max) {
		fail(w, 413, "request body too large")
	} else {
		fail(w, 400, "invalid JSON request")
	}
	return false
}

// DELETE clients may omit the body, or send an empty JSON object. Streaming
// bodies are still bounded; no mutation silently accepts an unbounded payload.
func emptyMutation(w http.ResponseWriter, r *http.Request) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	b, err := io.ReadAll(r.Body)
	if err != nil {
		fail(w, 413, "request body too large")
		return false
	}
	if len(b) == 0 {
		return true
	}
	r.Body = io.NopCloser(strings.NewReader(string(b)))
	var v struct{}
	return decode(w, r, &v)
}
func (h *Handler) sameOrigin(r *http.Request) bool {
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
		return false
	}
	if h.options.PublicOrigin != "" {
		if len(r.Header.Values("Origin")) > 1 {
			return false
		}
		if r.Host != strings.TrimPrefix(h.options.PublicOrigin, "https://") {
			return false
		}
		origin := r.Header.Get("Origin")
		return origin == "" || origin == h.options.PublicOrigin
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		scheme := "http"
		if r.TLS != nil {
			scheme = "https"
		}
		return origin == scheme+"://"+r.Host
	}
	return true
}
func (h *Handler) cleanupLocked(now time.Time) {
	for id, s := range h.sessions {
		if !now.Before(s.expires) {
			delete(h.sessions, id)
			h.revokeTransactionsLocked(id)
		}
	}
	for id, t := range h.transactions {
		if !now.Before(t.expires) {
			delete(h.transactions, id)
		}
	}
}
func (h *Handler) authentication(r *http.Request) (string, session, bool, bool) {
	if auth := r.Header.Get("Authorization"); auth != "" {
		if h.options.OIDC {
			return "", session{}, false, true
		}
		sum := sha256.Sum256([]byte(strings.TrimPrefix(auth, "Bearer ")))
		ok := strings.HasPrefix(auth, "Bearer ") && subtle.ConstantTimeCompare(sum[:], h.token[:]) == 1
		return "", session{}, ok, true
	}
	cookie, err := r.Cookie(cookieName)
	if err != nil {
		return "", session{}, false, false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.cleanupLocked(h.options.Clock())
	s, ok := h.sessions[cookie.Value]
	return cookie.Value, s, ok, false
}
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
	if r.RequestURI != r.URL.Path || r.URL.RawQuery != "" || r.URL.ForceQuery || r.URL.EscapedPath() != r.URL.Path || !strings.HasPrefix(r.RequestURI, "/") {
		fail(w, 404, "not found")
		return
	}
	if r.ContentLength > maxBody {
		if r.URL.Path == "/api/connections/registration/library" {
			libraryFailure(w, 400, "invalid_request", "Invalid request.")
			return
		}
		if r.URL.Path == "/api/connections/registration/progress" {
			nativeFailure(w, 400, "invalid_request", "Invalid request.")
			return
		}
		fail(w, 413, "request body too large")
		return
	}
	path := r.URL.Path
	switch path {
	case "/", "/assets/app.css", "/assets/app.js":
		if r.Method != "GET" {
			fail(w, 405, "method not allowed")
			return
		}
		if h.options.Static == nil {
			fail(w, 404, "not found")
			return
		}
		h.options.Static.ServeHTTP(w, r)
		return
	case "/health":
		if r.Method != "GET" {
			fail(w, 405, "method not allowed")
			return
		}
		send(w, 200, map[string]bool{"ok": true})
		return
	case "/api/auth":
		if r.Method != "GET" {
			fail(w, 405, "method not allowed")
			return
		}
		mode := "legacy"
		login := ""
		if h.options.OIDC {
			mode = "oidc"
			login = "/auth/oidc/login"
		}
		send(w, 200, map[string]any{"mode": mode, "login_path": login, "mapping_management": h.options.OIDC || h.options.SetMappings != nil})
		return
	case "/api/login":
		if h.options.OIDC {
			fail(w, 401, "legacy login disabled")
			return
		}
		if r.Method != "POST" {
			fail(w, 405, "method not allowed")
			return
		}
		h.login(w, r)
		return
	}
	var methods string
	switch path {
	case "/api/status", "/api/books", "/api/connections":
		methods = "GET"
	case "/api/session":
		methods = "GET DELETE"
	case "/api/mappings":
		methods = "GET PUT"
	case "/api/connections/amazon", "/api/connections/kosync":
		methods = "PUT DELETE"
	case "/api/connections/amazon/test", "/api/connections/kosync/test", "/api/amazon/registration/start", "/api/amazon/registration/complete", "/api/connections/registration/progress", "/api/connections/registration/library", "/api/sync/preview", "/api/sync/manual/prepare", "/api/sync/manual/commit":
		methods = "POST"
	case "/api/amazon/registration":
		methods = "DELETE"
	default:
		fail(w, 404, "not found")
		return
	}
	if !strings.Contains(" "+methods+" ", " "+r.Method+" ") {
		fail(w, 405, "method not allowed")
		return
	}
	id, s, ok, bearer := h.authentication(r)
	if !ok {
		if path == "/api/connections/registration/library" {
			libraryFailure(w, 401, "session_required", "Browser session required.")
			return
		}
		if path == "/api/connections/registration/progress" {
			nativeFailure(w, 401, "session_required", "Browser session required.")
			return
		}
		fail(w, 401, "unauthorized")
		return
	}
	mutation := r.Method != "GET"
	if mutation && !bearer && (!h.sameOrigin(r) || !same(r.Header.Get("X-CSRF-Token"), s.csrf)) {
		if path == "/api/connections/registration/library" {
			libraryFailure(w, 403, "forbidden", "Same-origin CSRF validation required.")
			return
		}
		if path == "/api/connections/registration/progress" {
			nativeFailure(w, 403, "forbidden", "Same-origin CSRF validation required.")
			return
		}
		fail(w, 403, "same-origin CSRF validation required")
		return
	}
	if r.Method == "DELETE" && !emptyMutation(w, r) {
		return
	}
	if path == "/api/session" {
		if bearer {
			fail(w, 401, "browser session required")
			return
		}
		if r.Method == "GET" {
			send(w, 200, map[string]string{"csrf_token": s.csrf})
			return
		}
		h.mu.Lock()
		delete(h.sessions, id)
		h.revokeTransactionsLocked(id)
		h.mu.Unlock()
		http.SetCookie(w, h.sessionCookie(r, "", -1))
		send(w, 200, map[string]bool{"ok": true})
		return
	}
	if path == "/api/mappings" {
		if r.Method == "GET" {
			books := []config.BookMapping{}
			if h.options.Mappings != nil {
				books = h.options.Mappings()
			}
			send(w, 200, map[string]any{"books": books})
			return
		}
		if h.options.SetMappings == nil {
			fail(w, 405, "mapping management unavailable")
			return
		}
		var body struct {
			Books []config.BookMapping `json:"books"`
		}
		if !decode(w, r, &body) {
			return
		}
		if config.ValidateMappings(body.Books) != nil {
			fail(w, 400, "invalid mappings")
			return
		}
		if h.options.SetMappings(body.Books) != nil {
			fail(w, 503, "mapping persistence unavailable")
			return
		}
		send(w, 200, map[string]any{"books": body.Books})
		return
	}
	if path == "/api/status" || path == "/api/books" {
		if h.options.Data == nil {
			fail(w, 503, "observer unavailable")
			return
		}
		h.options.Data.ServeHTTP(w, r)
		return
	}
	if h.manager == nil {
		fail(w, 503, "connection management unavailable")
		return
	}
	if path == "/api/sync/manual/prepare" {
		h.manualPrepare(w, r, id, bearer)
		return
	}
	if path == "/api/sync/manual/commit" {
		h.manualCommit(w, r, id, bearer)
		return
	}
	if path == "/api/sync/preview" {
		h.syncPreview(w, r, id, bearer)
		return
	}
	if path == "/api/connections/registration/library" {
		h.nativeLibrary(w, r, id, bearer)
		return
	}
	if path == "/api/connections/registration/progress" {
		h.nativeProgress(w, r, id, bearer)
		return
	}
	if strings.HasPrefix(path, "/api/amazon/registration") {
		h.registration(w, r, id, bearer)
		return
	}
	if path == "/api/connections" {
		send(w, 200, h.manager.Status())
		return
	}
	h.connection(w, r)
}
func (h *Handler) sessionCookie(r *http.Request, value string, maxAge int) *http.Cookie {
	return &http.Cookie{Name: cookieName, Value: value, Path: "/", HttpOnly: true, Secure: r.TLS != nil || h.options.PublicOrigin != "", SameSite: http.SameSiteStrictMode, MaxAge: maxAge}
}
func (h *Handler) login(w http.ResponseWriter, r *http.Request) {
	if !h.sameOrigin(r) {
		fail(w, 403, "same-origin request required")
		return
	}
	now := h.options.Clock()
	h.mu.Lock()
	h.cleanupLocked(now)
	if h.window.IsZero() || !now.Before(h.window.Add(time.Minute)) {
		h.window = now
		h.attempts = 0
	}
	if h.attempts <= 10 {
		h.attempts++
	}
	limited := h.attempts > 10
	h.mu.Unlock()
	if limited {
		w.Header().Set("Retry-After", "60")
		fail(w, 429, "login rate limit exceeded")
		return
	}
	var body struct {
		Token string `json:"token"`
	}
	if !decode(w, r, &body) {
		return
	}
	sum := sha256.Sum256([]byte(body.Token))
	body.Token = ""
	if subtle.ConstantTimeCompare(sum[:], h.token[:]) != 1 {
		fail(w, 401, "unauthorized")
		return
	}
	id, err := randomToken()
	if err != nil {
		fail(w, 503, "session unavailable")
		return
	}
	csrf, err := randomToken()
	if err != nil {
		fail(w, 503, "session unavailable")
		return
	}
	h.mu.Lock()
	if len(h.sessions) >= 128 {
		h.mu.Unlock()
		fail(w, 503, "session capacity reached")
		return
	}
	if old, e := r.Cookie(cookieName); e == nil {
		delete(h.sessions, old.Value)
		h.revokeTransactionsLocked(old.Value)
	}
	h.sessions[id] = session{csrf, now.Add(sessionLife)}
	h.mu.Unlock()
	http.SetCookie(w, h.sessionCookie(r, id, int(sessionLife/time.Second)))
	send(w, 200, map[string]string{"csrf_token": csrf})
}
func (h *Handler) connection(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	provider := "amazon"
	if strings.Contains(path, "kosync") {
		provider = "kosync"
	}
	var err error
	switch r.Method {
	case "DELETE":
		err = h.manager.Disconnect(provider)
	case "PUT":
		if provider == "amazon" {
			var b struct {
				Cookie string `json:"cookie"`
				Token  string `json:"device_session_token"`
			}
			if !decode(w, r, &b) {
				return
			}
			err = h.manager.SaveAmazon(b.Cookie, b.Token)
			b.Cookie = ""
			b.Token = ""
		} else {
			var b struct {
				URL      string `json:"url"`
				Username string `json:"username"`
				Password string `json:"password"`
				Key      string `json:"key"`
			}
			if !decode(w, r, &b) {
				return
			}
			if (b.Password == "") == (b.Key == "") {
				fail(w, 400, "supply either password or key")
				return
			}
			if b.Password != "" {
				b.Key = kosync.PasswordKey(b.Password)
				b.Password = ""
			}
			err = h.manager.SaveKosync(b.URL, b.Username, b.Key)
			b.Key = ""
		}
	case "POST":
		if provider == "amazon" {
			var b struct {
				ASIN string `json:"asin"`
			}
			if !decode(w, r, &b) {
				return
			}
			if !asinRE.MatchString(b.ASIN) {
				fail(w, 400, "a ten-character ASIN is required")
				return
			}
			_, err = h.manager.ReadAmazon(r.Context(), b.ASIN)
		} else {
			var b struct{}
			if !decode(w, r, &b) {
				return
			}
			err = h.manager.TestKosync(r.Context())
		}
	}
	if err != nil {
		if r.Method == "POST" { // A failed verification is represented truthfully by the status, not a raw provider error.
			send(w, 200, h.manager.Status())
			return
		}
		if errors.Is(err, ErrKeyUnavailable) {
			fail(w, 503, ErrKeyUnavailable.Error())
			return
		}
		if errors.Is(err, ErrVault) {
			fail(w, 503, "credential storage unavailable")
			return
		}
		fail(w, 400, "invalid connection credentials or HTTPS URL")
		return
	}
	send(w, 200, h.manager.Status())
}
