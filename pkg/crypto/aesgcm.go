// Package crypto provides AES-256-GCM authenticated encryption for secrets that
// must be retrieved later (e.g. webhook signing secrets). Use this — not hashing —
// whenever you need the original value back. The master key is 32 bytes, supplied
// base64-encoded via the ARBITER_MASTER_KEY environment variable.
package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
)

// Encrypt encrypts plaintext with AES-256-GCM using a random nonce. The nonce is
// prepended to the ciphertext and the whole thing is base64 (std) encoded.
func Encrypt(key []byte, plaintext string) (string, error) {
	if len(key) != 32 {
		return "", fmt.Errorf("key must be 32 bytes, got %d", len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	// Seal appends ciphertext to nonce; result = nonce || ciphertext || tag.
	sealed := gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return base64.StdEncoding.EncodeToString(sealed), nil
}

// Decrypt reverses Encrypt.
func Decrypt(key []byte, encoded string) (string, error) {
	if len(key) != 32 {
		return "", fmt.Errorf("key must be 32 bytes, got %d", len(key))
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(raw) < gcm.NonceSize() {
		return "", errors.New("ciphertext too short")
	}
	nonce, ct := raw[:gcm.NonceSize()], raw[gcm.NonceSize():]
	plaintext, err := gcm.Open(nil, nonce, ct, nil)
	if err != nil {
		return "", err // authentication failed (wrong key or tampered data)
	}
	return string(plaintext), nil
}

// ParseMasterKey decodes a base64-encoded 32-byte master key from a string
// (typically the ARBITER_MASTER_KEY env var).
func ParseMasterKey(s string) ([]byte, error) {
	if s == "" {
		return nil, errors.New("master key is empty")
	}
	k, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return nil, fmt.Errorf("master key is not valid base64: %w", err)
	}
	if len(k) != 32 {
		return nil, fmt.Errorf("master key must decode to 32 bytes, got %d", len(k))
	}
	return k, nil
}

// EncodeKey is a helper (used by tests and the key-generation CLI hint) to
// base64-encode a raw key.
func EncodeKey(key []byte) string {
	return base64.StdEncoding.EncodeToString(key)
}
