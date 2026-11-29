package registration

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

func TestRegionalProfilesExactSignInAndExchange(t *testing.T) {
	for _, tc := range []struct {
		name, selection, host, endpoint, domain, assoc, id string
		marketplace                                        Marketplace
	}{
		{"legacy_us", "", "www.amazon.com", "https://api.amazon.com/auth/register", ".amazon.com", "amzn_audible_ios_us", "ATVPDKIKX0DER", MarketplaceUS},
		{"explicit_us", "us", "www.amazon.com", "https://api.amazon.com/auth/register", ".amazon.com", "amzn_audible_ios_us", "ATVPDKIKX0DER", MarketplaceUS},
		{"germany", "de", "www.amazon.de", "https://api.amazon.de/auth/register", ".amazon.de", "amzn_audible_ios_de", "A1PA6795UKMFR9", MarketplaceDE},
	} {
		t.Run(tc.name, func(t *testing.T) {
			key := keyPEM(t, false)
			var tx *Transaction
			calls := 0
			client := New(doerFunc(func(r *http.Request) (*http.Response, error) {
				calls++
				if r.URL.String() != tc.endpoint || r.Method != "POST" || r.Header.Get("Content-Type") != "application/json" || r.Header.Get("User-Agent") != "" {
					t.Fatal("unexpected endpoint, method or explicit headers")
				}
				var got map[string]any
				if json.NewDecoder(r.Body).Decode(&got) != nil {
					t.Fatal("invalid exchange JSON")
				}
				want := map[string]any{
					"requested_token_type": []any{"bearer", "mac_dms", "website_cookies", "store_authentication_cookie"},
					"cookies":              map[string]any{"website_cookies": []any{}, "domain": tc.domain},
					"registration_data":    map[string]any{"domain": "Device", "app_version": "3.56.2", "device_serial": tx.serial, "device_type": "A2CZJZGLK2JJVM", "device_name": "KindleSyncer (experimental)", "os_version": "15.0.0", "software_version": "35602678", "device_model": "iPhone", "app_name": "KindleSyncer"},
					"auth_data":            map[string]any{"client_id": tx.clientID, "authorization_code": "secret-code", "code_verifier": tx.verifier, "code_algorithm": "SHA-256", "client_domain": "DeviceLegacy"},
					"requested_extensions": []any{"device_info", "customer_info"},
				}
				if !reflect.DeepEqual(got, want) {
					t.Fatal("exchange payload does not match the complete selected profile")
				}
				return response(200, success(key)), nil
			}))
			var login string
			var err error
			tx, login, err = client.BeginForMarketplace(tc.selection)
			if err != nil || tx.Marketplace() != tc.marketplace {
				t.Fatal("profile selection failed")
			}
			u, err := url.Parse(login)
			if err != nil || u.Scheme != "https" || u.Host != tc.host || u.Path != "/ap/signin" {
				t.Fatal("unexpected sign-in endpoint")
			}
			hash := sha256.Sum256([]byte(tx.verifier))
			want := url.Values{
				"openid.oa2.response_type": {"code"}, "openid.oa2.code_challenge_method": {"S256"}, "openid.oa2.code_challenge": {base64.RawURLEncoding.EncodeToString(hash[:])},
				"openid.return_to": {"https://" + tc.host + "/ap/maplanding"}, "openid.assoc_handle": {tc.assoc},
				"openid.identity": {"http://specs.openid.net/auth/2.0/identifier_select"}, "openid.claimed_id": {"http://specs.openid.net/auth/2.0/identifier_select"},
				"pageId": {"amzn_audible_ios"}, "accountStatusPolicy": {"P1"}, "openid.mode": {"checkid_setup"},
				"openid.ns.oa2": {"http://www.amazon.com/ap/ext/oauth/2"}, "openid.oa2.client_id": {"device:" + hex.EncodeToString([]byte(tx.serial+"#A2CZJZGLK2JJVM"))},
				"openid.ns.pape": {"http://specs.openid.net/extensions/pape/1.0"}, "marketPlaceId": {tc.id},
				"openid.oa2.scope": {"device_auth_access"}, "forceMobileLayout": {"true"}, "openid.ns": {"http://specs.openid.net/auth/2.0"}, "openid.pape.max_auth_age": {"0"},
			}
			if !reflect.DeepEqual(u.Query(), want) {
				t.Fatal("sign-in parameters do not match the complete selected profile")
			}
			creds, err := client.Complete(context.Background(), tx, " \nhttps://"+tc.host+"/ap/maplanding?openid.oa2.authorization_code=secret-code\t")
			if err != nil || creds.Marketplace != tc.marketplace || creds.DevicePrivateKey != key || calls != 1 {
				t.Fatal("selected transaction did not produce the expected credentials")
			}
		})
	}
}

func TestClosedMarketplaceSelectionAndTransaction(t *testing.T) {
	client := New(doerFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("invalid profile made a request")
		return nil, nil
	}))
	for _, input := range []string{"DE", "de ", "uk", "https://www.amazon.de", malicious, "__proto__"} {
		tx, login, err := client.BeginForMarketplace(input)
		if tx != nil || login != "" || PublicError(err).Code() != CodeUnsupportedMarketplace || strings.Contains(PublicError(err).Error(), malicious) {
			t.Fatal("unknown marketplace was not rejected safely")
		}
	}
	tx, _, _ := client.Begin()
	tx.marketplace = Marketplace(malicious)
	if _, err := client.Complete(context.Background(), tx, landing); PublicError(err).Code() != CodeInvalidTransaction || tx.Marketplace() != "" {
		t.Fatal("corrupt transaction profile was accepted")
	}
}

func TestSelectedMarketplaceLandingGuards(t *testing.T) {
	for _, tc := range []struct{ marketplace, host, other string }{{"us", "www.amazon.com", "www.amazon.de"}, {"de", "www.amazon.de", "www.amazon.com"}} {
		t.Run(tc.marketplace, func(t *testing.T) {
			client := New(doerFunc(func(*http.Request) (*http.Response, error) {
				t.Fatal("invalid landing URL made a request")
				return nil, nil
			}))
			tx, _, _ := client.BeginForMarketplace(tc.marketplace)
			base := "https://" + tc.host + "/ap/maplanding?openid.oa2.authorization_code=" + malicious
			for _, bad := range []struct{ name, value string }{
				{"cross_marketplace", strings.Replace(base, tc.host, tc.other, 1)},
				{"http", strings.Replace(base, "https:", "http:", 1)},
				{"port", strings.Replace(base, tc.host, tc.host+":443", 1)},
				{"userinfo", strings.Replace(base, tc.host, "user@"+tc.host, 1)},
				{"fragment", base + "#"}, {"fragment_value", base + "#" + malicious},
				{"duplicate_code", base + "&openid.oa2.authorization_code=x"}, {"duplicate_other", base + "&x=1&x=2"},
				{"wrong_path", strings.Replace(base, "/ap/maplanding", "/ap/signin", 1)},
				{"encoded_path", strings.Replace(base, "/ap/maplanding", "/ap%2fmaplanding", 1)},
				{"wrong_host", strings.Replace(base, tc.host, "evil.example", 1)},
				{"missing_code", "https://" + tc.host + "/ap/maplanding"},
				{"invalid_escape", base + "%zz"},
			} {
				t.Run(bad.name, func(t *testing.T) {
					creds, err := client.Complete(context.Background(), tx, bad.value)
					if creds != nil || err == nil || strings.Contains(err.Error(), malicious) {
						t.Fatal("landing URL was not rejected safely")
					}
					if bad.name == "cross_marketplace" && PublicError(err).Code() != CodeMarketplaceMismatch {
						t.Fatal("cross-marketplace URL did not produce mismatch guidance")
					}
				})
			}
		})
	}
}

func TestRegionalRedirectAndResponseOriginGuards(t *testing.T) {
	for _, marketplace := range []string{"us", "de"} {
		for _, redirected := range []bool{false, true} {
			calls := 0
			hc := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				calls++
				resp := response(200, success(keyPEM(t, false)))
				resp.Request = r
				if redirected {
					resp.StatusCode = 302
					resp.Header = http.Header{"Location": []string{"https://evil.example/" + malicious}}
				} else {
					resp.Request = &http.Request{URL: &url.URL{Scheme: "https", Host: "evil.example", Path: malicious}}
				}
				return resp, nil
			})}
			client := New(hc)
			tx, _, _ := client.BeginForMarketplace(marketplace)
			p, _ := profileFor(tx.marketplace)
			_, err := client.Complete(context.Background(), tx, "https://"+p.host+"/ap/maplanding?openid.oa2.authorization_code=x")
			if PublicError(err).Code() != CodeRedirect || calls != 1 || hc.CheckRedirect != nil {
				t.Fatal("redirect/origin restriction changed")
			}
		}
	}
}
