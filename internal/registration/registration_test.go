package registration

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

type doerFunc func(*http.Request) (*http.Response, error)

func (f doerFunc) Do(r *http.Request) (*http.Response, error) { return f(r) }
func response(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}
}

const landing = "https://www.amazon.com/ap/maplanding?openid.oa2.authorization_code=secret-code"

func keyPEM(t *testing.T, pkcs8 bool) string {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		t.Fatal(err)
	}
	b := x509.MarshalPKCS1PrivateKey(key)
	typ := "RSA PRIVATE KEY"
	if pkcs8 {
		b, err = x509.MarshalPKCS8PrivateKey(key)
		if err != nil {
			t.Fatal(err)
		}
		typ = "PRIVATE KEY"
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: typ, Bytes: b}))
}
func success(key string) string {
	b, _ := json.Marshal(map[string]any{"response": map[string]any{"success": map[string]any{"tokens": map[string]any{"mac_dms": map[string]string{"adp_token": "adp-secret", "device_private_key": key}, "bearer": map[string]string{"access_token": "access-secret", "refresh_token": "refresh-secret"}}}}})
	return string(b)
}
func TestFlow(t *testing.T) {
	for _, pkcs8 := range []bool{false, true} {
		t.Run(fmt.Sprint(pkcs8), func(t *testing.T) {
			key := keyPEM(t, pkcs8)
			var tx *Transaction
			c := New(doerFunc(func(r *http.Request) (*http.Response, error) {
				if r.Method != "POST" || r.URL.String() != registerURL || r.Header.Get("Content-Type") != "application/json" {
					t.Fatal("incorrect request")
				}
				deadline, ok := r.Context().Deadline()
				if !ok || time.Until(deadline) > 15*time.Second {
					t.Fatal("missing deadline")
				}
				var p struct {
					Auth         map[string]string `json:"auth_data"`
					Registration map[string]string `json:"registration_data"`
					Requested    []string          `json:"requested_token_type"`
					Cookies      map[string]any    `json:"cookies"`
					Extensions   []string          `json:"requested_extensions"`
				}
				if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
					t.Fatal(err)
				}
				if p.Auth["authorization_code"] != "secret-code" || p.Auth["code_verifier"] != tx.verifier || p.Auth["client_id"] != tx.clientID || p.Auth["code_algorithm"] != "SHA-256" || p.Auth["client_domain"] != "DeviceLegacy" {
					t.Fatal("wrong auth schema")
				}
				if p.Registration["device_serial"] != tx.serial || p.Registration["device_type"] != deviceType || p.Registration["device_name"] != "KindleSyncer (experimental)" || p.Registration["app_name"] != "KindleSyncer" || len(p.Requested) != 4 || len(p.Extensions) != 2 || p.Cookies["domain"] != ".amazon.com" {
					t.Fatal("wrong registration schema")
				}
				return response(200, success(key)), nil
			}))
			var sign string
			var err error
			tx, sign, err = c.Begin()
			if err != nil {
				t.Fatal(err)
			}
			u, err := url.Parse(sign)
			if err != nil || u.Scheme != "https" || u.Host != "www.amazon.com" || u.Path != "/ap/signin" {
				t.Fatal("bad sign-in URL")
			}
			q := u.Query()
			h := sha256.Sum256([]byte(tx.verifier))
			if q.Get("openid.oa2.code_challenge") != base64.RawURLEncoding.EncodeToString(h[:]) || q.Get("openid.oa2.code_challenge_method") != "S256" || q.Get("openid.oa2.client_id") != "device:"+hex.EncodeToString([]byte(tx.serial+"#"+deviceType)) {
				t.Fatal("wrong PKCE or client ID")
			}
			if len(tx.verifier) < 43 || strings.Contains(sign, tx.verifier) || strings.Contains(sign, "secret-code") {
				t.Fatal("secret leaked")
			}
			if _, err := json.Marshal(tx); err == nil {
				t.Fatal("transaction serialized")
			}
			for _, rendered := range []string{fmt.Sprintf("%v", tx), fmt.Sprintf("%+v", tx), fmt.Sprintf("%#v", tx), fmt.Sprintf("%#v", *tx)} {
				if strings.Contains(rendered, tx.verifier) || strings.Contains(rendered, tx.serial) || strings.Contains(rendered, tx.clientID) {
					t.Fatal("transaction formatted with secrets")
				}
			}
			creds, err := c.Complete(context.Background(), tx, landing)
			if err != nil {
				t.Fatal(err)
			}
			if creds.ADPToken != "adp-secret" || creds.DevicePrivateKey != key || creds.AccessToken != "access-secret" || creds.RefreshToken != "refresh-secret" || creds.DeviceSerial != tx.serial {
				t.Fatal("wrong credentials")
			}
		})
	}
}
func TestLandingValidation(t *testing.T) {
	c := New(doerFunc(func(*http.Request) (*http.Response, error) { t.Fatal("invalid URL requested"); return nil, nil }))
	tx, _, _ := c.Begin()
	for _, s := range []string{"", "http://www.amazon.com/ap/maplanding?openid.oa2.authorization_code=x", "https://evil.com/ap/maplanding?openid.oa2.authorization_code=x", "https://www.amazon.com:443/ap/maplanding?openid.oa2.authorization_code=x", "https://user@www.amazon.com/ap/maplanding?openid.oa2.authorization_code=x", landing + "#fragment", landing + "#", landing + "&openid.oa2.authorization_code=y", "https://www.amazon.com/ap/maplanding?authorization_code=x", "https://www.amazon.com/ap/maplanding?openid.oa2.authorization_code=", "https://www.amazon.com/ap/maplanding?openid.oa2.authorization_code=x%zz", "https://www.amazon.com/ap/other?openid.oa2.authorization_code=x", "https://www.amazon.com/ap%2fmaplanding?openid.oa2.authorization_code=x"} {
		if _, err := c.Complete(context.Background(), tx, s); err == nil {
			t.Errorf("accepted %q", s)
		}
	}
}
func TestResponseErrors(t *testing.T) {
	key := keyPEM(t, false)
	cases := []struct {
		name string
		fn   doerFunc
	}{
		{"network", func(*http.Request) (*http.Response, error) { return nil, errors.New("secret-code network secret") }},
		{"redirect", func(*http.Request) (*http.Response, error) { return response(302, "secret-code"), nil }},
		{"auth error", func(*http.Request) (*http.Response, error) { return response(401, "secret-code"), nil }},
		{"json error", func(*http.Request) (*http.Response, error) {
			return response(200, `{"response":{"error":"secret-code"}}`), nil
		}},
		{"malformed", func(*http.Request) (*http.Response, error) { return response(200, "secret-code"), nil }},
		{"large", func(*http.Request) (*http.Response, error) { return response(200, strings.Repeat("x", maxBody+1)), nil }},
		{"missing key", func(*http.Request) (*http.Response, error) { return response(200, success("")), nil }},
		{"invalid key", func(*http.Request) (*http.Response, error) { return response(200, success("bad")), nil }},
		{"missing token", func(*http.Request) (*http.Response, error) {
			return response(200, strings.Replace(success(key), "adp-secret", "", 1)), nil
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := New(tc.fn)
			tx, _, _ := c.Begin()
			creds, err := c.Complete(context.Background(), tx, landing)
			if err == nil || creds != nil || strings.Contains(err.Error(), "secret") {
				t.Fatal("unsafe result", err)
			}
		})
	}
}
func TestConcurrentBegin(t *testing.T) {
	c := New(nil)
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, _, err := c.Begin(); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
}
