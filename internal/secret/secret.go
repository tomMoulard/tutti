// Package secret encrypts values that the database holds.
package secret

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// Box encrypts and decrypts with one key.
type Box struct {
	aead cipher.AEAD
	key  []byte
}

// LoadBox reads the 32-byte key file, and creates it when it does not exist.
// The key stays outside the database, so a database backup alone is useless.
func LoadBox(path string) (*Box, error) {
	key, err := os.ReadFile(path) //nolint:gosec // The operator selects the path.
	if errors.Is(err, fs.ErrNotExist) {
		key = make([]byte, 32)
		_, _ = rand.Read(key) // Never returns an error.
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return nil, err
		}
		err = os.WriteFile(path, key, 0o600)
	}
	if err != nil {
		return nil, fmt.Errorf("secret key file: %w", err)
	}
	return NewBox(key)
}

// NewBox uses a 32-byte key.
func NewBox(key []byte) (*Box, error) {
	if len(key) != 32 {
		return nil, fmt.Errorf("the secret key has %d bytes, not 32", len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, err
	}
	return &Box{aead: aead, key: bytes.Clone(key)}, nil
}

// Derive returns a different 32-byte key for each use. It is always the same
// for the same key file.
func (b *Box) Derive(use string) ([]byte, error) {
	return hkdf.Key(sha256.New, b.key, nil, use, 32)
}

// Seal encrypts s. context binds the result to one use, for example an owner.
func (b *Box) Seal(s, context string) []byte {
	return b.aead.Seal(nil, nil, []byte(s), []byte(context)) //nolint:gosec // The AEAD makes a random nonce itself.
}

// Open decrypts the result of Seal with the same context.
func (b *Box) Open(sealed []byte, context string) (string, error) {
	out, err := b.aead.Open(nil, nil, sealed, []byte(context))
	if err != nil {
		return "", errors.New("cannot decrypt the value: the secret key file changed")
	}
	return string(out), nil
}
