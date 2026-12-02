package connect

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"kindlesyncer/internal/config"
	"kindlesyncer/internal/kosync"
)

func TestKosyncHTTPAuthContracts(t *testing.T) {
	for _, tc := range []struct {
		name       string
		status     int
		body       string
		credential string
		state      string
	}{
		{"standard", 200, `{"authorized":"OK"}`, `"password":"password"`, "connected"},
		{"grimmory-password", 200, `{"username":"ExampleReader"}`, `"password":"password"`, "connected"},
		{"grimmory-direct-key", 200, `{"username":"ExampleReader"}`, `"key":"5f4dcc3b5aa765d61d8327deb882cf99"`, "connected"},
		{"wrong-identity", 200, `{"username":"OtherReader"}`, `"password":"password"`, "configured"},
		{"duplicate-identities", 200, `{"username":"OtherReader","username":"ExampleReader"}`, `"password":"password"`, "configured"},
		{"explicit-rejection", 200, `{"authorized":"NO","username":"ExampleReader"}`, `"password":"password"`, "configured"},
		{"unknown-field", 200, `{"username":"ExampleReader","error":"denied"}`, `"password":"password"`, "configured"},
		{"unauthorized", 401, `{"username":"ExampleReader"}`, `"password":"password"`, "needs_reauth"},
		{"forbidden", 403, `{"username":"ExampleReader"}`, `"password":"password"`, "needs_reauth"},
		{"server-error", 500, `{"username":"ExampleReader"}`, `"password":"password"`, "cooldown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			provider := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.Method != http.MethodGet || r.URL.RequestURI() != "/api/koreader/users/auth" {
					t.Error("connection test must only call the auth route")
				}
				if r.Header.Get("x-auth-user") != "ExampleReader" || r.Header.Get("x-auth-key") != "5f4dcc3b5aa765d61d8327deb882cf99" || r.Header.Get("Accept") != "application/vnd.koreader.v1+json" {
					t.Error("saved password or direct key did not reach the existing auth contract")
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer provider.Close()
			m, err := NewManager(testVault(t), config.Credentials{}, Factories{
				Kosync: func(c config.Credentials) (KosyncReader, error) {
					return kosync.New(c.KosyncURL, c.KosyncUser, c.KosyncKey, "ExampleDevice", "ExampleID", provider.Client())
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			h, err := NewHandler("admin-secret", m, HTTPOptions{})
			if err != nil {
				t.Fatal(err)
			}
			cookie, csrf := login(t, h)
			body := `{"url":"` + provider.URL + `/api/koreader/","username":"ExampleReader",` + tc.credential + `}`
			if w := request(h, "PUT", "/api/connections/kosync", body, cookie, csrf, nil); w.Code != 200 || m.Status().Kosync.State != "configured" {
				t.Fatal("save must configure without verifying")
			}
			if calls.Load() != 0 {
				t.Fatal("save contacted the provider")
			}
			w := request(h, "POST", "/api/connections/kosync/test", `{}`, cookie, csrf, nil)
			var got Status
			if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil || got.Kosync.State != tc.state || m.Status().Kosync.State != tc.state {
				t.Fatalf("connection test HTTP status %d, state %q; want HTTP 200, state %q", w.Code, got.Kosync.State, tc.state)
			}
			if calls.Load() != 1 {
				t.Fatal("connection test must make exactly one provider request")
			}
			for _, private := range []string{"ExampleReader", "OtherReader", "5f4dcc3b5aa765d61d8327deb882cf99", tc.body} {
				if strings.Contains(w.Body.String(), private) {
					t.Fatal("connection status exposed identity, key or provider body")
				}
			}
		})
	}
}
