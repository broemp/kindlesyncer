package registration

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
)

const malicious = "PRIVATE-secret-code-verifier-token-key-cookie-account"

type secretTimeout struct{}

func (secretTimeout) Error() string   { return malicious }
func (secretTimeout) Timeout() bool   { return true }
func (secretTimeout) Temporary() bool { return false }

type failingBody struct{ err error }

func (b failingBody) Read([]byte) (int, error) { return 0, b.err }
func (failingBody) Close() error               { return nil }

func TestDiagnosticCategoriesAndSanitization(t *testing.T) {
	var logs bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&logs)
	defer log.SetOutput(previous)
	cases := []struct {
		name     string
		input    string
		response *http.Response
		err      error
		code     Code
		status   int
		upstream int
	}{
		{name: "missing", input: "https://www.amazon.com/ap/maplanding?untrusted=" + malicious, code: CodeMissingCode, status: 400},
		{name: "wrong host", input: "https://evil.example/ap/maplanding?code=" + malicious, code: CodeWrongHost, status: 400},
		{name: "marketplace", input: "https://www.amazon.de/ap/maplanding?code=" + malicious, code: CodeMarketplaceMismatch, status: 400},
		{name: "wrong path", input: "https://www.amazon.com/ap/signin?code=" + malicious, code: CodeWrongPath, status: 400},
		{name: "duplicate", input: landing + "&openid.oa2.authorization_code=" + malicious, code: CodeDuplicateParameter, status: 400},
		{name: "duplicate other", input: landing + "&x=1&x=" + malicious, code: CodeDuplicateParameter, status: 400},
		{name: "scheme", input: "http://www.amazon.com/ap/maplanding?code=" + malicious, code: CodeInvalidLandingURL, status: 400},
		{name: "network", err: &url.Error{Op: "POST", URL: malicious, Err: errors.New(malicious)}, code: CodeNetwork, status: 502},
		{name: "timeout", err: &url.Error{Op: "POST", URL: malicious, Err: secretTimeout{}}, code: CodeTimeout, status: 504},
		{name: "deadline", err: fmt.Errorf("%s: %w", malicious, context.DeadlineExceeded), code: CodeTimeout, status: 504},
		{name: "cancel", err: fmt.Errorf("%s: %w", malicious, context.Canceled), code: CodeCanceled, status: 408},
		{name: "redirect", response: response(302, malicious), code: CodeRedirect, status: 502, upstream: 302},
		{name: "rejected", response: response(401, `{"code":"`+malicious+`"}`), code: CodeUpstreamRejected, status: 502, upstream: 401},
		{name: "upstream error", response: response(503, malicious), code: CodeUpstreamRejected, status: 502, upstream: 503},
		{name: "followed redirect", response: &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(malicious)), Request: &http.Request{URL: &url.URL{Scheme: "https", Host: malicious}}}, code: CodeRedirect, status: 502},
		{name: "nil response", code: CodeMalformedResponse, status: 502},
		{name: "nil body", response: &http.Response{StatusCode: 200}, code: CodeMalformedResponse, status: 502},
		{name: "body read", response: &http.Response{StatusCode: 200, Body: failingBody{errors.New(malicious)}}, code: CodeNetwork, status: 502},
		{name: "body timeout", response: &http.Response{StatusCode: 200, Body: failingBody{secretTimeout{}}}, code: CodeTimeout, status: 504},
		{name: "malformed", response: response(200, malicious), code: CodeMalformedResponse, status: 502},
		{name: "too large", response: response(200, strings.Repeat(malicious, maxBody/len(malicious)+1)), code: CodeOversizedResponse, status: 502},
		{name: "envelope", response: response(200, `{"response":{"error":{"code":"`+malicious+`","message":"`+malicious+`"}}}`), code: CodeAmazonError, status: 502},
		{name: "root envelope", response: response(200, `{"error":"`+malicious+`"}`), code: CodeAmazonError, status: 502},
		{name: "missing credentials", response: response(200, `{}`), code: CodeMissingCredentials, status: 502},
		{name: "missing key", response: response(200, success("")), code: CodeMissingCredentials, status: 502},
		{name: "invalid key", response: response(200, success(malicious)), code: CodeInvalidPrivateKey, status: 502},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			c := New(doerFunc(func(*http.Request) (*http.Response, error) {
				calls++
				return tc.response, tc.err
			}))
			tx, _, _ := c.Begin()
			input := tc.input
			if input == "" {
				input = landing
			}
			creds, err := c.Complete(context.Background(), tx, input)
			var typed *Error
			if creds != nil || !errors.As(err, &typed) {
				t.Fatal("expected typed error")
			}
			d := PublicError(fmt.Errorf("%s: %w", malicious, err))
			if d.Code() != tc.code || d.HTTPStatus() != tc.status || d.UpstreamHTTPStatus() != tc.upstream {
				t.Fatalf("unexpected diagnostic: %s/%d/%d", d.Code(), d.HTTPStatus(), d.UpstreamHTTPStatus())
			}
			if tc.input != "" && calls != 0 {
				t.Fatal("invalid input made upstream request")
			}
			encoded, _ := json.Marshal(d)
			for _, rendered := range []string{err.Error(), d.PublicMessage(), string(d.Code()), fmt.Sprintf("%+v", d), fmt.Sprintf("%#v", d), string(encoded)} {
				for _, secret := range []string{malicious, "secret-code", tx.verifier, tx.serial, tx.clientID} {
					if strings.Contains(rendered, secret) {
						t.Fatal("diagnostic exposed secret")
					}
				}
			}
			if !strings.Contains(d.PublicMessage(), "Begin again") {
				t.Fatal("missing consumed-transaction guidance")
			}
		})
	}
	if strings.Contains(logs.String(), malicious) || logs.Len() != 0 {
		t.Fatal("registration wrote unexpected logs")
	}
}

func TestPublicErrorDefaultsAndRemoteWarning(t *testing.T) {
	for _, err := range []error{nil, errors.New(malicious), &Error{code: Code(malicious)}, (*Error)(nil)} {
		d := PublicError(err)
		if d.Code() != CodeFailed || d.HTTPStatus() != 502 || strings.Contains(d.Error(), malicious) {
			t.Fatal("unknown error not safely classified")
		}
	}
	for _, code := range []Code{CodeFailed, CodeTimeout, CodeCanceled, CodeNetwork, CodeMalformedResponse, CodeOversizedResponse, CodeMissingCredentials, CodeInvalidPrivateKey, CodeUpstreamRejected, CodeAmazonError} {
		if !strings.Contains(failure(code).PublicMessage(), "check Amazon account device management before retrying") {
			t.Fatal("missing remote registration warning", code)
		}
	}
}

func TestPrivateKeyEncodingsAndLimits(t *testing.T) {
	for _, format := range []struct {
		name  string
		pkcs8 bool
	}{{"pkcs1", false}, {"pkcs8", true}} {
		t.Run(format.name, func(t *testing.T) {
			pemKey := keyPEM(t, format.pkcs8)
			block, _ := pem.Decode([]byte(pemKey))
			bare := base64.StdEncoding.EncodeToString(block.Bytes)
			for _, tc := range []struct{ name, key string }{
				{"pem", pemKey},
				{"pem_crlf", strings.ReplaceAll(pemKey, "\n", "\r\n")},
				{"pem_outer_whitespace", " \t" + pemKey + "\r\n "},
				{"bare", bare},
				{"bare_outer_whitespace", " \t" + bare + "\r\n "},
			} {
				t.Run("valid_"+tc.name, func(t *testing.T) {
					c := New(doerFunc(func(*http.Request) (*http.Response, error) { return response(200, success(tc.key)), nil }))
					tx, _, _ := c.Begin()
					creds, err := c.Complete(context.Background(), tx, " \r\n"+landing+"\t ")
					if err != nil || creds.DevicePrivateKey != tc.key {
						t.Fatal("valid key encoding rejected")
					}
				})
			}
			// Re-encode the concatenated DER, rather than relying on bare+bare:
			// only DER lengths divisible by three omit base64 padding, so the
			// original malformed fixture sometimes failed at base64 decoding
			// without ever exercising the ASN.1 parser's trailing-data check.
			concatenatedDER := append(append([]byte(nil), block.Bytes...), block.Bytes...)
			trailingDER := append(append([]byte(nil), block.Bytes...), 0)
			for _, tc := range []struct{ name, key string }{
				{"invalid_base64_suffix", bare + "!"},
				{"concatenated_base64", bare + bare},
				{"concatenated_der_bare", base64.StdEncoding.EncodeToString(concatenatedDER)},
				{"concatenated_der_pem", string(pem.EncodeToMemory(&pem.Block{Type: block.Type, Bytes: concatenatedDER}))},
				{"trailing_der_byte_bare", base64.StdEncoding.EncodeToString(trailingDER)},
				{"trailing_der_byte_pem", string(pem.EncodeToMemory(&pem.Block{Type: block.Type, Bytes: trailingDER}))},
				{"internal_base64_newline", bare[:10] + "\n" + bare[10:]},
				{"oversized_key", strings.Repeat("A", maxPrivateKey+1)},
				{"trailing_pem_text", pemKey + malicious},
				{"leading_pem_text", "prefix" + pemKey},
				{"malformed_leading_pem_block", "-----BEGIN GARBAGE-----\nnot base64!\n-----END GARBAGE-----\n" + pemKey},
				{"malformed_same_type_pem_block", "-----BEGIN " + block.Type + "-----\n!\n-----END " + block.Type + "-----\n" + pemKey},
				{"concatenated_pem_blocks", pemKey + pemKey},
			} {
				t.Run("invalid_"+tc.name, func(t *testing.T) {
					if validRSAKey(tc.key) {
						t.Fatal("invalid key accepted")
					}
				})
			}
		})
	}
	ec, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal("unable to generate non-RSA fixture")
	}
	der, err := x509.MarshalPKCS8PrivateKey(ec)
	if err != nil {
		t.Fatal("unable to encode non-RSA fixture")
	}
	for _, tc := range []struct{ name, key string }{
		{"ec_bare", base64.StdEncoding.EncodeToString(der)},
		{"ec_pem", string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))},
		{"non_asn1_bare", "bm90IGEgS0VZ"},
		{"empty", ""},
	} {
		t.Run("invalid_"+tc.name, func(t *testing.T) {
			if validRSAKey(tc.key) {
				t.Fatal("non-RSA key accepted")
			}
		})
	}
}

func TestCanceledContextCannotReturnCredentials(t *testing.T) {
	for _, deadline := range []bool{false, true} {
		var ctx context.Context
		var cancel context.CancelFunc
		expected := CodeCanceled
		if deadline {
			ctx, cancel = context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
			expected = CodeTimeout
		} else {
			ctx, cancel = context.WithCancel(context.Background())
			cancel()
		}
		c := New(doerFunc(func(*http.Request) (*http.Response, error) {
			// Even an injected Doer ignoring context must not produce credentials.
			return response(200, success(keyPEM(t, false))), nil
		}))
		tx, _, _ := c.Begin()
		creds, err := c.Complete(ctx, tx, landing)
		cancel()
		if creds != nil || PublicError(err).Code() != expected {
			t.Fatal("context termination not enforced")
		}
	}
}

func TestSourceMatchingSerialsAreIndependent(t *testing.T) {
	serialRE := regexp.MustCompile(`^[0-9A-F]{32}$`)
	serials, verifiers := map[string]bool{}, map[string]bool{}
	c := New(nil)
	for range 64 {
		tx, _, err := c.Begin()
		if err != nil || !serialRE.MatchString(tx.serial) || serials[tx.serial] || verifiers[tx.verifier] || len(tx.verifier) != 43 {
			t.Fatal("serial format, independent randomness or verifier format invalid")
		}
		serials[tx.serial], verifiers[tx.verifier] = true, true
	}
}
