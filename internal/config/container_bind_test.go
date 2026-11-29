package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestContainerBindConfigOptIn(t *testing.T) {
	for _, tc := range []struct {
		name, fields string
		valid        bool
	}{
		{"default-loopback", "", true},
		{"loopback-explicit-false", `,"allow_container_network":false`, true},
		{"flag-alone-stays-loopback", `,"allow_container_network":true`, true},
		{"wildcard-default-rejected", `,"host":"0.0.0.0"`, false},
		{"wildcard-false-rejected", `,"host":"0.0.0.0","allow_container_network":false`, false},
		{"wildcard-opt-in", `,"host":"0.0.0.0","allow_container_network":true`, true},
		{"string-not-bool", `,"allow_container_network":"true"`, false},
		{"number-not-bool", `,"allow_container_network":1`, false},
		{"null-rejected", `,"allow_container_network":null`, false},
		{"private-address-rejected", `,"host":"10.0.0.2","allow_container_network":true`, false},
		{"public-address-rejected", `,"host":"192.0.2.1","allow_container_network":true`, false},
		{"ipv6-wildcard-rejected", `,"host":"::","allow_container_network":true`, false},
		{"mapped-ipv6-rejected", `,"host":"::ffff:0.0.0.0","allow_container_network":true`, false},
		{"hostname-rejected", `,"host":"localhost","allow_container_network":true`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "config.json")
			if err := os.WriteFile(file, []byte(`{"books":[]`+tc.fields+`}`), 0600); err != nil {
				t.Fatal(err)
			}
			cfg, err := Load(file)
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%v error=%v", tc.valid, err)
			}
			if tc.name == "default-loopback" && (cfg.Host != "127.0.0.1" || cfg.AllowContainerNetwork) {
				t.Fatal("default bind policy changed")
			}
			if tc.name == "flag-alone-stays-loopback" && cfg.Host != "127.0.0.1" {
				t.Fatal("opt-in implicitly changed the configured host")
			}
		})
	}
}

func TestContainerBindRequiresHTTPSOrigin(t *testing.T) {
	for _, tc := range []struct {
		name, host, origin string
		allow, valid       bool
	}{
		{"ordinary-loopback", "127.0.0.1", "", false, true},
		{"loopback-range", "127.0.0.2", "", false, true},
		{"origin-does-not-opt-in", "0.0.0.0", "https://example.test", false, false},
		{"flag-needs-origin", "0.0.0.0", "", true, false},
		{"flag-rejects-http-origin", "0.0.0.0", "http://example.test", true, false},
		{"flag-rejects-invalid-origin", "0.0.0.0", "https://user@example.test", true, false},
		{"explicit-container-bind", "0.0.0.0", "https://example.test", true, true},
		{"still-no-arbitrary-lan-bind", "10.0.0.2", "https://example.test", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := Config{Host: tc.host, AllowContainerNetwork: tc.allow, APITokenEnv: "TOKEN"}
			if err := cfg.ValidateHTTPBind(tc.origin); (err == nil) != tc.valid {
				t.Fatalf("valid=%v error=%v", tc.valid, err)
			}
			if tc.host != "0.0.0.0" {
				return
			}
			_, err := cfg.Credentials(func(name string) (string, bool) {
				switch name {
				case "TOKEN":
					return "synthetic-token", true
				case "KINDLESYNCER_PUBLIC_ORIGIN":
					return tc.origin, tc.origin != ""
				}
				return "", false
			})
			if (err == nil) != tc.valid {
				t.Fatalf("credentials valid=%v error=%v", tc.valid, err)
			}
		})
	}
}
