package registration

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestHTTPClientDoesNotFollowRedirect(t *testing.T) {
	calls := 0
	hc := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: http.StatusFound, Header: http.Header{"Location": []string{"https://evil.example/"}}, Body: io.NopCloser(strings.NewReader("secret")), Request: r}, nil
	})}
	c := New(hc)
	tx, _, _ := c.Begin()
	if _, err := c.Complete(context.Background(), tx, landing); err == nil || calls != 1 {
		t.Fatal("redirect followed or accepted")
	}
	if hc.CheckRedirect != nil {
		t.Fatal("modified caller's client")
	}
}
