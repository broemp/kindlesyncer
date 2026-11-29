package connect

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"kindlesyncer/internal/config"
	"kindlesyncer/internal/registration"
)

func writeRegionalVaultFixture(t *testing.T, v *Vault, native map[string]any) []byte {
	t.Helper()
	plain, err := json.Marshal(map[string]any{
		"amazon": map[string]string{"cookie": "secret-cookie", "device_session_token": "secret-token"},
		"kosync": map[string]string{"url": "https://example.org", "username": "secret-user", "key": "secret-key"},
		"native": native,
	})
	if err != nil {
		t.Fatal("unable to marshal synthetic vault")
	}
	defer clear(plain)
	nonce := make([]byte, v.aead.NonceSize())
	if _, err = rand.Read(nonce); err != nil {
		t.Fatal("unable to create fixture nonce")
	}
	// Literal old version/AAD ensure the fixture is compatible with existing v1
	// production vaults, rather than silently following a changed constant.
	body, err := json.Marshal(envelope{1, nonce, v.aead.Seal(nil, nonce, plain, []byte("kindlesyncer credentials v1"))})
	if err != nil || os.MkdirAll(filepath.Dir(v.path), 0700) != nil || os.WriteFile(v.path, body, 0600) != nil {
		t.Fatal("unable to write encrypted synthetic vault")
	}
	return body
}

func nativeMarketplaceFixture() map[string]any {
	return map[string]any{"adp_token": "native-secret-adp", "device_private_key": "native-secret-key", "device_serial": "native-secret-serial", "access_token": "native-secret-access", "refresh_token": "native-secret-refresh"}
}

func TestNativeMarketplaceVaultLegacyUSAndDE(t *testing.T) {
	for _, tc := range []struct {
		name, input string
		want        registration.Marketplace
	}{{"legacy_missing", "", registration.MarketplaceUS}, {"explicit_us", "us", registration.MarketplaceUS}, {"germany", "de", registration.MarketplaceDE}} {
		t.Run(tc.name, func(t *testing.T) {
			v := testVault(t)
			fixture := nativeMarketplaceFixture()
			if tc.input != "" {
				fixture["marketplace"] = tc.input
			}
			original := writeRegionalVaultFixture(t, v, fixture)
			got, found, err := v.load()
			if err != nil || !found || got.Native.Marketplace != tc.want {
				t.Fatal("legacy/regional vault did not load with the expected profile")
			}
			wantNative := &registration.Credentials{ADPToken: "native-secret-adp", DevicePrivateKey: "native-secret-key", DeviceSerial: "native-secret-serial", AccessToken: "native-secret-access", RefreshToken: "native-secret-refresh", Marketplace: tc.want}
			if !reflect.DeepEqual(got.Native, wantNative) || got.Amazon.Cookie != "secret-cookie" || got.Kosync.Key != "secret-key" {
				t.Fatal("credential material changed during profile normalization")
			}
			afterLoad, _ := os.ReadFile(v.path)
			if !bytes.Equal(original, afterLoad) {
				t.Fatal("loading a legacy vault rewrote stored credentials")
			}
			if err = v.save(got); err != nil {
				t.Fatal("unable to save normalized profile")
			}
			reloaded, ok, err := v.load()
			if err != nil || !ok || !reflect.DeepEqual(got, reloaded) || vaultVersion != 1 || string(vaultAAD) != "kindlesyncer credentials v1" {
				t.Fatal("profile round-trip changed data or encryption contract")
			}
			m, err := NewManager(v, config.Credentials{}, Factories{})
			if err != nil || m.Status().Registration.Marketplace != tc.want || m.Status().Registration.State != "registered_unverified" {
				t.Fatal("status did not report the safe stored marketplace")
			}
			status, _ := json.Marshal(m.Status().Registration)
			var fields map[string]any
			if json.Unmarshal(status, &fields) != nil || len(fields) != 5 || fields["marketplace"] != string(tc.want) {
				t.Fatal("registration status exposed unexpected fields")
			}
		})
	}
}

func TestNativeMarketplaceVaultUnknownFailsClosed(t *testing.T) {
	for _, input := range []any{"fr", "DE", "de ", registrationSecret, "https://api.amazon.de", 123} {
		v := testVault(t)
		fixture := nativeMarketplaceFixture()
		fixture["marketplace"] = input
		writeRegionalVaultFixture(t, v, fixture)
		got, found, err := v.load()
		if !errors.Is(err, ErrVault) || found || got.Native != nil {
			t.Fatal("unknown stored marketplace was accepted")
		}
	}
	h, m, _, _ := testHandler(t)
	_ = h
	valid := &registration.Credentials{ADPToken: registrationSecret, DevicePrivateKey: registrationSecret, DeviceSerial: registrationSecret, Marketplace: registration.MarketplaceDE}
	if m.saveNative(valid) != nil {
		t.Fatal("valid regional native credentials were rejected")
	}
	original, _ := os.ReadFile(m.vault.path)
	invalid := *valid
	invalid.Marketplace = registration.Marketplace(registrationSecret)
	if !errors.Is(m.saveNative(&invalid), ErrVault) || !reflect.DeepEqual(m.creds.Native, valid) {
		t.Fatal("invalid native profile replaced existing credentials")
	}
	if !errors.Is(m.vault.save(credentials{Native: &invalid}), ErrVault) {
		t.Fatal("vault saved an unknown native profile")
	}
	after, _ := os.ReadFile(m.vault.path)
	if !bytes.Equal(original, after) {
		t.Fatal("failed profile validation changed existing encrypted credentials")
	}
	legacy := *valid
	legacy.Marketplace = ""
	if m.vault.save(credentials{Native: &legacy}) != nil || legacy.Marketplace != "" {
		t.Fatal("normalization mutated caller-owned legacy credentials")
	}
	got, found, err := m.vault.load()
	if err != nil || !found || got.Native.Marketplace != registration.MarketplaceUS {
		t.Fatal("missing profile did not normalize to legacy US on save")
	}
}
