package connect

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"kindlesyncer/internal/kosync"
)

func TestManualTLSWire(t *testing.T) {
	for _, tc := range []struct {
		name, ack, expectedAck string
		status                 int
		initialize, uncertain  bool
	}{
		{"standard", `{"document":"ExampleDoc_1","timestamp":124}`, "standard", 200, false, false},
		{"grimmory", `{"status":"progress updated"}`, "grimmory_status", 200, false, false},
		{"applied-malformed-ack", `{"status":"unexpected"}`, "none", 200, false, true},
		{"applied-put-401", `{"error":"synthetic-private-error"}`, "none", 401, false, true},
		{"applied-put-403", `{"error":"synthetic-private-error"}`, "none", 403, false, true},
		{"initialize-404", `{"status":"progress updated"}`, "grimmory_status", 200, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var reads, writes atomic.Int32
			provider := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("x-auth-user") != "ExampleReader" || r.Header.Get("x-auth-key") != "5f4dcc3b5aa765d61d8327deb882cf99" || r.Header.Get("Accept") != "application/vnd.koreader.v1+json" {
					t.Error("manual requests changed authentication representation")
				}
				w.Header().Set("Content-Type", "application/json")
				switch {
				case r.Method == "GET" && r.URL.RequestURI() == "/api/koreader/syncs/progress/ExampleDoc_1":
					n := reads.Add(1)
					if n < 3 && tc.initialize {
						w.WriteHeader(404)
						_, _ = w.Write([]byte(`{"error":"synthetic-private-error"}`))
						return
					}
					p := manualBaseline()
					if n == 3 {
						p = manualDesired()
						p.Percentage = float64(float32(p.Percentage))
					}
					_ = json.NewEncoder(w).Encode(p)
				case r.Method == "PUT" && r.URL.RequestURI() == "/api/koreader/syncs/progress":
					writes.Add(1)
					var body map[string]json.RawMessage
					if r.Header.Get("Content-Type") != "application/json" || json.NewDecoder(r.Body).Decode(&body) != nil || len(body) != 5 {
						t.Error("PUT must contain exactly the five standard KOReader fields")
					}
					for key, expected := range map[string]string{"document": "ExampleDoc_1", "progress": "/body/p[2].0", "device": "ManualExample", "device_id": "ManualExampleID"} {
						var value string
						if json.Unmarshal(body[key], &value) != nil || value != expected {
							t.Error("PUT local position/device field changed")
						}
					}
					var percentage float64
					if json.Unmarshal(body["percentage"], &percentage) != nil || percentage != .42 {
						t.Error("PUT must use the user-confirmed fractional percentage")
					}
					w.WriteHeader(tc.status)
					_, _ = w.Write([]byte(tc.ack))
				default:
					t.Error("unexpected provider call: no Auth/native/catalog/progress extras allowed")
					w.WriteHeader(500)
				}
			}))
			defer provider.Close()
			client, err := kosync.New(provider.URL+"/api/koreader/", "ExampleReader", kosync.PasswordKey("password"), "ManualExample", "ManualExampleID", provider.Client())
			if err != nil {
				t.Fatal(err)
			}
			h, _, c, s := manualHandler(t, client)
			p := prepareManual(t, h, c, s)
			if reads.Load() != 1 || writes.Load() != 0 || p.Initialize != tc.initialize {
				t.Fatal("prepare performed more than the one target GET")
			}
			w := commitManual(h, c, s, p.Token, tc.initialize)
			r := checkManualResult(t, w, 200, "verified", true, true)
			if r.Acknowledgment != tc.expectedAck || r.Uncertain != tc.uncertain || reads.Load() != 3 || writes.Load() != 1 {
				t.Fatal("TLS manual path did not perform exactly GET, GET, PUT, GET")
			}
			if strings.Contains(w.Body.String(), "synthetic-private-error") || strings.Contains(w.Body.String(), p.Token) {
				t.Fatal("raw provider error or plan token leaked")
			}
		})
	}
}

func TestManualTLSReadAuthenticationIsNotAppLogout(t *testing.T) {
	for _, status := range []int{401, 403} {
		var reads atomic.Int32
		provider := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "GET" || r.URL.RequestURI() != "/api/koreader/syncs/progress/ExampleDoc_1" {
				t.Error("prepare made a non-target-read request")
			}
			reads.Add(1)
			w.WriteHeader(status)
			_, _ = w.Write([]byte("synthetic-private-error"))
		}))
		client, err := kosync.New(provider.URL+"/api/koreader", "ExampleReader", "synthetic-key", "ManualExample", "ManualExampleID", provider.Client())
		if err != nil {
			t.Fatal(err)
		}
		h, _, c, s := manualHandler(t, client)
		w := request(h, "POST", "/api/sync/manual/prepare", manualPrepareBody, c, s, nil)
		r := checkManualResult(t, w, 502, "", false, false)
		if r.Code != "manual_target_authentication" || reads.Load() != 1 || strings.Contains(w.Body.String(), "synthetic-private-error") {
			t.Fatal("provider authentication must be a fixed domain error")
		}
		if w := request(h, "GET", "/api/session", "", c, "", nil); w.Code != 200 {
			t.Fatal("provider authentication error ended the app session")
		}
		provider.Close()
	}
}

// Compile-time coverage that the real client is the same read/write primitive
// used by manual plans, not a separate unreviewed wire implementation.
var _ manualWriter = (*kosync.Client)(nil)
