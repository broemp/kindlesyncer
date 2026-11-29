package config

import "testing"

func TestPublicOriginCredentials(t *testing.T) {
	c := Config{APITokenEnv: "TOKEN"}
	for _, tc := range []struct {
		input, want string
		valid       bool
	}{
		{"", "", true}, {"https://EXAMPLE.test:443", "https://example.test", true}, {"https://[::1]:8443", "https://[::1]:8443", true},
		{"http://example.test", "", false}, {"https://user@example.test", "", false}, {"https://example.test/", "", false}, {"https://example.test?x", "", false}, {"https://example.test#", "", false}, {"https://*.example.test", "", false}, {"https://example.test:0", "", false}, {"https://example.test:65536", "", false}, {"https://example.test:", "", false},
	} {
		t.Run(tc.input, func(t *testing.T) {
			got, err := c.Credentials(func(k string) (string, bool) {
				if k == "TOKEN" {
					return "token", true
				}
				if k == "KINDLESYNCER_PUBLIC_ORIGIN" {
					return tc.input, true
				}
				return "", false
			})
			if (err == nil) != tc.valid || got.PublicOrigin != tc.want {
				t.Fatalf("got %#v, %v", got, err)
			}
		})
	}
}
