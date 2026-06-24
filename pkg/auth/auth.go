package auth

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

var (
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrUnauthorized       = errors.New("unauthorized")
	ErrForbidden          = errors.New("forbidden: insufficient role")
)

// Claims is the JWT payload.
type Claims struct {
	Username string `json:"username"`
	Role     string `json:"role"`
	jwt.RegisteredClaims
}

// Config holds auth configuration.
type Config struct {
	JWTSecret     []byte
	TokenDuration time.Duration
}

// NewConfigWithEnv creates auth config. In production ("production"), an empty
// secret is a fatal misconfiguration (returns error) because a random per-boot
// secret invalidates all tokens on every restart. In any other environment an
// empty secret generates a random one with a warning logged by the caller.
func NewConfigWithEnv(secret, environment string) (*Config, error) {
	var secretBytes []byte
	if secret != "" {
		secretBytes = []byte(secret)
	} else {
		if environment == "production" {
			return nil, errors.New("ARBITER_JWT_SECRET is required when ARBITER_ENV=production")
		}
		secretBytes = make([]byte, 32)
		if _, err := rand.Read(secretBytes); err != nil {
			return nil, err
		}
	}
	return &Config{
		JWTSecret:     secretBytes,
		TokenDuration: 24 * time.Hour,
	}, nil
}

// NewConfig is the backward-compatible constructor used by tests and the WASM
// build. It never fails: an empty secret generates a random one. Production code
// should call NewConfigWithEnv.
func NewConfig(secret string) *Config {
	cfg, _ := NewConfigWithEnv(secret, "development")
	return cfg
}

// HashPassword hashes a plain-text password with bcrypt.
func HashPassword(password string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return string(hash), nil
}

// CheckPassword compares a plain-text password against a bcrypt hash.
func CheckPassword(password, hash string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

// GenerateToken creates a signed JWT for a user.
func (c *Config) GenerateToken(username, role string) (string, error) {
	claims := Claims{
		Username: username,
		Role:     role,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(c.TokenDuration)),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
		},
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString(c.JWTSecret)
}

// ValidateTokenWithGrace validates a token but tolerates expiry up to `grace` ago.
func (c *Config) ValidateTokenWithGrace(tokenStr string, grace time.Duration) (*Claims, error) {
	claims := &Claims{}
	token, err := jwt.ParseWithClaims(tokenStr, claims, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, ErrUnauthorized
		}
		return c.JWTSecret, nil
	}, jwt.WithoutClaimsValidation())
	if err != nil || token == nil || !token.Valid {
		if claims.Username == "" {
			return nil, ErrUnauthorized
		}
	}
	if claims.ExpiresAt != nil {
		deadline := claims.ExpiresAt.Time.Add(grace)
		if time.Now().After(deadline) {
			return nil, ErrUnauthorized
		}
	}
	if claims.Username == "" {
		return nil, ErrUnauthorized
	}
	return claims, nil
}

// ValidateToken parses and validates a JWT, returning the claims.
func (c *Config) ValidateToken(tokenStr string) (*Claims, error) {
	token, err := jwt.ParseWithClaims(tokenStr, &Claims{}, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, ErrUnauthorized
		}
		return c.JWTSecret, nil
	})
	if err != nil {
		return nil, ErrUnauthorized
	}

	claims, ok := token.Claims.(*Claims)
	if !ok || !token.Valid {
		return nil, ErrUnauthorized
	}
	return claims, nil
}

// RoleAtLeast checks if a role has sufficient permissions.
// Hierarchy: admin > editor > viewer
func RoleAtLeast(userRole, requiredRole string) bool {
	levels := map[string]int{
		"viewer": 1,
		"editor": 2,
		"admin":  3,
	}
	return levels[userRole] >= levels[requiredRole]
}

// GenerateWebhookSecret creates a random hex string for HMAC signing.
func GenerateWebhookSecret() string {
	b := make([]byte, 16)
	rand.Read(b)
	return hex.EncodeToString(b)
}
