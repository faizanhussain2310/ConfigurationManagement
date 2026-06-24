# Arbiter — Learning Path

A structured guide to understanding this project end to end.
Follow the phases in order. Don't skip ahead to code before finishing the docs phases.

---

## Phase 1 — Concepts (what this is and why it exists)

Read these four docs before touching any code. They answer the "what" and "why".

- [ ] `docs/code-walkthrough.md` — narrative + file-by-file reading order (merged beginner + backend guides)
- [ ] `docs/how-it-works.md` — the fundamental mental model: context in, value out
- [ ] `docs/competitive-landscape.md` — why this exists vs Unleash, Flagsmith, Flipt, Drools
- [ ] `docs/technology-tradeoffs.md` — why Go, why SQLite, why CodeMirror, why not alternatives

**Goal after Phase 1:** You should be able to explain what Arbiter does in one sentence and why each tech was chosen.

---

## Phase 2 — Architecture and Data (the blueprint)

These docs describe the system structure before you look at any code.

- [ ] `docs/architecture.md` — layer diagram, data flow, directory map, concurrency patterns
- [ ] `docs/data-model.md` — all 6 DB tables, their columns, and the versioning lifecycle
- [ ] `docs/operators.md` — all 10 operators with examples
- [ ] `docs/api-reference.md` — full REST API reference
- [ ] `docs/ui-backend-linkage.md` — component → handler → store map (trace any button click to SQL)

**Goal after Phase 2:** You should understand the DB schema, what every API endpoint does, and how operators work.

---

## Phase 3 — Code Guides (how to read the source)

- [ ] `docs/frontend.md` — component tree, shared draft state, state flow (merged frontend docs)
- [ ] `docs/development-guide.md` — how to run, build, test
- [ ] `SECURITY.md` — security configuration reference
- [ ] `wasm/README.md` — WASM consumer contract

**Goal after Phase 3:** You should know the layout of every package and what each file's job is before reading it.

---

## Phase 4 — Source Code (read in this order)

Now read the actual code. Follow `docs/backend-code-guide.md` while doing this.

### Engine (pure logic, no I/O)
- [ ] `pkg/engine/types.go` — Rule, Node, Condition, EvalResult structs. Custom `UnmarshalJSON` handles falsy values.
- [ ] `pkg/engine/evaluate.go` — tree walker: `Evaluate()` → `evalNode()` → `evalCondition()`.
- [ ] `pkg/engine/operators.go` — 10 operators. `pct` hashes `ruleID + fieldValue` with FNV-1a.
- [ ] `pkg/engine/compose.go` — composite strategies + DFS cycle detection.
- [ ] `pkg/engine/validate.go` — depth ≤ 20, max 10 conditions, operator type checks.
- [ ] `pkg/engine/context.go` — dot-notation field extraction.

### Storage
- [ ] `pkg/store/migrations.go` — schema for all tables.
- [ ] `pkg/store/sqlite.go` — CRUD, two pools (write=1, read=4), WAL mode.
- [ ] `pkg/store/users.go` — user CRUD
- [ ] `pkg/store/webhooks.go` — webhook CRUD
- [ ] `pkg/store/apikeys.go` — API key CRUD
- [ ] `pkg/store/deliveries.go` — webhook delivery queue
- [ ] `pkg/store/seeds.go` — example rules + default admin

### HTTP Layer
- [ ] `pkg/api/routes.go` — Chi router, middleware chain, SPA fallback.
- [ ] `pkg/api/middleware.go` — Logger, CORS, Auth, RBAC.
- [ ] `pkg/api/handlers.go` — core CRUD + evaluate + batch.
- [ ] `pkg/api/handlers_auth.go` — login, register, refresh, list users.
- [ ] `pkg/api/handlers_version.go` — list versions, get version, rollback.
- [ ] `pkg/api/handlers_apikeys.go` — API key management.
- [ ] `pkg/api/handlers_config.go` — config endpoints.
- [ ] `pkg/api/handlers_duplicate.go` — duplication.
- [ ] `pkg/api/handlers_import.go` — import/export.
- [ ] `pkg/api/handlers_webhook.go` — webhook CRUD + deliveries.

### Auth, Crypto, Webhooks
- [ ] `pkg/auth/auth.go` — JWT (HS256, 24h), bcrypt, role hierarchy.
- [ ] `pkg/crypto/crypto.go` — AES-256-GCM for webhook secret encryption.
- [ ] `pkg/webhooks/worker.go` — retry worker with exponential backoff.
- [ ] `pkg/webhooks/fire.go` — async dispatch, HMAC signing.

### Entry Point
- [ ] `cmd/arbiter/main.go` — server startup, graceful shutdown.
- [ ] `cmd/wasm/main.go` — WASM bridge.

### Frontend
- [ ] `web/src/api/client.ts` — typed API client, JWT injection, silent refresh.
- [ ] `web/src/hooks/useAuth.tsx` — auth context + proactive refresh.
- [ ] `web/src/App.tsx` — Dashboard, shared draftTree state.
- [ ] `web/src/components/RuleList.tsx` — sidebar, debounced ID check.
- [ ] `web/src/components/Editor.tsx` — CodeMirror JSON editor, dirty indicator.
- [ ] `web/src/components/TreeEditor.tsx` — ReactFlow visual editor (writes shared tree).
- [ ] `web/src/components/DiffView.tsx` — node-level structural diff.
- [ ] `web/src/components/TestPanel.tsx` — live evaluation.
- [ ] `web/src/components/HistoryView.tsx` — history + versions + rollback.

### SDK
- [ ] `sdk/arbiter/client.go` — Go client library.

**Goal after Phase 4:** You should be able to trace any request from HTTP handler → engine → store → response.

---

## Phase 5 — Run and Verify

- [ ] Run `go test ./... -v` — all tests should pass. Tests are the best edge-case documentation.
- [ ] Run `make build` and start the server.
- [ ] Open `http://localhost:8080`, login with `admin/admin`.
- [ ] Test the seeded rules in the Test tab: try `{"employees": 150}` against `pricing_tier`.
- [ ] Make a cURL request to `POST /api/rules/pricing_tier/evaluate`.
- [ ] Edit a rule, check the version history, try a rollback.

---

## Phase 6 — Visual Reference

These two files were created as visual companions to the above:

- [ ] `docs/arbiter-overview.html` — project overview: thesis, architecture diagram, request flow, tech stack, version history. Open in browser.
- [ ] `docs/arbiter-components.html` — component deep dive: every package, all operators table, DB schema, full API endpoint list, frontend layout. Open in browser.

---

## Key Things to Understand Deeply

These are the concepts that everything else builds on:

1. **The Node type** (`pkg/engine/types.go`) — a Node is either a branch (condition + then + else) or a leaf (value). That's the entire tree model.

2. **Why custom UnmarshalJSON** — Go's `omitempty` would silently discard `false`, `0`, `""` as zero values. A leaf node with `{"value": false}` would lose its value. The custom unmarshaler fixes this.

3. **The pct operator** — `hash(ruleID + ":" + userID) mod 100 < threshold`. Deterministic per user per rule. The ruleID salt decorrelates buckets across rules.

4. **Two DB pools** — SQLite allows concurrent readers but only one writer. `writeDB` (max 1 conn) for all writes, `readDB` (max 4 conns) for reads in WAL mode.

5. **Atomic versioning** — CreateRule and UpdateRule do two writes (rules table + rule_versions table) in a single transaction. Either both succeed or neither does.

6. **Non-destructive rollback** — rolling back to v2 when at v5 creates v6 with v2's content. Version history is always append-only.

7. **WASM compilation** — the same `pkg/engine` package compiles to WebAssembly via `GOOS=js GOARCH=wasm`. No code duplication. The engine has zero I/O specifically to make this possible.

---

## Estimated Time

| Phase | Time |
|-------|------|
| Phase 1 — Concepts | 1–2 hours |
| Phase 2 — Architecture and Data | 2–3 hours |
| Phase 3 — Code Guides | 1–2 hours |
| Phase 4 — Source Code | 4–6 hours |
| Phase 5 — Run and Verify | 1 hour |
| Phase 6 — Visual Reference | 30 min |
| **Total** | **~10–14 hours** |
