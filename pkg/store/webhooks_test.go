package store_test

import (
	"context"
	"strings"
	"testing"

	"github.com/faizanhussain/arbiter/pkg/store"
)

func newTestStore(t *testing.T) *store.Store {
	t.Helper()
	s, err := store.New(t.TempDir() + "/test.db")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestWebhookSecretEncryptedAtRest(t *testing.T) {
	s := newTestStore(t)
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 1)
	}
	s.SetMasterKey(key)

	ctx := context.Background()
	plaintextSecret := "hmac-signing-secret"
	hook, err := s.CreateWebhook(ctx, "https://example.com/hook", "*", plaintextSecret)
	if err != nil {
		t.Fatalf("create webhook: %v", err)
	}
	// API object returns the usable plaintext secret.
	if hook.Secret != plaintextSecret {
		t.Fatalf("returned secret should be plaintext usable value, got %q", hook.Secret)
	}

	// Raw DB column must NOT contain the plaintext.
	raw := s.RawWebhookSecretForTest(ctx, hook.ID)
	if strings.Contains(raw, plaintextSecret) {
		t.Fatalf("raw column leaks plaintext secret: %q", raw)
	}

	// GetActiveWebhooks must decrypt back to plaintext.
	active, err := s.GetActiveWebhooks(ctx, "rule.created")
	if err != nil {
		t.Fatalf("get active: %v", err)
	}
	if len(active) != 1 || active[0].Secret != plaintextSecret {
		t.Fatalf("decrypted secret mismatch: %+v", active)
	}
}

func TestWebhookSecretPlaintextFallback(t *testing.T) {
	s := newTestStore(t) // no master key set
	ctx := context.Background()
	hook, err := s.CreateWebhook(ctx, "https://example.com/hook", "*", "plain")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	raw := s.RawWebhookSecretForTest(ctx, hook.ID)
	if raw != "plain" {
		t.Fatalf("without master key, secret should be stored plaintext, got %q", raw)
	}
}
