# Arbiter — Gaps and Observations

Running log of architectural gaps, security issues, and engineering observations
identified while studying the codebase. Each entry has a category, severity,
description, impact, and recommended fix.

**Categories:** security · architecture · ops · design
**Severities:** critical · high · medium · low

---

## GAP-001 — Evaluate endpoint has no authentication

**Category:** security
**Severity:** critical

**Description:**
`POST /evaluate` is completely open. Any caller who knows the URL can evaluate
any rule against any context, no credentials required.

**Impact:**
- Rule logic is exposed to unauthenticated callers
- Competitors or attackers can probe your feature flag logic
- In practice, a leaked URL = leaked business logic

**Recommended fix:**
Introduce read-only API keys. Flow:
1. User generates an API key in the dashboard
2. Arbiter stores `SHA-256(key)` in the DB — never the raw key
3. Caller sends `Authorization: Bearer <raw-key>` header
4. Arbiter hashes the incoming key and compares against stored hash
5. Match → allow; mismatch → 401

SHA-256 is correct here (unlike webhooks — see GAP-002) because you only need
to verify, not reconstruct the original value.

---

## GAP-002 — Webhook secret stored in plaintext

**Category:** security
**Severity:** high

**Description:**
Webhook secrets are stored as plaintext strings in the SQLite database
(`webhooks.secret` column). If the database file is stolen, all secrets
are immediately readable.

**Impact:**
- Attacker with DB access can forge webhook signatures for any endpoint
- Any backup, log, or export that includes the DB exposes all secrets

**Recommended fix:**
Encrypt at rest using AES-256-GCM with a MASTER_KEY:

```
MASTER_KEY → env var or secrets manager (AWS KMS, HashiCorp Vault)

store:   ciphertext = AES-256-GCM(MASTER_KEY, plaintext_secret)
retrieve: plaintext_secret = AES-256-GCM-Decrypt(MASTER_KEY, ciphertext)
```

**Why not hash it?**
Because HMAC signing requires the original raw secret to re-sign outgoing
webhooks. A one-way hash cannot be reversed. Hashing is correct for
passwords and API keys (verify-only). For secrets you need back, encrypt.

If the DB is stolen without the MASTER_KEY, the attacker has ciphertext
that is computationally useless.

---

## GAP-003 — No optimistic locking on rule updates

**Category:** architecture
**Severity:** medium

**Description:**
`PUT /rules/:id` has no version check. Two editors saving the same rule
concurrently will silently overwrite each other (last-write-wins).

**Impact:**
- Lost updates — one editor's changes disappear without any error
- No way to detect or recover from concurrent edits

**Recommended fix:**
Add a `version` integer column to the `rules` table. On update:
1. Client reads rule — gets back `version: 5`
2. Client sends `PUT /rules/:id` with `version: 5` in body
3. Server runs: `UPDATE rules SET ... WHERE id=? AND version=5`
4. If 0 rows updated → 409 Conflict (someone else already updated)
5. If 1 row updated → increment version, return success

This is optimistic locking — no DB-level lock held, contention only
detected at write time.

---

## GAP-004 — No webhook retry mechanism

**Category:** ops
**Severity:** medium

**Description:**
`pkg/webhooks/fire.go` fires webhooks in a goroutine with a 10-second
timeout and no retry. If the receiver is down, the event is silently lost.

**Impact:**
- Rule evaluation events are dropped if the downstream service is temporarily unavailable
- No observability into failed deliveries
- No way for operators to replay missed events

**Recommended fix:**
Standard webhook retry pattern:
1. Store outgoing events in a `webhook_deliveries` table with status `pending`
2. Background goroutine retries with exponential backoff: 1s → 5s → 30s → 5min
3. After N failures, mark `status = failed` and alert
4. Expose a `GET /webhooks/:id/deliveries` endpoint for operators to inspect

For Arbiter's scale, this can be implemented with a simple SQLite-backed
queue without external infrastructure.

---

## GAP-005 — Incomplete tree can be activated without guardrail

**Category:** design
**Severity:** low

**Description:**
`validate.go:validateNode` is intentionally permissive — branch nodes with
missing `Condition`, `Then`, or `Else` pass validation and can be saved with
`status: active`. At evaluation time the engine silently returns
`{value: null, default: true}` for any incomplete branch it hits.

**Impact:**
- A partially built rule can go live in production
- Callers receive `null + default: true` with no indication the rule is broken
- No save-time warning that the tree is incomplete

**Recommended fix:**
Keep saves permissive but add a completeness check gated on `status == "active"`.
This supports "save draft, fix later" workflows while preventing broken rules
from going live.

```go
// In ValidateRule, after the existing validateNode call:
if r.Status == "active" {
    if err := validateCompleteness(&root, 0); err != nil {
        return fmt.Errorf("rule cannot be activated with incomplete tree: %w", err)
    }
}
```

`validateCompleteness` walks every node and errors if any branch node is
missing `Condition`, `Then`, or `Else`. Draft rules remain saveable at any
state of completion — only the `active` transition is gated.

**Why not strict on every save?**
Blocking saves of incomplete trees breaks the editor UX — a user building a
tree node-by-node would be unable to save progress mid-way. The right contract
is: incomplete is fine as `draft`; incomplete is rejected as `active`.

---

## OBS-001 — MASTER_KEY pattern for secrets at rest

**Category:** observation (architectural pattern)

**Description:**
The correct pattern for secrets that must be retrieved (webhook secrets,
OAuth tokens, private keys) is **encrypt-at-rest with a MASTER_KEY**, not hashing.

```
MASTER_KEY source options:
  - Environment variable (simplest, works for single-server)
  - AWS KMS (key never leaves KMS, audit log of every decrypt)
  - HashiCorp Vault (self-hosted, fine-grained access control)
```

If the DB is stolen without the MASTER_KEY, the attacker has ciphertext
that is computationally useless. This is defense-in-depth.

**Contrast with API keys / passwords:**
Those use one-way hashing (bcrypt, Argon2, SHA-256) because you only need
to verify — you never need the original value back. The choice between
hash and encrypt depends entirely on whether you need the original.

---

## OBS-002 — busy_timeout never fires in single-process Arbiter

**Category:** observation (Go + SQLite internals)

**Description:**
Arbiter configures `?_busy_timeout=5000` and `_txlock=immediate` on the
write connection. The comment in the code says these "rarely fire" — but
with `writeDB` pool size = 1, they essentially never fire within a single
process.

**Why:** Go's `database/sql` queues goroutines internally via a channel
before handing them the single connection. SQLite never sees concurrent
writers from within one Go process — it only sees one goroutine at a time.
`busy_timeout` only matters if a second OS process (another Arbiter
instance, the sqlite3 CLI, a migration tool) also holds a write lock on
the same file.

**What `_txlock=immediate` actually does:**
Fails fast at `BEGIN` rather than mid-transaction. Benefit is performance
(no wasted reads before a predictable failure), not correctness —
both DEFERRED and IMMEDIATE result in zero committed data on contention.

---

## GAP-006 — No token refresh endpoint

**Category:** security
**Severity:** medium

**Description:**
There is no `POST /api/auth/refresh` endpoint. Tokens have a hard 24-hour expiry set at
`pkg/auth/auth.go:43`. When a token expires, the next API call returns 401, the frontend
clears the token (`web/src/api/client.ts:85`), and the user is forced to log in again —
even if they were actively using the app.

**Impact:**
- Users mid-session are suddenly logged out after 24h with no warning
- There is no silent token renewal mechanism
- If `ARBITER_JWT_SECRET` is not set, tokens are also invalidated on every restart (see GAP-010)

**Recommended fix:**
Add a refresh endpoint:
```
POST /api/auth/refresh
  Headers: Authorization: Bearer <existing-token>
  Accepts: a valid or recently-expired token (up to X minutes grace period)
  Returns: new token with fresh 24h expiry
```
The client calls this proactively (e.g., if token is less than 1 hour from expiry on
page focus) to keep sessions alive without re-prompting for credentials.

---

## GAP-007 — Test strategy not documented

**Category:** architecture
**Severity:** low

**Description:**
The repo has no written convention distinguishing unit tests from integration tests.
Currently tests live co-located (`pkg/engine/evaluate_test.go` beside `evaluate.go`),
which is Go idiomatic and correct. But there is no guidance for where to put integration,
e2e, or contract tests if the project grows.

**Recommended fix:**
Document the convention explicitly:
- **Unit tests:** co-located `_test.go` files (`pkg/engine/*`, `pkg/auth/*`) — test one
  function in isolation, no DB, no HTTP
- **Integration tests:** `pkg/store/sqlite_test.go` already exists as the integration tier —
  tests that spin up a real SQLite DB
- **A top-level `tests/` directory is NOT the Go standard** — this is a Java/Python
  convention. In Go, tests live beside the code they test.

---

## GAP-008 — JSON storage contract in SQLite is undocumented

**Category:** architecture
**Severity:** low

**Description:**
`tree`, `default_value`, `context`, and `result` columns are stored as SQLite TEXT.
The serialization round-trip (Go struct → JSON string → SQLite TEXT → Go string →
`json.RawMessage`) has specific behavior that is only documented in code comments:
- No size limit enforced at the DB level (SQLite TEXT is unbounded)
- `modernc.org/sqlite` returns TEXT as Go `string`, not `[]byte`, requiring a manual cast:
  `r.Tree = json.RawMessage(treeStr)` in `scanRule()` (`pkg/store/sqlite.go`)
- Nullable fields use `sql.NullString` / `sql.NullTime` sentinel pattern

**Recommended fix:**
Add a section to `docs/data-model.md` explaining:
- Why TEXT is used instead of a native JSON type (SQLite has no separate JSON column type)
- The string → RawMessage cast workaround and why direct scanning fails
- What `sql.NullString` means and when it is used
- What the maximum practical tree size is (current: no enforced limit, typical rule ~1KB)

---

## GAP-009 — Schedule violation reason is a free-form string, not a structured code

**Category:** design
**Severity:** low

**Description:**
When a rule is outside its scheduled activation window, the engine returns:
```json
{"path": ["rule outside scheduled activation window"], "default": true}
```
This is a human-readable string embedded in the `path` array. Callers who want to
programmatically distinguish "outside schedule" from "hit default branch" or
"tree incomplete" must do fragile string matching.

**Impact:**
- Client code like `if result.path[0] === "rule outside scheduled activation window"` is
  brittle and breaks if the string is ever changed
- No way to distinguish the three `default: true` cases without string parsing

**Recommended fix:**
Add a `reason_code` field to `EvalResult`:
```go
type EvalResult struct {
    Value      any      `json:"value"`
    Path       []string `json:"path"`
    Default    bool     `json:"default"`
    ReasonCode string   `json:"reason_code,omitempty"` // "OUTSIDE_SCHEDULE", "DEFAULT_VALUE", "INCOMPLETE_TREE"
    Error      string   `json:"error,omitempty"`
    Elapsed    string   `json:"elapsed"`
}
```
Backwards compatible — existing callers can ignore the new field.

---

## GAP-010 — No retry policy for DB writes or webhook delivery

**Category:** ops
**Severity:** medium

**Description:**
Two write paths have no retry logic:
1. DB writes: if `SQLITE_BUSY` occurs (rare but possible under cross-process contention,
   e.g., a concurrent migration tool), error bubbles up as HTTP 500 with no retry
2. Webhook delivery (`pkg/webhooks/fire.go`): single attempt, 10s timeout, errors
   are only logged. See also GAP-004 for the full webhook retry design.

**Recommended fix:**
For DB writes: wrap `writeDB` calls in a bounded retry with exponential backoff
(1–3 retries, 50–200ms) for `SQLITE_BUSY` errors specifically. All other errors
should fail immediately.

For webhooks: see GAP-004 (persistent delivery queue with status tracking).

---

## GAP-011 — ARBITER_JWT_SECRET not set → tokens invalidated on every restart

**Category:** ops
**Severity:** high

**Description:**
If `ARBITER_JWT_SECRET` is not set, `auth.NewConfig("")` generates a random 32-byte
secret at startup (`pkg/auth/auth.go:38`). Every restart/redeploy generates a new
secret, invalidating all existing tokens. Users are silently logged out after every
deploy.

**Impact:**
- All active sessions are killed on every restart
- Not obvious to operators why users keep getting logged out
- In development this is invisible (you restart often and re-login), but in production
  it causes user-facing session disruption

**Recommended fix:**
- Make `ARBITER_JWT_SECRET` required for production (fail fast with a clear error if
  not set and environment is not development)
- Or at minimum, log a `WARN: ARBITER_JWT_SECRET not set, tokens will not survive
  restart` warning on startup
- Document this in the deployment checklist

---

## GAP-012 — Webhook event matching uses LIKE, not normalized table

**Category:** architecture
**Severity:** low

**Description:**
`GetActiveWebhooks` queries (`pkg/store/webhooks.go:69`):
```sql
WHERE active = 1 AND (events = '*' OR events LIKE '%' || ? || '%')
```
The `events` column is a comma-separated string like `"rule.created,rule.updated"`.
The LIKE query cannot use an index and can produce false positives if event names
share prefixes (e.g., `rule.create` would match a LIKE pattern for `rule.create.v2`).

**Impact:** Low at current scale (< 100 webhooks). Unscalable for large deployments.

**Recommended fix:**
- For v1: document the known limitation
- For v2: normalize into a `webhook_events(webhook_id INTEGER, event TEXT)` table
  with an index on `event`, allowing exact-match joins instead of LIKE

---

## GAP-013 — No pagination guidance: offset vs cursor

**Category:** design
**Severity:** low

**Description:**
All list endpoints use offset pagination (`?limit=50&offset=0`). This works well for
small, low-churn admin datasets (rules, versions, users). It has known issues at scale:
- **Page drift:** if a row is inserted while paginating, items can be missed or duplicated
- **Performance:** degrades as offset grows (SQLite must scan and discard rows to reach
  the offset position)

**Recommended fix:**
For this project: offset pagination is acceptable and should be documented as a
conscious tradeoff. For future scale: migrate `ListRules` and `ListEvalHistory` to
keyset/cursor pagination using `updated_at + id` as a stable cursor, since results
are already ordered by `updated_at DESC`.

---

## GAP-014 — CORS must be tightened for production deployment

**Category:** security
**Severity:** medium

**Description:**
`pkg/api/middleware.go` sets `Access-Control-Allow-Origin: *` unconditionally.
This is a development convenience. In production behind a reverse proxy (nginx, Caddy,
Cloudflare), the frontend is served from a known origin. Wildcard CORS is unnecessary
and allows any web origin to make authenticated requests to the API using the user's
stored token.

**Recommended fix:**
Accept an `ARBITER_ALLOWED_ORIGINS` environment variable (comma-separated). If set,
CORS middleware echoes back only matching origins. If not set, default to `*` to
preserve current development behavior.

```go
// pkg/api/middleware.go
allowedOrigins := strings.Split(os.Getenv("ARBITER_ALLOWED_ORIGINS"), ",")
// echo back the request Origin only if it's in the allowed list
```

---

## GAP-015 — WASM consumer contract is undocumented

**Category:** architecture
**Severity:** low

**Description:**
The WASM build (`cmd/wasm/main.go`) exposes `evaluate` and `validateRule`. Callers
using the WASM engine directly (embedded in a web app or Node.js) do NOT get:
- Schedule enforcement (`active_from` / `active_until` checks)
- Version history or eval history logging
- Authentication or RBAC
- Composite rule resolution (fetching child rules from DB)

These are all API-layer concerns. This is by design (engine is pure), but it is not
documented anywhere.

**Impact:**
A developer embedding the WASM engine will silently skip schedule checks and composite
rule resolution unless they implement those themselves on the JS side.

**Recommended fix:**
Add `wasm/README.md` documenting:
- What the WASM engine DOES: evaluate decision trees, validate rule structure
- What it does NOT do: check schedules, persist history, enforce auth, resolve composites
- Caller responsibility: check `active_from/active_until` before calling `evaluate()`

---

## GAP-016 — Frontend rebuild required for any UI change is not prominently documented

**Category:** ops
**Severity:** low

**Description:**
Because `web/dist/` is embedded via `//go:embed`, any frontend change requires both
`npm run build` and `go build`. This is mentioned in `docs/architecture.md` but is not
in a prominent developer-facing checklist. The dev mode flag (`go run -tags dev`) exists
but is easy to miss.

**Recommended fix:**
Add a `## Development Workflow` section to the top-level README with explicit steps:
```
Backend-only change:  go run ./cmd/arbiter/
Frontend change (dev): npm run dev (Vite) + go run -tags dev ./cmd/arbiter/
Full rebuild:          make build    (already in Makefile)
Production image:      make docker
```

---

## GAP-017 — No native raw config storage; config values must be wrapped in rules

**Category:** design
**Severity:** low

**Description:**
Arbiter currently models everything as a decision tree rule. A plain config value —
like `checkout_button_color = "#FF5733"` — must be expressed as a rule with a
single leaf node `{"value": "#FF5733"}`. This works, but the model is leaky: the
dashboard shows it as a "feature flag" or "decision tree" when it's really just
a key-value pair that optionally has a rule attached.

The natural mental model for a configuration management system is:
- **Config key**: a named value with a type and a default
- **Rule (optional)**: a decision tree that overrides the default based on context

This is how LaunchDarkly and Flipt work: a flag has a default value, and rules
are an optional override layer on top.

**Impact:**
- Forces unnecessary tree modeling for simple key-value configs
- Makes it harder to distinguish "this is a simple config" from "this is a complex rule"
- Limits adoption for teams that want pure config storage without evaluation logic

**Recommended fix (future feature):**
Introduce a `config` type alongside the existing rule types. A config stores:
- A typed default value (string, number, boolean, JSON object)
- An optional rule tree for context-based overrides

API additions:
- `GET /api/config/{key}` — return raw value (no tree evaluation if no rule attached)
- `GET /api/config/{key}/evaluate` — evaluate rule if attached, else return default

This aligns the system with its stated goal of "configuration management" rather than
"rule engine only."

---

## GAP-018 — Async eval history can be silently lost on server crash

**Category:** ops
**Severity:** low

**Description:**
Eval history is written in a background goroutine (`go h.Store.InsertEvalHistory(...)`)
after the HTTP response is sent (`pkg/api/handlers.go:254`). If the server process
crashes between sending the response and the goroutine completing the DB write, the
history entry is lost with no error or retry.

**Why it was designed this way:**
History writes should never delay or fail the evaluation response. A history write
failure returning HTTP 500 for a successful evaluation would be wrong. This is a
deliberate tradeoff: history is for debugging, not billing.

**Impact:**
Low. Eval history loss on crash is acceptable for a debugging tool. However, this
is undocumented, and a future operator might be surprised by missing history entries
after a crash.

**Recommended fix:**
Document the "fire and forget" contract explicitly in `docs/architecture.md` and
`docs/api-reference.md`:
> Evaluation history is written asynchronously. Entries may be missing if the server
> restarts between an evaluation and its history write. Do not rely on eval history
> for billing, compliance, or audit purposes.

If eval history ever becomes critical, migrate to a synchronous write inside the
request, accepting the small latency cost.

---

## GAP-019 — Token refresh: silent retry on 401 not implemented

**Category:** security · architecture
**Severity:** medium

**Description:**
When a JWT token expires, the next API call returns 401. The current frontend behavior
(`web/src/api/client.ts:85`) clears the token and forces re-login. There is no silent
refresh or automatic retry.

**Two separate gaps:**
1. **No refresh endpoint on the server** — there is no `POST /api/auth/refresh` that
   accepts a valid or recently-expired token and issues a new one
2. **No auto-retry in the client** — the `request()` function in `client.ts` does not
   attempt a refresh and re-issue the original request on receiving a 401

**Impact:**
- Users mid-session are suddenly logged out after 24h with no warning
- Any request that happens to fire at the moment of expiry fails, even if the server
  would have accepted it one second earlier

**Recommended fix:**

Server-side (`pkg/api/handlers_auth.go`):
```go
// POST /api/auth/refresh
// Accepts a valid or recently-expired token (grace period e.g. 5 minutes)
// Returns a new token with fresh 24h expiry
func (h *Handler) RefreshToken(w http.ResponseWriter, r *http.Request) {
    token := extractToken(r)
    claims, err := h.Auth.ValidateTokenWithGrace(token, 5*time.Minute)
    if err != nil {
        writeError(w, http.StatusUnauthorized, "token cannot be refreshed")
        return
    }
    newToken, _ := h.Auth.GenerateToken(claims.Username, claims.Role)
    writeJSON(w, http.StatusOK, map[string]string{"token": newToken})
}
```

Client-side (`web/src/api/client.ts`):
```typescript
async function request<T>(path: string, options?: RequestInit): Promise<T> {
  const res = await fetch(BASE + path, { headers, ...options })
  if (res.status === 401 && !path.includes('/auth/')) {
    const refreshed = await tryRefreshToken()   // calls POST /api/auth/refresh
    if (refreshed) {
      return request(path, options)             // retry original request once
    }
    setToken(null)                              // refresh failed → force re-login
    throw new Error('Session expired')
  }
  ...
}
```

This makes token expiry invisible to users — they stay logged in as long as they're
active, without needing to type their password again.

---

## GAP-020 — Rule ID uniqueness not validated before form submission

**Category:** design
**Severity:** low

**Description:**
The "New Rule" form in `RuleList.tsx` allows any string as an ID and only shows an error
after `api.createRule()` fails with a 409 Conflict response from the server. The user
types an ID, fills out the rest of the form, clicks Create, and only then sees "rule with
id '...' already exists." This is a poor UX pattern — the error is shown too late.

**Recommended fix:**
Add a debounced availability check on the ID input field (same pattern Instagram uses for
username selection). On ID change:
1. Wait 400ms (debounce — don't fire on every keystroke)
2. Call `GET /api/rules/{id}` — if it returns 200, ID is taken; if 404, ID is available
3. Show inline indicator (green checkmark or red "already taken") next to the input
4. Disable the Create button while the check is loading or if ID is taken

A Bloom filter is NOT appropriate here — Bloom filters are for millions of items where
avoiding a DB round-trip has measurable cost. At rule-count scale (hundreds), a direct API
call is correct, cheap, and gives an exact answer with no false positives.

```typescript
// In RuleList.tsx
useEffect(() => {
  if (!newId.trim()) { setIdStatus('empty'); return }
  setIdStatus('checking')
  const timer = setTimeout(async () => {
    try {
      await api.getRule(newId.trim())
      setIdStatus('taken')     // 200 → rule exists
    } catch {
      setIdStatus('available') // 404 → ID is free
    }
  }, 400)
  return () => clearTimeout(timer)
}, [newId])
```

---

## GAP-021 — Visual tree editor is read-only (not wired up for writes)

**Category:** design
**Severity:** medium

**Description:**
`TreeEditor.tsx` renders the decision tree as a visual drag-and-drop ReactFlow graph.
The `onChange` prop exists on the component but is not wired up in `App.tsx`. Changes
made in the visual editor (dragging nodes, editing inline fields) do NOT propagate back
to the JSON editor tab or save to the backend.

**Impact:**
- Users who prefer visual editing must switch to the JSON tab to actually make changes
- The visual editor is a viewer, not an editor, despite appearing interactive
- No indication in the UI that visual edits are discarded

**Recommended fix (planned for v2):**
1. Lift `treeJson` state up to `Dashboard` in `App.tsx` so both tabs share one source of truth
2. Wire `TreeEditor`'s `onChange` to update the shared `treeJson` state
3. Add a visual indicator showing unsaved changes
4. Gate the Save button on valid JSON (parseable tree) regardless of which tab made the edit

The core challenge is bidirectional sync: JSON text ↔ ReactFlow node graph. Any change
in either view must update the other without infinite re-render loops. Use a single
canonical state (parsed tree object) and derive both views from it.

---

## GAP-022 — Version diff shows "entire tree changed" for deep changes

**Category:** design
**Severity:** low

**Description:**
`DiffView.tsx` compares two rule versions by comparing top-level fields: `name`,
`description`, `status`, and `tree` (the full JSON string). If any node deep inside
the tree changed, the diff shows the entire tree JSON as "changed" — there is no
node-level highlighting of which specific branch or condition was modified.

**Impact:**
- For large trees, understanding what actually changed requires manual JSON diffing
- The audit trail is less useful than it could be for debugging production incidents

**Recommended fix (future):**
Implement a structural JSON diff on the `tree` field:
- Parse both versions' trees into `Node` objects
- Walk both trees in parallel to find differing nodes
- Highlight the specific branch/condition/value that changed

For v1 of the fix: use a line-by-line text diff library (e.g., `diff` npm package) on
the formatted JSON strings to at least show which JSON lines changed, even without
tree-level semantics.

---

## GAP-023 — Default admin credentials not prominently documented for open source users

**Category:** security · ops
**Severity:** medium

**Description:**
`pkg/store/seeds.go:128` seeds a default `admin/admin` user on first run. This is logged
to stdout (`"Seeding default admin user (admin/admin)..."`) and shown as a hint in
`LoginPage.tsx`. However, there is no:
- Warning in the README to change the password immediately
- Enforcement that the default password has been changed before production use
- `SECURITY.md` file explaining the threat model

For an open source project, default credentials that users forget to change are a common
real-world attack vector (Shodan scans find exposed instances with default creds).

**Recommended fix:**
1. Add to `README.md`: prominent "Default credentials: admin/admin — change immediately"
   warning with steps to create a new admin and delete the default account
2. Add `SECURITY.md` covering: default credentials, JWT secret requirement, CORS
   hardening, and responsible disclosure policy
3. On first login with default credentials, show a banner: "You are using the default
   admin password. Please change it in the Users panel."

---

## GAP-024 — Numeric type mismatch silently treated as equal

**Category:** architecture
**Severity:** medium

**Description:**
`evalNumericCompare()` in `pkg/engine/operators.go` returns `0` when either operand
cannot be coerced to `float64` (e.g., when a context field is a string like `"unknown"`
but the rule condition uses `gte`/`lte`/`gt`/`lt`):

```go
if !aOk || !bOk {
    return 0  // ← treated as "equal"
}
```

Since `0` means equal, callers that check `>= 0` (for `gte`) or `<= 0` (for `lte`)
will get `true` on a type mismatch. Example:

```json
{ "field": "age", "operator": "gte", "value": 18 }
```

If context contains `{"age": "unknown"}`, the rule evaluates to **true** — because
`evalNumericCompare("unknown", 18)` returns `0`, and `0 >= 0` is `true`.

**Impact:**
- Rules silently pass when context data is malformed or missing
- No indication to the caller that a type error occurred
- Can cause incorrect feature flag activation or incorrect pricing tier assignment

**Recommended fix:**
Propagate a distinct sentinel value (or boolean ok flag) from `evalNumericCompare`
and return `false` in the caller when either operand is non-numeric:

```go
// In evalSingleCondition:
fa, aOk := toFloat64(fieldValue)
fb, bOk := toFloat64(condValue)
if !aOk || !bOk {
    return false  // fail-safe: non-numeric field → condition does not match
}
```

Alternatively, add an `errors` field to `EvalResult` so callers can detect type mismatches.

---

## GAP-025 — Regex cache missing double-checked locking

**Category:** architecture
**Severity:** low

**Description:**
`getCompiledRegex()` in `pkg/engine/operators.go` has a TOCTOU (time-of-check
time-of-use) window between releasing the read lock and acquiring the write lock.
Two goroutines with the same unseen pattern can both see a cache miss, both compile
the regex, and both attempt to store it:

```go
regexMu.RLock()
if re, ok := regexCache[pattern]; ok {
    regexMu.RUnlock()
    return re, nil
}
regexMu.RUnlock()
// ← window: two goroutines can both reach here simultaneously

re, err := regexp.Compile(pattern)  // both compile

regexMu.Lock()
regexCache[pattern] = re  // second write silently overwrites first
regexMu.Unlock()
```

**Impact:**
- Wasted CPU: redundant compilations under concurrent load with many distinct patterns
- Not a correctness bug (both compilations produce identical `*regexp.Regexp`)
- Low severity at typical Arbiter scale, but worth fixing for correctness hygiene

**Recommended fix:**
Add a second cache check inside the write lock (double-checked locking pattern):

```go
regexMu.Lock()
if existing, ok := regexCache[pattern]; ok {
    regexMu.Unlock()
    return existing, nil  // another goroutine already stored it
}
regexCache[pattern] = re
regexMu.Unlock()
```

---

## GAP-026 — Inconsistent error surface in EvalResult

**Category:** design
**Severity:** medium

**Description:**
When a rule cannot be evaluated (e.g., outside schedule window, composite child not
found), the server reuses the `path` array — which is meant for tracing rule logic —
to carry operational error messages:

```json
{ "value": null, "path": ["rule outside scheduled activation window"], "default": true }
{ "value": null, "path": ["child rule not found: pricing_tier"], "default": true }
```

`path` was designed to show the decision trail through the tree (e.g., `"age gte 18 → true"`).
Mixing operational errors into it breaks consumers who parse path for debugging.

**Industry standard (problem/reason/suggestion pattern):**

Most APIs use a dedicated error envelope:
```json
{
  "value": null,
  "default": true,
  "reason": "OUTSIDE_SCHEDULE",          ← machine-readable code
  "reason_message": "rule outside scheduled activation window",
  "path": []                             ← empty: no tree traversal occurred
}
```

Or for batch results where partial failure is expected:
```json
{
  "rule_id": "pricing_tier",
  "value": null,
  "default": true,
  "error": {
    "code": "OUTSIDE_SCHEDULE",
    "message": "rule is not active until 2026-07-01T00:00:00Z"
  }
}
```

**Impact:**
- Consumers checking `path[0]` to understand why evaluation defaulted will get operational
  strings mixed with logic strings depending on the failure mode
- Hard to programmatically distinguish "tree resolved to default" vs "rule wasn't evaluated"
- Breaks path-based debugging tooling

**Recommended fix:**
Add a `reason` (machine-readable enum) and `reason_message` (human string) to `EvalResult`.
Reserve `path` exclusively for tree-traversal steps:

```go
type EvalResult struct {
    Value         any      `json:"value"`
    Path          []string `json:"path"`
    Default       bool     `json:"default"`
    Elapsed       string   `json:"elapsed"`
    Error         string   `json:"error,omitempty"`
    Reason        string   `json:"reason,omitempty"`         // NEW
    ReasonMessage string   `json:"reason_message,omitempty"` // NEW
}
```

Reason codes: `OUTSIDE_SCHEDULE`, `CHILD_NOT_FOUND`, `NESTED_COMPOSITE_UNSUPPORTED`,
`TREE_INCOMPLETE`, `TYPE_MISMATCH`.

---

## GAP-027 — DuplicateRule uses sequential DB probing loop

**Category:** architecture
**Severity:** low

**Description:**
`handlers_duplicate.go` finds an available copy ID by issuing up to 10 individual
`RuleExists` queries in a loop:

```go
for i := 0; ; i++ {
    candidateID := newID  // "pricing_tier-copy", then "pricing_tier-copy-1", ..., "-9"
    exists, _ := h.Store.RuleExists(r.Context(), candidateID)
    if !exists {
        newID = candidateID
        break
    }
    if i > 9 {
        writeError(w, 409, "too many copies exist")
        return
    }
}
```

Problems:
1. Up to 10 sequential DB roundtrips per request (N+1 pattern)
2. Hard cap of 10 copies — 11th duplicate returns 409
3. `string(rune('0'+i))` works only for i=1–9; i=10 would produce `:` (ASCII 58)

**Recommended fix (option A — single SQL query):**
```sql
SELECT id FROM rules
WHERE id LIKE 'pricing_tier-copy%'
ORDER BY id DESC LIMIT 1
-- Extract the current max suffix, increment by 1
```

**Recommended fix (option B — random suffix, no loop):**
```go
import "crypto/rand"
import "encoding/hex"

b := make([]byte, 4)
rand.Read(b)
newID := id + "-copy-" + hex.EncodeToString(b)
// e.g., "pricing_tier-copy-a3f9b2c1" — collision probability negligible
```

Option B is O(1), requires no DB roundtrip for the name, and removes the 10-copy cap entirely.

---

## OBS-003 — null + default contract is undocumented

**Category:** observation (API contract)

**Description:**
When `POST /evaluate` hits an incomplete tree branch, it returns:
```json
{"value": null, "default": true, "path": ["→ then branch missing (default)"]}
```

This is a valid and safe signal — the engine never panics, never corrupts
data. But the contract ("if `default: true`, fall back to your own
hardcoded behavior") is not documented in `docs/api-reference.md`.

**Impact:**
Callers who only check `value` (not `default`) will silently treat `null`
as a real answer. This is a silent integration bug waiting to happen.

**Recommended fix:**
Add a section to `docs/api-reference.md` explaining:
- `default: false` → rule resolved to a real value, trust `value`
- `default: true` → rule hit an incomplete branch or the rule's own
  `default_value`; caller should fall back to hardcoded behavior
- Optionally: add `?strict=true` query param that returns HTTP 422
  instead of null+default for callers who want hard failures

---
