package auth

import (
	"testing"
)

func TestHashAndCheckPassword(t *testing.T) {
	hash, err := HashPassword("secret123")
	if err != nil {
		t.Fatal(err)
	}
	if !CheckPassword("secret123", hash) {
		t.Error("expected password to match")
	}
	if CheckPassword("wrong", hash) {
		t.Error("expected wrong password to not match")
	}
}

func TestGenerateAndValidateToken(t *testing.T) {
	cfg := NewConfig("test-secret-key")

	token, err := cfg.GenerateToken("alice", "admin")
	if err != nil {
		t.Fatal(err)
	}
	if token == "" {
		t.Fatal("token should not be empty")
	}

	claims, err := cfg.ValidateToken(token)
	if err != nil {
		t.Fatal(err)
	}
	if claims.Username != "alice" {
		t.Errorf("expected username alice, got %s", claims.Username)
	}
	if claims.Role != "admin" {
		t.Errorf("expected role admin, got %s", claims.Role)
	}
}

func TestValidateTokenInvalid(t *testing.T) {
	cfg := NewConfig("test-secret-key")

	_, err := cfg.ValidateToken("garbage")
	if err == nil {
		t.Error("expected error for invalid token")
	}

	// Token signed with different secret
	other := NewConfig("other-secret")
	token, _ := other.GenerateToken("bob", "viewer")
	_, err = cfg.ValidateToken(token)
	if err == nil {
		t.Error("expected error for token signed with different secret")
	}
}

func TestRoleAtLeast(t *testing.T) {
	tests := []struct {
		user, required string
		want           bool
	}{
		{"admin", "admin", true},
		{"admin", "editor", true},
		{"admin", "viewer", true},
		{"editor", "editor", true},
		{"editor", "viewer", true},
		{"editor", "admin", false},
		{"viewer", "viewer", true},
		{"viewer", "editor", false},
		{"viewer", "admin", false},
		{"unknown", "viewer", false},
	}
	for _, tt := range tests {
		got := RoleAtLeast(tt.user, tt.required)
		if got != tt.want {
			t.Errorf("RoleAtLeast(%q, %q) = %v, want %v", tt.user, tt.required, got, tt.want)
		}
	}
}

func TestNewConfigRandomSecret(t *testing.T) {
	cfg := NewConfig("")
	if len(cfg.JWTSecret) != 32 {
		t.Errorf("expected 32-byte random secret, got %d bytes", len(cfg.JWTSecret))
	}
}

func TestGenerateWebhookSecret(t *testing.T) {
	s := GenerateWebhookSecret()
	if len(s) != 32 { // 16 bytes = 32 hex chars
		t.Errorf("expected 32 hex chars, got %d", len(s))
	}
}

func TestNewConfigWithEnv_ProductionRequiresSecret(t *testing.T) {
	// Empty secret in production must return an error.
	cfg, err := NewConfigWithEnv("", "production")
	if err == nil {
		t.Fatal("expected error when secret empty in production, got nil")
	}
	if cfg != nil {
		t.Fatalf("expected nil config on error, got %#v", cfg)
	}
}

func TestNewConfigWithEnv_DevelopmentGeneratesSecret(t *testing.T) {
	cfg, err := NewConfigWithEnv("", "development")
	if err != nil {
		t.Fatalf("development should not error on empty secret: %v", err)
	}
	if len(cfg.JWTSecret) != 32 {
		t.Fatalf("expected 32-byte generated secret, got %d bytes", len(cfg.JWTSecret))
	}
}

func TestNewConfigWithEnv_ExplicitSecretAlwaysOK(t *testing.T) {
	cfg, err := NewConfigWithEnv("my-secret", "production")
	if err != nil {
		t.Fatalf("explicit secret must be accepted in production: %v", err)
	}
	if string(cfg.JWTSecret) != "my-secret" {
		t.Fatalf("secret not honored, got %q", string(cfg.JWTSecret))
	}
}
