# Plan 01 — Security & Secrets Implementation Plan

> **For agentic workers:** Implement this plan task-by-task. Steps use checkbox
> (`- [ ]`) syntax for tracking. Tick each as you complete it. Do NOT batch-skip
> verification steps. Commit after each task with the message given.

**Goal:** Close all security/secret-handling gaps: make `ARBITER_JWT_SECRET` safe
in production (GAP-011), encrypt webhook secrets at rest (GAP-002 / OBS-001), add
opt-in API-key authentication to the evaluate endpoints (GAP-001), allow CORS to be
locked down per-deployment (GAP-014), and harden the default `admin/admin` account
(GAP-023).

**Architecture:** A new `pkg/crypto` package provides AES-256-GCM encrypt/decrypt
gated on an `ARBITER_MASTER_KEY` env var. The webhook store transparently encrypts
the `secret` column when a master key is present, plaintext otherwise (loud WARN).
A new `api_keys` table + `pkg/store/apikeys.go` + admin handlers let an admin mint
read API keys; a new middleware enforces them on `/api/evaluate` and
`/api/rules/{id}/evaluate` **only when at least one key exists** (opt-in). CORS reads
`ARBITER_ALLOWED_ORIGINS`. Auth config fails fast in production without a JWT secret.

**Tech Stack:** Go 1.22, `crypto/aes`, `crypto/cipher`, `crypto/rand`, `crypto/sha256`,
`modernc.org/sqlite`, `go-chi/chi/v5`, `golang-jwt/jwt/v5`.

**Module path:** `github.com/faizanhussain/arbiter`

---

## Pre-flight (read once)

Files you will touch or create:

- Create: `pkg/crypto/aesgcm.go`, `pkg/crypto/aesgcm_test.go`
- Create: `pkg/store/apikeys.go`, `pkg/store/apikeys_test.go`
- Create: `pkg/api/handlers_apikeys.go`
- Modify: `pkg/auth/auth.go` (NewConfig signature), `pkg/auth/auth_test.go`
- Modify: `cmd/arbiter/main.go` (env handling, pass env to NewConfig)
- Modify: `pkg/store/migrations.go` (add `api_keys` table)
- Modify: `pkg/store/webhooks.go` (encrypt/decrypt secret)
- Modify: `pkg/store/sqlite.go` (Store gains a `MasterKey []byte` field + setter)
- Modify: `pkg/api/middleware.go` (CORS env, new APIKeyOrPublic middleware)
- Modify: `pkg/api/routes.go` (apply API-key middleware + register admin routes)
- Modify: `pkg/api/handlers_auth.go` (`Me` returns `using_default_password`)
- Modify: `web/src/components/LoginPage.tsx`, `web/src/hooks/useAuth.tsx`, `web/src/api/client.ts`
- Create: `SECURITY.md`
- Modify: `README.md`

Run `go test ./... -count=1` now and confirm it is GREEN before starting. If it is
red, stop and report — these plans assume a green baseline.

---

## Task 1: JWT secret fail-fast in production (GAP-011)

**Why:** If `ARBITER_JWT_SECRET` is unset, `auth.NewConfig("")` generates a random
secret each boot, silently logging users out on every restart. In production this
must hard-fail; in development it should warn.

**Files:**
- Modify: `pkg/auth/auth.go:32-45` (`NewConfig`)
- Modify: `pkg/auth/auth_test.go` (add tests)
- Modify: `cmd/arbiter/main.go:30-51`

- [ ] **Step 1: Write failing tests**

Append to `pkg/auth/auth_test.go`:

```go
func TestNewConfigWithEnv_ProductionRequiresSecret(t *testing.T) {
	// Empty secret in production must return an error.
	cfg, err := auth.NewConfigWithEnv("", "production")
	if err == nil {
		t.Fatal("expected error when secret empty in production, got nil")
	}
	if cfg != nil {
		t.Fatalf("expected nil config on error, got %#v", cfg)
	}
}

func TestNewConfigWithEnv_DevelopmentGeneratesSecret(t *testing.T) {
	cfg, err := auth.NewConfigWithEnv("", "development")
	if err != nil {
		t.Fatalf("development should not error on empty secret: %v", err)
	}
	if len(cfg.JWTSecret) != 32 {
		t.Fatalf("expected 32-byte generated secret, got %d bytes", len(cfg.JWTSecret))
	}
}

func TestNewConfigWithEnv_ExplicitSecretAlwaysOK(t *testing.T) {
	cfg, err := auth.NewConfigWithEnv("my-secret", "production")
	if err != nil {
		t.Fatalf("explicit secret must be accepted in production: %v", err)
	}
	if string(cfg.JWTSecret) != "my-secret" {
		t.Fatalf("secret not honored, got %q", string(cfg.JWTSecret))
	}
}
```

- [ ] **Step 2: Run tests, confirm they fail to compile**

Run: `go test ./pkg/auth/ -run TestNewConfigWithEnv -count=1`
Expected: FAIL — `undefined: auth.NewConfigWithEnv`

- [ ] **Step 3: Implement `NewConfigWithEnv` and keep `NewConfig` as a wrapper**

In `pkg/auth/auth.go`, replace the existing `NewConfig` function (lines 32-45) with:

```go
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
```

`errors` is already imported in `auth.go` (line 6). `rand` and `time` are already imported.

- [ ] **Step 4: Run tests, confirm PASS**

Run: `go test ./pkg/auth/ -count=1`
Expected: PASS (all auth tests, including pre-existing ones).

- [ ] **Step 5: Wire into `main.go`**

In `cmd/arbiter/main.go`, replace lines 30-31 and line 51.

Replace:
```go
	// JWT secret from env or auto-generated
	jwtSecret := os.Getenv("ARBITER_JWT_SECRET")
```
with:
```go
	// JWT secret + environment. In production an empty secret is fatal.
	jwtSecret := os.Getenv("ARBITER_JWT_SECRET")
	environment := os.Getenv("ARBITER_ENV")
	if environment == "" {
		environment = "development"
	}
```

Replace:
```go
	// Auth config
	authCfg := auth.NewConfig(jwtSecret)
```
with:
```go
	// Auth config
	authCfg, err := auth.NewConfigWithEnv(jwtSecret, environment)
	if err != nil {
		log.Fatalf("auth config: %v", err)
	}
	if jwtSecret == "" {
		log.Println("WARN: ARBITER_JWT_SECRET not set — tokens will NOT survive a restart")
	}
```

> Note: `err` is already declared earlier in `main.go` (line 34 `s, err := store.New(...)`),
> so use `=` not `:=` ... but `authCfg` is new. Go requires at least one new var on the
> left of `:=`. Since `authCfg` is new, `authCfg, err := ...` is valid (err is reused).

- [ ] **Step 6: Verify build**

Run: `go build ./...`
Expected: no output (success).

- [ ] **Step 7: Commit**

```bash
git add pkg/auth/auth.go pkg/auth/auth_test.go cmd/arbiter/main.go
git commit -m "feat(auth): fail fast on missing JWT secret in production (GAP-011)"
```

---

## Task 2: AES-256-GCM crypto package (GAP-002 / OBS-001 foundation)

**Why:** Webhook secrets must be retrievable (to re-sign outgoing HMAC), so they
must be **encrypted**, not hashed. This task builds the reusable primitive.

**Files:**
- Create: `pkg/crypto/aesgcm.go`
- Create: `pkg/crypto/aesgcm_test.go`

- [ ] **Step 1: Write failing tests**

Create `pkg/crypto/aesgcm_test.go`:

```go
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
```

- [ ] **Step 2: Run, confirm fail to compile**

Run: `go test ./pkg/crypto/ -count=1`
Expected: FAIL — package `crypto` has no Go files / undefined functions.

- [ ] **Step 3: Implement the crypto package**

Create `pkg/crypto/aesgcm.go`:

```go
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
```

- [ ] **Step 4: Run tests, confirm PASS**

Run: `go test ./pkg/crypto/ -count=1`
Expected: PASS (all 5 tests).

- [ ] **Step 5: Commit**

```bash
git add pkg/crypto/
git commit -m "feat(crypto): AES-256-GCM encrypt/decrypt for secrets at rest (OBS-001)"
```

---

## Task 3: Encrypt webhook secrets at rest (GAP-002)

**Why:** `webhook_subscriptions.secret` is stored plaintext. Encrypt it when a master
key is configured; otherwise keep plaintext with a one-time WARN (backward compatible).

**Files:**
- Modify: `pkg/store/sqlite.go` (add `MasterKey []byte` field + `SetMasterKey`)
- Modify: `pkg/store/webhooks.go` (encrypt on write, decrypt on read)
- Create/extend: `pkg/store/webhooks_test.go`
- Modify: `cmd/arbiter/main.go` (parse `ARBITER_MASTER_KEY`, call `SetMasterKey`)

- [ ] **Step 1: Add `MasterKey` to `Store`**

In `pkg/store/sqlite.go`, in the `Store` struct (lines 18-25), add a field:

```go
type Store struct {
	writeDB *sql.DB
	readDB  *sql.DB

	pruneCounters sync.Map

	// MasterKey, when non-nil (32 bytes), enables AES-256-GCM encryption of
	// secret columns (currently webhook secrets). Nil => plaintext fallback.
	masterKey []byte
}
```

Add a setter at the end of the `--- Meta ---` section (after `SetMeta`, around line 542):

```go
// SetMasterKey configures the encryption key for secret columns. Pass nil to keep
// plaintext behavior. Must be 32 bytes when non-nil.
func (s *Store) SetMasterKey(key []byte) {
	s.masterKey = key
}
```

- [ ] **Step 2: Write failing test**

Create `pkg/store/webhooks_test.go` (if a webhooks test file already exists, append the funcs):

```go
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
```

> The test calls `RawWebhookSecretForTest` — a tiny test-only helper you add next so
> the test can read the raw column. Keeping it in the `store` package (exported) is
> acceptable for this codebase's testing style.

- [ ] **Step 3: Run, confirm fail to compile**

Run: `go test ./pkg/store/ -run TestWebhookSecret -count=1`
Expected: FAIL — `undefined: RawWebhookSecretForTest`.

- [ ] **Step 4: Implement encrypt/decrypt in `pkg/store/webhooks.go`**

At the top of `pkg/store/webhooks.go`, update imports to include crypto + log:

```go
import (
	"context"
	"database/sql"
	"log"
	"time"

	"github.com/faizanhussain/arbiter/pkg/crypto"
)
```

Add two private helpers at the bottom of the file:

```go
// encryptSecret encrypts a webhook secret if a master key is configured.
// Falls back to plaintext (with a WARN) when no key is set.
func (s *Store) encryptSecret(plaintext string) string {
	if plaintext == "" {
		return ""
	}
	if s.masterKey == nil {
		log.Println("WARN: ARBITER_MASTER_KEY not set — webhook secret stored in PLAINTEXT (GAP-002)")
		return plaintext
	}
	ct, err := crypto.Encrypt(s.masterKey, plaintext)
	if err != nil {
		log.Printf("WARN: webhook secret encryption failed, storing plaintext: %v", err)
		return plaintext
	}
	// Prefix marks a value as ciphertext so decryptSecret knows to decrypt.
	return "enc:" + ct
}

// decryptSecret reverses encryptSecret. Values without the "enc:" prefix are
// returned as-is (legacy plaintext rows).
func (s *Store) decryptSecret(stored string) string {
	const prefix = "enc:"
	if len(stored) < len(prefix) || stored[:len(prefix)] != prefix {
		return stored // legacy plaintext
	}
	if s.masterKey == nil {
		log.Println("WARN: encrypted webhook secret found but ARBITER_MASTER_KEY not set")
		return ""
	}
	pt, err := crypto.Decrypt(s.masterKey, stored[len(prefix):])
	if err != nil {
		log.Printf("WARN: webhook secret decryption failed: %v", err)
		return ""
	}
	return pt
}

// RawWebhookSecretForTest reads the raw secret column (test/diagnostic use only).
func (s *Store) RawWebhookSecretForTest(ctx context.Context, id int) string {
	var raw string
	_ = s.readDB.QueryRowContext(ctx, `SELECT secret FROM webhook_subscriptions WHERE id = ?`, id).Scan(&raw)
	return raw
}
```

Now wire them in:

In `CreateWebhook` (line 20-38), change the INSERT to store the encrypted form but
return the plaintext to the caller. Replace the function body's `result, err := ...`
line's `secret` argument and the returned `Secret`:

```go
func (s *Store) CreateWebhook(ctx context.Context, url, events, secret string) (*Webhook, error) {
	now := time.Now().UTC()
	stored := s.encryptSecret(secret)
	result, err := s.writeDB.ExecContext(ctx,
		`INSERT INTO webhook_subscriptions (url, events, secret, active, created_at) VALUES (?, ?, ?, 1, ?)`,
		url, events, stored, now,
	)
	if err != nil {
		return nil, err
	}
	id, _ := result.LastInsertId()
	return &Webhook{
		ID:        int(id),
		URL:       url,
		Events:    events,
		Secret:    secret, // return plaintext usable value
		Active:    true,
		CreatedAt: now,
	}, nil
}
```

In `GetActiveWebhooks` (line 66-86), decrypt each row's secret. After the
`if err := rows.Scan(...)` block and `h.Active = active == 1`, add `h.Secret = s.decryptSecret(h.Secret)`:

```go
	for rows.Next() {
		var h Webhook
		var active int
		if err := rows.Scan(&h.ID, &h.URL, &h.Events, &h.Secret, &active, &h.CreatedAt); err != nil {
			return nil, err
		}
		h.Active = active == 1
		h.Secret = s.decryptSecret(h.Secret) // decrypt for HMAC signing
		hooks = append(hooks, h)
	}
```

In `ListWebhooks` (line 41-63) — **do NOT decrypt**; instead mask the secret so it's
never returned to the dashboard. After `h.Active = active == 1`, set:

```go
		h.Active = active == 1
		if h.Secret != "" {
			h.Secret = "********" // never expose secrets in the list view
		}
		hooks = append(hooks, h)
```

- [ ] **Step 5: Run tests, confirm PASS**

Run: `go test ./pkg/store/ -run TestWebhookSecret -count=1`
Expected: PASS (both tests).

- [ ] **Step 6: Wire master key in `main.go`**

In `cmd/arbiter/main.go`, after the `s, err := store.New(dbPath)` block (after line 38
`defer s.Close()`), add:

```go
	// Optional encryption-at-rest key for secret columns.
	if mk := os.Getenv("ARBITER_MASTER_KEY"); mk != "" {
		key, err := crypto.ParseMasterKey(mk)
		if err != nil {
			log.Fatalf("ARBITER_MASTER_KEY: %v", err)
		}
		s.SetMasterKey(key)
		log.Println("Encryption at rest: ENABLED (webhook secrets)")
	} else {
		log.Println("WARN: ARBITER_MASTER_KEY not set — webhook secrets stored in plaintext")
	}
```

Add `"github.com/faizanhussain/arbiter/pkg/crypto"` to the import block in `main.go`.

- [ ] **Step 7: Verify full build + tests**

Run: `go build ./... && go test ./pkg/store/ ./pkg/crypto/ -count=1`
Expected: build succeeds; tests PASS.

- [ ] **Step 8: Commit**

```bash
git add pkg/store/ cmd/arbiter/main.go
git commit -m "feat(webhooks): encrypt secrets at rest with master key, plaintext fallback (GAP-002)"
```

---

## Task 4: `api_keys` table + store layer (GAP-001 part 1)

**Why:** Read-only API keys for the evaluate endpoints. Store only `SHA-256(key)`.

**Files:**
- Modify: `pkg/store/migrations.go` (append `api_keys` table)
- Create: `pkg/store/apikeys.go`
- Create: `pkg/store/apikeys_test.go`

- [ ] **Step 1: Add the table to the schema string**

In `pkg/store/migrations.go`, append before the closing backtick (after the
`webhook_subscriptions` table, line 70):

```sql

CREATE TABLE IF NOT EXISTS api_keys (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL,
    key_hash TEXT UNIQUE NOT NULL,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    last_used_at DATETIME
);

CREATE INDEX IF NOT EXISTS idx_api_keys_hash ON api_keys(key_hash);
```

- [ ] **Step 2: Write failing tests**

Create `pkg/store/apikeys_test.go`:

```go
package store_test

import (
	"context"
	"testing"

	"github.com/faizanhussain/arbiter/pkg/store"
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
```

- [ ] **Step 3: Run, confirm fail**

Run: `go test ./pkg/store/ -run TestAPIKeyLifecycle -count=1`
Expected: FAIL — undefined methods.

- [ ] **Step 4: Implement `pkg/store/apikeys.go`**

```go
package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"time"
)

// APIKey is the public (safe) representation of an API key. It never contains the
// hash or the raw key.
type APIKey struct {
	ID         int        `json:"id"`
	Name       string     `json:"name"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
}

// hashKey returns the hex SHA-256 of a raw key. SHA-256 (not bcrypt) is correct
// here because keys are high-entropy random tokens; we only need verify-by-equality.
func hashKey(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// CreateAPIKey stores SHA-256(raw) under a human-readable name.
func (s *Store) CreateAPIKey(ctx context.Context, name, rawKey string) (*APIKey, error) {
	now := time.Now().UTC()
	res, err := s.writeDB.ExecContext(ctx,
		`INSERT INTO api_keys (name, key_hash, created_at) VALUES (?, ?, ?)`,
		name, hashKey(rawKey), now,
	)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	return &APIKey{ID: int(id), Name: name, CreatedAt: now}, nil
}

// ValidateAPIKey returns true if the raw key matches a stored hash. On match it
// updates last_used_at (best-effort).
func (s *Store) ValidateAPIKey(ctx context.Context, rawKey string) (bool, error) {
	if rawKey == "" {
		return false, nil
	}
	var id int
	err := s.readDB.QueryRowContext(ctx,
		`SELECT id FROM api_keys WHERE key_hash = ?`, hashKey(rawKey)).Scan(&id)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	// best-effort last_used update; ignore error
	_, _ = s.writeDB.ExecContext(ctx,
		`UPDATE api_keys SET last_used_at = ? WHERE id = ?`, time.Now().UTC(), id)
	return true, nil
}

// CountAPIKeys returns the number of keys. Zero means the evaluate auth gate is OFF.
func (s *Store) CountAPIKeys(ctx context.Context) (int, error) {
	var n int
	err := s.readDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM api_keys`).Scan(&n)
	return n, err
}

// ListAPIKeys returns safe metadata (no hashes).
func (s *Store) ListAPIKeys(ctx context.Context) ([]APIKey, error) {
	rows, err := s.readDB.QueryContext(ctx,
		`SELECT id, name, created_at, last_used_at FROM api_keys ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var keys []APIKey
	for rows.Next() {
		var k APIKey
		var lastUsed sql.NullTime
		if err := rows.Scan(&k.ID, &k.Name, &k.CreatedAt, &lastUsed); err != nil {
			return nil, err
		}
		if lastUsed.Valid {
			k.LastUsedAt = &lastUsed.Time
		}
		keys = append(keys, k)
	}
	if keys == nil {
		keys = []APIKey{}
	}
	return keys, rows.Err()
}

// DeleteAPIKey removes a key by id.
func (s *Store) DeleteAPIKey(ctx context.Context, id int) error {
	res, err := s.writeDB.ExecContext(ctx, `DELETE FROM api_keys WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}
```

- [ ] **Step 5: Run tests, confirm PASS**

Run: `go test ./pkg/store/ -run TestAPIKeyLifecycle -count=1`
Expected: PASS.

- [ ] **Step 6: Commit**

```bash
git add pkg/store/migrations.go pkg/store/apikeys.go pkg/store/apikeys_test.go
git commit -m "feat(store): api_keys table + SHA-256 key storage (GAP-001)"
```

---

## Task 5: API-key admin handlers + opt-in middleware + routes (GAP-001 part 2)

**Files:**
- Create: `pkg/api/handlers_apikeys.go`
- Modify: `pkg/api/middleware.go` (new `APIKeyOrPublic` middleware)
- Modify: `pkg/api/routes.go` (apply middleware, register admin routes)

- [ ] **Step 1: Implement admin handlers**

Create `pkg/api/handlers_apikeys.go`:

```go
package api

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
)

// generateRawKey returns a random "arb_<32 hex>" API key.
func generateRawKey() string {
	b := make([]byte, 16)
	rand.Read(b)
	return "arb_" + hex.EncodeToString(b)
}

// CreateAPIKey handles POST /api/admin/api-keys (admin only).
// The raw key is returned EXACTLY ONCE in this response and never stored.
func (h *Handler) CreateAPIKey(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}
	rawKey := generateRawKey()
	rec, err := h.Store.CreateAPIKey(r.Context(), body.Name, rawKey)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"id":         rec.ID,
		"name":       rec.Name,
		"created_at": rec.CreatedAt,
		"key":        rawKey, // shown once; store it now
		"warning":    "This key will not be shown again. Store it securely.",
	})
}

// ListAPIKeys handles GET /api/admin/api-keys (admin only).
func (h *Handler) ListAPIKeys(w http.ResponseWriter, r *http.Request) {
	keys, err := h.Store.ListAPIKeys(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"api_keys": keys})
}

// DeleteAPIKey handles DELETE /api/admin/api-keys/{id} (admin only).
func (h *Handler) DeleteAPIKey(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}
	if err := h.Store.DeleteAPIKey(r.Context(), id); err != nil {
		writeError(w, http.StatusNotFound, "key not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}
```

- [ ] **Step 2: Implement opt-in middleware**

In `pkg/api/middleware.go`, add a new middleware. It needs access to the store, so it
takes `*store.Store`. Add the import `"github.com/faizanhussain/arbiter/pkg/store"` to
`middleware.go`.

```go
// APIKeyOrPublic enforces read API-key auth on the wrapped handler ONLY when at
// least one API key exists (opt-in). With zero keys the endpoint stays public,
// preserving backward compatibility. A JWT-authenticated dashboard user (any role)
// also passes, so the dashboard's Test panel keeps working.
func APIKeyOrPublic(s *store.Store, authCfg *auth.Config) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			count, err := s.CountAPIKeys(r.Context())
			if err != nil {
				writeError(w, http.StatusInternalServerError, "auth check failed")
				return
			}
			if count == 0 {
				next.ServeHTTP(w, r) // gate off: public
				return
			}
			// Gate on. Accept either a valid JWT (logged-in dashboard user) ...
			if token := extractToken(r); token != "" {
				if _, err := authCfg.ValidateToken(token); err == nil {
					next.ServeHTTP(w, r)
					return
				}
			}
			// ... or a valid X-API-Key header.
			apiKey := r.Header.Get("X-API-Key")
			ok, err := s.ValidateAPIKey(r.Context(), apiKey)
			if err != nil {
				writeError(w, http.StatusInternalServerError, "auth check failed")
				return
			}
			if !ok {
				writeError(w, http.StatusUnauthorized, "valid API key required (send X-API-Key header)")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
```

> Design note: we use a dedicated `X-API-Key` header (not `Authorization: Bearer`) so
> evaluate API keys never collide with dashboard JWTs. The gaps doc mentioned `Bearer`;
> `X-API-Key` is the safer choice given JWTs already own `Authorization`. Document this
> in `08-docs-consolidation.md` (api-reference.md).

- [ ] **Step 3: Apply middleware + register admin routes in `routes.go`**

In `pkg/api/routes.go`:

Replace the batch evaluate line (line 56):
```go
	// Batch evaluate (public read)
	r.Post("/api/evaluate", h.BatchEvaluate)
```
with:
```go
	// Batch evaluate — opt-in API-key auth (public until first key is created)
	r.Group(func(r chi.Router) {
		r.Use(APIKeyOrPublic(s, authCfg))
		r.Post("/api/evaluate", h.BatchEvaluate)
	})
```

Inside the `r.Route("/api/rules/{id}", ...)` block, the per-rule evaluate is at line 69
(`r.Post("/evaluate", h.EvaluateRule)`). Wrap just that route. Replace the "Read
endpoints (public)" group so evaluate is gated:

```go
		// Read endpoints (public)
		r.Get("/", h.GetRule)
		r.Get("/history", h.GetEvalHistory)
		r.Get("/versions", h.ListVersions)
		r.Get("/export", h.ExportRule)

		// Evaluate — opt-in API-key auth
		r.Group(func(r chi.Router) {
			r.Use(APIKeyOrPublic(s, authCfg))
			r.Post("/evaluate", h.EvaluateRule)
		})
```

Add the admin API-key routes inside the existing admin group, OR add a new admin group.
After the webhook admin group (lines 86-92), add:

```go
	// API key management (admin only)
	r.Group(func(r chi.Router) {
		r.Use(AuthRequired(authCfg))
		r.Use(RequireRole("admin"))
		r.Post("/api/admin/api-keys", h.CreateAPIKey)
		r.Get("/api/admin/api-keys", h.ListAPIKeys)
		r.Delete("/api/admin/api-keys/{id}", h.DeleteAPIKey)
	})
```

- [ ] **Step 4: Verify build**

Run: `go build ./...`
Expected: success. (If `auth` is not imported in `middleware.go`, it already is — line 10.)

- [ ] **Step 5: Manual smoke test (optional but recommended)**

```bash
go run ./cmd/arbiter &
sleep 2
# Evaluate works without a key (gate off):
curl -s -XPOST localhost:8080/api/rules/dark_mode_rollout/evaluate -d '{"context":{"user.id":"u1"}}' | head -c 200
# Login, create a key:
TOKEN=$(curl -s -XPOST localhost:8080/api/auth/login -d '{"username":"admin","password":"admin"}' | python3 -c 'import sys,json;print(json.load(sys.stdin)["token"])')
KEY=$(curl -s -XPOST localhost:8080/api/admin/api-keys -H "Authorization: Bearer $TOKEN" -d '{"name":"test"}' | python3 -c 'import sys,json;print(json.load(sys.stdin)["key"])')
# Now evaluate WITHOUT key should 401:
curl -s -o /dev/null -w "%{http_code}\n" -XPOST localhost:8080/api/rules/dark_mode_rollout/evaluate -d '{"context":{}}'   # expect 401
# WITH key should 200:
curl -s -o /dev/null -w "%{http_code}\n" -XPOST localhost:8080/api/rules/dark_mode_rollout/evaluate -H "X-API-Key: $KEY" -d '{"context":{}}'   # expect 200
kill %1
```
Expected: first 200, then 401, then 200.

- [ ] **Step 6: Commit**

```bash
git add pkg/api/handlers_apikeys.go pkg/api/middleware.go pkg/api/routes.go
git commit -m "feat(api): opt-in API-key auth on evaluate endpoints (GAP-001)"
```

---

## Task 6: CORS allow-list via env (GAP-014)

**Files:**
- Modify: `pkg/api/middleware.go:23-35` (`CORS`)
- Create: `pkg/api/middleware_test.go`

- [ ] **Step 1: Write failing test**

Create `pkg/api/middleware_test.go`:

```go
package api

import (
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

func TestCORS_WildcardWhenUnset(t *testing.T) {
	os.Unsetenv("ARBITER_ALLOWED_ORIGINS")
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/health", nil)
	req.Header.Set("Origin", "https://evil.example")
	CORS(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})).ServeHTTP(rec, req)
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "*" {
		t.Fatalf("expected * when unset, got %q", got)
	}
}

func TestCORS_EchoesAllowedOrigin(t *testing.T) {
	os.Setenv("ARBITER_ALLOWED_ORIGINS", "https://app.example,https://admin.example")
	defer os.Unsetenv("ARBITER_ALLOWED_ORIGINS")

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/health", nil)
	req.Header.Set("Origin", "https://app.example")
	CORS(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})).ServeHTTP(rec, req)
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "https://app.example" {
		t.Fatalf("expected echoed origin, got %q", got)
	}
}

func TestCORS_BlocksDisallowedOrigin(t *testing.T) {
	os.Setenv("ARBITER_ALLOWED_ORIGINS", "https://app.example")
	defer os.Unsetenv("ARBITER_ALLOWED_ORIGINS")

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/health", nil)
	req.Header.Set("Origin", "https://evil.example")
	CORS(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})).ServeHTTP(rec, req)
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("expected no ACAO header for disallowed origin, got %q", got)
	}
}
```

- [ ] **Step 2: Run, confirm fail**

Run: `go test ./pkg/api/ -run TestCORS -count=1`
Expected: FAIL (current CORS always sets `*`, so `TestCORS_BlocksDisallowedOrigin` fails).

- [ ] **Step 3: Implement env-aware CORS**

In `pkg/api/middleware.go`, add `"os"` and `"strings"` to imports (strings is already there).
Replace the `CORS` function (lines 23-35):

```go
// CORS adds CORS headers. If ARBITER_ALLOWED_ORIGINS is set (comma-separated), only
// matching origins are echoed back. If unset, falls back to "*" (dev convenience).
func CORS(next http.Handler) http.Handler {
	allowed := parseAllowedOrigins(os.Getenv("ARBITER_ALLOWED_ORIGINS"))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if len(allowed) == 0 {
			w.Header().Set("Access-Control-Allow-Origin", "*")
		} else if origin != "" && allowed[origin] {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
		}
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-API-Key")
		if r.Method == "OPTIONS" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func parseAllowedOrigins(env string) map[string]bool {
	env = strings.TrimSpace(env)
	if env == "" {
		return nil
	}
	m := map[string]bool{}
	for _, o := range strings.Split(env, ",") {
		if o = strings.TrimSpace(o); o != "" {
			m[o] = true
		}
	}
	return m
}
```

> Note we also added `X-API-Key` to allowed headers (needed by Task 5).

- [ ] **Step 4: Run tests, confirm PASS**

Run: `go test ./pkg/api/ -run TestCORS -count=1`
Expected: PASS (all 3).

- [ ] **Step 5: Commit**

```bash
git add pkg/api/middleware.go pkg/api/middleware_test.go
git commit -m "feat(api): CORS allow-list via ARBITER_ALLOWED_ORIGINS (GAP-014)"
```

---

## Task 7: Default-credential hardening (GAP-023)

**Why:** Surface a loud warning in the dashboard when the operator is still using the
seeded `admin/admin` account, and ship `SECURITY.md`.

**Files:**
- Modify: `pkg/api/handlers_auth.go` (`Me` returns `using_default_password`)
- Modify: `pkg/store/users.go` (add `UserUsesPassword` helper) — read it first
- Modify: `web/src/hooks/useAuth.tsx`, `web/src/components/LoginPage.tsx` (banner)
- Create: `SECURITY.md`
- Modify: `README.md` (warning block)

- [ ] **Step 1: Read `pkg/store/users.go`** to learn the exact `User` struct and
  `GetUserByUsername` signature. Confirm the password hash field name (expected
  `PasswordHash`).

- [ ] **Step 2: Add a default-password check helper in `pkg/store/users.go`**

Add (uses bcrypt to compare the seeded default "admin" against the admin's stored hash):

```go
// AdminUsesDefaultPassword reports whether the "admin" user still has the seeded
// password "admin". Used to warn operators to rotate the default credential.
func (s *Store) AdminUsesDefaultPassword(ctx context.Context) bool {
	u, err := s.GetUserByUsername(ctx, "admin")
	if err != nil {
		return false
	}
	return bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte("admin")) == nil
}
```

Add `"golang.org/x/crypto/bcrypt"` and `"context"` imports if not present in `users.go`.

- [ ] **Step 3: Return the flag from `Me`**

In `pkg/api/handlers_auth.go`, in the `Me` handler (lines 84-94), extend the response:

```go
func (h *Handler) Me(w http.ResponseWriter, r *http.Request) {
	claims := GetClaims(r)
	if claims == nil {
		writeError(w, http.StatusUnauthorized, "not authenticated")
		return
	}
	usingDefault := claims.Username == "admin" && h.Store.AdminUsesDefaultPassword(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"username":               claims.Username,
		"role":                   claims.Role,
		"using_default_password": usingDefault,
	})
}
```

- [ ] **Step 4: Surface in the frontend**

Read `web/src/hooks/useAuth.tsx` first. Add `usingDefaultPassword` to the auth context
(populated from the `/auth/me` response) and render a banner in `Dashboard` (in
`App.tsx`) or `TopBar.tsx` when true:

```tsx
{usingDefaultPassword && (
  <div className="banner-warning" role="alert">
    You are using the default <code>admin/admin</code> credentials.
    Create a new admin and delete the default account in the Users panel.
  </div>
)}
```

Add `client.ts` `me()` return type field: extend the `me` call's generic to
`{ username: string; role: string; using_default_password?: boolean }` (line 101).

Add a minimal `.banner-warning` style to `web/src/styles/global.css` (amber background,
dark text, full width).

- [ ] **Step 5: Create `SECURITY.md`** (repo root):

```markdown
# Security Policy

## Default credentials
Arbiter seeds a default `admin` / `admin` account on first run. **Change it immediately:**
1. Log in as `admin`.
2. Open the Users panel → create a new admin user with a strong password.
3. Delete the default `admin` account.

## Required production settings
| Variable | Purpose | Production requirement |
|----------|---------|------------------------|
| `ARBITER_ENV=production` | Enables strict mode | Recommended |
| `ARBITER_JWT_SECRET` | Stable JWT signing key | **Required** (server refuses to start without it in production) |
| `ARBITER_MASTER_KEY` | base64 32-byte key for encrypting webhook secrets at rest | Strongly recommended |
| `ARBITER_ALLOWED_ORIGINS` | Comma-separated CORS allow-list | Recommended behind a known frontend origin |

Generate a master key: `head -c 32 /dev/urandom | base64`

## API keys
Read-only API keys gate the evaluate endpoints once at least one key exists
(opt-in). Manage them under the Admin → API Keys panel (`/api/admin/api-keys`).
Keys are shown once at creation and stored only as SHA-256 hashes.

## Reporting a vulnerability
Email <security@your-domain.example> with details. Do not open public issues for
security reports.
```

- [ ] **Step 6: Add the README warning** — near the top of `README.md`, add a blockquote:

```markdown
> **Security:** Arbiter ships with default `admin/admin` credentials. Change them
> immediately (see [SECURITY.md](SECURITY.md)). In production set `ARBITER_ENV=production`,
> `ARBITER_JWT_SECRET`, `ARBITER_MASTER_KEY`, and `ARBITER_ALLOWED_ORIGINS`.
```

- [ ] **Step 7: Verify build (backend + frontend)**

Run: `go build ./... && cd web && npm run build && cd ..`
Expected: both succeed.

- [ ] **Step 8: Commit**

```bash
git add pkg/api/handlers_auth.go pkg/store/users.go web/src SECURITY.md README.md
git commit -m "feat(security): warn on default admin creds + SECURITY.md (GAP-023)"
```

---

## Plan 01 Exit Gate (MUST be green before Plan 02/03)

Run all three and confirm success:

```bash
go build ./...
go test ./... -count=1
cd web && npm run build && cd ..
```

Expected:
- `go build ./...` → no output
- `go test ./... -count=1` → `ok` for every package, no `FAIL`
- `npm run build` → `tsc` passes, `vite build` writes `web/dist`

If any step fails, fix it before proceeding. Do not start the next plan with a red gate.

---

## Gaps closed by this plan

- **GAP-001** — opt-in API-key auth on evaluate endpoints ✅
- **GAP-002** — webhook secrets encrypted at rest (AES-256-GCM) ✅
- **GAP-011** — JWT secret fail-fast in production ✅
- **GAP-014** — CORS allow-list via env ✅
- **GAP-023** — default-credential hardening + SECURITY.md ✅
- **OBS-001** — MASTER_KEY encrypt-at-rest pattern implemented ✅

## Docs to update later (handled in Plan 08)

`api-reference.md` (evaluate auth, `X-API-Key`, admin api-keys endpoints),
`architecture.md` (CORS env, master key, public-endpoint table), `data-model.md`
(`api_keys` table, encrypted `secret` column), `development-guide.md` (new env vars),
`competitive-landscape.md` (remove stale "no auth" claim), README (already done here).
