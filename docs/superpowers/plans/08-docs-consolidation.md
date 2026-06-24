# Plan 08 — Documentation: Doc-Only Gaps + Consolidation Implementation Plan

> **For agentic workers:** This plan is documentation-only — no production code, no
> tests to run beyond a final link check. Tick `- [ ]`, commit per task.
> **Depends on:** Plans 01–07 (the docs describe what those plans shipped). Run last
> except for Plan 09. **Do NOT touch the `Resume/` folder.**

**Goal:** (A) Close every documentation-only gap (GAP-007, 008, 013, 015, 016, 018,
OBS-002, OBS-003). (B) Update the docs that became inaccurate because Plans 01–07
changed the code. (C) Consolidate the redundant doc set (17 → ~14 files) and fix the
schema/version drift, while preserving the learning-path intent.

**Architecture:** Establish single sources of truth: `data-model.md` owns the schema;
`api-reference.md` owns endpoints; `operators.md` owns operators; `technology-tradeoffs.md`
owns tech rationale. Merge the two frontend docs and the two code-walkthrough docs.
Reduce README to teasers that link out.

**Tech Stack:** Markdown only.

---

## Pre-flight (read once)

Current doc inventory (do not touch `Resume/`):
- Root: `README.md`, `LEARNING_PATH.md`, `CHANGELOG.md`, `TODOS.md`, `CLAUDE.md`, `SECURITY.md` (created in Plan 01)
- `docs/`: `api-reference.md`, `architecture.md`, `backend-code-guide.md`,
  `beginner-guide.md`, `competitive-landscape.md`, `data-model.md`, `development-guide.md`,
  `frontend-architecture.md`, `frontend-overview.md`, `how-it-works.md`, `operators.md`,
  `technology-tradeoffs.md`, `gaps-and-observations.md`, plus `arbiter-overview.html`,
  `arbiter-components.html`.

> **Method for each doc edit:** read the file fully first, make the change, and keep the
> existing voice/structure. Don't rewrite wholesale unless a task says "merge".

---

## Task 1: Doc-only gap — test strategy (GAP-007)

**Files:** Modify `docs/development-guide.md`

- [ ] **Step 1: Add a "Testing Strategy" section** to `docs/development-guide.md`:

```markdown
## Testing Strategy

Arbiter follows Go conventions — tests live beside the code they test.

- **Unit tests** — co-located `_test.go` files (`pkg/engine/*_test.go`, `pkg/auth/*_test.go`,
  `pkg/crypto/*_test.go`). Test one function in isolation; no DB, no HTTP.
- **Integration tests** — `pkg/store/*_test.go` spin up a real SQLite DB in a temp dir
  (`store.New(t.TempDir()+"/test.db")`). This is the integration tier.
- **HTTP/handler tests** — `pkg/api/*_test.go` use `net/http/httptest`.
- **Frontend tests** — Vitest + React Testing Library under `web/src/**/*.test.tsx`
  (run `cd web && npm run test`).

A top-level `tests/` directory is intentionally NOT used — that is a Java/Python
convention, not Go's.

Run everything: `go test ./... -count=1` (backend) and `npm run test` (frontend).
```

- [ ] **Step 2: Commit**

```bash
git add docs/development-guide.md
git commit -m "docs: document test strategy (GAP-007)"
```

---

## Task 2: Doc-only gap — JSON-in-SQLite contract (GAP-008) + OBS-002

**Files:** Modify `docs/data-model.md`

- [ ] **Step 1: Add a "JSON Storage Contract" section** to `docs/data-model.md`:

```markdown
## JSON Storage Contract (SQLite TEXT columns)

`tree`, `default_value`, `context`, and `result` are stored as SQLite `TEXT` (SQLite has
no dedicated JSON column type). Behavior to know:

- **No size limit** is enforced at the DB level (SQLite TEXT is unbounded). Typical rule
  trees are ~1 KB.
- **`modernc.org/sqlite` returns TEXT as Go `string`**, not `[]byte`. Code must cast
  manually: `r.Tree = json.RawMessage(treeStr)` in `scanRule()` (`pkg/store/sqlite.go`).
  Direct scanning into `json.RawMessage` fails.
- **Nullable JSON** uses the `sql.NullString` sentinel pattern (`default_value`); nullable
  timestamps use `sql.NullTime` (`active_from`, `active_until`).
- **Round trip:** Go struct → `json.Marshal` → SQLite TEXT → Go `string` → `json.RawMessage`.

## SQLite concurrency note (OBS-002)

The write pool is capped at 1 connection (`writeDB.SetMaxOpenConns(1)`), so Go's
`database/sql` serializes writers via its internal channel before SQLite sees them.
Consequently `?_busy_timeout=5000` essentially never fires within a single process — it
only matters if a *second OS process* (another Arbiter instance, the `sqlite3` CLI, a
migration tool) holds a write lock on the same file. `_txlock=immediate` makes
transactions fail fast at `BEGIN` rather than mid-transaction; both DEFERRED and
IMMEDIATE commit zero data on contention — IMMEDIATE just fails earlier. (Bounded retry
for cross-process `SQLITE_BUSY` was added in the data-integrity work — see
`pkg/store/sqlite.go` `withWriteRetry`.)
```

- [ ] **Step 2: Commit the uncommitted OBS-002 code comment too**

The working tree already has the explanatory comment in `pkg/store/sqlite.go` (the
`git status` "modified" entry). Stage and commit it with the docs:

```bash
git add docs/data-model.md pkg/store/sqlite.go
git commit -m "docs: JSON storage contract + busy_timeout note (GAP-008, OBS-002)"
```

---

## Task 3: Doc-only gaps — pagination (GAP-013), null+default (OBS-003), async history (GAP-018)

**Files:** Modify `docs/api-reference.md`, `docs/architecture.md`

- [ ] **Step 1: Pagination tradeoff (GAP-013)** — add to `docs/api-reference.md`:

```markdown
## Pagination

All list endpoints use offset pagination (`?limit=50&offset=0`). This is a conscious
tradeoff: it is simple and correct for small, low-churn admin datasets (rules, versions,
history). Known limitations at scale:
- **Page drift** — rows inserted mid-pagination can be skipped or duplicated.
- **Deep-offset cost** — SQLite scans and discards rows to reach a large offset.

For large deployments, migrate `ListRules`/`ListEvalHistory` to keyset/cursor pagination
using `updated_at + id` as a stable cursor (results are already ordered by `updated_at DESC`).
```

- [ ] **Step 2: null + default contract (OBS-003)** — add to `docs/api-reference.md`:

```markdown
## Evaluation result contract: `default`

Every evaluation returns a `default` boolean. Callers MUST check it:
- `default: false` → the rule resolved to a real value; trust `value`.
- `default: true` → the rule hit an incomplete branch or returned its configured
  `default_value`; the caller should fall back to its own hardcoded behavior. Inspect
  `reason` (`TREE_INCOMPLETE`, `DEFAULT_VALUE`, `OUTSIDE_SCHEDULE`, …) for why.

Callers that read only `value` will silently treat `null` as a real answer — a latent
integration bug. (A future `?strict=true` query param may return HTTP 422 instead of
`null + default` for callers that prefer hard failures.)
```

- [ ] **Step 3: Async eval history caveat (GAP-018)** — add to both
  `docs/api-reference.md` and `docs/architecture.md`:

```markdown
> **Eval history is written asynchronously** (fire-and-forget, after the response is
> sent). Entries may be missing if the server restarts between an evaluation and its
> history write. This is deliberate — a history-write failure must never fail a
> successful evaluation. **Do not rely on eval history for billing, compliance, or audit.**
```

- [ ] **Step 4: Commit**

```bash
git add docs/api-reference.md docs/architecture.md
git commit -m "docs: pagination, null+default contract, async history caveats (GAP-013/018, OBS-003)"
```

---

## Task 4: Doc-only gaps — WASM contract (GAP-015) + dev workflow (GAP-016)

**Files:** Create `wasm/README.md`; modify `README.md`

- [ ] **Step 1: Create `wasm/README.md` (GAP-015)**:

```markdown
# Arbiter WASM Engine

The WASM build (`cmd/wasm/main.go`) compiles the pure evaluation engine to WebAssembly,
exposing two JS-callable functions: `evaluate` and `validateRule`.

## What the WASM engine DOES
- Evaluate a decision tree against a context object (`evaluate`).
- Validate a rule's tree structure (`validateRule`).
- Supports all operators, combinators, `pct` rollout, and the `config` override tree.

## What it does NOT do (these are API-layer concerns)
- **Schedule enforcement** — it does NOT check `active_from` / `active_until`. The caller
  must check the activation window before calling `evaluate()`.
- **Version history / eval history** — no persistence.
- **Authentication / RBAC / API keys** — none.
- **Composite resolution** — it does NOT fetch child rules from a DB; composite rules must
  be resolved by the caller.

## Caller responsibility
If you embed the WASM engine directly (browser or Node), you own schedule checks and
composite resolution. The engine is intentionally pure.

## Build
`make wasm` → produces `wasm/arbiter.wasm` + `wasm/wasm_exec.js`. See `wasm/example.html`.
```

- [ ] **Step 2: Add a "Development Workflow" section to `README.md` (GAP-016)**:

```markdown
## Development Workflow

| Change | Command |
|--------|---------|
| Backend-only | `go run ./cmd/arbiter/` |
| Frontend (live reload) | `cd web && npm run dev` (Vite) + `go run -tags dev ./cmd/arbiter/` |
| Frontend tests | `cd web && npm run test` |
| Backend tests | `go test ./... -count=1` |
| Full rebuild (embed dist) | `make build` |
| WASM engine | `make wasm` |
| Production image | `make docker` *(if defined)* |

> Because `web/dist/` is embedded via `//go:embed`, any UI change requires both
> `npm run build` and `go build` (or just `make build`). The `-tags dev` flag serves the
> frontend from disk for live development.
```

- [ ] **Step 3: Commit**

```bash
git add wasm/README.md README.md
git commit -m "docs: WASM consumer contract + dev workflow (GAP-015/016)"
```

---

## Task 5: Update docs changed by Plans 01–07 (accuracy fixes)

**Files:** `docs/api-reference.md`, `docs/architecture.md`, `docs/data-model.md`,
`docs/competitive-landscape.md`, `docs/operators.md`, `docs/how-it-works.md`, `README.md`,
`CHANGELOG.md`

Work through this checklist — each line is a concrete edit. Read the target section, then update.

- [ ] **API reference (`docs/api-reference.md`):**
  - [ ] Mark evaluate endpoints as **opt-in API-key auth** (send `X-API-Key`; public until
        first key exists). Document `POST/GET/DELETE /api/admin/api-keys`.
  - [ ] Add `POST /api/auth/refresh`.
  - [ ] Add the `reason` / `reason_message` fields + reason-code table to the evaluate
        response schema.
  - [ ] Document `PUT /api/rules/{id}` optimistic locking: send `version`; `409` on conflict.
  - [ ] Add `GET /api/rules/{id}/versions/{version}` (full snapshot).
  - [ ] Add `GET /api/webhooks/{id}/deliveries`.
  - [ ] Add `config` type + `GET /api/config/{key}` and `/evaluate`.
  - [ ] Note duplicate IDs now use a random `-copy-<hex>` suffix.

- [ ] **Architecture (`docs/architecture.md`):**
  - [ ] Update the public-endpoint table (evaluate is now opt-in gated).
  - [ ] Add new env vars: `ARBITER_ENV`, `ARBITER_MASTER_KEY`, `ARBITER_ALLOWED_ORIGINS`.
  - [ ] Webhook delivery flow is now a durable queue + retry worker (not fire-and-forget).
  - [ ] Rule-mutation flow now checks `WHERE id=? AND version=?`.
  - [ ] Remove the duplicated DB schema block; link to `data-model.md` as the source of truth.

- [ ] **Data model (`docs/data-model.md`):** — **fix the v1→v3 drift**
  - [ ] Update the `rules` / `rule_versions` DDL to the current schema (includes
        `environment`, `active_from`, `active_until`, `modified_by`).
  - [ ] Add the new tables: `users`, `webhook_subscriptions`, `api_keys`,
        `webhook_deliveries`, `webhook_events`.
  - [ ] Note the `secret` column may hold `enc:`-prefixed ciphertext.
  - [ ] Add the `config` type to the `type` enum + the CHECK-upgrade note.

- [ ] **Competitive landscape (`docs/competitive-landscape.md`):**
  - [ ] Remove the stale "No authentication in v1" claim — auth/RBAC + opt-in evaluate
        keys now exist.
  - [ ] Update the "configuration management" positioning — native `config` type now ships.

- [ ] **Operators (`docs/operators.md`):**
  - [ ] Document that numeric operators (`gt/gte/lt/lte`) now return **false** on a
        non-numeric operand (previously silently "equal") — see `TYPE_MISMATCH`.

- [ ] **How it works (`docs/how-it-works.md`):**
  - [ ] Add the config-vs-decision-tree mental model (a config is a value with an optional
        override tree).
  - [ ] Clarify reason codes vs the `path` trace.

- [ ] **README + CHANGELOG:**
  - [ ] README: add `config` to the types list; ensure the security blockquote (Plan 01)
        is present; reconcile Go-version/binary-size numbers with `development-guide.md`
        and `architecture.md` (pick one set of numbers and use it everywhere).
  - [ ] CHANGELOG: add an `[Unreleased]` section summarizing the gap-remediation work
        (security, reason codes, optimistic locking, webhook durability, config type,
        frontend fixes). Ensure the JWT "auto-refresh" claim is accurate (Plan 02 made it true).

- [ ] **Commit**

```bash
git add docs/ README.md CHANGELOG.md
git commit -m "docs: update reference/architecture/data-model for shipped gap fixes (01-07)"
```

---

## Task 6: Consolidation — merge redundant docs

**Goal:** Reduce overlap; establish single sources of truth. Preserve `LEARNING_PATH.md`
as the spine and update its links.

- [ ] **Step 1: Merge the two frontend docs → `docs/frontend.md`**

Create `docs/frontend.md` combining `frontend-overview.md` (file-by-file component
breakdown) + `frontend-architecture.md` (component tree, state-flow, UI mockups). Keep
one canonical version. **Add** the new behavior from Plan 06: shared `draftTree` state in
`Dashboard`, the visual editor now writes, debounced ID check, structural diff. Then:

```bash
git rm docs/frontend-overview.md docs/frontend-architecture.md
git add docs/frontend.md
```

- [ ] **Step 2: Merge the two code-walkthrough docs → `docs/code-walkthrough.md`**

Create `docs/code-walkthrough.md` from `beginner-guide.md` (narrative + mental model +
common patterns) and `backend-code-guide.md` (file-by-file reading order with line
counts). One narrative, file-by-file order, "what to notice" callouts. Update for new
files (`pkg/crypto`, `pkg/store/apikeys.go`, `pkg/store/deliveries.go`,
`pkg/webhooks/worker.go`, `pkg/api/handlers_apikeys.go`, `handlers_config.go`). Then:

```bash
git rm docs/beginner-guide.md docs/backend-code-guide.md
git add docs/code-walkthrough.md
```

- [ ] **Step 3: Reduce README's duplicated comparison matrix**

In `README.md`, replace the full "Arbiter vs the Field" matrix with a 3–5 row teaser that
links to `docs/competitive-landscape.md` (the canonical matrix). Likewise reduce the full
"Technology Choices" table to a teaser linking `docs/technology-tradeoffs.md`, and the
operator table to a short list linking `docs/operators.md`.

- [ ] **Step 4: Trim/retire `TODOS.md`**

`TODOS.md` lists items now shipped (WASM, composition, auth/RBAC, webhooks, visual
editor). Replace its body with a short note pointing to `docs/gaps-and-observations.md`
as the live backlog, keeping only genuinely-open items (if any).

- [ ] **Step 5: Update `LEARNING_PATH.md` links**

Repoint references: `frontend-overview.md`/`frontend-architecture.md` → `frontend.md`;
`beginner-guide.md`/`backend-code-guide.md` → `code-walkthrough.md`. Verify the
`arbiter-overview.html` / `arbiter-components.html` references still resolve (they exist
in `docs/`). Add the new docs (`SECURITY.md`, `wasm/README.md`) to the relevant phase.

- [ ] **Step 6: Commit**

```bash
git add docs/ README.md TODOS.md LEARNING_PATH.md
git commit -m "docs: consolidate frontend + code-walkthrough docs, dedup README, refresh learning path"
```

---

## Task 7: Link check

- [ ] **Step 1: Find dead internal links** to the removed/renamed files.

Run (reports any references to the deleted filenames — all should be gone except in
`gaps-and-observations.md` history or this plans folder):

```bash
grep -rn -E "frontend-overview\.md|frontend-architecture\.md|beginner-guide\.md|backend-code-guide\.md" --include="*.md" . | grep -v "docs/superpowers/plans/"
```

Expected: no output (besides possibly historical mentions you choose to leave). Fix any
stragglers, then re-run.

- [ ] **Step 2: Commit any fixes**

```bash
git add -A
git commit -m "docs: fix dangling links after consolidation"
```

---

## Plan 08 Exit Gate

- `grep` link check returns clean.
- `git status` clean (everything committed).
- No code files changed in this plan except the already-staged OBS-002 comment in
  `pkg/store/sqlite.go` (Task 2) — so `go build ./...` must still pass:

```bash
go build ./...
```

Expected: success.

---

## Gaps closed by this plan

- **GAP-007** — test strategy documented ✅
- **GAP-008** — JSON-in-SQLite storage contract documented ✅
- **GAP-013** — offset-vs-cursor pagination tradeoff documented ✅
- **GAP-015** — WASM consumer contract (`wasm/README.md`) ✅
- **GAP-016** — development workflow in README ✅
- **GAP-018** — async eval-history caveat documented ✅
- **OBS-002** — busy_timeout explanation documented + comment committed ✅
- **OBS-003** — null+default contract documented ✅
- Plus: all docs updated for Plans 01–07, redundancy reduced (17 → ~14 docs).
