package amazon

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type fake func(*http.Request) (*http.Response, error)

func (f fake) Do(r *http.Request) (*http.Response, error) { return f(r) }
func TestRead(t *testing.T) {
	body := `{"lastPageReadData":{"position":12345678901234567890,"syncTime":"001","deviceName":"reader"}}`
	c, _ := New("cookie", "token", fake(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != "https://read.amazon.com/service/mobile/reader/startReading?asin=B012345678&clientVersion=20000100" || r.Header.Get("Cookie") != "cookie" {
			t.Fatal("request")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	}))
	p, e := c.ReadProgress(context.Background(), "B012345678")
	if e != nil || p.Position != json.Number("12345678901234567890") || p.SyncTime != "001" {
		t.Fatalf("%+v %v", p, e)
	}
}
func TestErrors(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
		want   error
	}{{200, `{}`, ErrSchema}, {200, `{"lastPageReadData":{"position":true}}`, ErrSchema}, {200, `{"lastPageReadData":{"position":1.0}}`, ErrSchema}, {200, `{"lastPageReadData":{"position":null}}`, ErrSchema}, {200, strings.Repeat("[", 2000), ErrSchema}, {200, strings.Repeat("x", 1024*1024+1), ErrSchema}, {200, "<html>secret", ErrChallenge}, {401, "secret", ErrAuthentication}, {429, "secret", ErrRateLimit}, {302, "secret", ErrRedirect}, {500, "secret", ErrNetwork}} {
		c, _ := New("cookie", "token", fake(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
		}))
		_, e := c.ReadProgress(context.Background(), "B012345678")
		if !errors.Is(e, tc.want) || strings.Contains(e.Error(), "secret") {
			t.Fatalf("%v", e)
		}
	}
}
