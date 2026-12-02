package kosync

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestWriteAcknowledgements(t *testing.T) {
	tests := []struct {
		name, body, ack string
		timestamp       *float64
	}{
		{"standard zero", `{"document":"abc_123","timestamp":0}`, "standard", floatPtr(0)},
		{"standard extras", `{"document":"abc_123","timestamp":123.5,"status":"other","extra":true}`, "standard", floatPtr(123.5)},
		{"grimmory", `{"status":"progress updated"}`, "grimmory_status", nil},
		{"escaped status", `{"sta\u0074us":"progress updated"}`, "grimmory_status", nil},
		{"duplicate matching", `{"status":"progress updated","status":"progress updated"}`, "", nil},
		{"duplicate conflicting", `{"status":"error","status":"progress updated"}`, "", nil},
		{"duplicate escaped", `{"status":"progress updated","sta\u0074us":"progress updated"}`, "", nil},
		{"error status", `{"status":"error"}`, "", nil},
		{"extra error", `{"status":"progress updated","error":"bad"}`, "", nil},
		{"extra field", `{"status":"progress updated","other":1}`, "", nil},
		{"invalid document with status", `{"document":"wrong","timestamp":1,"status":"progress updated"}`, "", nil},
		{"missing timestamp with status", `{"document":"abc_123","status":"progress updated"}`, "", nil},
		{"invalid timestamp with status", `{"timestamp":null,"status":"progress updated"}`, "", nil},
		{"missing timestamp", `{"document":"abc_123"}`, "", nil},
		{"status whitespace", `{"status":" progress updated"}`, "", nil},
		{"status case", `{"status":"Progress updated"}`, "", nil},
		{"status type", `{"status":true}`, "", nil},
		{"empty", ``, "", nil}, {"html", `<html></html>`, "", nil},
		{"malformed", `{"status":`, "", nil},
		{"trailing", `{"status":"progress updated"}{}`, "", nil},
		{"array", `[]`, "", nil},
		{"too large", `{"status":"progress updated","x":"` + strings.Repeat("a", 1024*1024) + `"}`, "", nil},
		{"too deep", `{"x":` + strings.Repeat("[", 129) + `0` + strings.Repeat("]", 129) + `}`, "", nil},
		{"invalid utf8", "{\"status\":\"\xff\"}", "", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPut || r.URL.Path != "/base/syncs/progress" || r.Header.Get("Accept") != "application/vnd.koreader.v1+json" || r.Header.Get("Content-Type") != "application/json" || r.Header.Get("x-auth-user") != "synthetic" || r.Header.Get("x-auth-key") != PasswordKey("synthetic-password") {
					t.Error("incorrect request")
				}
				var payload map[string]any
				if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
					t.Error(err)
				}
				if !reflect.DeepEqual(payload, map[string]any{"document": "abc_123", "progress": "/synthetic", "percentage": 0.5, "device": "test-device", "device_id": "test-id"}) {
					t.Errorf("payload: %#v", payload)
				}
				_, _ = w.Write([]byte(tt.body))
			}))
			defer server.Close()
			c, err := New(server.URL+"/base", "synthetic", PasswordKey("synthetic-password"), "test-device", "test-id", server.Client())
			if err != nil {
				t.Fatal(err)
			}
			got, err := c.WriteProgress(context.Background(), "abc_123", "/synthetic", .5)
			if tt.ack == "" {
				if !errors.Is(err, ErrProtocol) || got != nil {
					t.Fatalf("got %+v, %v", got, err)
				}
				return
			}
			if err != nil || got == nil || got.Document != "abc_123" || got.Acknowledgement != tt.ack || !reflect.DeepEqual(got.Timestamp, tt.timestamp) {
				t.Fatalf("got %+v, %v", got, err)
			}
		})
	}
}
func floatPtr(v float64) *float64 { return &v }

func TestWriteStatusAndInput(t *testing.T) {
	for _, tc := range []struct {
		code int
		want error
	}{{202, ErrProtocol}, {401, ErrAuthentication}, {403, ErrAuthentication}, {429, ErrTransient}, {500, ErrTransient}, {302, ErrProtocol}} {
		t.Run(http.StatusText(tc.code), func(t *testing.T) {
			calls := 0
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				w.WriteHeader(tc.code)
				_, _ = w.Write([]byte(`{"status":"progress updated"}`))
			}))
			defer server.Close()
			c, _ := New(server.URL, "synthetic", "key", "device", "id", server.Client())
			_, err := c.WriteProgress(context.Background(), "abc", "x", .5)
			if !errors.Is(err, tc.want) || calls != 1 {
				t.Fatalf("error %v calls %d", err, calls)
			}
		})
	}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"document":"abc","timestamp":0}`))
	}))
	defer server.Close()
	c, _ := New(server.URL, "synthetic", "key", "device", "id", server.Client())
	for _, p := range []float64{0, 1} {
		if _, err := c.WriteProgress(context.Background(), "abc", "x", p); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []float64{-0.1, 1.1, math.NaN(), math.Inf(1)} {
		if _, err := c.WriteProgress(context.Background(), "abc", "x", p); err == nil {
			t.Fatalf("accepted %v", p)
		}
	}
	if _, err := c.WriteProgress(context.Background(), "bad/document", "x", .5); err == nil {
		t.Fatal("accepted invalid document")
	}
}
