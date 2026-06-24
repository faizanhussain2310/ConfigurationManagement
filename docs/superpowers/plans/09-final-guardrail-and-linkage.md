# Plan 09 — Final Guardrail & UI↔Backend Linkage Implementation Plan

> **For agentic workers:** Run this LAST, after Plans 01–08 are all merged and green.
> This plan compiles/tests the entire system end-to-end and produces the UI↔backend
> linkage document the team requested. Tick `- [ ]`, commit per task.

**Goal:** Prove the whole system still compiles and passes tests after all gap
remediation (a single authoritative guardrail), and write `docs/ui-backend-linkage.md`
that maps every dashboard component to its backend handler and store method.

**Tech Stack:** Go 1.22 toolchain, Node/Vite/Vitest, Markdown.

---

## Task 1: Full-system compile & test guardrail

This is the master gate. Every command must succeed with no `FAIL` and no compile error.
Run them in order from the repo root.

- [ ] **Step 1: Go vet + build everything**

Run:
```bash
go vet ./...
go build ./...
```
Expected: no output from either (success). Fix any issue before continuing.

- [ ] **Step 2: Go tests with the race detector**

Run:
```bash
go test ./... -race -count=1
```
Expected: `ok` for every package; no `FAIL`, no `DATA RACE`.

- [ ] **Step 3: WASM still compiles**

Run:
```bash
make wasm
```
Expected: `Built wasm/arbiter.wasm (...)` with no errors.

- [ ] **Step 4: SDK builds & tests independently**

The SDK is its own module (`sdk/arbiter/go.mod`).
Run:
```bash
cd sdk/arbiter && go build ./... && go test ./... -count=1 && cd ../..
```
Expected: success.

- [ ] **Step 5: Frontend type-check, tests, and production build**

Run:
```bash
cd web && npm install && npm run test && npm run build && cd ..
```
Expected: Vitest tests pass; `tsc` reports no type errors; `vite build` writes `web/dist`.

- [ ] **Step 6: Full embedded build (frontend → embedded → binary)**

Run:
```bash
make build
```
Expected: builds `./arbiter` with the freshly-built `web/dist` embedded. No errors.

- [ ] **Step 7: Smoke-test the running binary**

Run:
```bash
rm -f arbiter.db
./arbiter & sleep 2
# Health
curl -s -o /dev/null -w "health:%{http_code}\n" localhost:8080/api/health
# Login
TOKEN=$(curl -s -XPOST localhost:8080/api/auth/login -d '{"username":"admin","password":"admin"}' | python3 -c 'import sys,json;print(json.load(sys.stdin)["token"])')
echo "login token len: ${#TOKEN}"
# Refresh (Plan 02)
curl -s -o /dev/null -w "refresh:%{http_code}\n" -XPOST localhost:8080/api/auth/refresh -H "Authorization: Bearer $TOKEN"
# Evaluate (public until a key exists — Plan 01)
curl -s -o /dev/null -w "evaluate:%{http_code}\n" -XPOST localhost:8080/api/rules/dark_mode_rollout/evaluate -d '{"context":{"user.id":"u1"}}'
# Config endpoint (Plan 07) — only if 07 ran
curl -s -o /dev/null -w "config:%{http_code}\n" localhost:8080/api/config/checkout_button_color
kill %1
```
Expected (when all plans ran): `health:200`, non-zero token length, `refresh:200`,
`evaluate:200`, `config:200`.

- [ ] **Step 8: Record the guardrail result**

If every step passed, you are done with verification. If running this in CI, ensure these
commands are the CI gate. Commit any incidental fixes:

```bash
git add -A
git commit -m "chore: final full-system compile/test guardrail green"
```

> **If any step fails:** do NOT paper over it. Trace the failure to the plan that
> introduced it, fix the root cause in that area, and re-run the entire gate from Step 1.

---

## Task 2: Write `docs/ui-backend-linkage.md`

**Files:** Create `docs/ui-backend-linkage.md`

- [ ] **Step 1: Create the linkage document**

Write the following to `docs/ui-backend-linkage.md`. Verify each row against the current
code before committing (routes in `pkg/api/routes.go`, calls in `web/src/api/client.ts`).
Update any row that drifted while implementing Plans 01–08.

```markdown
# UI ↔ Backend Linkage

How every piece of the Arbiter dashboard connects to the Go backend. Use this to trace a
button click all the way to a SQL statement.

## The single chokepoint: `web/src/api/client.ts`

Every component talks to the backend through the `api.*` object in
`web/src/api/client.ts`. There is one `request<T>()` helper that:
1. Adds `Content-Type: application/json` and, if logged in, `Authorization: Bearer <jwt>`.
2. On a `401` for a non-`/auth/` route, silently calls `POST /api/auth/refresh` once and
   replays the request; if refresh fails it clears the token and forces re-login
   (Plan 02 / GAP-019).
3. Throws `Error(data.error)` on non-2xx so components can `catch` and `showToast`.

All requests are prefixed with `/api`. The Go router (`pkg/api/routes.go`,
`api.NewRouter`) serves both the JSON API and the embedded SPA (`web/dist` via
`//go:embed`). Non-API paths fall through to `index.html` (SPA routing).

## Middleware chain (every request)

`pkg/api/routes.go` wires global middleware in order:

```
Logger → CORS → MaxBodySize(1MB) → AuthOptional(jwt)
```

- **Logger** — logs `method path status duration`.
- **CORS** — echoes allowed origins from `ARBITER_ALLOWED_ORIGINS`, else `*` (GAP-014).
- **MaxBodySize** — caps bodies at 1 MB.
- **AuthOptional** — decodes a JWT if present (doesn't require it).

Per-route groups add:
- **AuthRequired** — 401 without a valid JWT.
- **RequireRole("editor"|"admin")** — 403 without sufficient role (hierarchy admin>editor>viewer).
- **APIKeyOrPublic** — opt-in evaluate gate: public until ≥1 API key exists, then requires
  a valid JWT or `X-API-Key` header (GAP-001).

## Component → endpoint → handler → store map

| UI component | User action | `client.ts` call | HTTP route | Go handler (`pkg/api`) | Store method (`pkg/store`) |
|---|---|---|---|---|---|
| `LoginPage.tsx` | Log in | `api.login` | `POST /api/auth/login` | `Login` | `GetUserByUsername` |
| `useAuth.tsx` | Session check | `api.me` | `GET /api/auth/me` | `Me` | (JWT claims) + `AdminUsesDefaultPassword` |
| `useAuth.tsx` | Proactive renew | `api.refresh` | `POST /api/auth/refresh` | `RefreshToken` | (JWT) |
| `RuleList.tsx` / `useRules.ts` | List sidebar | `api.listRules` | `GET /api/rules` | `ListRules` | `ListRules` |
| `RuleList.tsx` | Create rule | `api.createRule` | `POST /api/rules` (editor+) | `CreateRule` | `CreateRule` |
| `RuleList.tsx` | ID availability (debounced) | `api.getRule` | `GET /api/rules/{id}` | `GetRule` | `GetRule` |
| `Editor.tsx` | Save (with version) | `api.updateRule` | `PUT /api/rules/{id}` (editor+) | `UpdateRule` → 409 on conflict | `UpdateRule` (optimistic lock) |
| `Editor.tsx` | Delete | `api.deleteRule` | `DELETE /api/rules/{id}` (editor+) | `DeleteRule` | `DeleteRule` |
| `Editor.tsx` | Duplicate | `api.duplicate` | `POST /api/rules/{id}/duplicate` (editor+) | `DuplicateRule` (random suffix) | `DuplicateRule` |
| `Editor.tsx` | Export | `api.exportRule` | `GET /api/rules/{id}/export` | `ExportRule` | `GetRule` |
| `ConfigEditor.tsx` | Edit config default | (via `Editor` save) | `PUT /api/rules/{id}` | `UpdateRule` | `UpdateRule` |
| `TestPanel.tsx` | Run evaluation | `api.evaluate` | `POST /api/rules/{id}/evaluate` (opt-in key) | `EvaluateRule` | `GetRule` + `engine.Evaluate` (+ async `InsertEvalHistory`) |
| `TreeEditor.tsx` | Visual edit | shared `draftTree` → `api.updateRule` | `PUT /api/rules/{id}` | `UpdateRule` | `UpdateRule` |
| `HistoryView.tsx` | Eval history | `api.getHistory` | `GET /api/rules/{id}/history` | `GetEvalHistory` | `ListEvalHistory` |
| `HistoryView.tsx` | Version list | `api.getVersions` | `GET /api/rules/{id}/versions` | `ListVersions` | `ListVersions` |
| `HistoryView.tsx` | Rollback | `api.rollback` | `POST /api/rules/{id}/rollback/{v}` (editor+) | `RollbackToVersion` | `RollbackToVersion` |
| `DiffView.tsx` | Structural diff | `api.getVersion` (×2) | `GET /api/rules/{id}/versions/{v}` | `GetVersion` | `GetVersion` |
| `TopBar.tsx` | Import | `api.importRule` | `POST /api/rules/import` (editor+) | `ImportRule` | `ImportRule` |
| `WebhookManager.tsx` | List/create/delete hooks | `api.listWebhooks` / `createWebhook` / `deleteWebhook` | `/api/webhooks*` (admin) | `handlers_webhook.go` | `pkg/store/webhooks.go` |
| `WebhookManager.tsx` | Delivery log | (add `api.webhookDeliveries`) | `GET /api/webhooks/{id}/deliveries` (admin) | `ListWebhookDeliveries` | `ListDeliveries` |
| `UserManager.tsx` | List/create users | `api.listUsers` / `register` | `/api/auth/users`, `/api/auth/register` (admin) | `handlers_auth.go` | `pkg/store/users.go` |
| Admin → API Keys panel | Mint/list/revoke keys | (add `api.*ApiKey`) | `/api/admin/api-keys*` (admin) | `handlers_apikeys.go` | `pkg/store/apikeys.go` |

## Request lifecycle (example: clicking "Save" in the Editor)

1. `Editor.handleSave` parses the CodeMirror JSON, then calls
   `api.updateRule(id, { ...fields, version })`.
2. `client.ts request()` issues `PUT /api/rules/{id}` with the JWT header.
3. Router: `Logger → CORS → MaxBodySize → AuthOptional → AuthRequired → RequireRole("editor")`
   → `Handler.UpdateRule`.
4. `UpdateRule` validates (`engine.ValidateRule` — incomplete-tree guard if activating),
   calls `Store.UpdateRule` (which checks `WHERE id=? AND version=?`; mismatch →
   `ErrVersionConflict` → HTTP 409), writes a new `rule_versions` snapshot, and fires a
   `rule.updated` webhook (enqueued to `webhook_deliveries`, delivered by the background
   worker).
5. On success the handler re-fetches and returns the rule; `Editor.onSave` updates state
   and shows a toast. On 409 the client shows "reload and retry".

## Background subsystems (no direct UI)

- **Webhook delivery worker** (`pkg/webhooks/worker.go`) — drains `webhook_deliveries`
  every second, POSTs with HMAC signature, retries with exponential backoff (GAP-004/010).
- **Eval-history pruning** — `InsertEvalHistory` prunes to 1000 entries/rule every 100th
  insert; writes are fire-and-forget (GAP-018).
- **Seeding** — `Seed` (example rules) and `SeedAdmin` (default admin) run once at startup.
```

- [ ] **Step 2: Verify the table against reality**

Cross-check each route exists in `pkg/api/routes.go` and each `api.*` method exists in
`web/src/api/client.ts`. For rows marked "(add ...)" — those client helpers are added by
their respective plans (api-keys: Plan 01 follow-up; deliveries: Plan 05). If a UI panel
for API keys or deliveries was not built, note it as "endpoint exists; UI panel TBD".

- [ ] **Step 3: Link it from the docs index**

Add `docs/ui-backend-linkage.md` to `LEARNING_PATH.md` (architecture phase) and reference
it from `docs/frontend.md` and `docs/architecture.md`.

- [ ] **Step 4: Commit**

```bash
git add docs/ui-backend-linkage.md LEARNING_PATH.md docs/frontend.md docs/architecture.md
git commit -m "docs: UI↔backend linkage map"
```

---

## Plan 09 Exit Gate (the final gate for the whole effort)

```bash
go vet ./...
go build ./...
go test ./... -race -count=1
make wasm
cd sdk/arbiter && go build ./... && go test ./... -count=1 && cd ../..
cd web && npm run test && npm run build && cd ..
make build
```

Every command green = the entire gap-remediation program is complete and the system
compiles, tests, and runs end-to-end.

---

## What this plan delivers

- A single authoritative compile/test/run guardrail across Go, WASM, SDK, and frontend ✅
- `docs/ui-backend-linkage.md` — the component→handler→store map + request lifecycle ✅
