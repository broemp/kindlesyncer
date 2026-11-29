package kosync

import (
	"context"
	"errors"
	"io"
	"math"
	"net/http"
	"strings"
	"testing"
)

type fake func(*http.Request) (*http.Response, error)

func (f fake) Do(r *http.Request) (*http.Response, error) { return f(r) }
func TestWire(t *testing.T) {
	body := `{}`
	calls := 0
	c, e := New("https://example.test/base/", "alice", "key", "reader", "id", fake(func(r *http.Request) (*http.Response, error) {
		calls++
		if !strings.HasPrefix(r.URL.String(), "https://example.test/base/") {
			t.Fatal(r.URL)
		}
		if r.URL.Path == "/base/healthcheck" && r.Header.Get("x-auth-key") != "" {
			t.Fatal("health credentials")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	}))
	if e != nil {
		t.Fatal(e)
	}
	p, e := c.ReadProgress(context.Background(), "abc")
	if e != nil || p != nil {
		t.Fatal(p, e)
	}
	body = `{"state":"OK"}`
	if ok, e := c.Health(context.Background()); !ok || e != nil {
		t.Fatal(e)
	}
	body = `{"authorized":"OK"}`
	if ok, e := c.Auth(context.Background()); !ok || e != nil {
		t.Fatal(e)
	}
	body = `{"document":"abc","timestamp":123}`
	if _, e = c.WriteProgress(context.Background(), "abc", "/x", .5); e != nil {
		t.Fatal(e)
	}
	if calls != 4 || PasswordKey("password") != "5f4dcc3b5aa765d61d8327deb882cf99" {
		t.Fatal("wire")
	}
}
func TestMalformed(t *testing.T) {
	for _, body := range []string{`[]`, `null`, `{"document":"abc","progress":"p"}`, `{"document":"abc","progress":"p","percentage":null}`, `{"document":"abc","progress":"p","percentage":true}`, `{"document":"abc","progress":"p","percentage":1e999}`, `{"document":"abc","progress":"p","percentage":1.1}`, strings.Repeat("[", 2000), strings.Repeat("x", 1024*1024+1)} {
		c, _ := New("https://example.test", "u", "k", "d", "i", fake(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
		}))
		_, e := c.ReadProgress(context.Background(), "abc")
		if !errors.Is(e, ErrProtocol) {
			t.Fatalf("expected protocol: %v", e)
		}
	}
}
func TestInputsAndStatus(t *testing.T) {
	for _, u := range []string{"http://example.test", "https://u:p@example.test", "https://example.test/?x=y", "https://example.test:99999"} {
		if _, e := New(u, "u", "k", "d", "i", nil); e == nil {
			t.Fatal(u)
		}
	}
	calls := 0
	c, _ := New("https://example.test", "u", "k", "d", "i", fake(func(*http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 503, Body: io.NopCloser(strings.NewReader("secret"))}, nil
	}))
	_, e := c.WriteProgress(context.Background(), "abc", "x", .5)
	if !errors.Is(e, ErrTransient) || calls != 1 || strings.Contains(e.Error(), "secret") {
		t.Fatal(e)
	}
	if _, e = c.WriteProgress(context.Background(), "abc", "x", math.NaN()); e == nil {
		t.Fatal("NaN")
	}
	if _, e = c.ReadProgress(context.Background(), "../x"); e == nil {
		t.Fatal("document")
	}
}
