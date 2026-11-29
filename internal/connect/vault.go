// Package connect manages local credentials, read-only connections and browser sessions.
package connect

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"

	"kindlesyncer/internal/registration"
)

var (
	ErrKeyUnavailable = errors.New("credential changes require a master key file")
	ErrVault          = errors.New("credential vault unavailable or invalid")
)

const vaultVersion = 1
const maxVaultBytes = 256000

var vaultAAD = []byte("kindlesyncer credentials v1")

type amazonCredentials struct {
	Cookie string `json:"cookie"`
	Token  string `json:"device_session_token"`
}
type kosyncCredentials struct {
	URL      string `json:"url"`
	Username string `json:"username"`
	Key      string `json:"key"`
}
type credentials struct {
	Amazon *amazonCredentials        `json:"amazon"`
	Kosync *kosyncCredentials        `json:"kosync"`
	Native *registration.Credentials `json:"native,omitempty"`
}
type envelope struct {
	Version    int    `json:"version"`
	Nonce      []byte `json:"nonce"`
	Ciphertext []byte `json:"ciphertext"`
}

// Vault never creates a key or falls back to plaintext. The key is a separate
// private regular file containing exactly 32 raw bytes. An empty key path
// permits legacy env-only operation, but disables every credential mutation.
type Vault struct {
	path string
	aead cipher.AEAD
}

func NewVault(path, keyFile string) (*Vault, error) {
	v := &Vault{path: path}
	if keyFile == "" {
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			return nil, ErrVault
		}
		return v, nil
	}
	p, err := filepath.Abs(path)
	if err != nil {
		return nil, ErrVault
	}
	k, err := filepath.Abs(keyFile)
	if err != nil || p == k {
		return nil, ErrVault
	}
	key, err := readPrivate(keyFile, 32)
	if err != nil || len(key) != 32 {
		return nil, ErrVault
	}
	block, err := aes.NewCipher(key)
	clear(key)
	if err != nil {
		return nil, ErrVault
	}
	v.aead, err = cipher.NewGCM(block)
	if err != nil {
		return nil, ErrVault
	}
	return v, nil
}
func readPrivate(path string, max int64) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return nil, ErrVault
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, ErrVault
	}
	defer f.Close()
	actual, err := f.Stat()
	if err != nil || !os.SameFile(info, actual) {
		return nil, ErrVault
	}
	b, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil || int64(len(b)) > max {
		return nil, ErrVault
	}
	return b, nil
}
func (v *Vault) load() (credentials, bool, error) {
	var c credentials
	b, err := readPrivate(v.path, maxVaultBytes)
	if errors.Is(err, os.ErrNotExist) {
		return c, false, nil
	}
	if err != nil || v.aead == nil {
		return c, false, ErrVault
	}
	var e envelope
	if json.Unmarshal(b, &e) != nil || e.Version != vaultVersion || len(e.Nonce) != v.aead.NonceSize() {
		return c, false, ErrVault
	}
	plain, err := v.aead.Open(nil, e.Nonce, e.Ciphertext, vaultAAD)
	if err != nil {
		return c, false, ErrVault
	}
	defer clear(plain)
	if json.Unmarshal(plain, &c) != nil {
		return credentials{}, false, ErrVault
	}
	c.Native, err = normalizedNative(c.Native)
	if err != nil {
		return credentials{}, false, ErrVault
	}
	return c, true, nil
}

// Normalize only the newly added closed identifier. Do not re-interpret or
// replace legacy credential material, mutate callers, or rewrite the vault on load.
func normalizedNative(native *registration.Credentials) (*registration.Credentials, error) {
	if native == nil {
		return nil, nil
	}
	marketplace, err := registration.ParseMarketplace(string(native.Marketplace))
	if err != nil {
		return nil, ErrVault
	}
	copy := *native
	copy.Marketplace = marketplace
	return &copy, nil
}

func (v *Vault) save(c credentials) error {
	if v == nil || v.aead == nil {
		return ErrKeyUnavailable
	}
	native, err := normalizedNative(c.Native)
	if err != nil {
		return ErrVault
	}
	c.Native = native
	plain, err := json.Marshal(c)
	if err != nil {
		return ErrVault
	}
	defer clear(plain)
	nonce := make([]byte, v.aead.NonceSize())
	if _, err = rand.Read(nonce); err != nil {
		return ErrVault
	}
	b, err := json.Marshal(envelope{vaultVersion, nonce, v.aead.Seal(nil, nonce, plain, vaultAAD)})
	// Never commit a file larger than our own restart read limit.
	if err != nil || len(b) > maxVaultBytes {
		return ErrVault
	}
	dir := filepath.Dir(v.path)
	if err = os.MkdirAll(dir, 0700); err != nil {
		return ErrVault
	}
	f, err := os.CreateTemp(dir, ".credentials-*")
	if err != nil {
		return ErrVault
	}
	name := f.Name()
	defer os.Remove(name)
	fail := func() error { f.Close(); return ErrVault }
	if err = f.Chmod(0600); err != nil {
		return fail()
	}
	if _, err = f.Write(b); err != nil {
		return fail()
	}
	if err = f.Sync(); err != nil {
		return fail()
	}
	if err = f.Close(); err != nil {
		return ErrVault
	}
	if err = os.Rename(name, v.path); err != nil {
		return ErrVault
	}
	d, err := os.Open(dir)
	if err != nil {
		return ErrVault
	}
	defer d.Close()
	if err = d.Sync(); err != nil {
		return ErrVault
	}
	return nil
}
