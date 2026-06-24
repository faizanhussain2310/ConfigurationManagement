# Code Walkthrough

Arbiter is a configuration-management system (feature flags, decision trees, kill switches). This guide walks the codebase file-by-file.

## Mental Model

Four concentric layers, each blind to the layer above it:

```
┌── Frontend (React dashboard)
│   ├── API (HTTP handlers)
│   │   ├── Store (SQLite persistence)
│   │   │   ├── Engine (pure evaluation logic)
│   │   │   └──
```

The Engine has zero external dependencies. It compiles to WASM, runs in a CLI, or evaluates server-side unchanged.

**Common patterns**
- `json.RawMessage` — delays tree parsing until evaluation time
- `context.Context` as first arg — carries deadlines, cancellation, auth claims
- `writeError(w, status, msg)` — uniform `{"error":"msg"}` responses
- `getUsername(r)` — extracts JWT username for `modified_by` audit fields
- `go func() { ... }()` — async work (eval history, webhook delivery) without blocking the response

---

## 1. `pkg/engine/types.go` (~176 lines)

Vocabulary of the system. Read this first.

**What to notice**
- `Rule` — `Tree` is `json.RawMessage` (raw JSON bytes, unparsed until needed)
- `Environment` (production/staging/development), `ActiveFrom`/`ActiveUntil` (*time.Time, nullable)
- `Node` — leaf (has `Value`) or branch (has `Condition` + `Then` + `Else`)
- `Condition` — single comparison or logical group via `combinator`
- Custom `UnmarshalJSON` on `Node` (lines 78–122). `omitempty` drops `false`/`0`/`""` by default; the `HasValue` bool preserves them as valid leaf values.
- `IsScheduleActive()` — returns true when both fields are nil (no schedule) or current UTC is inside the window.

## 2. `pkg/engine/context.go` (26 lines)

`GetField()` does dot-path traversal: `"user.age"` → `25`. This is how conditions reach into nested context.

## 3. `pkg/engine/evaluate.go` (~129 lines)

The core algorithm. Read top to bottom.

**What to notice**
- `Evaluate()` — entry point; returns `EvalResult` with `Value`, `Path`, and timing
- `evalNode()` — recursive tree walk. Leaf → return value. Branch → evaluate condition, recurse into `then` or `else`
- `evalCombinator()` — AND short-circuits on first false; OR on first true
- `Path` slice records every decision for debugging ("age > 18 → true, country in [US,CA] → false")

## 4. `pkg/engine/operators.go` (~191 lines)

10 comparison operators.

**What to notice**
- `pct` — percentage rollout. FNV-1a hash of `ruleID + ":" + fieldValue` → deterministic 0-99. Same user always gets the same result for the same rule, but different rules decorrelate.
- `regex` — caches compiled patterns behind `sync.RWMutex`. First evaluation compiles; later ones reuse.
- `in` / `nin` — type-aware array membership (handles JSON number/string mismatches).

## 5. `pkg/engine/validate.go` (~170 lines)

Pre-save guardrails.

**What to notice**
- Max tree depth 20, combinator nesting 3, 10 conditions per group
- Regex must compile; percentage 0-100

## 6. `pkg/engine/compose.go` (~183 lines)

Composite rules reference child rules by ID.

**What to notice**
- Four strategies: `all_true`, `any_true`, `first_match`, `merge_results`
- `DetectCycles()` — DFS with 3-state coloring (unvisited/in-progress/done) to catch `A→B→A` before save.

## 7. `pkg/store/migrations.go` (~63 lines)

Schema definition. 6 tables.

**What to notice**
- Tables: `rules`, `rule_versions`, `eval_history`, `users`, `webhook_subscriptions`, `_meta`
- `rule_versions` stores immutable snapshots — every edit is a new row; old state is never lost
- `environment`, `active_from`/`active_until`, and `modified_by` added in later migrations

## 8. `pkg/store/sqlite.go` (~600 lines)

The persistence layer.

**What to notice**
- **Two connection pools** — `writeDB` (max 1, SQLite is single-writer), `readDB` (max 4). WAL mode means reads never block writes.
- **Automatic versioning** — `UpdateRule()` is one transaction: (1) update `rules`, (2) insert snapshot into `rule_versions`. Rollback on any failure.
- **Rollback to version** copies the old version into the current rule and creates a *new* version. "Roll back to v1 at v3" produces v4 = v1's data.
- **Eval history pruning** — atomic counter per rule; every 100 inserts prunes to the latest 1000. Avoids expensive `COUNT(*)` on every insert.
- **Nullable times** — `sql.NullTime` for `active_from`/`active_until` (SQLite has no native nullable time)
- **Audit trail** — `modified_by` flows through every mutating path (create, update, rollback, duplicate, import)

## 9. `pkg/store/seeds.go` (~143 lines)

4 example rules + default admin user (`admin`/`admin`). Only runs once, tracked in `_meta`.

## 10. `pkg/store/users.go` (~110 lines) and `pkg/store/webhooks.go` (~100 lines)

Straightforward CRUD.

**What to notice**
- `GetUserByUsername` returns the password hash (needed for login verification)
- `ListUsers` does not return hashes (never expose them to the frontend)
- Webhook create auto-generates an HMAC secret

## 11. `pkg/crypto/aesgcm.go` (~88 lines) *[new]*

AES-256-GCM authenticated encryption for secrets that must be retrieved later (e.g. webhook signing secrets).

**What to notice**
- `Encrypt()` — random nonce prepended to ciphertext, base64-encoded. Uses `gcm.Seal(nonce, nonce, plaintext, nil)`.
- `Decrypt()` — splits nonce from ciphertext, verifies auth tag via `gcm.Open()`. Tampered data returns an error.
- `ParseMasterKey()` — decodes `ARBITER_MASTER_KEY` env var (base64, must be exactly 32 bytes).
- Use encryption (this package) when you need the original value back. Use hashing elsewhere.

## 12. `pkg/store/apikeys.go` (~107 lines) *[new]*

API key CRUD with SHA-256 hashing.

**What to notice**
- SHA-256 (not bcrypt) because keys are high-entropy random tokens — we only need verify-by-equality
- `CreateAPIKey` stores the hash; the caller receives the raw key exactly once
- `ValidateAPIKey` updates `last_used_at` best-effort (ignores errors so a slow write doesn't block the response)
- `CountAPIKeys` — zero keys means the evaluate-auth gate is OFF (backward-compatible public access)

## 13. `pkg/store/deliveries.go` (~120 lines) *[new]*

Webhook delivery queue.

**What to notice**
- `EnqueueDelivery` inserts `pending` rows with `next_attempt_at = now`
- `ClaimDueDeliveries` polls for pending rows whose `next_attempt_at` has passed, oldest first
- `MarkDelivered`, `RescheduleDelivery`, `MarkFailed` — state transitions managed by the worker
- All writes go through `withWriteRetry` for SQLite busy handling

## 14. `pkg/webhooks/worker.go` (~70 lines) *[new]*

Background retry worker with exponential backoff.

**What to notice**
- `StartWorker` loops on a 1-second ticker, drains due deliveries in batches of 50
- `backoffSchedule`: 1s → 5s → 30s → 5min. After 5 total attempts the delivery is permanently failed.
- `process()` looks up the webhook URL+secret, calls `deliver()`. On failure: reschedule or mark failed.
- Launched from `cmd/arbiter/main.go` via `go dispatcher.StartWorker(ctx)`

## 15. `pkg/webhooks/fire.go` (~113 lines)

Event delivery.

**What to notice**
- `Fire()` is a goroutine — async, doesn't block the API response
- Marshals payload → computes HMAC-SHA256 → POST with 10-second timeout
- Signature in `X-Arbiter-Signature` header. Receivers recompute HMAC to verify integrity.

## 16. `pkg/auth/auth.go` (~110 lines)

JWT + bcrypt.

**What to notice**
- HS256 signing, 24-hour expiry
- `RoleAtLeast()` maps viewer=1, editor=2, admin=3 and compares numerically
- bcrypt is intentionally slow (the feature); stolen DB = slow brute-force

## 17. `pkg/api/middleware.go` (~128 lines)

Request pipeline.

**What to notice**
- Order: Logger → CORS → MaxBodySize(1MB) → `AuthOptional` → route
- `AuthRequired` / `RequireRole` are applied per-route, not globally

## 18. `pkg/api/routes.go` (~145 lines)

Chi router.

**What to notice**
- `POST /api/rules/import` must be registered *before* `/api/rules/{id}` — otherwise "import" is matched as an `:id` parameter
- Public: health, list/get rules, evaluate, batch evaluate, history, versions, export
- Editor+: create, update, delete, rollback, duplicate, import
- Admin: user management, webhook CRUD, API keys

## 19. `pkg/api/handlers.go` (~350 lines)

Main API handlers.

**What to notice**
- `EvaluateRule()` → fetch rule → check `IsScheduleActive()` → call `engine.Evaluate()` → async eval-history write
- `BatchEvaluate()` worker pool with `chan struct{}` semaphore, capped at 10 goroutines
- `evaluateComposite()` lives here (not in engine) because it needs the store to fetch child rules
- Schedule enforcement happens at the HTTP layer, not inside the engine

## 20. `pkg/api/handlers_apikeys.go` (~108 lines) *[new]*

API key HTTP handlers.

**What to notice**
- `generateRawKey()` — `arb_<32 hex>`, 16 random bytes
- `CreateAPIKey` returns the raw key exactly once with a warning. Never stored in plain text.
- `APIKeyOrPublic` middleware — opt-in gate. With zero keys the endpoint stays public. With keys present, accepts either a valid `X-API-Key` header or a valid JWT (dashboard users).

## 21. `pkg/api/handlers_config.go` (~88 lines) *[new]*

Config endpoint handlers.

**What to notice**
- `GetConfig` — returns the raw `default_value` of a `config` type rule without evaluating any override tree
- `EvaluateConfig` — evaluates the override tree against the provided context (POST body), falls back to `default_value`
- Both enforce the rule `type == "config"`; returns 404 otherwise
- Schedule-aware: inactive configs return the default with reason `engine.ReasonOutsideSchedule`

## 22. `pkg/api/handlers_auth.go` (~104 lines)

Login checks bcrypt, generates JWT. Register is admin-only.

## 23. `pkg/api/handlers_webhook.go` (~72 lines)

Webhook CRUD with auto-generated HMAC secrets.

## 24. `pkg/api/handlers_version.go`

Version listing and rollback.

## 25. `pkg/api/handlers_import.go`

Export downloads JSON; import validates JSON and detects ID conflicts.

## 26. `pkg/api/handlers_duplicate.go`

Copies a rule with a new ID.

## 27. `cmd/arbiter/main.go` (~84 lines)

Entry point.

**What to notice**
- Reads env vars: `PORT`, `DB_PATH`, `ARBITER_JWT_SECRET`, `ARBITER_MASTER_KEY`
- Creates store → migrations → seeds → builds router → starts server
- `dispatcher.StartWorker(ctx)` launches the webhook retry worker
- Graceful shutdown: up to 5 seconds for in-flight requests on SIGINT/SIGTERM

## 28. `cmd/wasm/main.go` (~83 lines)

Compiles the engine to WebAssembly.

**What to notice**
- Exposes `arbiter.evaluate(treeJSON, context)` and `arbiter.validateRule(treeJSON)` to JavaScript
- `select {}` at end keeps the Go runtime alive (WASM exits when `main` returns)

## 29. Frontend — `web/src/components/RuleList.tsx` (~126 lines) *[new]*

Rule list sidebar.

**What to notice**
- **Debounced ID availability check** — 400ms `setTimeout` on `newId` change. Calls `api.getRule(id)`; 200 = taken, 404 = available. Clears timer on unmount / re-type.
- Inline creation form with type (`feature_flag` / `decision_tree` / `kill_switch` / `config`) and environment dropdown

## 30. Frontend — `web/src/components/treeDiff.ts` (~48 lines) *[new]*

Structural diff for decision trees.

**What to notice**
- `diffTrees(a, b, path)` walks two parsed trees in parallel, returns `TreeChange[]`
- Change kinds: `condition`, `value`, `structure`
- Recurses into `then`/`else` branches; compares leaf values via `JSON.stringify`
- Empty array means identical (GAP-022 requirement)

## 31. Frontend — `web/src/components/DiffView.tsx` (~64 lines) *[new]*

Version comparison UI.

**What to notice**
- Loads two versions in parallel via `Promise.all`, parses tree JSON if string, runs `diffTrees()`
- `cancelled` flag prevents state updates after unmount (race-condition guard)
- Renders metadata changes (name, status) + tree-level `TreeChange` rows
- Uses `diff-added` / `diff-removed` CSS classes for visual diff highlighting

## Quick Reference

```bash
make run                          # start server
make test                         # all tests (real SQLite, not mocks)
cd web && npm run build           # build frontend
make wasm                         # build WASM
make build                        # full binary with embedded frontend
```
