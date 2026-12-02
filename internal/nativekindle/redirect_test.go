package nativekindle

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"io"
	"net/http"
	"strings"
	"testing"

	"kindlesyncer/internal/registration"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestHTTPClientRejectsRedirect(t *testing.T) {
	key, _ := rsa.GenerateKey(rand.Reader, 1024)
	creds := &registration.Credentials{ADPToken: "secret", DevicePrivateKey: base64.StdEncoding.EncodeToString(x509.MarshalPKCS1PrivateKey(key))}
	calls := 0
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 302, Header: http.Header{"Location": []string{"https://evil.invalid/"}}, Body: io.NopCloser(strings.NewReader("secret")), Request: r}, nil
	})
	c, e := New(creds, &http.Client{Transport: transport}, nil)
	if e != nil {
		t.Fatal(e)
	}
	_, e = c.ReadProgress(context.Background(), "ABCDEFGHI1")
	if e == nil || e.Error() != string(RedirectRejected) || calls != 1 {
		t.Fatalf("redirect: %v calls=%d", e, calls)
	}
}
