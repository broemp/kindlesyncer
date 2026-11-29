package connect

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kindlesyncer/internal/registration"
)

func testVault(t *testing.T) *Vault {
	t.Helper()
	dir := t.TempDir()
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	keyPath := filepath.Join(dir, "master-key")
	if err := os.WriteFile(keyPath, key, 0600); err != nil {
		t.Fatal(err)
	}
	v, err := NewVault(filepath.Join(dir, "state", "credentials"), keyPath)
	if err != nil {
		t.Fatal(err)
	}
	return v
}
func TestVaultRoundtripTamperAndPermissions(t *testing.T) {
	v := testVault(t)
	c := credentials{Amazon: &amazonCredentials{"secret-cookie", "secret-token"}, Kosync: &kosyncCredentials{"https://example.org", "secret-user", "secret-key"}, Native: &registration.Credentials{ADPToken: "native-secret", DevicePrivateKey: "private-secret", DeviceSerial: "serial-secret"}}
	if err := v.save(c); err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(v.path)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"secret-cookie", "secret-token", "secret-user", "secret-key", "native-secret", "private-secret", "serial-secret"} {
		if bytes.Contains(original, []byte(secret)) {
			t.Fatal("plaintext secret persisted")
		}
	}
	info, err := os.Stat(v.path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("vault permissions", err)
	}
	keyPath := filepath.Join(filepath.Dir(filepath.Dir(v.path)), "master-key")
	restarted, err := NewVault(v.path, keyPath)
	if err != nil {
		t.Fatal(err)
	}
	got, ok, err := restarted.load()
	if err != nil || !ok || got.Amazon.Cookie != c.Amazon.Cookie || got.Native.ADPToken != c.Native.ADPToken {
		t.Fatal("restart failed", err)
	}
	if err = v.save(c); err != nil {
		t.Fatal(err)
	}
	second, _ := os.ReadFile(v.path)
	if bytes.Equal(original, second) {
		t.Fatal("nonce reused")
	}
	var e envelope
	if err = json.Unmarshal(original, &e); err != nil {
		t.Fatal(err)
	}
	for _, mutate := range []func(*envelope){func(e *envelope) { e.Version++ }, func(e *envelope) { e.Nonce[0] ^= 1 }, func(e *envelope) { e.Ciphertext[0] ^= 1 }} {
		var changed envelope
		_ = json.Unmarshal(original, &changed)
		mutate(&changed)
		b, _ := json.Marshal(changed)
		if err = os.WriteFile(v.path, b, 0600); err != nil {
			t.Fatal(err)
		}
		if _, _, err = v.load(); !errors.Is(err, ErrVault) {
			t.Fatal("tamper accepted")
		}
	}
	if err = os.WriteFile(v.path, original, 0600); err != nil {
		t.Fatal(err)
	}
	if err = v.save(credentials{Amazon: &amazonCredentials{Cookie: strings.Repeat("s", maxVaultBytes), Token: "token"}}); !errors.Is(err, ErrVault) {
		t.Fatal("unreadable oversized vault committed", err)
	}
	unchanged, _ := os.ReadFile(v.path)
	if !bytes.Equal(unchanged, original) {
		t.Fatal("failed oversized replacement damaged vault")
	}
	if err = os.Chmod(v.path, 0644); err != nil {
		t.Fatal(err)
	}
	if _, _, err = v.load(); !errors.Is(err, ErrVault) {
		t.Fatal("public vault accepted")
	}
	entries, _ := os.ReadDir(filepath.Dir(v.path))
	if len(entries) != 1 {
		t.Fatal("temporary credential file left behind")
	}
}
func TestVaultKeySafety(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "vault")
	key := filepath.Join(dir, "key")
	v, err := NewVault(path, "")
	if err != nil {
		t.Fatal(err)
	}
	if err = v.save(credentials{}); !errors.Is(err, ErrKeyUnavailable) {
		t.Fatal(err)
	}
	for _, data := range [][]byte{make([]byte, 31), make([]byte, 33), []byte("plaintext")} {
		if err = os.WriteFile(key, data, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err = NewVault(path, key); !errors.Is(err, ErrVault) {
			t.Fatal("bad key accepted")
		}
	}
	if err = os.WriteFile(key, make([]byte, 32), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(key, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err = NewVault(path, key); !errors.Is(err, ErrVault) {
		t.Fatal("public key accepted")
	}
	if err = os.Chmod(key, 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err = os.Symlink(key, link); err != nil {
		t.Fatal(err)
	}
	if _, err = NewVault(path, link); !errors.Is(err, ErrVault) {
		t.Fatal("symlink key accepted")
	}
	if _, err = NewVault(key, key); !errors.Is(err, ErrVault) {
		t.Fatal("key used as vault")
	}
	if err = os.WriteFile(path, []byte(`{"amazon":{"cookie":"plaintext"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = NewVault(path, ""); !errors.Is(err, ErrVault) {
		t.Fatal("existing vault ignored without key")
	}
	v, err = NewVault(path, key)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = v.load(); !errors.Is(err, ErrVault) {
		t.Fatal("plaintext fallback")
	}
}
