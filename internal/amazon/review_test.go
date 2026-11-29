package amazon

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestExactResponseKeyAndChallengeWhitespace(t *testing.T) {
	for _, tc := range []struct {
		body     string
		position string
		err      error
	}{
		{`{"lastPageReadData":{"position":"good"},"lastpagereaddata":{"position":"bad"}}`, "good", nil},
		{`{"lastpagereaddata":{"position":"bad"}}`, "", ErrSchema},
		{"\f<html>secret", "", ErrChallenge},
		{"\v<!doctype html>secret", "", ErrChallenge},
	} {
		c, _ := New("cookie", "token", fake(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
		}))
		p, err := c.ReadProgress(context.Background(), "B012345678")
		if !errors.Is(err, tc.err) {
			t.Fatalf("body %q: %v", tc.body, err)
		}
		if err == nil && (p == nil || p.Position != tc.position) {
			t.Fatalf("unexpected progress: %+v", p)
		}
	}
}

type countingBody struct{ n int }

func (b *countingBody) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 'x'
	}
	b.n += len(p)
	return len(p), nil
}
func (b *countingBody) Close() error { return nil }
func TestInjectedBodyReadBound(t *testing.T) {
	b := &countingBody{}
	c, _ := New("cookie", "token", fake(func(*http.Request) (*http.Response, error) { return &http.Response{StatusCode: 200, Body: b}, nil }))
	_, err := c.ReadProgress(context.Background(), "B012345678")
	if !errors.Is(err, ErrSchema) || b.n != 1024*1024+1 {
		t.Fatalf("err %v read %d", err, b.n)
	}
}

func TestTLSRedirectBlocked(t *testing.T) {
	var forwarded atomic.Int32
	target := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { forwarded.Add(1) }))
	defer target.Close()
	source := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "cookie" || r.Header.Get("x-adp-session-token") != "token" {
			t.Error("missing credentials")
		}
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer source.Close()
	h := source.Client()
	tr := h.Transport.(*http.Transport).Clone()
	tr.TLSClientConfig.ServerName = "127.0.0.1"
	dialer := &net.Dialer{}
	tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if addr == "read.amazon.com:443" {
			addr = source.Listener.Addr().String()
		}
		return dialer.DialContext(ctx, network, addr)
	}
	h.Transport = tr
	c, _ := New("cookie", "token", h)
	_, err := c.ReadProgress(context.Background(), "B012345678")
	if !errors.Is(err, ErrRedirect) || forwarded.Load() != 0 {
		t.Fatalf("redirect: %v, forwarded %d", err, forwarded.Load())
	}
}
