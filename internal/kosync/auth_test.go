package kosync

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestAuthResponseContracts(t *testing.T) {
	const username = "ExampleReader"
	const key = "synthetic-reusable-key"
	tests := []struct {
		name   string
		status int
		body   string
		want   error
	}{
		{"standard", 200, `{"authorized":"OK"}`, nil},
		// Preserve the existing standard response contract, including extra fields.
		{"standard-with-extra-fields", 200, `{"authorized":"OK","username":"OtherReader","extra":true}`, nil},
		{"grimmory", 200, `{"username":"ExampleReader"}`, nil},
		{"grimmory-escaped-key", 200, `{"user\u006eame":"ExampleReader"}`, nil},
		{"conflicting-duplicate-usernames", 200, `{"username":"OtherReader","username":"ExampleReader"}`, ErrProtocol},
		{"matching-duplicate-usernames", 200, `{"username":"ExampleReader","username":"ExampleReader"}`, ErrProtocol},
		{"escaped-duplicate-username", 200, `{"username":"ExampleReader","user\u006eame":"ExampleReader"}`, ErrProtocol},
		{"standard-with-duplicate-usernames", 200, `{"authorized":"OK","username":"OtherReader","username":"ExampleReader"}`, nil},
		{"grimmory-whitespace", 200, " \n{\"username\":\"ExampleReader\"}\n", nil},
		{"unauthorized", 401, `{"username":"ExampleReader"}`, ErrAuthentication},
		{"forbidden", 403, `{"authorized":"OK"}`, ErrAuthentication},
		{"server-error", 500, `{"username":"ExampleReader"}`, ErrTransient},
		{"other-success-status", 201, `{"username":"ExampleReader"}`, ErrProtocol},
		{"empty-object", 200, `{}`, ErrProtocol},
		{"missing-username", 200, `{"success":true}`, ErrProtocol},
		{"empty-username", 200, `{"username":""}`, ErrProtocol},
		{"wrong-username", 200, `{"username":"OtherReader"}`, ErrProtocol},
		{"username-case-mismatch", 200, `{"username":"examplereader"}`, ErrProtocol},
		{"username-not-trimmed", 200, `{"username":" ExampleReader "}`, ErrProtocol},
		{"username-null", 200, `{"username":null}`, ErrProtocol},
		{"username-number", 200, `{"username":123}`, ErrProtocol},
		{"username-boolean", 200, `{"username":true}`, ErrProtocol},
		{"username-object", 200, `{"username":{"name":"ExampleReader"}}`, ErrProtocol},
		{"username-array", 200, `{"username":["ExampleReader"]}`, ErrProtocol},
		{"unknown-extra-field", 200, `{"username":"ExampleReader","extra":true}`, ErrProtocol},
		{"error-with-username", 200, `{"username":"ExampleReader","error":"denied"}`, ErrProtocol},
		{"null-error-with-username", 200, `{"username":"ExampleReader","error":null}`, ErrProtocol},
		{"false-success-with-username", 200, `{"username":"ExampleReader","success":false}`, ErrProtocol},
		{"authorized-no", 200, `{"authorized":"NO"}`, ErrProtocol},
		{"authorized-no-with-username", 200, `{"authorized":"NO","username":"ExampleReader"}`, ErrProtocol},
		{"authorized-empty-with-username", 200, `{"authorized":"","username":"ExampleReader"}`, ErrProtocol},
		{"authorized-null-with-username", 200, `{"authorized":null,"username":"ExampleReader"}`, ErrProtocol},
		{"authorized-false-with-username", 200, `{"authorized":false,"username":"ExampleReader"}`, ErrProtocol},
		{"authorized-number-with-username", 200, `{"authorized":1,"username":"ExampleReader"}`, ErrProtocol},
		{"authorized-object-with-username", 200, `{"authorized":{},"username":"ExampleReader"}`, ErrProtocol},
		{"authorized-array-with-username", 200, `{"authorized":[],"username":"ExampleReader"}`, ErrProtocol},
		{"authorized-case-mismatch", 200, `{"authorized":"ok","username":"ExampleReader"}`, ErrProtocol},
		{"authorized-field-case-mismatch", 200, `{"Authorized":"OK","username":"ExampleReader"}`, ErrProtocol},
		{"malformed-json", 200, `{"username":"ExampleReader"`, ErrProtocol},
		{"html", 200, `<html>Login</html>`, ErrProtocol},
		{"empty-body", 200, ``, ErrProtocol},
		{"null-body", 200, `null`, ErrProtocol},
		{"array-body", 200, `[{"username":"ExampleReader"}]`, ErrProtocol},
		{"string-body", 200, `"ExampleReader"`, ErrProtocol},
		{"grimmory-trailing-json", 200, `{"username":"ExampleReader"}{}`, ErrProtocol},
		{"standard-trailing-json", 200, `{"authorized":"OK"}{}`, ErrProtocol},
		{"grimmory-trailing-garbage", 200, `{"username":"ExampleReader"}garbage`, ErrProtocol},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.Method != http.MethodGet || r.URL.RequestURI() != "/api/koreader/users/auth" {
					t.Error("auth method or path changed")
				}
				if r.Header.Get("Accept") != "application/vnd.koreader.v1+json" || r.Header.Get("x-auth-user") != username || r.Header.Get("x-auth-key") != key {
					t.Error("auth headers changed")
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()
			c, err := New(server.URL+"/api/koreader/", username, key, "ExampleDevice", "ExampleID", server.Client())
			if err != nil {
				t.Fatal(err)
			}
			ok, err := c.Auth(context.Background())
			if ok != (tc.want == nil) || !errors.Is(err, tc.want) {
				t.Fatalf("Auth = %v, %v; want success %v, error %v", ok, err, tc.want == nil, tc.want)
			}
			if calls.Load() != 1 {
				t.Fatal("auth must make exactly one request")
			}
		})
	}
}

func TestAuthPasswordKeyAndBasePrefix(t *testing.T) {
	const passwordKey = "5f4dcc3b5aa765d61d8327deb882cf99"
	if PasswordKey("password") != passwordKey {
		t.Fatal("password key must remain lowercase hexadecimal MD5")
	}
	for _, suffix := range []string{"/prefix/api/koreader", "/prefix/api/koreader/"} {
		t.Run(suffix, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.Method != http.MethodGet || r.URL.RequestURI() != "/prefix/api/koreader/users/auth" {
					t.Error("base prefix or trailing slash handling changed")
				}
				if r.Header.Get("x-auth-key") != passwordKey || r.Header.Get("x-auth-user") != "ExampleReader" || r.Header.Get("Accept") != "application/vnd.koreader.v1+json" {
					t.Error("password-key request representation changed")
				}
				_, _ = w.Write([]byte(`{"username":"ExampleReader"}`))
			}))
			defer server.Close()
			c, err := New(server.URL+suffix, "ExampleReader", PasswordKey("password"), "ExampleDevice", "ExampleID", server.Client())
			if err != nil {
				t.Fatal(err)
			}
			if ok, err := c.Auth(context.Background()); !ok || err != nil {
				t.Fatalf("Auth = %v, %v", ok, err)
			}
			if calls.Load() != 1 {
				t.Fatal("auth must make exactly one request")
			}
		})
	}
}
