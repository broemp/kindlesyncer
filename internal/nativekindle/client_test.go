package nativekindle

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strings"
	"testing"
	"time"

	"kindlesyncer/internal/registration"
)

type doerFunc func(*http.Request) (*http.Response, error)

func (f doerFunc) Do(r *http.Request) (*http.Response, error) { return f(r) }
func TestRequestAndKeys(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		t.Fatal(err)
	}
	der := x509.MarshalPKCS1PrivateKey(key)
	pk8, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	formats := []string{base64.StdEncoding.EncodeToString(der), base64.StdEncoding.EncodeToString(pk8), string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: der})), string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pk8}))}
	now := time.Date(2025, 1, 2, 3, 4, 5, 123456789, time.UTC)
	d := doerFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != "https://cde-ta-g7g.amazon.com/FionaCDEServiceEngine/sidecar?type=PDOC&key=ABCDEFGHI1" || r.Method != "GET" || r.Body != nil {
			t.Fatal("wrong request")
		}
		date := "2025-01-02T03:04:05.123456+00:00Z"
		if r.Header.Get("x-adp-token") != "secret" || r.Header.Get("x-adp-alg") != "SHA256withRSA:1.0" {
			t.Fatal("headers")
		}
		signature := r.Header.Get("x-adp-signature")
		if !strings.HasSuffix(signature, ":"+date) {
			t.Fatal("date")
		}
		sig, e := base64.StdEncoding.DecodeString(strings.TrimSuffix(signature, ":"+date))
		if e != nil {
			t.Fatal(e)
		}
		hash := sha256.Sum256([]byte("GET\n/FionaCDEServiceEngine/sidecar?type=PDOC&key=ABCDEFGHI1\n" + date + "\n\nsecret"))
		if e = rsa.VerifyPKCS1v15(&key.PublicKey, crypto.SHA256, hash[:], sig); e != nil {
			t.Fatal(e)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"payload":{"records":[{"type":"kindle.lpr","location":900719925474099312345}]}}`))}, nil
	})
	for _, f := range formats {
		c, e := New(&registration.Credentials{ADPToken: "secret", DevicePrivateKey: f}, d, func() time.Time { return now })
		if e != nil {
			t.Fatal(e)
		}
		p, e := c.ReadProgress(context.Background(), "ABCDEFGHI1")
		if e != nil || p.Location != "900719925474099312345" || p.LocationKind != "integer" {
			t.Fatalf("%+v %v", p, e)
		}
		if strings.Contains(fmt.Sprintf("%#v %v", c, c), "secret") {
			t.Fatal("leak")
		}
	}
	for _, f := range []string{formats[0] + "AAAA", formats[2] + "junk"} {
		if _, e := New(&registration.Credentials{ADPToken: "secret", DevicePrivateKey: f}, d, nil); e == nil {
			t.Fatal("accepted junk")
		}
	}
}
func TestProbeIdentifierBoundariesAndSignature(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		t.Fatal(err)
	}
	creds := &registration.Credentials{ADPToken: "secret", DevicePrivateKey: base64.StdEncoding.EncodeToString(x509.MarshalPKCS1PrivateKey(key))}
	now := time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, id := range []string{"ABCDEFGHI1", "abcdefghi1", "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567", "abcdefghijklmnopqrstuvwxyz234567"} {
		calls := 0
		c, err := New(creds, doerFunc(func(r *http.Request) (*http.Response, error) {
			calls++
			path := "/FionaCDEServiceEngine/sidecar?type=PDOC&key=" + id
			if r.Method != "GET" || r.URL.RequestURI() != path {
				t.Fatalf("request mismatch: %s %s", r.Method, r.URL.RequestURI())
			}
			date := "2025-01-02T03:04:05.000000+00:00Z"
			parts := strings.Split(r.Header.Get("x-adp-signature"), ":"+date)
			if len(parts) != 2 || parts[1] != "" {
				t.Fatal("signature date")
			}
			sig, e := base64.StdEncoding.DecodeString(parts[0])
			if e != nil {
				t.Fatal(e)
			}
			digest := sha256.Sum256([]byte("GET\n" + path + "\n" + date + "\n\nsecret"))
			if e = rsa.VerifyPKCS1v15(&key.PublicKey, crypto.SHA256, digest[:], sig); e != nil {
				t.Fatal(e)
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"payload":{"records":[{"type":"kindle.lpr","location":1}]}}`))}, nil
		}), func() time.Time { return now })
		if err != nil {
			t.Fatal(err)
		}
		if _, err = c.ReadProgress(context.Background(), id); err != nil || calls != 1 {
			t.Fatalf("%q: %v calls=%d", id, err, calls)
		}
	}
	calls := 0
	c, err := New(creds, doerFunc(func(*http.Request) (*http.Response, error) { calls++; return nil, errors.New("unexpected") }), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"", strings.Repeat("a", 9), strings.Repeat("a", 11), strings.Repeat("a", 31), strings.Repeat("a", 33), "abcdefghé", "abcdefghi/", "abcdefghi?", "abcdefghi&", "abcdefghi\n", "abcdefghi "} {
		if _, err := c.ReadProgress(context.Background(), id); err == nil || calls != 0 {
			t.Fatalf("invalid %q: %v calls=%d", id, err, calls)
		}
	}
}

func TestClientFormattingRedactsValueAndPointer(t *testing.T) {
	const token = "synthetic-token-marker"
	const keyMarker = "123456789012345678901234567890123456789"
	keyValue, ok := new(big.Int).SetString(keyMarker, 10)
	if !ok {
		t.Fatal("invalid synthetic key marker")
	}
	client := &Client{token: token, key: &rsa.PrivateKey{D: keyValue}}
	for _, tc := range []struct {
		name  string
		value any
	}{
		{"pointer", client},
		{"value", *client},
	} {
		for _, verb := range []string{"%v", "%+v", "%#v"} {
			t.Run(tc.name+verb, func(t *testing.T) {
				got := fmt.Sprintf(verb, tc.value)
				if strings.Contains(got, token) || strings.Contains(got, keyMarker) || strings.Contains(got, keyValue.Text(16)) || got != "nativekindle.Client" {
					t.Fatal("client formatting did not redact synthetic credentials")
				}
			})
		}
	}
}

func TestParse(t *testing.T) {
	cases := []struct {
		body     string
		code     Code
		location string
	}{
		{`{"payload":{"records":[{"type":"kindle.lpr","location":"000123","creationTime":"original"}]}}`, "", "000123"},
		{`{"payload":{"records":[]}}`, NoProgress, ""}, {`{}`, UnsupportedResponse, ""},
		{`{"payload":{"records":[{"type":"kindle.lpr","location":1},{"type":"kindle.lpr","location":2}]}}`, AmbiguousProgress, ""},
		{`{"x":{"a":1,"\u0061":2},"payload":{"records":[]}}`, UnsupportedResponse, ""},
		{`{"payload":{"records":[{"type":"kindle.lpr","location":1.0}]}}`, UnsupportedResponse, ""},
		{strings.Repeat("[", 34) + "0" + strings.Repeat("]", 34), UnsupportedResponse, ""},
	}
	for _, tc := range cases {
		p, e := parse([]byte(tc.body), time.Time{})
		if tc.code == "" {
			if e != nil || p.Location != tc.location || p.LocationKind != "numeric_string" || p.CreationTime != "original" {
				t.Fatalf("%+v %v", p, e)
			}
		} else {
			var ne *Error
			if !errors.As(e, &ne) || ne.Code != tc.code {
				t.Fatalf("%s: %v", tc.body, e)
			}
		}
	}
}
func TestStatusAndCancellation(t *testing.T) {
	key, _ := rsa.GenerateKey(rand.Reader, 1024)
	creds := &registration.Credentials{ADPToken: "secret", DevicePrivateKey: base64.StdEncoding.EncodeToString(x509.MarshalPKCS1PrivateKey(key))}
	for status, code := range map[int]Code{301: RedirectRejected, 401: Unauthorized, 403: Forbidden, 429: RateLimited, 500: Unavailable} {
		c, _ := New(creds, doerFunc(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader("secret"))}, nil
		}), nil)
		_, e := c.ReadProgress(context.Background(), "ABCDEFGHI1")
		if e.Error() != string(code) {
			t.Fatal(e)
		}
	}
	c, _ := New(creds, doerFunc(func(r *http.Request) (*http.Response, error) {
		<-r.Context().Done()
		return nil, fmt.Errorf("secret %s", r.URL)
	}), nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, e := c.ReadProgress(ctx, "ABCDEFGHI1")
	if e.Error() != string(Unavailable) {
		t.Fatal(e)
	}
	c, _ = New(creds, doerFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(strings.Repeat("x", (1<<20)+1)))}, nil
	}), nil)
	_, e = c.ReadProgress(context.Background(), "ABCDEFGHI1")
	if e.Error() != string(UnsupportedResponse) {
		t.Fatal(e)
	}
}
