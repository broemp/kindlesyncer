// Package amazon provides a read-only Cloud Reader adapter.
package amazon

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

type Doer interface {
	Do(*http.Request) (*http.Response, error)
}
type Progress struct {
	ASIN       string  `json:"asin"`
	Position   any     `json:"position"`
	SyncTime   any     `json:"sync_time"`
	DeviceName *string `json:"device_name"`
}

var (
	ErrAuthentication = errors.New("amazon authentication failed")
	ErrChallenge      = errors.New("amazon returned an HTML challenge")
	ErrRateLimit      = errors.New("amazon rate limit")
	ErrNetwork        = errors.New("amazon network failure")
	ErrSchema         = errors.New("amazon invalid response")
	ErrRedirect       = errors.New("amazon redirect rejected")
	asinPattern       = regexp.MustCompile(`^[A-Za-z0-9]{10}$`)
	integerPattern    = regexp.MustCompile(`^-?(0|[1-9][0-9]*)$`)
)

type Client struct {
	cookie, token string
	client        Doer
}

func validHeader(s string) bool {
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
func New(cookie, deviceSessionToken string, client Doer) (*Client, error) {
	if !validHeader(cookie) || !validHeader(deviceSessionToken) {
		return nil, errors.New("invalid amazon credentials")
	}
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	if h, ok := client.(*http.Client); ok {
		copy := *h
		copy.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		client = &copy
	}
	return &Client{cookie, deviceSessionToken, client}, nil
}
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
func rawValue(v json.RawMessage, optional bool) (any, bool) {
	if len(v) == 0 || string(v) == "null" {
		return nil, optional
	}
	var s string
	if json.Unmarshal(v, &s) == nil {
		return s, s != ""
	}
	if integerPattern.Match(v) {
		return json.Number(string(v)), true
	}
	return nil, false
}
func (c *Client) ReadProgress(ctx context.Context, asin string) (*Progress, error) {
	if !asinPattern.MatchString(asin) {
		return nil, errors.New("invalid asin")
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	q := url.Values{"asin": {asin}, "clientVersion": {"20000100"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://read.amazon.com/service/mobile/reader/startReading?"+q.Encode(), nil)
	if err != nil {
		return nil, ErrNetwork
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Cookie", c.cookie)
	req.Header.Set("x-adp-session-token", c.token)
	res, err := c.client.Do(req)
	if err != nil {
		if res != nil && res.Body != nil {
			res.Body.Close()
		}
		return nil, ErrNetwork
	}
	if res == nil {
		return nil, ErrNetwork
	}
	if res.Body != nil {
		defer res.Body.Close()
	}
	switch {
	case res.StatusCode >= 300 && res.StatusCode < 400:
		return nil, ErrRedirect
	case res.StatusCode == 401 || res.StatusCode == 403:
		return nil, ErrAuthentication
	case res.StatusCode == 429:
		return nil, ErrRateLimit
	case res.StatusCode != 200:
		return nil, ErrNetwork
	}
	if res.Body == nil {
		return nil, ErrSchema
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 1024*1024+1))
	if err != nil {
		return nil, ErrNetwork
	}
	if len(b) > 1024*1024 {
		return nil, ErrSchema
	}
	low := strings.ToLower(strings.TrimLeft(string(b), " \t\r\n\v\f"))
	for _, p := range []string{"<!doctype html", "<html", "<head", "<body"} {
		if strings.HasPrefix(low, p) {
			return nil, ErrChallenge
		}
	}
	if !utf8.Valid(b) || !boundedJSON(b) {
		return nil, ErrSchema
	}
	var top map[string]json.RawMessage
	if json.Unmarshal(b, &top) != nil || len(top["lastPageReadData"]) == 0 || bytes.Equal(top["lastPageReadData"], []byte("null")) {
		return nil, ErrSchema
	}
	var last map[string]json.RawMessage
	if json.Unmarshal(top["lastPageReadData"], &last) != nil || last == nil {
		return nil, ErrSchema
	}
	pos, ok := rawValue(last["position"], false)
	if !ok {
		return nil, ErrSchema
	}
	sync, ok := rawValue(last["syncTime"], true)
	if !ok {
		return nil, ErrSchema
	}
	var device *string
	if d := last["deviceName"]; len(d) > 0 && string(d) != "null" {
		var s string
		if json.Unmarshal(d, &s) != nil || s == "" {
			return nil, ErrSchema
		}
		device = &s
	}
	return &Progress{asin, pos, sync, device}, nil
}
