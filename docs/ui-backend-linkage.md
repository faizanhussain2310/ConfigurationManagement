# UI ↔ Backend Linkage

How every piece of the Arbiter dashboard connects to the Go backend. Use this to trace a button click all the way to a SQL statement.

## The single chokepoint: `web/src/api/client.ts`

Every component talks to the backend through the `api.*` object in `web/src/api/client.ts`. One `request<T>()` helper:
1. Adds `Content-Type: application/json` and, if logged in, `Authorization: Bearer <jwt>`.
2. On a `401` for a non-`/auth/` route, silently calls `POST /api/auth/refresh` once and replays the request; if refresh fails it clears the token and forces re-login (Plan 02 / GAP-019).
3. Throws `Error(data.error)` on non-2xx so components can `catch` and `showToast`.

All requests are prefixed with `/api`. The Go router (`pkg/api/routes.go`) serves both the JSON API and the embedded SPA (`web/dist`). Non-API paths fall through to `index.html`.

## Middleware chain (every request)

`pkg/api/routes.go` wires global middleware in order:

```
Logger → CORS → MaxBodySize(1MB) → AuthOptional(jwt)
```

Per-route groups add:
- **AuthRequired** — 401 without a valid JWT.
- **RequireRole("editor"|"admin")** — 403 without sufficient role.
- **APIKeyOrPublic** — opt-in evaluate gate: public until ≥1 API key exists, then requires a valid JWT or `X-API-Key` header (GAP-001).

## Component → endpoint → handler → store map

| UI component | User action | `client.ts` call | HTTP route | Go handler (`pkg/api`) | Store method (`pkg/store`) |
|---|---|---|---|---|---|
| `LoginPage.tsx` | Log in | `api.login` | `POST /api/auth/login` | `Login` | `GetUserByUsername` |
| `useAuth.tsx` | Session check | `api.me` | `GET /api/auth/me` | `Me` | (JWT claims) + `AdminUsesDefaultPassword` |
| `useAuth.tsx` | Proactive renew | `api.refresh` | `POST /api/auth/refresh` | `RefreshToken` | (JWT) |
| `RuleList.tsx` | List sidebar | `api.listRules` | `GET /api/rules` | `ListRules` | `ListRules` |
| `RuleList.tsx` | Create rule | `api.createRule` | `POST /api/rules` (editor+) | `CreateRule` | `CreateRule` |
| `RuleList.tsx` | ID availability (debounced) | `api.getRule` | `GET /api/rules/{id}` | `GetRule` | `GetRule` |
| `Editor.tsx` | Save (with version) | `api.updateRule` | `PUT /api/rules/{id}` (editor+) | `UpdateRule` → 409 on conflict | `UpdateRule` (optimistic lock) |
| `Editor.tsx` | Delete | `api.deleteRule` | `DELETE /api/rules/{id}` (editor+) | `DeleteRule` | `DeleteRule` |
| `Editor.tsx` | Duplicate | `api.duplicate` | `POST /api/rules/{id}/duplicate` (editor+) | `DuplicateRule` (random suffix) | `DuplicateRule` |
| `Editor.tsx` | Export | `api.exportRule` | `GET /api/rules/{id}/export` | `ExportRule` | `GetRule` |
| `ConfigEditor.tsx` | Edit config default | (via Editor save) | `PUT /api/rules/{id}` | `UpdateRule` | `UpdateRule` |
| `TestPanel.tsx` | Run evaluation | `api.evaluate` | `POST /api/rules/{id}/evaluate` | `EvaluateRule` | `GetRule` + `engine.Evaluate` + async `InsertEvalHistory` |
| `TreeEditor.tsx` | Visual edit | shared `draftTree` → `api.updateRule` | `PUT /api/rules/{id}` | `UpdateRule` | `UpdateRule` |
| `HistoryView.tsx` | Eval history | `api.getHistory` | `GET /api/rules/{id}/history` | `GetEvalHistory` | `ListEvalHistory` |
| `HistoryView.tsx` | Version list | `api.getVersions` | `GET /api/rules/{id}/versions` | `ListVersions` | `ListVersions` |
| `HistoryView.tsx` | Rollback | `api.rollback` | `POST /api/rules/{id}/rollback/{v}` (editor+) | `RollbackToVersion` | `RollbackToVersion` |
| `DiffView.tsx` | Structural diff | `api.getVersion` (×2) | `GET /api/rules/{id}/versions/{v}` | `GetVersion` | `GetVersion` |
| `TopBar.tsx` | Import | `api.importRule` | `POST /api/rules/import` (editor+) | `ImportRule` | `ImportRule` |
| `WebhookManager.tsx` | List/create/delete hooks | `api.listWebhooks` / `createWebhook` / `deleteWebhook` | `/api/webhooks*` (admin) | `handlers_webhook.go` | `pkg/store/webhooks.go` |
| `WebhookManager.tsx` | Delivery log | `api.webhookDeliveries` | `GET /api/webhooks/{id}/deliveries` (admin) | `ListWebhookDeliveries` | `ListDeliveries` |
| `UserManager.tsx` | List/create users | `api.listUsers` / `register` | `/api/auth/users`, `/api/auth/register` (admin) | `handlers_auth.go` | `pkg/store/users.go` |
| Admin → API Keys panel | Mint/list/revoke keys | `api.*ApiKey` | `/api/admin/api-keys*` (admin) | `handlers_apikeys.go` | `pkg/store/apikeys.go` |

## Request lifecycle (example: clicking "Save" in the Editor)

1. `Editor.handleSave` parses the CodeMirror JSON, then calls `api.updateRule(id, { ...fields, version })`.
2. `client.ts request()` issues `PUT /api/rules/{id}` with the JWT header.
3. Router: `Logger → CORS → MaxBodySize → AuthOptional → AuthRequired → RequireRole("editor")` → `Handler.UpdateRule`.
4. `UpdateRule` validates (`engine.ValidateRule` — incomplete-tree guard if activating), calls `Store.UpdateRule` (which checks `WHERE id=? AND version=?`; mismatch → `ErrVersionConflict` → HTTP 409), writes a new `rule_versions` snapshot, and fires a `rule.updated` webhook (enqueued to `webhook_deliveries`, delivered by the background worker).
5. On success the handler re-fetches and returns the rule; `Editor.onSave` updates state and shows a toast. On 409 the client shows "reload and retry".

## Background subsystems (no direct UI)

- **Webhook delivery worker** (`pkg/webhooks/worker.go`) — drains `webhook_deliveries` every second, POSTs with HMAC signature, retries with exponential backoff (GAP-004/010).
- **Eval-history pruning** — `InsertEvalHistory` prunes to 1000 entries/rule every 100th insert; writes are fire-and-forget (GAP-018).
- **Seeding** — `Seed` (example rules) and `SeedAdmin` (default admin) run once at startup.
