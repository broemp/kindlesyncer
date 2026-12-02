package nativekindle

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"mime"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// LibraryDebugOptions enables temporary, catalog-only structured tracing. Until
// must be explicitly configured by the application; the library never reads the
// environment. Every emission (including in-flight responses) checks expiry.
// A zero expiry or nil sink disables tracing. No raw provider text is logged.
type LibraryDebugOptions struct {
	Until  time.Time
	Printf func(string, ...any)
}

const libraryDebugRecordLimit = 8 << 10
const libraryDebugActionLimit = 64 << 10

// These objects contain ephemeral secrets solely to veto error classification.
// They must never be formatted or marshaled using their underlying fields.
type libraryTrace struct {
	options LibraryDebugOptions
	clock   func() time.Time
	id      string
	market  string
	used    int
	closed  bool
	secrets []string
	unsafe  bool
	pending *libraryTraceHop
}

func (libraryTrace) String() string               { return "[library trace]" }
func (libraryTrace) GoString() string             { return "[library trace]" }
func (libraryTrace) MarshalJSON() ([]byte, error) { return []byte(`{}`), nil }

type libraryTraceHop struct {
	started time.Time
	record  libraryTraceRecord
}

type libraryTraceRecord struct {
	Event       string          `json:"event"`
	Action      string          `json:"action"`
	Direction   string          `json:"direction"`
	Endpoint    string          `json:"endpoint"`
	Method      string          `json:"method"`
	Path        string          `json:"path"`
	Marketplace string          `json:"marketplace"`
	ElapsedMS   int64           `json:"elapsed_ms"`
	Status      int             `json:"status,omitempty"`
	MediaType   string          `json:"media_type,omitempty"`
	Bytes       int             `json:"body_bytes"`
	Capped      bool            `json:"body_bytes_capped"`
	BodyRead    bool            `json:"body_read"`
	Body        map[string]any  `json:"body,omitempty"`
	Outcome     string          `json:"parse_outcome,omitempty"`
	Stage       LibraryStage    `json:"diagnostic_stage,omitempty"`
	Reason      LibraryReason   `json:"diagnostic_reason,omitempty"`
	Code        LibraryCode     `json:"code,omitempty"`
	Cookies     map[string]bool `json:"known_cookie_presence,omitempty"`
}

func (c *LibraryClient) newTrace() *libraryTrace {
	if c.debug.Printf == nil || !c.clock().Before(c.debug.Until) {
		return nil
	}
	var entropy [16]byte
	if _, err := rand.Read(entropy[:]); err != nil {
		return nil // An unavailable diagnostic must not fail the reader.
	}
	market := "us"
	if c.suffix == "de" {
		market = "de"
	} else if c.suffix != "com" {
		return nil
	}
	t := &libraryTrace{options: c.debug, clock: c.clock, id: hex.EncodeToString(entropy[:]), market: market}
	for _, secret := range c.debugSecrets {
		t.addSecret(secret)
	}
	return t
}

func (t *libraryTrace) active() bool {
	if t == nil || t.closed {
		return false
	}
	if !t.clock().Before(t.options.Until) {
		t.closed = true
		return false
	}
	return true
}

func (t *libraryTrace) addSecret(s string) {
	if s == "" || !t.active() {
		return
	}
	for _, existing := range t.secrets {
		if s == existing {
			return
		}
	}
	if len(s) > 65536 || len(t.secrets) >= 256 {
		t.unsafe = true // Fail closed rather than classify partially screened text.
		return
	}
	t.secrets = append(t.secrets, s)
}

// No strings from a URL, method, header or body become record labels.
func traceEndpoint(path string) (label, method, fixedPath string, stage LibraryStage) {
	switch path {
	case "/ap/exchangetoken/cookies":
		return "cookie_exchange", "POST", "/ap/exchangetoken/cookies", LibraryStageCookieExchange
	case libraryPdocs:
		return "pdocs_page", "GET", libraryPdocs, LibraryStageCSRFPage
	case "/hz/mycd/digital-console/contentlist/booksAll/dateDsc/":
		return "books_page", "GET", "/hz/mycd/digital-console/contentlist/booksAll/dateDsc/", LibraryStageCSRFPage
	case "/hz/mycd/myx":
		return "mycd_page", "GET", "/hz/mycd/myx", LibraryStageCSRFPage
	case "/hz/mycd/digital-console/ajax":
		return "catalog", "POST", "/hz/mycd/digital-console/ajax", LibraryStageCatalogRequest
	}
	return "", "", "", ""
}

func traceCookies(cookies websiteCookies) map[string]bool {
	view := make(map[string]bool, 3)
	for _, name := range []string{"session-id", "at-main", "at-main-de"} {
		_, view[name] = cookies[name]
	}
	return view
}

func (t *libraryTrace) cookies(cookies websiteCookies) {
	if t.active() && t.pending != nil {
		t.pending.record.Cookies = traceCookies(cookies)
	}
}

func (t *libraryTrace) begin(method, path string, bodyBytes int, cookies websiteCookies) *libraryTraceHop {
	if !t.active() {
		return nil
	}
	label, expectedMethod, fixedPath, stage := traceEndpoint(path)
	if label == "" || method != expectedMethod {
		return nil
	}
	r := libraryTraceRecord{Event: "amazon_library_trace", Action: t.id, Direction: "request", Endpoint: label, Method: expectedMethod, Path: fixedPath, Marketplace: t.market, Stage: stage}
	r.Cookies = traceCookies(cookies)
	r.Bytes, r.Capped = traceSize(bodyBytes, 4<<20)
	if method == "POST" {
		r.MediaType = "application/x-www-form-urlencoded"
	}
	if label == "cookie_exchange" {
		domain := ".amazon.com"
		if t.market == "de" {
			domain = ".amazon.de"
		}
		r.Body = map[string]any{"app_name": "Audible", "app_version": "4.60", "source_token": "[REDACTED]", "requested_token_type": "auth_cookies", "source_token_type": "refresh_token", "domain": domain}
	} else if label == "catalog" {
		// These are developer constants, NOT a serialization of the request body.
		r.Body = map[string]any{"activity": "GetContentOwnershipData", "activityInput": json.RawMessage(libraryInput), "csrfToken": "[REDACTED]"}
	}
	t.emit(r)
	r.Direction, r.Body, r.MediaType = "response", nil, "missing"
	h := &libraryTraceHop{started: t.clock(), record: r}
	t.pending = h
	return h
}

func traceSize(n, limit int) (int, bool) {
	if n < 0 {
		return 0, true
	}
	if n > limit {
		return limit, true
	}
	return n, false
}

func traceMediaType(header string) string {
	if header == "" {
		return "missing"
	}
	if len(header) > 256 {
		return "other"
	}
	media, _, err := mime.ParseMediaType(header)
	if err != nil {
		return "invalid"
	}
	switch media {
	case "application/json", "text/html", "text/plain", "application/xhtml+xml":
		return media
	}
	return "other"
}

// capture retains only the sanitized view, never the body, headers or response.
func (t *libraryTrace) capture(h *libraryTraceHop, resp *http.Response, data []byte, read bool, limit int, cookies websiteCookies) {
	if h == nil || !t.active() {
		return
	}
	r := &h.record
	r.ElapsedMS = t.clock().Sub(h.started).Milliseconds()
	if r.ElapsedMS < 0 {
		r.ElapsedMS = 0
	} else if r.ElapsedMS > 30000 {
		r.ElapsedMS = 30000
	}
	r.Bytes, r.Capped = traceSize(len(data), limit)
	r.BodyRead = read
	r.Cookies = traceCookies(cookies)
	if resp != nil {
		if resp.StatusCode >= 100 && resp.StatusCode <= 599 {
			r.Status = resp.StatusCode
		}
		r.MediaType = traceMediaType(resp.Header.Get("Content-Type"))
		for i, raw := range resp.Header.Values("Set-Cookie") {
			if i >= 100 || len(raw) > 8192 {
				t.unsafe = true
				break
			}
			if cookie, err := http.ParseSetCookie(raw); err == nil {
				t.addSecret(cookie.Value)
			} else {
				t.unsafe = true
			}
		}
	}
	for _, cookie := range cookies {
		t.addSecret(cookie.Value)
	}
	if !read || r.Capped {
		return
	}
	if r.Endpoint == "catalog" || r.Endpoint == "cookie_exchange" {
		r.Body = t.jsonView(data, r.Endpoint == "catalog")
	} else {
		csrf := false
		if utf8.Valid(data) {
			for _, re := range libraryCSRF {
				match := re.FindSubmatch(data)
				if len(match) > 1 && utf8.RuneCount(match[1]) > 4 {
					csrf = true
				}
			}
		}
		r.Body = map[string]any{"utf8": utf8.Valid(data), "csrf_pattern_present": csrf, "challenge_present": challenge(data)}
	}
}

func (t *libraryTrace) finish(stage LibraryStage, err error, outcome string) {
	if !t.active() || t.pending == nil {
		return
	}
	h := t.pending
	t.pending = nil
	r := h.record
	if stage.Valid() {
		r.Stage = stage
	}
	switch outcome {
	case "accepted", "csrf_found", "csrf_missing":
		r.Outcome = outcome
	}
	if err != nil {
		r.Outcome = "rejected"
		if e, ok := err.(*LibraryError); ok && e != nil {
			switch e.Code {
			case LibraryMissingRefreshToken, LibraryInvalidCredentials, LibraryUnauthorized, LibraryForbidden, LibraryRateLimited, LibraryRedirectRejected, LibraryChallenge, LibraryUnsupportedResponse, LibraryUnavailable:
				r.Code = e.Code
			}
			r.Reason = e.CatalogReason()
		}
	}
	t.emit(r)
}

func (t *libraryTrace) emit(r libraryTraceRecord) {
	if !t.active() {
		return
	}
	b, err := json.Marshal(r)
	// Reserve space for the standard Go logger timestamp/prefix and newline.
	const overhead = 128
	if err != nil || len(b)+overhead > libraryDebugRecordLimit || t.used+len(b)+overhead > libraryDebugActionLimit || !t.active() {
		return
	}
	t.used += len(b) + overhead
	// A broken optional diagnostic sink must not change provider-reader behavior.
	defer func() { _ = recover() }()
	t.options.Printf("%s", b)
}

func traceType(v any) string {
	switch v.(type) {
	case nil:
		return "null"
	case bool:
		return "boolean"
	case string:
		return "string_redacted"
	case json.Number:
		return "number_redacted"
	case []any:
		return "array_redacted"
	case map[string]any:
		return "object_redacted"
	}
	return "redacted"
}

func traceSuccess(v any) string {
	if b, ok := v.(bool); ok {
		if b {
			return "true"
		}
		return "false"
	}
	return traceType(v)
}

func (t *libraryTrace) jsonView(data []byte, catalog bool) map[string]any {
	root, err := strictLibraryJSON(data)
	if err != nil {
		return map[string]any{"structure": "invalid_json_object"}
	}
	view := map[string]any{"structure": "object", "unknown_fields": "redacted"}
	if !catalog {
		// Never descend into cookie groups or copy their names or values.
		if response, exists := root["response"]; exists {
			view["response"] = traceType(response)
			if r, ok := response.(map[string]any); ok {
				if tokens, exists := r["tokens"]; exists {
					view["tokens"] = traceType(tokens)
					if tokens, ok := tokens.(map[string]any); ok {
						if cookies, exists := tokens["cookies"]; exists {
							view["cookies"] = traceType(cookies)
						}
					}
				}
			}
		}
		return view
	}
	t.catalogView(view, root)
	if nested, exists := root["GetContentOwnershipData"]; exists {
		view["GetContentOwnershipData"] = traceType(nested)
		if m, ok := nested.(map[string]any); ok {
			n := map[string]any{"structure": "object", "unknown_fields": "redacted"}
			t.catalogView(n, m)
			view["GetContentOwnershipData"] = n
		}
	}
	return view
}

func (t *libraryTrace) catalogView(view, m map[string]any) {
	if v, exists := m["success"]; exists {
		view["success"] = traceSuccess(v)
	}
	if v, exists := m["items"]; exists {
		view["items"] = traceType(v) // No array traversal, values or item count.
	}
	// Opportunistic fixed error slots, not a claim about a provider error schema.
	// Unknown keys (including within an error object) are never reflected.
	for _, key := range []string{"error", "code", "message", "errorCode", "errorMessage", "errorType"} {
		if v, exists := m[key]; exists {
			field := t.errorField(v)
			if key == "error" {
				if obj, ok := v.(map[string]any); ok {
					for _, sub := range []string{"code", "type", "message", "errorCode", "errorMessage"} {
						if value, exists := obj[sub]; exists {
							field[sub] = t.errorField(value)
						}
					}
				}
			}
			view[key] = field
		}
	}
}

func (t *libraryTrace) errorField(v any) map[string]any {
	field := map[string]any{"type": traceType(v)}
	s, ok := v.(string)
	if !ok || t.unsafe || len(s) > 256 || !utf8.ValidString(s) {
		return field
	}
	lower := strings.ToLower(s)
	for _, secret := range t.secrets {
		// The input is capped at 256 bytes. Avoid allocating large lowercased
		// key/token copies that cannot possibly occur in such an input.
		if len(secret) <= 3*len(s) && (strings.Contains(s, secret) || strings.Contains(lower, strings.ToLower(secret))) {
			return field
		}
	}
	// Exact whole-value category vocabulary: never copy or regex-scrub arbitrary
	// messages. Emails, URLs, UUIDs, identifiers, unknown words, control chars,
	// extra text and punctuation cannot match a category. This establishes no cause.
	category := ""
	switch lower {
	case "invalid request", "invalid_request", "invalidrequest", "invalidrequestexception":
		category = "invalid_request"
	case "invalid csrf token", "csrf token is invalid", "invalid_csrf_token":
		category = "invalid_csrf_token"
	case "invalid token", "invalid_token":
		category = "invalid_token"
	case "expired token", "expired_token":
		category = "expired_token"
	case "session expired", "session_expired":
		category = "session_expired"
	case "unauthorized", "not authorized":
		category = "unauthorized"
	case "forbidden", "access denied", "access_denied":
		category = "access_denied"
	case "missing parameter", "missing_parameter":
		category = "missing_parameter"
	case "invalid parameter", "invalid_parameter":
		category = "invalid_parameter"
	case "internal error", "internal_error":
		category = "internal_error"
	case "service unavailable", "service_unavailable":
		category = "service_unavailable"
	}
	if category != "" {
		field["category"] = category
	}
	// Lexical hints contain ONLY fixed labels, not fragments or normalized text.
	// Exact word boundaries prevent matches embedded in opaque identifiers.
	// These hints are not a provider error contract or an inferred failure cause.
	words := strings.FieldsFunc(lower, func(r rune) bool {
		return !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_')
	})
	var flags []string
	for _, entry := range []struct{ word, flag string }{
		{"csrf", "mentions_csrf"}, {"clientid", "mentions_client_id"}, {"session", "mentions_session"},
		{"token", "mentions_token"}, {"missing", "mentions_missing"}, {"invalid", "mentions_invalid"},
		{"required", "mentions_required"}, {"unauthorized", "mentions_unauthorized"}, {"forbidden", "mentions_forbidden"},
	} {
		for _, word := range words {
			if word == entry.word {
				flags = append(flags, entry.flag)
				break
			}
		}
	}
	if len(flags) > 0 {
		field["lexical_flags"] = flags
	}
	return field
}
