package connect

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

// ReadPrivateFile refuses symlinks, nonregular and group/world-accessible files.
func ReadPrivateFile(path string, max int64) ([]byte, error) { return readPrivate(path, max) }

func ReadMasterKey(path string) ([]byte, error) {
	b, e := readPrivate(path, 32)
	if e != nil || len(b) != 32 {
		clear(b)
		return nil, ErrVault
	}
	return b, nil
}
func derive(key []byte, domain, value string) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(domain))
	h.Write([]byte{0})
	h.Write([]byte(value))
	return h.Sum(nil)
}
func PrincipalID(key []byte, issuer, subject string) string {
	// JSON array preserves boundaries even when claims contain delimiters.
	b, _ := json.Marshal([]string{issuer, subject})
	return hex.EncodeToString(derive(key, "kindlesyncer principal v1", string(b)))
}
func NewTenantVault(path string, master []byte, id string) (*Vault, error) {
	if len(master) != 32 {
		return nil, ErrVault
	}
	key := derive(master, "kindlesyncer tenant vault v1", id)
	defer clear(key)
	block, e := aes.NewCipher(key)
	if e != nil {
		return nil, ErrVault
	}
	var a cipher.AEAD
	a, e = cipher.NewGCM(block)
	if e != nil {
		return nil, ErrVault
	}
	return &Vault{path: path, aead: a}, nil
}

// PrivateDirectory never changes permissions on existing operator state.
func PrivateDirectory(path string) error {
	if e := os.MkdirAll(path, 0700); e != nil {
		return ErrVault
	}
	i, e := os.Lstat(path)
	if e != nil || !i.IsDir() || i.Mode()&os.ModeSymlink != 0 || i.Mode().Perm()&0077 != 0 {
		return ErrVault
	}
	return nil
}

// AtomicPrivateJSON commits a private, fsynced replacement in the same directory.
// A successful rename is the commit point; directory-sync failure cannot be
// rolled back safely and is returned separately as durability uncertainty.
func AtomicPrivateJSON(path string, value any) (committed bool, err error) {
	b, e := json.Marshal(value)
	if e != nil {
		return false, ErrVault
	}
	if i, e := os.Lstat(path); e == nil {
		if !i.Mode().IsRegular() || i.Mode().Perm()&0077 != 0 {
			return false, ErrVault
		}
	} else if !errors.Is(e, os.ErrNotExist) {
		return false, ErrVault
	}
	dir := filepath.Dir(path)
	f, e := os.CreateTemp(dir, ".state-*")
	if e != nil {
		return false, ErrVault
	}
	defer os.Remove(f.Name())
	if e = f.Chmod(0600); e == nil {
		_, e = f.Write(b)
	}
	if e == nil {
		e = f.Sync()
	}
	ce := f.Close()
	if e != nil || ce != nil {
		return false, ErrVault
	}
	if e = os.Rename(f.Name(), path); e != nil {
		return false, ErrVault
	}
	d, e := os.Open(dir)
	if e != nil {
		return true, ErrVault
	}
	defer d.Close()
	if d.Sync() != nil {
		return true, ErrVault
	}
	return true, nil
}
