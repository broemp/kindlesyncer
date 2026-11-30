package connect

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kindlesyncer/internal/registration"
)

const registrationSecret = "secret-auth-code-verifier-adp-access-refresh-private-key-cookie-account"
const diagnosticLanding = "https://www.amazon.com/ap/maplanding?openid.oa2.authorization_code=" + registrationSecret

type registrationDoer func(*http.Request) (*http.Response, error)

func (f registrationDoer) Do(r *http.Request) (*http.Response, error) { return f(r) }

type registrationTimeout struct{}

func (registrationTimeout) Error() string   { return registrationSecret }
func (registrationTimeout) Timeout() bool   { return true }
func (registrationTimeout) Temporary() bool { return false }

func TestRegistrationDiagnosticHTTPResponses(t *testing.T) {
	logs := captureRegistrationLogs(t)
	cases := []struct {
		name, input, body string
		upstream          int
		err               error
		status            int
		code              registration.Code
	}{
		{name: "missing code", input: "https://www.amazon.com/ap/maplanding", status: 400, code: registration.CodeMissingCode},
		{name: "wrong host", input: "https://evil.example/ap/maplanding?code=" + registrationSecret, status: 400, code: registration.CodeWrongHost},
		{name: "marketplace", input: "https://www.amazon.co.uk/ap/maplanding?code=" + registrationSecret, status: 400, code: registration.CodeUnsupportedMarketplace},
		{name: "wrong path", input: "https://www.amazon.com/ap/signin?code=" + registrationSecret, status: 400, code: registration.CodeWrongPath},
		{name: "duplicate", input: diagnosticLanding + "&openid.oa2.authorization_code=x", status: 400, code: registration.CodeDuplicateParameter},
		{name: "network", err: &url.Error{Op: "POST", URL: diagnosticLanding, Err: errors.New(registrationSecret)}, status: 502, code: registration.CodeNetwork},
		{name: "timeout", err: registrationTimeout{}, status: 504, code: registration.CodeTimeout},
		{name: "cancel", err: fmt.Errorf("%s: %w", registrationSecret, context.Canceled), status: 408, code: registration.CodeCanceled},
		{name: "redirect", upstream: 302, body: registrationSecret, status: 502, code: registration.CodeRedirect},
		{name: "reported private code", upstream: 400, body: `{"response":{"error":{"code":"InvalidToken","message":"` + registrationSecret + `"}}}`, status: 502, code: registration.CodeUpstreamRejected},
		{name: "reported standard code", upstream: 400, body: `{"response":{"error":{"code":"invalid_grant","message":"` + registrationSecret + `"}}}`, status: 502, code: registration.CodeUpstreamRejected},
		{name: "HTTP rejection", upstream: 403, body: `{"code":"` + registrationSecret + `","message":"` + registrationSecret + `"}`, status: 502, code: registration.CodeUpstreamRejected},
		{name: "ambiguous HTTP error", upstream: 503, body: `{"code":"` + registrationSecret + `","message":"` + registrationSecret + `"}`, status: 502, code: registration.CodeUpstreamRejected},
		{name: "malformed JSON", upstream: 200, body: registrationSecret, status: 502, code: registration.CodeMalformedResponse},
		{name: "oversize", upstream: 200, body: strings.Repeat("x", (1<<20)+1), status: 502, code: registration.CodeOversizedResponse},
		{name: "Amazon error envelope", upstream: 200, body: `{"response":{"error":{"code":"` + registrationSecret + `","message":"` + registrationSecret + `"}}}`, status: 502, code: registration.CodeAmazonError},
		{name: "missing credentials", upstream: 200, body: `{}`, status: 502, code: registration.CodeMissingCredentials},
		{name: "invalid key", upstream: 200, body: `{"response":{"success":{"tokens":{"mac_dms":{"adp_token":"` + registrationSecret + `","device_private_key":"` + registrationSecret + `"}}}}}`, status: 502, code: registration.CodeInvalidPrivateKey},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			logs.Reset()
			h, m, _, _ := testHandler(t)
			calls := 0
			secrets := []string{registrationSecret}
			h.options.Registration = registration.New(registrationDoer(func(r *http.Request) (*http.Response, error) {
				calls++
				var payload struct {
					Auth map[string]string `json:"auth_data"`
				}
				if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
					t.Fatal(err)
				}
				secrets = append(secrets, payload.Auth["code_verifier"])
				if tc.err != nil {
					return nil, tc.err
				}
				return &http.Response{StatusCode: tc.upstream, Header: http.Header{"X-Secret": []string{registrationSecret}}, Body: io.NopCloser(strings.NewReader(tc.body)), Request: r}, nil
			}))
			cookie, csrf := login(t, h)
			id := startRegistration(t, h, cookie, csrf)
			secrets = append(secrets, id, cookie.Value, csrf, "admin-secret")
			input := tc.input
			if input == "" {
				input = diagnosticLanding
			}
			body, _ := json.Marshal(map[string]string{"transaction_id": id, "landing_url": input})
			// CSRF rejection must not consume the transaction or exchange its code.
			if w := request(h, "POST", "/api/amazon/registration/complete", string(body), cookie, "", nil); w.Code != 403 || calls != 0 {
				t.Fatal("CSRF protection changed")
			}
			w := request(h, "POST", "/api/amazon/registration/complete", string(body), cookie, csrf, nil)
			var diagnostic map[string]string
			if json.Unmarshal(w.Body.Bytes(), &diagnostic) != nil || w.Code != tc.status || diagnostic["code"] != string(tc.code) || diagnostic["error"] == "" || len(diagnostic) != 2 {
				t.Fatal("incorrect safe diagnostic", w.Code, w.Body)
			}
			if !strings.Contains(diagnostic["error"], "Begin again") || w.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("missing retry or cache guidance")
			}
			if tc.input == "" && !strings.Contains(diagnostic["error"], "check Amazon account device management before retrying") {
				t.Fatal("missing warning about possible remote registration")
			}
			if tc.upstream >= 500 && strings.Contains(diagnostic["error"], "Amazon rejected") {
				t.Fatal("ambiguous server error stated definitive rejection")
			}
			for _, secret := range secrets {
				if secret != "" && (strings.Contains(w.Body.String(), secret) || strings.Contains(fmt.Sprint(w.Header()), secret) || strings.Contains(logs.String(), secret)) {
					t.Fatal("secret exposed in response or log")
				}
			}
			if tc.input != "" && calls != 0 {
				t.Fatal("invalid input contacted upstream")
			}
			upstream := 0
			if tc.code == registration.CodeRedirect || tc.code == registration.CodeUpstreamRejected {
				upstream = tc.upstream
			}
			completionLog := fmt.Sprintf("event=registration_complete code=%s http_status=%d upstream_status=%d", tc.code, tc.status, upstream)
			if tc.code == registration.CodeUpstreamRejected {
				reason := "unknown"
				if tc.name == "reported standard code" {
					reason = "invalid_grant"
				} else if tc.name == "reported private code" {
					reason = "amazon_invalid_token"
				}
				completionLog += " upstream_reason=" + reason
			}
			assertRegistrationLogs(t, logs, registrationStartLog, completionLog)
			beforeReplay := calls
			if replay := request(h, "POST", "/api/amazon/registration/complete", string(body), cookie, csrf, nil); replay.Code != 400 || !strings.Contains(replay.Body.String(), "registration_transaction_invalid") || calls != beforeReplay {
				t.Fatal("failed transaction was replayable")
			}
			assertRegistrationLogs(t, logs, registrationStartLog, completionLog, "event=registration_complete code=registration_transaction_invalid http_status=400 upstream_status=0")
			if m.Status().Registration.State != "not_registered" {
				t.Fatal("failed exchange persisted credentials")
			}
		})
	}
}

func TestRegistrationUnknownClientFailureAndNilResult(t *testing.T) {
	for _, f := range []*fakeRegistration{{err: errors.New(registrationSecret)}, {complete: func(context.Context) (*registration.Credentials, error) { return nil, nil }}} {
		h, _, _, _ := testHandler(t)
		h.options.Registration = f
		cookie, csrf := login(t, h)
		id := startRegistration(t, h, cookie, csrf)
		w := request(h, "POST", "/api/amazon/registration/complete", `{"transaction_id":"`+id+`","landing_url":"`+registrationSecret+`"}`, cookie, csrf, nil)
		if w.Code != 502 || !strings.Contains(w.Body.String(), "registration_failed") || strings.Contains(w.Body.String(), registrationSecret) {
			t.Fatal("unknown client failure exposed", w.Code, w.Body)
		}
	}
}

func TestRegistrationMalformedKeyResponsesAreSanitized(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		t.Fatal("unable to generate synthetic key")
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal("unable to encode synthetic key")
	}
	validPEM := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	trailingDER := append(append([]byte(nil), der...), 0)
	for _, tc := range []struct{ name, key string }{
		{"trailing_der_bare", base64.StdEncoding.EncodeToString(trailingDER)},
		{"trailing_der_pem", string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: trailingDER}))},
		{"malformed_pem_prefix", "-----BEGIN GARBAGE-----\n!\n-----END GARBAGE-----\n" + validPEM},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, m, _, _ := testHandler(t)
			h.options.Registration = registration.New(registrationDoer(func(r *http.Request) (*http.Response, error) {
				body, _ := json.Marshal(map[string]any{"response": map[string]any{"success": map[string]any{"tokens": map[string]any{"mac_dms": map[string]string{"adp_token": registrationSecret, "device_private_key": tc.key}}}}})
				return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(body)), Request: r}, nil
			}))
			cookie, csrf := login(t, h)
			id := startRegistration(t, h, cookie, csrf)
			w := request(h, "POST", "/api/amazon/registration/complete", `{"transaction_id":"`+id+`","landing_url":"`+diagnosticLanding+`"}`, cookie, csrf, nil)
			if w.Code != 502 || !strings.Contains(w.Body.String(), "registration_private_key_invalid") || !strings.Contains(w.Body.String(), "check Amazon account device management before retrying") || m.Status().Registration.State != "not_registered" {
				t.Fatal("malformed key response was not rejected safely")
			}
			for _, secret := range []string{registrationSecret, base64.StdEncoding.EncodeToString(der)[:40], "-----BEGIN", "GARBAGE"} {
				if strings.Contains(w.Body.String(), secret) {
					t.Fatal("malformed key response exposed a secret")
				}
			}
		})
	}
}

func TestRegistrationBareDERPersistsAndStorageFailureWarns(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		t.Fatal(err)
	}
	bare := base64.StdEncoding.EncodeToString(x509.MarshalPKCS1PrivateKey(key))
	for _, brokenStorage := range []bool{false, true} {
		t.Run(fmt.Sprint(brokenStorage), func(t *testing.T) {
			logs := captureRegistrationLogs(t)
			h, m, _, _ := testHandler(t)
			h.options.Registration = registration.New(registrationDoer(func(r *http.Request) (*http.Response, error) {
				body, _ := json.Marshal(map[string]any{"response": map[string]any{"success": map[string]any{"tokens": map[string]any{"mac_dms": map[string]string{"adp_token": registrationSecret, "device_private_key": bare}}}}})
				return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(body)), Request: r}, nil
			}))
			cookie, csrf := login(t, h)
			id := startRegistration(t, h, cookie, csrf)
			if brokenStorage {
				// A directory cannot be atomically replaced by the encrypted vault.
				m.vault.path = filepath.Join(t.TempDir(), registrationSecret)
				if err := os.Mkdir(m.vault.path, 0700); err != nil {
					t.Fatal(err)
				}
			}
			w := request(h, "POST", "/api/amazon/registration/complete", `{"transaction_id":"`+id+`","landing_url":"  `+diagnosticLanding+`  "}`, cookie, csrf, nil)
			if brokenStorage {
				if w.Code != 503 || !strings.Contains(w.Body.String(), "registration_storage_failed") || !strings.Contains(w.Body.String(), "check Amazon account device management before retrying") || m.Status().Registration.State != "not_registered" {
					t.Fatal("storage failure not accurately represented", w.Code, w.Body)
				}
			} else if w.Code != 200 || m.Status().Registration.State != "registered_unverified" || m.creds.Native.DevicePrivateKey != bare {
				t.Fatal("valid bare DER registration changed", w.Code, w.Body)
			}
			if brokenStorage {
				assertRegistrationLogs(t, logs, registrationStartLog, "event=registration_complete code=registration_storage_failed http_status=503 upstream_status=0")
			} else {
				assertRegistrationLogs(t, logs, registrationStartLog, registrationSavedLog)
				for _, message := range []string{w.Body.String(), m.Status().Registration.Message} {
					assertRegistrationSavedCopy(t, message)
				}
			}
			// Connection/status polls must never produce registration logs.
			beforePoll := logs.String()
			if status := request(h, "GET", "/api/connections", "", cookie, "", nil); status.Code != 200 || logs.String() != beforePoll {
				t.Fatal("status polling changed registration logs")
			}
			for _, secret := range []string{registrationSecret, bare, id, cookie.Value, csrf, "admin-secret"} {
				if strings.Contains(w.Body.String(), secret) || strings.Contains(logs.String(), secret) {
					t.Fatal("credential, identifier or storage path exposed")
				}
			}
		})
	}
}
