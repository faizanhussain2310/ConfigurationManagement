# API Reference

All endpoints return JSON. Errors follow the shape `{"error": "message"}`.

Base URL: `http://localhost:8080`

## Health Check

### `GET /api/health`

```bash
curl http://localhost:8080/api/health
```

Response `200`:
```json
{"status": "ok"}
```

---

## Rules CRUD

### `POST /api/rules` — Create a rule

```bash
curl -X POST http://localhost:8080/api/rules \
  -H "Content-Type: application/json" \
  -d '{
    "id": "my_flag",
    "name": "My Feature Flag",
    "description": "Controls the new checkout flow",
    "type": "feature_flag",
    "tree": {"value": true},
    "default_value": false,
    "status": "active"
  }'
```

**Required fields:** `id`, `name`, `type`, `tree`

**Optional fields:** `description`, `default_value`, `status` (defaults to `"active"`)

**Valid types:** `feature_flag`, `decision_tree`, `kill_switch`, `composite`, `config`

**Valid statuses:** `active`, `draft`, `disabled`

Response `201`:
```json
{
  "id": "my_flag",
  "name": "My Feature Flag",
  "description": "Controls the new checkout flow",
  "type": "feature_flag",
  "version": 1,
  "tree": {"value": true},
  "default_value": false,
  "status": "active",
  "created_at": "2026-03-31T12:00:00Z",
  "updated_at": "2026-03-31T12:00:00Z"
}
```

Error `409` if ID already exists:
```json
{"error": "rule with id 'my_flag' already exists"}
```

Error `400` on validation failure:
```json
{"error": "invalid operator: 'foo' (valid: eq, neq, gt, gte, lt, lte, in, nin, regex, pct)"}
```

---

### `GET /api/rules` — List rules (paginated)

```bash
curl "http://localhost:8080/api/rules?limit=10&offset=0"
```

**Query params:**
- `limit` (default: 50, max: 100)
- `offset` (default: 0)

Response `200`:
```json
{
  "rules": [
    {
      "id": "pricing_tier",
      "name": "Pricing Tier",
      "type": "decision_tree",
      "version": 1,
      "status": "active",
      "...": "..."
    }
  ],
  "total": 4,
  "limit": 10,
  "offset": 0
}
```

`total` is the count of all rules (not just this page). Use it for pagination UI:
- Total pages = `ceil(total / limit)`
- Next page = `offset + limit`

---

### `GET /api/rules/:id` — Get a single rule

```bash
curl http://localhost:8080/api/rules/pricing_tier
```

Response `200`: Full rule object (same shape as create response).

Error `404`:
```json
{"error": "rule not found"}
```

---

### `PUT /api/rules/:id` — Update a rule

Updates the rule and creates a new version (v+1) atomically.

```bash
curl -X PUT http://localhost:8080/api/rules/pricing_tier \
  -H "Content-Type: application/json" \
  -d '{
    "name": "Pricing Tier v2",
    "type": "decision_tree",
    "tree": {"value": "enterprise"},
    "status": "active"
  }'
```

The `id` in the URL takes precedence over any `id` in the body. You don't need to send `id` in the body.

Response `200`: Updated rule with incremented `version`.

**Optimistic locking:** Include `version` (the current version you're editing). If the rule has been modified since you loaded it, you get `409 Conflict`:
```json
{"error": "version conflict: expected version 3, current version 4"}
```

Reload, re-apply your changes, and retry.

---

### `DELETE /api/rules/:id` — Delete a rule

Hard delete. Cascades to all versions and evaluation history.

```bash
curl -X DELETE http://localhost:8080/api/rules/my_flag
```

Response `200`:
```json
{"status": "deleted"}
```

Error `404` if rule doesn't exist.

---

## Evaluation

### `POST /api/rules/:id/evaluate` — Evaluate a single rule

Send a context object, get a value back with the decision path.

```bash
curl -X POST http://localhost:8080/api/rules/pricing_tier/evaluate \
  -H "Content-Type: application/json" \
  -d '{"context": {"org": {"employees": 50}}}'
```

Response `200`:
```json
{
  "value": "team",
  "path": [
    "org.employees gte 100 → false",
    "org.employees gte 10 → true",
    "→ value: team"
  ],
  "default": false,
  "reason": "MATCH",
  "reason_message": "Rule resolved to a leaf value",
  "elapsed": "29µs"
}
```

**Fields explained:**
- `value`: The result of the evaluation. Can be any JSON type (boolean, string, number, null).
- `path`: Array of strings showing each decision the engine made. Read top to bottom.
- `default`: `true` if the engine returned the rule's default value or hit an incomplete branch.
- `reason`: Canonical reason code. One of `MATCH`, `TREE_INCOMPLETE`, `DEFAULT_VALUE`, `OUTSIDE_SCHEDULE`, `TYPE_MISMATCH`, `ERROR`.
- `reason_message`: Human-readable description of the reason.
- `elapsed`: How long the evaluation took (tree walk only, not counting DB fetch).

**Empty context** is valid. Missing fields in conditions evaluate to `false`:

```bash
curl -X POST http://localhost:8080/api/rules/pricing_tier/evaluate \
  -H "Content-Type: application/json" \
  -d '{"context": {}}'
```

---

## Evaluation Auth

Read endpoints (list rules, get rule, get version) are public. Evaluate endpoints (`POST /api/rules/:id/evaluate`, `POST /api/evaluate`) are public **until the first API key is created**, then they require either a valid JWT or an `X-API-Key` header. This is opt-in auth for backward compatibility (GAP-001).

```bash
curl -X POST http://localhost:8080/api/rules/pricing_tier/evaluate \
  -H "Content-Type: application/json" \
  -d '{"context": {}}'
```

---

### `POST /api/evaluate` — Batch evaluate multiple rules

Evaluates multiple rules against the same context in parallel. Each rule is independent. One rule failing doesn't affect the others.

```bash
curl -X POST http://localhost:8080/api/evaluate \
  -H "Content-Type: application/json" \
  -d '{
    "rule_ids": ["pricing_tier", "dark_mode_rollout", "nonexistent"],
    "context": {"org": {"employees": 50}, "user": {"id": "user_123"}}
  }'
```

Response `200`:
```json
{
  "results": [
    {
      "rule_id": "pricing_tier",
      "result": {"value": "team", "path": [...], "default": false, "elapsed": "29µs"}
    },
    {
      "rule_id": "dark_mode_rollout",
      "result": {"value": false, "path": [...], "default": false, "elapsed": "12µs"}
    },
    {
      "rule_id": "nonexistent",
      "result": {"error": "rule not found", "path": []}
    }
  ]
}
```

Results preserve the order of `rule_ids`. Up to 10 rules are evaluated concurrently (worker pool).

---

## Evaluation History

### `GET /api/rules/:id/history` — Get evaluation history (paginated)

```bash
curl "http://localhost:8080/api/rules/pricing_tier/history?limit=10&offset=0"
```

**Query params:** `limit` (default: 50, max: 100), `offset` (default: 0)

Response `200`:
```json
{
  "entries": [
    {
      "id": 42,
      "rule_id": "pricing_tier",
      "context": {"org": {"employees": 50}},
      "result": {"value": "team", "path": [...], "default": false, "elapsed": "29µs"},
      "created_at": "2026-03-31T12:05:00Z"
    }
  ],
  "total": 156,
  "limit": 10,
  "offset": 0
}
```

Entries are ordered newest first. Max 1,000 entries retained per rule (older entries are automatically pruned).

---

## Versioning

### `GET /api/rules/:id/versions` — List version history

```bash
curl http://localhost:8080/api/rules/pricing_tier/versions
```

Response `200`:
```json
{
  "versions": [
    {"version": 3, "name": "Pricing Tier v2", "status": "active", "created_at": "2026-03-31T14:00:00Z"},
    {"version": 2, "name": "Pricing Tier", "status": "active", "created_at": "2026-03-31T13:00:00Z"},
    {"version": 1, "name": "Pricing Tier", "status": "active", "created_at": "2026-03-31T12:00:00Z"}
  ]
}
```

Versions are ordered newest first. This is the summary view (no tree JSON). The dashboard fetches full snapshots individually to compute diffs.

---

### `GET /api/rules/:id/versions/:version` — Get a full version snapshot

```bash
curl http://localhost:8080/api/rules/pricing_tier/versions/3
```

Response `200`: Full rule object at that version (including `tree` JSON).

Error `404` if the version doesn't exist.

---

Creates a **new** version (v+1) that copies the target version's snapshot. Non-destructive: the version chain is preserved.

```bash
curl -X POST http://localhost:8080/api/rules/pricing_tier/rollback/1
```

If the rule is at v3 and you rollback to v1, this creates v4 with v1's content. v1, v2, and v3 still exist in history.

Response `200`: The rule at its new version (same shape as GET rule).

Error `404` if the rule or target version doesn't exist.

---

## Import / Export

### `GET /api/rules/:id/export` — Export a rule as JSON

Downloads the rule as a `.json` file (includes `Content-Disposition` header).

```bash
curl http://localhost:8080/api/rules/pricing_tier/export -o pricing_tier.json
```

The exported file is the same shape as the rule object. You can import it into another Arbiter instance.

---

### `POST /api/rules/import` — Import a rule from JSON

The request body IS the rule JSON (same shape as create).

```bash
curl -X POST http://localhost:8080/api/rules/import \
  -H "Content-Type: application/json" \
  -d @pricing_tier.json
```

**Conflict handling:**

If a rule with the same `id` already exists, you get `409`:
```json
{
  "error": "conflict: rule pricing_tier already exists",
  "existing": {
    "id": "pricing_tier",
    "name": "Pricing Tier",
    "version": 3,
    "...": "..."
  }
}
```

To force-overwrite, add `?force=true`:
```bash
curl -X POST "http://localhost:8080/api/rules/import?force=true" \
  -H "Content-Type: application/json" \
  -d @pricing_tier.json
```

Force import creates a new version (v+1) on the existing rule. The existing version history is preserved.

Response `201`: The imported rule.

---

## Duplicate

### `POST /api/rules/:id/duplicate` — Duplicate a rule

Creates a copy with a random `-copy-<hex>` suffix (e.g., `pricing_tier-copy-3f2a`). The suffix prevents collisions without sequential retries.

```bash
curl -X POST http://localhost:8080/api/rules/pricing_tier/duplicate
```

Response `201`:
```json
{
  "id": "pricing_tier-copy",
  "name": "Pricing Tier-copy",
  "version": 1,
  "...": "..."
}
```

The duplicate starts at version 1 with its own version history. It copies the source rule's current tree, default value, description, type, and status.

---

## Error Shapes

All errors follow this format:

```json
{"error": "human-readable error message"}
```

| Status | When |
|--------|------|
| `400` | Invalid JSON, validation failure (bad operator, tree too deep, etc.) |
| `401` | Missing or invalid JWT token (for protected endpoints) |
| `403` | Insufficient role permissions |
| `404` | Rule or version not found |
| `409` | ID collision on create or import (import includes `existing` metadata) |
| `413` | Request body exceeds 1MB |
| `500` | Database or internal error |

---

## Authentication

All write endpoints require a JWT token in the `Authorization` header.
Read endpoints (list rules, get rule, evaluate) are public.

### `POST /api/auth/login` — Get a JWT token

```bash
curl -X POST http://localhost:8080/api/auth/login \
  -H "Content-Type: application/json" \
  -d '{"username": "admin", "password": "admin"}'
```

Response `200`:
```json
{"token": "eyJhbG...", "username": "admin", "role": "admin"}
```

### `GET /api/auth/me` — Current user info

Requires: valid JWT.

```bash
curl http://localhost:8080/api/auth/me \
  -H "Authorization: Bearer <token>"
```

Response `200`:
```json
{"username": "admin", "role": "admin"}
```

### `POST /api/auth/register` — Create a new user (admin only)

```bash
curl -X POST http://localhost:8080/api/auth/register \
  -H "Authorization: Bearer <admin-token>" \
  -H "Content-Type: application/json" \
  -d '{"username": "alice", "password": "pass123", "role": "editor"}'
```

### `GET /api/auth/users` — List users (admin only)

```bash
curl http://localhost:8080/api/auth/users \
  -H "Authorization: Bearer <admin-token>"
```

### Role hierarchy

| Role | Can read | Can create/edit/delete rules | Can manage users & webhooks |
|------|----------|-------------------------------|------------------------------|
| viewer | Yes | No | No |
| editor | Yes | Yes | No |
| admin | Yes | Yes | Yes |

---

## Webhooks (admin only)

### `POST /api/webhooks` — Create a webhook subscription

```bash
curl -X POST http://localhost:8080/api/webhooks \
  -H "Authorization: Bearer <admin-token>" \
  -H "Content-Type: application/json" \
  -d '{"url": "https://example.com/hook", "events": "*"}'
```

Events: `rule.created`, `rule.updated`, `rule.deleted`, or `*` (all).

Response `201`: returns the webhook with auto-generated HMAC secret.

### `GET /api/webhooks` — List webhooks

### `DELETE /api/webhooks/:id` — Delete a webhook

Webhook payloads are signed with HMAC-SHA256. The signature is in the `X-Arbiter-Signature` header.

---

## Composite Rules

Composite rules combine results from multiple child rules using a strategy.

Create a composite rule with `"type": "composite"` and a tree like:

```json
{
  "strategy": "all_true",
  "rule_ids": ["feature_a", "feature_b"]
}
```

Strategies: `all_true`, `any_true`, `first_match`, `merge_results`.

Evaluate just like any other rule: `POST /api/rules/:id/evaluate`.
Nested composites are not allowed (max 1 level deep).

---

## Pagination

All list endpoints use offset pagination (`?limit=50&offset=0`). This is a conscious tradeoff: it is simple and correct for small, low-churn admin datasets (rules, versions, history). Known limitations at scale:
- **Page drift** — rows inserted mid-pagination can be skipped or duplicated.
- **Deep-offset cost** — SQLite scans and discards rows to reach a large offset.

For large deployments, migrate `ListRules`/`ListEvalHistory` to keyset/cursor pagination using `updated_at + id` as a stable cursor (results are already ordered by `updated_at DESC`).

---

## Evaluation result contract: `default`

Every evaluation returns a `default` boolean. Callers MUST check it:
- `default: false` → the rule resolved to a real value; trust `value`.
- `default: true` → the rule hit an incomplete branch or returned its configured `default_value`; the caller should fall back to its own hardcoded behavior. Inspect `reason` (`TREE_INCOMPLETE`, `DEFAULT_VALUE`, `OUTSIDE_SCHEDULE`, …) for why.

Callers that read only `value` will silently treat `null` as a real answer — a latent integration bug. (A future `?strict=true` query param may return HTTP 422 instead of `null + default` for callers that prefer hard failures.)

---

## Auth Refresh

### `POST /api/auth/refresh` — Renew a JWT before it expires

Send the current (still-valid) token in the `Authorization` header. Returns a fresh token with a new 24-hour expiry.

```bash
curl -X POST http://localhost:8080/api/auth/refresh \
  -H "Authorization: Bearer <token>"
```

Response `200`:
```json
{"token": "eyJhbG...", "username": "admin", "role": "admin"}
```

The client silently calls refresh on any `401` and replays the request (one retry). Proactive refresh runs when the token has < 1 hour left and the user re-focuses the browser.

---

## API Key Management (admin only)

When at least one API key exists, evaluate endpoints (`POST /api/rules/:id/evaluate`, `POST /api/evaluate`) require either a valid JWT or an `X-API-Key` header. Until the first key is created, evaluate stays public (backward compatible).

### `POST /api/admin/api-keys` — Create a key

```bash
curl -X POST http://localhost:8080/api/admin/api-keys \
  -H "Authorization: Bearer <admin-token>" \
  -H "Content-Type: application/json" \
  -d '{"name": "prod-service"}'
```

Response `201`:
```json
{"key": "ak_live_abcdefghijklmnopqrstuvwxyz123456", "name": "prod-service"}
```

**The plaintext key is returned only once.** Store it securely; the database holds a bcrypt hash.

### `GET /api/admin/api-keys` — List keys

Returns metadata (name, created_at, last_used_at). The secret is not included.

### `DELETE /api/admin/api-keys/:id` — Revoke a key

---

## Config Convenience Endpoints

`config` rules have dedicated read/eval endpoints outside the rule tree.

### `GET /api/config/:key`

```bash
curl http://localhost:8080/api/config/checkout_button_color
```

Response `200`:
```json
{"key": "checkout_button_color", "value": "#3b82f6"}
```

### `POST /api/config/:key/evaluate`

Evaluate a config rule with override-tree resolution. Same `context` format as rule evaluation.

```bash
curl -X POST http://localhost:8080/api/config/checkout_button_color/evaluate \
  -H "Content-Type: application/json" \
  -d '{"context": {"user": {"tier": "premium"}}}'
```

Response `200`:
```json
{"key": "checkout_button_color", "value": "#1d4ed8", "default": false}
```

---

## Webhook Deliveries (admin only)

### `GET /api/webhooks/:id/deliveries` — Delivery log

```bash
curl http://localhost:8080/api/webhooks/1/deliveries \
  -H "Authorization: Bearer <admin-token>"
```

Response `200`:
```json
{
  "deliveries": [
    {"id": 1, "event": "rule.updated", "status": "success", "attempts": 1, "created_at": "..."},
    {"id": 2, "event": "rule.updated", "status": "failed", "attempts": 5, "last_error": "timeout", "created_at": "..."}
  ]
}
```

---

## Async eval-history caveat

> **Eval history is written asynchronously** (fire-and-forget, after the response is sent). Entries may be missing if the server restarts between an evaluation and its history write. This is deliberate — a history-write failure must never fail a successful evaluation. **Do not rely on eval history for billing, compliance, or audit.**
