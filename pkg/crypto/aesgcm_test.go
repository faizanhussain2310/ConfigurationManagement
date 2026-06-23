package crypto_test

import (
	"testing"

	"github.com/faizanhussain/arbiter/pkg/crypto"
)

func key32() []byte {
	k := make([]byte, 32)
	for i := range k {
		k[i] = byte(i)
	}
	return k
}

func TestEncryptDecryptRoundTrip(t *testing.T) {
	key := key32()
	plaintext := "super-secret-webhook-value"

	ciphertext, err := crypto.Encrypt(key, plaintext)
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	if ciphertext == plaintext {
		t.Fatal("ciphertext must differ from plaintext")
	}

	got, err := crypto.Decrypt(key, ciphertext)
	if err != nil {
		t.Fatalf("decrypt: %v", err)
	}
	if got != plaintext {
		t.Fatalf("round trip mismatch: got %q want %q", got, plaintext)
	}
}

func TestEncryptIsNondeterministic(t *testing.T) {
	key := key32()
	a, _ := crypto.Encrypt(key, "same")
	b, _ := crypto.Encrypt(key, "same")
	if a == b {
		t.Fatal("two encryptions of the same plaintext must differ (random nonce)")
	}
}

func TestDecryptWrongKeyFails(t *testing.T) {
	good := key32()
	bad := make([]byte, 32) // all zeros
	ct, _ := crypto.Encrypt(good, "secret")
	if _, err := crypto.Decrypt(bad, ct); err == nil {
		t.Fatal("decrypt with wrong key must fail")
	}
}

func TestEncryptRejectsBadKeyLength(t *testing.T) {
	if _, err := crypto.Encrypt([]byte("short"), "x"); err == nil {
		t.Fatal("expected error for non-32-byte key")
	}
}

func TestParseMasterKey(t *testing.T) {
	// 32 bytes base64-encoded.
	valid := crypto.EncodeKey(key32())
	k, err := crypto.ParseMasterKey(valid)
	if err != nil {
		t.Fatalf("ParseMasterKey valid: %v", err)
	}
	if len(k) != 32 {
		t.Fatalf("expected 32-byte key, got %d", len(k))
	}
	if _, err := crypto.ParseMasterKey("not-base64!!"); err == nil {
		t.Fatal("expected error for invalid base64")
	}
	if _, err := crypto.ParseMasterKey(""); err == nil {
		t.Fatal("expected error for empty key")
	}
}
