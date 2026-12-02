// Package kosync implements explicit-position KOReader synchronization.
package kosync

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type Doer interface {
	Do(*http.Request) (*http.Response, error)
}
type Progress struct {
	Document   string   `json:"document"`
	Progress   string   `json:"progress"`
	Percentage float64  `json:"percentage"`
	Device     *string  `json:"device"`
	DeviceID   *string  `json:"device_id"`
	Timestamp  *float64 `json:"timestamp"`
}
type WriteResult struct {
	// Document is the server echo for standard acknowledgements; for Grimmory it is the associated request value.
	Document        string   `json:"document"`
	Timestamp       *float64 `json:"timestamp"`
	Acknowledgement string   `json:"acknowledgement"`
}

var (
	ErrAuthentication = errors.New("kosync authentication failed")
	ErrTransient      = errors.New("kosync transient failure")
	ErrProtocol       = errors.New("kosync protocol failure")
	// ErrNotFound is specific to an HTTP 404 on a progress GET. It does not
	// distinguish a missing book from missing progress.
	ErrNotFound = errors.New("kosync progress not found")
	documentRE  = regexp.MustCompile(`^[A-Za-z0-9_]+$`)
)

type Client struct {
	base, username, key, device, deviceID string
	client                                Doer
}

func PasswordKey(password string) string {
	sum := md5.Sum([]byte(password))
	return hex.EncodeToString(sum[:])
}
func headerOK(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < 32 || r == 127 {
			return false
		}
	}
	return true
}
func New(baseURL, username, key, device, deviceID string, client Doer) (*Client, error) {
	u, err := url.Parse(baseURL)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" {
		return nil, errors.New("invalid kosync URL")
	}
	if _, err = url.ParseRequestURI(baseURL); err != nil {
		return nil, errors.New("invalid kosync URL")
	}
	if u.Port() != "" {
		p, e := strconv.Atoi(u.Port())
		if e != nil || p < 1 || p > 65535 {
			return nil, errors.New("invalid kosync URL")
		}
	}
	if !headerOK(username) || !headerOK(key) || device == "" || deviceID == "" {
		return nil, errors.New("invalid kosync credentials or device")
	}
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	if h, ok := client.(*http.Client); ok {
		copy := *h
		copy.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		client = &copy
	}
	return &Client{strings.TrimRight(u.String(), "/"), username, key, device, deviceID, client}, nil
}
func (c *Client) request(ctx context.Context, method, path string, payload any, auth bool) (map[string]json.RawMessage, error) {
	return c.requestWithBody(ctx, method, path, payload, auth, nil)
}

// requestWithBody optionally retains the bounded original JSON for member
// validation. The shared map decoder and other requests are unchanged.
func (c *Client) requestWithBody(ctx context.Context, method, path string, payload any, auth bool, responseBody *[]byte) (map[string]json.RawMessage, error) {
	var body io.Reader
	if payload != nil {
		b, e := json.Marshal(payload)
		if e != nil {
			return nil, ErrProtocol
		}
		body = bytes.NewReader(b)
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, e := http.NewRequestWithContext(ctx, method, c.base+path, body)
	if e != nil {
		return nil, ErrProtocol
	}
	req.Header.Set("Accept", "application/vnd.koreader.v1+json")
	if auth {
		req.Header.Set("x-auth-user", c.username)
		req.Header.Set("x-auth-key", c.key)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, e := c.client.Do(req)
	if e != nil {
		if res != nil && res.Body != nil {
			res.Body.Close()
		}
		return nil, ErrTransient
	}
	if res == nil {
		return nil, ErrTransient
	}
	if res.Body != nil {
		defer res.Body.Close()
	}
	switch {
	case res.StatusCode == 401 || res.StatusCode == 403:
		return nil, ErrAuthentication
	case res.StatusCode == 429 || res.StatusCode >= 500 && res.StatusCode <= 599:
		return nil, ErrTransient
	case res.StatusCode == http.StatusNotFound && method == http.MethodGet && strings.HasPrefix(path, "/syncs/progress/"):
		return nil, ErrNotFound
	case res.StatusCode != 200:
		return nil, ErrProtocol
	}
	if res.Body == nil {
		return nil, ErrProtocol
	}
	b, e := io.ReadAll(io.LimitReader(res.Body, 1024*1024+1))
	if e != nil {
		return nil, ErrTransient
	}
	if len(b) > 1024*1024 || !utf8.Valid(b) || !boundedJSON(b) {
		return nil, ErrProtocol
	}
	if responseBody != nil {
		*responseBody = b
	}
	var result map[string]json.RawMessage
	if json.Unmarshal(b, &result) != nil || result == nil {
		return nil, ErrProtocol
	}
	return result, nil
}

// boundedJSON rejects excessively deep structures without interpreting string contents.
func boundedJSON(b []byte) bool {
	depth := 0
	quoted := false
	escaped := false
	for _, c := range b {
		if quoted {
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				quoted = false
			}
			continue
		}
		switch c {
		case '"':
			quoted = true
		case '{', '[':
			depth++
			if depth > 128 {
				return false
			}
		case '}', ']':
			depth--
		}
	}
	return true
}
func str(v json.RawMessage) (string, bool) {
	var s string
	if len(v) == 0 || bytes.Equal(v, []byte("null")) || json.Unmarshal(v, &s) != nil || s == "" {
		return "", false
	}
	return s, true
}
func number(v json.RawMessage) (float64, bool) {
	if len(v) == 0 || bytes.Equal(v, []byte("null")) {
		return 0, false
	}
	var n float64
	if json.Unmarshal(v, &n) != nil || math.IsNaN(n) || math.IsInf(n, 0) {
		return 0, false
	}
	return n, true
}
func optionalString(v json.RawMessage) (*string, bool) {
	if len(v) == 0 || bytes.Equal(v, []byte("null")) {
		return nil, true
	}
	s, ok := str(v)
	return &s, ok
}
func optionalNumber(v json.RawMessage) (*float64, bool) {
	if len(v) == 0 || bytes.Equal(v, []byte("null")) {
		return nil, true
	}
	n, ok := number(v)
	return &n, ok
}
func (c *Client) Health(ctx context.Context) (bool, error) {
	m, e := c.request(ctx, "GET", "/healthcheck", nil, false)
	if e != nil {
		return false, e
	}
	s, _ := str(m["state"])
	if s != "OK" {
		return false, ErrProtocol
	}
	return true, nil
}
func (c *Client) Auth(ctx context.Context) (bool, error) {
	var body []byte
	m, e := c.requestWithBody(ctx, "GET", "/users/auth", nil, true, &body)
	if e != nil {
		return false, e
	}
	if authorized, present := m["authorized"]; present {
		s, _ := str(authorized)
		if s != "OK" {
			return false, ErrProtocol
		}
		return true, nil
	}
	// Grimmory returns only {"username":"..."} on successful authentication.
	// Inspect original members: map decoding would collapse duplicate keys.
	if grimmoryAuth(body, c.username) {
		return true, nil
	}
	return false, ErrProtocol
}

func grimmoryAuth(body []byte, requestedUsername string) bool {
	d := json.NewDecoder(bytes.NewReader(body))
	if token, err := d.Token(); err != nil || token != json.Delim('{') {
		return false
	}
	// Token decodes escaped member names, so escaped duplicates also count.
	if field, err := d.Token(); err != nil || field != "username" {
		return false
	}
	var username string
	if d.Decode(&username) != nil || username == "" || username != requestedUsername || d.More() {
		return false
	}
	if token, err := d.Token(); err != nil || token != json.Delim('}') {
		return false
	}
	var extra any
	return d.Decode(&extra) == io.EOF
}

func (c *Client) ReadProgress(ctx context.Context, document string) (*Progress, error) {
	if !documentRE.MatchString(document) {
		return nil, errors.New("invalid document")
	}
	m, e := c.request(ctx, "GET", "/syncs/progress/"+document, nil, true)
	if e != nil {
		return nil, e
	}
	if len(m) == 0 {
		return nil, nil
	}
	doc, ok := str(m["document"])
	if !ok || doc != document {
		return nil, ErrProtocol
	}
	p, ok := str(m["progress"])
	if !ok {
		return nil, ErrProtocol
	}
	pct, ok := number(m["percentage"])
	if !ok || pct < 0 || pct > 1 {
		return nil, ErrProtocol
	}
	d, ok := optionalString(m["device"])
	if !ok {
		return nil, ErrProtocol
	}
	id, ok := optionalString(m["device_id"])
	if !ok {
		return nil, ErrProtocol
	}
	t, ok := optionalNumber(m["timestamp"])
	if !ok {
		return nil, ErrProtocol
	}
	return &Progress{doc, p, pct, d, id, t}, nil
}

// WriteProgress sends one write without retrying. Errors are unreconciled, not
// definitive failures: the mutation may have applied. Future callers must not
// retry blindly; reconcile by reading. An acknowledgement does not prove device
// navigation or a complete sync.
func (c *Client) WriteProgress(ctx context.Context, document, progress string, percentage float64) (*WriteResult, error) {
	if !documentRE.MatchString(document) || progress == "" || math.IsNaN(percentage) || math.IsInf(percentage, 0) || percentage < 0 || percentage > 1 {
		return nil, errors.New("invalid progress input")
	}
	var body []byte
	m, e := c.requestWithBody(ctx, "PUT", "/syncs/progress", map[string]any{"document": document, "progress": progress, "percentage": percentage, "device": c.device, "device_id": c.deviceID}, true, &body)
	if e != nil {
		return nil, e
	}
	_, hasDocument := m["document"]
	_, hasTimestamp := m["timestamp"]
	if !hasDocument && !hasTimestamp && grimmoryWriteAck(body) {
		return &WriteResult{Document: document, Acknowledgement: "grimmory_status"}, nil
	}
	doc, ok := str(m["document"])
	if !ok || doc != document {
		return nil, ErrProtocol
	}
	t, ok := number(m["timestamp"])
	if !ok {
		return nil, ErrProtocol
	}
	return &WriteResult{Document: doc, Timestamp: &t, Acknowledgement: "standard"}, nil
}

// grimmoryWriteAck inspects original members so duplicate decoded keys cannot
// be hidden by map decoding.
func grimmoryWriteAck(body []byte) bool {
	d := json.NewDecoder(bytes.NewReader(body))
	if token, err := d.Token(); err != nil || token != json.Delim('{') {
		return false
	}
	if field, err := d.Token(); err != nil || field != "status" {
		return false
	}
	var status string
	if d.Decode(&status) != nil || status != "progress updated" || d.More() {
		return false
	}
	if token, err := d.Token(); err != nil || token != json.Delim('}') {
		return false
	}
	var extra any
	return d.Decode(&extra) == io.EOF
}
