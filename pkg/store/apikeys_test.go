package store_test

import (
	"context"
	"testing"
)

func TestAPIKeyLifecycle(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	// Initially zero keys => opt-in gate is OFF.
	n, err := s.CountAPIKeys(ctx)
	if err != nil {
		t.Fatalf("count: %v", err)
	}
	if n != 0 {
		t.Fatalf("expected 0 keys, got %d", n)
	}

	rawKey := "arb_testrawkey_abcdef0123456789"
	rec, err := s.CreateAPIKey(ctx, "ci-pipeline", rawKey)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if rec.Name != "ci-pipeline" {
		t.Fatalf("name mismatch: %+v", rec)
	}

	// Validating the raw key succeeds.
	ok, err := s.ValidateAPIKey(ctx, rawKey)
	if err != nil {
		t.Fatalf("validate: %v", err)
	}
	if !ok {
		t.Fatal("expected valid key to validate true")
	}

	// Wrong key fails.
	ok, _ = s.ValidateAPIKey(ctx, "wrong")
	if ok {
		t.Fatal("expected wrong key to validate false")
	}

	// Count is now 1 => gate is ON.
	n, _ = s.CountAPIKeys(ctx)
	if n != 1 {
		t.Fatalf("expected 1 key, got %d", n)
	}

	// List does not expose the hash or raw key.
	keys, err := s.ListAPIKeys(ctx)
	if err != nil || len(keys) != 1 {
		t.Fatalf("list: %v len=%d", err, len(keys))
	}

	// Delete.
	if err := s.DeleteAPIKey(ctx, rec.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	n, _ = s.CountAPIKeys(ctx)
	if n != 0 {
		t.Fatalf("expected 0 keys after delete, got %d", n)
	}
}
