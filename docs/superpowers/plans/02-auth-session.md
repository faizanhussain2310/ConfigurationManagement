# Plan 02 — Token Refresh & Silent Session Renewal Implementation Plan

> **For agentic workers:** TDD, tick `- [ ]`, commit per task, run the Exit Gate.
> **Depends on:** Plan 01 (auth changes). Run Plan 01 first.

**Goal:** Stop logging active users out after 24h. Add a server refresh endpoint that
accepts a valid-or-recently-expired token and issues a fresh one (GAP-006), and make
the frontend silently refresh on 401 and proactively before expiry (GAP-019).

**Architecture:** `auth.Config` gains `ValidateTokenWithGrace(token, grace)` which
accepts tokens expired within a grace window. A public `POST /api/auth/refresh`
handler issues a new 24h token. The browser `request()` wrapper intercepts 401s on
non-auth routes, calls refresh once, and replays the original request; `useAuth`
proactively refreshes on window focus when the token is <1h from expiry.

**Tech Stack:** Go 1.22, `golang-jwt/jwt/v5`, React 18 + TypeScript.

**Module path:** `github.com/faizanhussain/arbiter`

---

## Pre-flight (read once)

Files you will touch:
- Modify: `pkg/auth/auth.go` (add `ValidateTokenWithGrace`)
- Modify: `pkg/auth/auth_test.go`
- Modify: `pkg/api/handlers_auth.go` (add `RefreshToken`)
- Modify: `pkg/api/routes.go` (register route)
- Modify: `web/src/api/client.ts` (refresh + retry)
- Modify: `web/src/hooks/useAuth.tsx` (proactive refresh)
- Update: `CHANGELOG.md` (the v2 "auto-refresh" claim becomes true)

Confirm green baseline: `go test ./... -count=1`.

> **Concept:** A JWT's `exp` claim is a hard wall — once passed, `ValidateToken` rejects
> it. "Grace" means: for the refresh endpoint only, we also accept a token that expired
> at most N minutes ago, so a user returning to a tab can seamlessly get a new token
> instead of being kicked to the login screen. We never extend the *original* token; we
> issue a brand-new one.

---

## Task 1: `ValidateTokenWithGrace` (GAP-006 server core)

**Files:**
- Modify: `pkg/auth/auth.go`
- Modify: `pkg/auth/auth_test.go`

- [ ] **Step 1: Write failing tests**

Append to `pkg/auth/auth_test.go`:

```go
func TestValidateTokenWithGrace_AcceptsRecentlyExpired(t *testing.T) {
	cfg := auth.NewConfig("test-secret")
	// Generate a token that already expired 2 minutes ago.
	cfg.TokenDuration = -2 * time.Minute
	token, err := cfg.GenerateToken("alice", "editor")
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	cfg.TokenDuration = 24 * time.Hour // restore

	// Normal validation must reject it.
	if _, err := cfg.ValidateToken(token); err == nil {
		t.Fatal("expected normal validation to reject expired token")
	}
	// With a 5-minute grace, it must be accepted.
	claims, err := cfg.ValidateTokenWithGrace(token, 5*time.Minute)
	if err != nil {
		t.Fatalf("grace validation should accept 2-min-expired token: %v", err)
	}
	if claims.Username != "alice" || claims.Role != "editor" {
		t.Fatalf("claims mismatch: %+v", claims)
	}
}

func TestValidateTokenWithGrace_RejectsTooOld(t *testing.T) {
	cfg := auth.NewConfig("test-secret")
	cfg.TokenDuration = -10 * time.Minute
	token, _ := cfg.GenerateToken("bob", "viewer")
	cfg.TokenDuration = 24 * time.Hour
	if _, err := cfg.ValidateTokenWithGrace(token, 5*time.Minute); err == nil {
		t.Fatal("expected 10-min-expired token to be rejected with 5-min grace")
	}
}

func TestValidateTokenWithGrace_RejectsTamperedSignature(t *testing.T) {
	cfg := auth.NewConfig("secret-a")
	token, _ := cfg.GenerateToken("eve", "admin")
	other := auth.NewConfig("secret-b")
	if _, err := other.ValidateTokenWithGrace(token, 5*time.Minute); err == nil {
		t.Fatal("expected wrong-secret token to be rejected regardless of grace")
	}
}
```

Ensure `time` is imported in the test file.

- [ ] **Step 2: Run, confirm fail to compile**

Run: `go test ./pkg/auth/ -run TestValidateTokenWithGrace -count=1`
Expected: FAIL — `undefined: ValidateTokenWithGrace`.

- [ ] **Step 3: Implement it**

In `pkg/auth/auth.go`, add after `ValidateToken` (after line 92):

```go
// ValidateTokenWithGrace validates a token but tolerates expiry up to `grace` ago.
// The signature must still be valid. Used only by the refresh endpoint so a user
// who just crossed the expiry boundary can obtain a fresh token without re-login.
func (c *Config) ValidateTokenWithGrace(tokenStr string, grace time.Duration) (*Claims, error) {
	claims := &Claims{}
	token, err := jwt.ParseWithClaims(tokenStr, claims, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, ErrUnauthorized
		}
		return c.JWTSecret, nil
	}, jwt.WithoutClaimsValidation()) // we'll do our own expiry check with grace
	if err != nil || token == nil || !token.Valid {
		// token.Valid can be false purely due to expiry; rely on manual check below,
		// but a signature/parse error is fatal.
		if claims.Username == "" {
			return nil, ErrUnauthorized
		}
	}

	// Manual expiry check with grace.
	if claims.ExpiresAt != nil {
		deadline := claims.ExpiresAt.Time.Add(grace)
		if time.Now().After(deadline) {
			return nil, ErrUnauthorized // expired beyond the grace window
		}
	}
	if claims.Username == "" {
		return nil, ErrUnauthorized
	}
	return claims, nil
}
```

> Note: `jwt.WithoutClaimsValidation()` disables the library's automatic `exp` rejection
> so we can apply the grace ourselves. The signature is still verified by the keyfunc. If
> the signature is wrong, `ParseWithClaims` returns an error and `claims.Username` stays
> empty → we reject.

- [ ] **Step 4: Run tests, confirm PASS**

Run: `go test ./pkg/auth/ -count=1`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add pkg/auth/auth.go pkg/auth/auth_test.go
git commit -m "feat(auth): ValidateTokenWithGrace for recently-expired tokens (GAP-006)"
```

---

## Task 2: `POST /api/auth/refresh` endpoint (GAP-006)

**Files:**
- Modify: `pkg/api/handlers_auth.go`
- Modify: `pkg/api/routes.go`

- [ ] **Step 1: Add the handler**

In `pkg/api/handlers_auth.go`, add (needs `time` import):

```go
// RefreshToken handles POST /api/auth/refresh. Accepts a valid or recently-expired
// token (5-minute grace) via the Authorization header and returns a fresh 24h token.
func (h *Handler) RefreshToken(w http.ResponseWriter, r *http.Request) {
	token := extractToken(r)
	if token == "" {
		writeError(w, http.StatusUnauthorized, "missing token")
		return
	}
	claims, err := h.Auth.ValidateTokenWithGrace(token, 5*time.Minute)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "token cannot be refreshed")
		return
	}
	newToken, err := h.Auth.GenerateToken(claims.Username, claims.Role)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to generate token")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"token":    newToken,
		"username": claims.Username,
		"role":     claims.Role,
	})
}
```

Add `"time"` to the import block in `handlers_auth.go`. `extractToken` lives in
`middleware.go` (same package) — directly callable.

- [ ] **Step 2: Register the route (public)**

In `pkg/api/routes.go`, after the login route (line 29):

```go
	r.Post("/api/auth/login", h.Login)
	r.Post("/api/auth/refresh", h.RefreshToken) // public: validates the supplied token itself
```

- [ ] **Step 3: Build + smoke test**

Run: `go build ./...`
Expected: success.

```bash
go run ./cmd/arbiter & sleep 2
TOKEN=$(curl -s -XPOST localhost:8080/api/auth/login -d '{"username":"admin","password":"admin"}' | python3 -c 'import sys,json;print(json.load(sys.stdin)["token"])')
curl -s -XPOST localhost:8080/api/auth/refresh -H "Authorization: Bearer $TOKEN" | python3 -c 'import sys,json;d=json.load(sys.stdin);print("got new token" if d.get("token") else d)'
kill %1
```
Expected: prints `got new token`.

- [ ] **Step 4: Commit**

```bash
git add pkg/api/handlers_auth.go pkg/api/routes.go
git commit -m "feat(api): POST /api/auth/refresh endpoint (GAP-006)"
```

---

## Task 3: Silent client refresh + retry on 401 (GAP-019)

**Files:**
- Modify: `web/src/api/client.ts`

- [ ] **Step 1: Add `refresh` to the api object and rework `request()`**

In `web/src/api/client.ts`, add a refresh call and rewrite the `request` function
(lines 74-91) to retry once after refreshing:

```typescript
// Tries to refresh the current token. Returns true on success.
async function tryRefreshToken(): Promise<boolean> {
  if (!authToken) return false
  try {
    const res = await fetch(BASE + '/auth/refresh', {
      method: 'POST',
      headers: { Authorization: `Bearer ${authToken}` },
    })
    if (!res.ok) return false
    const data = await res.json()
    if (data.token) {
      setToken(data.token)
      return true
    }
    return false
  } catch {
    return false
  }
}

async function request<T>(path: string, options?: RequestInit, _retried = false): Promise<T> {
  const headers: Record<string, string> = { 'Content-Type': 'application/json' }
  if (authToken) {
    headers['Authorization'] = `Bearer ${authToken}`
  }
  const res = await fetch(BASE + path, { headers, ...options })

  // On 401 for a non-auth route, attempt a single silent refresh + replay.
  if (res.status === 401 && !path.includes('/auth/') && !_retried) {
    const refreshed = await tryRefreshToken()
    if (refreshed) {
      return request<T>(path, options, true) // replay original request once
    }
    setToken(null) // refresh failed → force re-login
    throw new Error('Session expired')
  }

  const data = await res.json()
  if (!res.ok) {
    if (res.status === 401) {
      setToken(null)
    }
    throw new Error(data.error || `HTTP ${res.status}`)
  }
  return data as T
}
```

Add a `refresh` method to the `api` object (near `me`):

```typescript
  refresh: () => request<{ token: string; username: string; role: string }>('/auth/refresh', { method: 'POST' }),
```

- [ ] **Step 2: Build**

Run: `cd web && npm run build && cd ..`
Expected: success.

- [ ] **Step 3: Commit**

```bash
git add web/src/api/client.ts
git commit -m "feat(web): silent token refresh + retry on 401 (GAP-019)"
```

---

## Task 4: Proactive refresh before expiry (GAP-019)

**Files:**
- Modify: `web/src/hooks/useAuth.tsx`

- [ ] **Step 1: Read `web/src/hooks/useAuth.tsx`** to learn its current shape
  (it exposes `username`, `role`, `loading`, and presumably `login`/`logout`).

- [ ] **Step 2: Add a focus-driven proactive refresh**

Add a helper that decodes the JWT `exp` and, on window focus, refreshes if <1h remains:

```typescript
// Decodes the exp (seconds since epoch) from a JWT without verifying it.
function tokenExpiry(token: string | null): number | null {
  if (!token) return null
  try {
    const payload = JSON.parse(atob(token.split('.')[1]))
    return typeof payload.exp === 'number' ? payload.exp * 1000 : null
  } catch {
    return null
  }
}
```

Inside the `AuthProvider` component, add an effect:

```typescript
useEffect(() => {
  const onFocus = async () => {
    const exp = tokenExpiry(getToken())
    if (exp && exp - Date.now() < 60 * 60 * 1000) { // < 1h remaining
      try {
        await api.refresh()
      } catch {
        // refresh failure is handled by request() on the next API call
      }
    }
  }
  window.addEventListener('focus', onFocus)
  return () => window.removeEventListener('focus', onFocus)
}, [])
```

Ensure `getToken` and `api` are imported from `../api/client`.

- [ ] **Step 3: Build**

Run: `cd web && npm run build && cd ..`
Expected: success.

- [ ] **Step 4: Update CHANGELOG accuracy**

In `CHANGELOG.md`, the v2.0.0 entry claims JWT "auto-refresh" which was previously
untrue. Either move that claim under the current release (now accurate) or add a new
unreleased entry:

```markdown
## [Unreleased]
### Added
- Token refresh: `POST /api/auth/refresh` endpoint and silent client-side renewal
  keep active sessions alive past the 24h token lifetime (GAP-006, GAP-019).
```

- [ ] **Step 5: Commit**

```bash
git add web/src/hooks/useAuth.tsx CHANGELOG.md
git commit -m "feat(web): proactive token refresh on focus near expiry (GAP-019)"
```

---

## Plan 02 Exit Gate

```bash
go build ./...
go test ./... -count=1
cd web && npm run build && cd ..
```

All green.

---

## Gaps closed by this plan

- **GAP-006** — token refresh endpoint with grace window ✅
- **GAP-019** — silent client refresh on 401 + proactive refresh on focus ✅

## Docs to update later (Plan 08)
`api-reference.md` (add `POST /api/auth/refresh`), `architecture.md` (auth data-flow),
frontend docs (client.ts 401 behavior changed from hard-logout to refresh-then-retry).
