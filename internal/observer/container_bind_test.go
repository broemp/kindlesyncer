package observer

import (
	"context"
	"net/http/httptest"
	"testing"

	"kindlesyncer/internal/config"
)

func TestServerRevalidatesContainerBind(t *testing.T) {
	for _, tc := range []struct {
		name, host, origin string
		allow, valid       bool
	}{
		{"default-loopback", "127.0.0.1", "", false, true},
		{"no-implicit-wildcard", "0.0.0.0", "https://example.test", false, false},
		{"opt-in-needs-origin", "0.0.0.0", "", true, false},
		{"opt-in-needs-https", "0.0.0.0", "http://example.test", true, false},
		{"explicit-bridge", "0.0.0.0", "https://example.test", true, true},
		{"not-arbitrary-private-ip", "10.0.0.2", "https://example.test", true, false},
		{"not-ipv6", "::", "https://example.test", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := testConfig(t)
			cfg.Host, cfg.Port, cfg.AllowContainerNetwork = tc.host, 18080, tc.allow
			o, err := New(cfg, func(context.Context, config.BookMapping) map[string]any { return nil })
			if err != nil {
				t.Fatal(err)
			}
			defer o.Close()
			server, err := NewServer(o, "synthetic-token", ServerOptions{PublicOrigin: tc.origin})
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%v error=%v", tc.valid, err)
			}
			if !tc.valid {
				return
			}
			if server.Addr != tc.host+":18080" {
				t.Fatal("unexpected bind address")
			}
			request := httptest.NewRequest("GET", "/health", nil)
			response := httptest.NewRecorder()
			server.Handler.ServeHTTP(response, request)
			if response.Code != 200 {
				t.Fatal("credential-free health rejected")
			}
		})
	}
}
