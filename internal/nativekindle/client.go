// Package nativekindle implements an experimental read-only PDOC observer.
package nativekindle

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"kindlesyncer/internal/registration"
)

type Doer interface {
	Do(*http.Request) (*http.Response, error)
}
type Code string

const (
	InvalidASIN         Code = "invalid_asin"
	InvalidCredentials  Code = "invalid_credentials"
	Unauthorized        Code = "unauthorized"
	Forbidden           Code = "forbidden"
	RateLimited         Code = "rate_limited"
	RedirectRejected    Code = "redirect_rejected"
	Unavailable         Code = "unavailable"
	UnsupportedResponse Code = "unsupported_response"
	NoProgress          Code = "no_progress"
	AmbiguousProgress   Code = "ambiguous_progress"
)

type Error struct{ Code Code }

func (e *Error) Error() string { return string(e.Code) }
func failure(c Code) error     { return &Error{Code: c} }

type Client struct {
	token string
	key   *rsa.PrivateKey
	doer  Doer
	clock func() time.Time
}

func (Client) String() string                { return "nativekindle.Client" }
func (Client) GoString() string              { return "nativekindle.Client" }
func (*Client) MarshalJSON() ([]byte, error) { return []byte(`{}`), nil }

type Progress struct {
	Experimental bool   `json:"experimental"`
	ReadOnly     bool   `json:"read_only"`
	ContentType  string `json:"content_type"`
	RecordType   string `json:"record_type"`
	Location     string `json:"location"`
	LocationKind string `json:"location_kind"`
	CreationTime string `json:"creation_time,omitempty"`
	ObservedAt   string `json:"observed_at"`
}

func New(creds *registration.Credentials, doer Doer, clock func() time.Time) (*Client, error) {
	if creds == nil || len(creds.ADPToken) == 0 || len(creds.ADPToken) > 65536 || strings.ContainsAny(creds.ADPToken, "\r\n") {
		return nil, failure(InvalidCredentials)
	}
	// Header values must be valid HTTP field values.
	for _, r := range creds.ADPToken {
		if (r < 32 && r != '\t') || r == 127 {
			return nil, failure(InvalidCredentials)
		}
	}
	key, err := registration.ParseDevicePrivateKey(creds.DevicePrivateKey)
	if err != nil {
		return nil, failure(InvalidCredentials)
	}
	if doer == nil {
		doer = &http.Client{}
	}
	if hc, ok := doer.(*http.Client); ok {
		clone := *hc
		clone.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		if clone.Timeout == 0 || clone.Timeout > 30*time.Second {
			clone.Timeout = 30 * time.Second
		}
		doer = &clone
	}
	if clock == nil {
		clock = time.Now
	}
	return &Client{token: creds.ADPToken, key: key, doer: doer, clock: clock}, nil
}
func (c *Client) ReadProgress(ctx context.Context, asin string) (*Progress, error) {
	if len(asin) != 10 && len(asin) != 32 {
		return nil, failure(InvalidASIN)
	}
	for i := 0; i < len(asin); i++ {
		b := asin[i]
		if !((b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')) {
			return nil, failure(InvalidASIN)
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	path := "/FionaCDEServiceEngine/sidecar?type=PDOC&key=" + asin
	now := c.clock().UTC()
	date := now.Format("2006-01-02T15:04:05.000000") + "+00:00Z"
	digest := sha256.Sum256([]byte("GET\n" + path + "\n" + date + "\n\n" + c.token))
	sig, err := rsa.SignPKCS1v15(rand.Reader, c.key, crypto.SHA256, digest[:])
	if err != nil {
		return nil, failure(InvalidCredentials)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://cde-ta-g7g.amazon.com"+path, nil)
	if err != nil {
		return nil, failure(Unavailable)
	}
	req.Header.Set("x-adp-token", c.token)
	req.Header.Set("x-adp-alg", "SHA256withRSA:1.0")
	req.Header.Set("x-adp-signature", base64.StdEncoding.EncodeToString(sig)+":"+date)
	resp, err := c.doer.Do(req)
	if err != nil {
		if resp != nil && resp.Body != nil {
			resp.Body.Close()
		}
		return nil, failure(Unavailable)
	}
	if resp == nil {
		return nil, failure(Unavailable)
	}
	if resp.Body == nil {
		return nil, failure(UnsupportedResponse)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode >= 300 && resp.StatusCode < 400:
		return nil, failure(RedirectRejected)
	case resp.StatusCode == 401:
		return nil, failure(Unauthorized)
	case resp.StatusCode == 403:
		return nil, failure(Forbidden)
	case resp.StatusCode == 429:
		return nil, failure(RateLimited)
	case resp.StatusCode < 200 || resp.StatusCode >= 300:
		return nil, failure(Unavailable)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, (1<<20)+1))
	if err != nil || len(body) > 1<<20 {
		return nil, failure(UnsupportedResponse)
	}
	return parse(body, now)
}

// readValue enforces global duplicate-key, nesting and element limits before extraction.
func readValue(d *json.Decoder, depth int, count *int) (any, error) {
	if depth > 32 {
		return nil, failure(UnsupportedResponse)
	}
	*count++
	if *count > 10000 {
		return nil, failure(UnsupportedResponse)
	}
	t, err := d.Token()
	if err != nil {
		return nil, err
	}
	delim, ok := t.(json.Delim)
	if !ok {
		return t, nil
	}
	switch delim {
	case '{':
		m := map[string]any{}
		for d.More() {
			k, err := d.Token()
			if err != nil {
				return nil, err
			}
			s, ok := k.(string)
			if !ok {
				return nil, failure(UnsupportedResponse)
			}
			if _, exists := m[s]; exists {
				return nil, failure(UnsupportedResponse)
			}
			v, err := readValue(d, depth+1, count)
			if err != nil {
				return nil, err
			}
			m[s] = v
		}
		t, err = d.Token()
		if err != nil || t != json.Delim('}') {
			return nil, failure(UnsupportedResponse)
		}
		return m, nil
	case '[':
		a := []any{}
		for d.More() {
			v, err := readValue(d, depth+1, count)
			if err != nil {
				return nil, err
			}
			a = append(a, v)
		}
		t, err = d.Token()
		if err != nil || t != json.Delim(']') {
			return nil, failure(UnsupportedResponse)
		}
		return a, nil
	}
	return nil, failure(UnsupportedResponse)
}
func parse(body []byte, now time.Time) (*Progress, error) {
	d := json.NewDecoder(strings.NewReader(string(body)))
	d.UseNumber()
	n := 0
	root, err := readValue(d, 0, &n)
	if err != nil {
		return nil, failure(UnsupportedResponse)
	}
	if _, err = d.Token(); err != io.EOF {
		return nil, failure(UnsupportedResponse)
	}
	obj, ok := root.(map[string]any)
	if !ok {
		return nil, failure(UnsupportedResponse)
	}
	payload, ok := obj["payload"].(map[string]any)
	if !ok {
		return nil, failure(UnsupportedResponse)
	}
	records, ok := payload["records"].([]any)
	if !ok || len(records) > 1000 {
		return nil, failure(UnsupportedResponse)
	}
	var match map[string]any
	matches := 0
	for _, v := range records {
		r, ok := v.(map[string]any)
		if !ok {
			return nil, failure(UnsupportedResponse)
		}
		typ, ok := r["type"].(string)
		if !ok {
			return nil, failure(UnsupportedResponse)
		}
		if typ == "kindle.lpr" {
			matches++
			match = r
		}
	}
	if matches == 0 {
		return nil, failure(NoProgress)
	}
	if matches > 1 {
		return nil, failure(AmbiguousProgress)
	}
	var location, kind string
	switch v := match["location"].(type) {
	case json.Number:
		location = string(v)
		kind = "integer"
	case string:
		location = v
		kind = "numeric_string"
	default:
		return nil, failure(UnsupportedResponse)
	}
	if len(location) == 0 {
		return nil, failure(UnsupportedResponse)
	}
	for i := range len(location) {
		if location[i] < '0' || location[i] > '9' {
			return nil, failure(UnsupportedResponse)
		}
	}
	creation := ""
	if v, exists := match["creationTime"]; exists {
		var ok bool
		creation, ok = v.(string)
		if !ok || len(creation) > 1024 {
			return nil, failure(UnsupportedResponse)
		}
	}
	return &Progress{Experimental: true, ReadOnly: true, ContentType: "PDOC", RecordType: "kindle.lpr", Location: location, LocationKind: kind, CreationTime: creation, ObservedAt: now.UTC().Format(time.RFC3339Nano)}, nil
}
