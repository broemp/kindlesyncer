package connect

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"kindlesyncer/internal/registration"
)

func startMarketplace(t *testing.T, h http.Handler, cookie *http.Cookie, csrf, selection string) string {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"confirm_device_registration": true, "marketplace": selection})
	w := request(h, "POST", "/api/amazon/registration/start", string(body), cookie, csrf, nil)
	var result struct {
		ID          string `json:"transaction_id"`
		URL         string `json:"login_url"`
		Marketplace string `json:"marketplace"`
	}
	want := selection
	if want == "" {
		want = "us"
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.ID == "" || result.Marketplace != want {
		t.Fatal("unable to start selected marketplace")
	}
	u, err := url.Parse(result.URL)
	host := "www.amazon.com"
	if want == "de" {
		host = "www.amazon.de"
	}
	if err != nil || u.Scheme != "https" || u.Host != host || u.Path != "/ap/signin" {
		t.Fatal("start returned an inconsistent regional link")
	}
	return result.ID
}

func regionalSuccessFixture(t *testing.T) []byte {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		t.Fatal("unable to generate synthetic private key")
	}
	private := string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}))
	body, _ := json.Marshal(map[string]any{"response": map[string]any{"success": map[string]any{"tokens": map[string]any{"mac_dms": map[string]string{"adp_token": registrationSecret, "device_private_key": private}}}}})
	return body
}

func TestRegionalRegistrationBackendPersistsSelectedProfile(t *testing.T) {
	fixture := regionalSuccessFixture(t)
	for _, tc := range []struct{ selection, host, endpoint, domain string }{
		{"", "www.amazon.com", "https://api.amazon.com/auth/register", ".amazon.com"},
		{"us", "www.amazon.com", "https://api.amazon.com/auth/register", ".amazon.com"},
		{"de", "www.amazon.de", "https://api.amazon.de/auth/register", ".amazon.de"},
	} {
		t.Run("selection_"+tc.selection, func(t *testing.T) {
			logs := captureRegistrationLogs(t)
			h, m, _, _ := testHandler(t)
			calls := 0
			h.options.Registration = registration.New(registrationDoer(func(r *http.Request) (*http.Response, error) {
				calls++
				var payload struct {
					Cookies struct {
						Domain string `json:"domain"`
					} `json:"cookies"`
				}
				if r.URL.String() != tc.endpoint || json.NewDecoder(r.Body).Decode(&payload) != nil || payload.Cookies.Domain != tc.domain {
					t.Fatal("backend exchanged against the wrong regional profile")
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(fixture)), Request: r}, nil
			}))
			cookie, csrf := login(t, h)
			id := startMarketplace(t, h, cookie, csrf, tc.selection)
			landing := "https://" + tc.host + "/ap/maplanding?openid.oa2.authorization_code=" + registrationSecret
			// Completion has no marketplace selector: profile comes from its tx.
			body, _ := json.Marshal(map[string]string{"transaction_id": id, "landing_url": landing, "marketplace": "us"})
			if w := request(h, "POST", "/api/amazon/registration/complete", string(body), cookie, csrf, nil); w.Code != 400 || calls != 0 {
				t.Fatal("completion accepted an extra marketplace field")
			}
			assertRegistrationLogs(t, logs, registrationStartLog, "event=registration_complete code=registration_request_invalid http_status=0 upstream_status=0")
			logs.Reset()
			body, _ = json.Marshal(map[string]string{"transaction_id": id, "landing_url": landing})
			w := request(h, "POST", "/api/amazon/registration/complete", string(body), cookie, csrf, nil)
			want, _ := registration.ParseMarketplace(tc.selection)
			if w.Code != 200 || calls != 1 || m.Status().Registration.Marketplace != want || m.creds.Native.Marketplace != want || m.Status().Amazon.State != "not_configured" {
				t.Fatal("regional completion did not persist its selected profile")
			}
			loaded, ok, err := m.vault.load()
			if err != nil || !ok || loaded.Native.Marketplace != want {
				t.Fatal("regional credentials did not survive vault reload")
			}
			assertRegistrationLogs(t, logs, registrationSavedLog)
			request(h, "GET", "/api/connections", "", cookie, "", nil)
			assertRegistrationLogs(t, logs, registrationSavedLog)
			if strings.Contains(w.Body.String(), registrationSecret) || strings.Contains(logs.String(), registrationSecret) || strings.Contains(logs.String(), id) {
				t.Fatal("regional success exposed sensitive data")
			}
		})
	}
}

type countingRegionalBegin struct {
	fakeRegistration
	begins int
}

func (f *countingRegionalBegin) BeginForMarketplace(value string) (*registration.Transaction, string, error) {
	f.begins++
	return f.fakeRegistration.BeginForMarketplace(value)
}

func TestUnknownMarketplaceRejectedBeforeClient(t *testing.T) {
	logs := captureRegistrationLogs(t)
	h, _, _, _ := testHandler(t)
	f := &countingRegionalBegin{}
	h.options.Registration = f
	cookie, csrf := login(t, h)
	for _, input := range []string{registrationSecret, "DE", "de ", "fr", "__proto__", "https://www.amazon.de"} {
		logs.Reset()
		body, _ := json.Marshal(map[string]any{"confirm_device_registration": true, "marketplace": input})
		w := request(h, "POST", "/api/amazon/registration/start", string(body), cookie, csrf, nil)
		if w.Code != 400 || f.begins != 0 || f.calls != 0 || len(h.transactions) != 0 || !strings.Contains(w.Body.String(), "registration_marketplace_unsupported") || strings.Contains(w.Body.String(), registrationSecret) {
			t.Fatal("unknown marketplace was not rejected before registration")
		}
		assertRegistrationLogs(t, logs, "event=registration_start code=registration_marketplace_unsupported http_status=400 upstream_status=0")
	}
	logs.Reset()
	w := request(h, "POST", "/api/amazon/registration/start", `{"confirm_device_registration":false,"marketplace":"de"}`, cookie, csrf, nil)
	if w.Code != 400 || f.begins != 0 {
		t.Fatal("DE selection bypassed explicit consent")
	}
	assertRegistrationLogs(t, logs, "event=registration_start code=registration_consent_required http_status=400 upstream_status=0")
}

func TestDECrossLocaleSessionReplayAndExpiry(t *testing.T) {
	logs := captureRegistrationLogs(t)
	h, _, _, _ := testHandler(t)
	now := time.Unix(1000, 0)
	h.options.Clock = func() time.Time { return now }
	calls := 0
	h.options.Registration = registration.New(registrationDoer(func(*http.Request) (*http.Response, error) {
		calls++
		t.Fatal("invalid transaction contacted upstream")
		return nil, nil
	}))
	cookie, csrf := login(t, h)
	other, otherCSRF := login(t, h)
	id := startMarketplace(t, h, cookie, csrf, "de")
	logs.Reset()
	body := `{"transaction_id":"` + id + `","landing_url":"` + diagnosticLanding + `"}`
	if w := request(h, "POST", "/api/amazon/registration/complete", body, other, otherCSRF, nil); w.Code != 400 || calls != 0 {
		t.Fatal("cross-session DE transaction was accepted")
	}
	assertRegistrationLogs(t, logs, "event=registration_complete code=registration_transaction_invalid http_status=400 upstream_status=0")
	logs.Reset()
	if w := request(h, "POST", "/api/amazon/registration/complete", body, cookie, csrf, nil); w.Code != 400 || !strings.Contains(w.Body.String(), "registration_marketplace_mismatch") || strings.Contains(w.Body.String(), registrationSecret) {
		t.Fatal("cross-locale landing URL was not safely rejected")
	}
	assertRegistrationLogs(t, logs, "event=registration_complete code=registration_marketplace_mismatch http_status=400 upstream_status=0")
	logs.Reset()
	body = strings.Replace(body, "www.amazon.com", "www.amazon.de", 1)
	if w := request(h, "POST", "/api/amazon/registration/complete", body, cookie, csrf, nil); w.Code != 400 || calls != 0 {
		t.Fatal("failed cross-locale transaction was replayable")
	}
	assertRegistrationLogs(t, logs, "event=registration_complete code=registration_transaction_invalid http_status=400 upstream_status=0")
	id = startMarketplace(t, h, cookie, csrf, "de")
	logs.Reset()
	now = now.Add(10 * time.Minute)
	body = `{"transaction_id":"` + id + `","landing_url":"https://www.amazon.de/ap/maplanding?openid.oa2.authorization_code=` + registrationSecret + `"}`
	if w := request(h, "POST", "/api/amazon/registration/complete", body, cookie, csrf, nil); w.Code != 400 || calls != 0 {
		t.Fatal("expired DE transaction was accepted")
	}
	assertRegistrationLogs(t, logs, "event=registration_complete code=registration_transaction_invalid http_status=400 upstream_status=0")
}

func TestDEUpstreamFailureLogRedaction(t *testing.T) {
	logs := captureRegistrationLogs(t)
	h, _, _, _ := testHandler(t)
	h.options.Registration = registration.New(registrationDoer(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != "https://api.amazon.de/auth/register" {
			t.Fatal("DE registration used a non-DE endpoint")
		}
		return &http.Response{StatusCode: 400, Body: io.NopCloser(strings.NewReader(`{"code":"` + registrationSecret + `","message":"` + registrationSecret + `"}`)), Header: http.Header{"X-Secret": []string{registrationSecret}}, Request: r}, nil
	}))
	cookie, csrf := login(t, h)
	id := startMarketplace(t, h, cookie, csrf, "de")
	w := request(h, "POST", "/api/amazon/registration/complete", `{"transaction_id":"`+id+`","landing_url":"https://www.amazon.de/ap/maplanding?openid.oa2.authorization_code=`+registrationSecret+`"}`, cookie, csrf, nil)
	if w.Code != 502 || strings.Contains(w.Body.String(), registrationSecret) || !strings.Contains(w.Body.String(), "check Amazon account device management") {
		t.Fatal("DE rejection did not preserve safe guidance")
	}
	assertRegistrationLogs(t, logs, registrationStartLog, "event=registration_complete code=registration_upstream_rejected http_status=502 upstream_status=400 upstream_reason=unknown")
}
