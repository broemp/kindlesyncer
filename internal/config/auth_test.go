package config

import (
	"strings"
	"testing"
)

func TestOIDCConfigBoundsAndNoGlobalCredentialLookup(t *testing.T) {
	env := map[string]string{"KINDLESYNCER_AUTH_MODE": "oidc", "KINDLESYNCER_OIDC_ISSUER": "https://idp.example/issuer", "KINDLESYNCER_OIDC_CLIENT_ID": "client", "KINDLESYNCER_OIDC_CLIENT_SECRET_FILE": "/private/client", "KINDLESYNCER_MASTER_KEY_FILE": "/private/master", "KINDLESYNCER_PUBLIC_ORIGIN": "https://app.example"}
	lookup := func(k string) (string, bool) {
		if strings.Contains(k, "AMAZON") || strings.Contains(k, "KOSYNC") || k == "GLOBAL_API" {
			t.Fatal("OIDC inspected global credentials", k)
		}
		v, ok := env[k]
		return v, ok
	}
	c := Config{Host: "127.0.0.1", APITokenEnv: "GLOBAL_API", AmazonCookieEnv: "AMAZON", KosyncURLEnv: "KOSYNC"}
	creds, e := c.Credentials(lookup)
	if e != nil || creds.Auth.Mode != "oidc" || creds.Auth.MaxUsers != 32 || creds.Auth.ProviderParallelism != 4 || creds.APIToken != "" || creds.AmazonCookie != "" {
		t.Fatal(creds.Auth, e)
	}
	for _, x := range []struct{ key, value string }{{"AUTH_MODE", "wrong"}, {"OIDC_ISSUER", "http://idp.example"}, {"OIDC_ISSUER", "https://user@idp.example"}, {"OIDC_ISSUER", "https://idp.example?bad=yes"}, {"OIDC_CLIENT_ID", ""}, {"OIDC_CLIENT_SECRET_FILE", ""}, {"PUBLIC_ORIGIN", ""}, {"MASTER_KEY_FILE", ""}, {"MAX_USERS", "0"}, {"MAX_USERS", "129"}, {"PROVIDER_PARALLELISM", "0"}, {"PROVIDER_PARALLELISM", "33"}} {
		t.Run(x.key+"="+x.value, func(t *testing.T) {
			key := "KINDLESYNCER_" + x.key
			old, ok := env[key]
			env[key] = x.value
			defer func() {
				if ok {
					env[key] = old
				} else {
					delete(env, key)
				}
			}()
			if _, e := c.Credentials(lookup); e == nil {
				t.Fatal("accepted invalid config")
			}
		})
	}
}
func TestMappingBounds(t *testing.T) {
	valid := BookMapping{ID: "book", ASIN: "B000000000", KosyncDocument: "doc"}
	if ValidateMappings([]BookMapping{}) != nil || ValidateMappings([]BookMapping{valid}) != nil {
		t.Fatal("valid mappings")
	}
	if ValidateMappings(nil) == nil || ValidateMappings([]BookMapping{valid, valid}) == nil {
		t.Fatal("nil/duplicate mappings")
	}
	books := make([]BookMapping, 101)
	if ValidateMappings(books) == nil {
		t.Fatal("book cap")
	}
}
