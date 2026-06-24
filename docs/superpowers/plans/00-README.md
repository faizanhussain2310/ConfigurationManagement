# Arbiter — Gap Remediation Plans (Index)

> **Created:** 2026-06-24
> **Source of truth for gaps:** `docs/gaps-and-observations.md` (GAP-001 … GAP-027, OBS-001 … OBS-003)

This directory contains 9 self-contained implementation plans that close every gap
documented in `docs/gaps-and-observations.md`, plus a documentation refactor and a
final compile/verify guardrail.

Each plan is written to be executed by an AI agent (or engineer) **in a fresh session
with zero prior context**. Every task lists exact file paths, full code, exact shell
commands, and expected output. Plans follow TDD where a test runner exists.

---

## How to execute these plans

1. Pick the **next plan in execution order** (below). Do not skip ahead — later plans
   depend on types/tables created in earlier ones.
2. Read the plan top to bottom **once** before touching code.
3. Work the tasks in order. Each task has bite-sized steps with `- [ ]` checkboxes.
   Tick them as you go.
4. A task is **done** only when its verification command prints the expected output.
5. Every plan ends with a **"Plan Exit Gate"** — a compile + test command that MUST be
   green before you move to the next plan.
6. Commit after each task using the commit message given in the task.

### Environment facts (true for all plans)

- **Language/stack:** Go 1.22+ backend (`pkg/`, `cmd/`), React 18 + Vite + TypeScript
  frontend (`web/`), embedded into the Go binary via `//go:embed web/dist` (`cmd/arbiter/embed.go`).
- **Module path:** `github.com/faizanhussain/arbiter` (see `go.mod`). All Go imports use this prefix.
- **DB:** SQLite via `modernc.org/sqlite` (pure Go, no cgo). Two pools: `writeDB` (max 1 conn),
  `readDB` (max 4 conns). Schema lives in `pkg/store/migrations.go` as a single `schema` string
  using `CREATE TABLE IF NOT EXISTS`. **Adding a table = append to that string.**
- **Run backend:** `go run ./cmd/arbiter` (serves on `:8080`, default login `admin`/`admin`).
- **Build everything:** `make build` (runs `npm run build` then `go build`).
- **Go tests:** `go test ./... -count=1` (from repo root).
- **Frontend build:** `cd web && npm run build` (runs `tsc` then `vite build`).
- **Frontend tests:** none existed yet — Plan 06 Task 0 adds Vitest. Plans before 06 have
  no FE test step; they rely on `npm run build` (type-check) for verification.

### Decisions already locked (do not re-litigate)

- **GAP-001 evaluate auth is OPT-IN.** Enforcement activates only when ≥1 API key exists.
  Zero keys → evaluate stays public (backward compatible). See `01-security-and-secrets.md`.
- **API key admin routes** live under `/api/admin/api-keys` (admin-only).
- **`ARBITER_MASTER_KEY` absent** → webhook secrets fall back to plaintext with a loud
  `WARN` log (backward compatible). Encryption only engages when the key is set.
- **All new `EvalResult` fields are additive** (`omitempty`) — never remove existing fields.

---

## Execution order (dependency-aware)

| # | Plan file | Theme | Depends on | Status |
|---|-----------|-------|------------|--------|
| 1 | `01-security-and-secrets.md` | JWT fail-fast, encrypt webhook secrets, opt-in API-key auth, CORS, default-cred hardening | — | ✅ COMPLETE |
| 2 | `03-eval-correctness.md` | Numeric type safety, regex lock, reason codes on `EvalResult` | — (but pairs with 01 conceptually) | ✅ COMPLETE |
| 3 | `04-data-concurrency.md` | Optimistic locking, DB retry, O(1) duplicate, activation guardrail | 03 (reason codes for `TREE_INCOMPLETE`) | ✅ COMPLETE |
| 4 | `02-auth-session.md` | Token refresh endpoint + silent client retry | 01 (auth changes) | ✅ COMPLETE |
| 5 | `05-ops-resilience.md` | Webhook delivery queue + retry, normalized webhook events | 01 (webhook secret encryption) | ✅ COMPLETE |
| 6 | `06-frontend-features.md` | Vitest harness, debounced ID check, visual editor writes, structural diff | 03, 04 (version endpoint, 409 handling) | 🟡 PARTIAL |
| 7 | `07-config-type-feature.md` | Native `config` rule type | 03, 04 | ✅ COMPLETE |
| 8 | `08-docs-consolidation.md` | Doc-only gaps + redundancy refactor + update docs changed by 01–07 | all code plans | ⏳ NOT STARTED |
| 9 | `09-final-guardrail-and-linkage.md` | Full compile/test gate + UI↔backend linkage doc | all | ⏳ NOT STARTED |

> **Recommended literal order:** 01 → 03 → 04 → 02 → 05 → 06 → 07 → 08 → 09.
> You MAY run 02 and 05 in parallel with 06/07 if using separate worktrees, but 08 and 09
> must run last.

---

## Current Status (2026-06-25)

### Plans Completed ✅

All 5 code plans (01–05, 07) are fully implemented, tested, and committed.
Key deliverables:
- **Plan 01:** JWT fail-fast (`ARBITER_ENV=production`), AES-256-GCM crypto package, API-key opt-in auth on evaluate endpoints, CORS allow-list (`ARBITER_ALLOWED_ORIGINS`), `SECURITY.md`, default-cred warning banner
- **Plan 02:** `POST /api/auth/refresh` endpoint with 5-min grace window, silent client retry on 401, proactive focus-driven refresh when <1h to expiry
- **Plan 03:** `evalNumericCompare` returns `(int, bool)` — fails safe on type mismatch; double-checked locking in regex cache; `EvalResult.Reason/ReasonMessage` with 6 canonical reason codes; `CompositeResult.Reason/ReasonMessage`
- **Plan 04:** Optimistic locking on `UpdateRule` (`WHERE version=?` → `ErrVersionConflict` → HTTP 409), `validateCompleteness` gated on `status=active`, O(1) random-suffix duplicate (`-copy-<hex>`)
- **Plan 05:** `webhook_deliveries` + `webhook_events` tables, delivery queue CRUD, retry worker with exponential backoff (1s→5s→30s→5min, max 5 attempts), normalized exact-match event query (no LIKE false positives), `GET /api/webhooks/{id}/deliveries`
- **Plan 07:** `config` added to `validRuleTypes` and CHECK constraint, `ValidateRule` requires `default_value` for config, `GET /api/config/{key}` + `/evaluate`, frontend type + client support

### Plans Partially Done 🟡

**Plan 06 — Frontend Features:**
- ✅ Task 0: Vitest + React Testing Library harness installed (`vitest`, `@testing-library/react`, `jsdom`, `vitest.config.ts`, `src/test/setup.ts`)
- ✅ Task 1: Debounced rule-ID availability check (400ms, `checking`/`available`/`taken` states)
- 🟡 Task 2: Single-version backend endpoint — `GetVersion` handler exists but route may need verification
- ❌ Task 3: Structural version diff (`treeDiff.ts`, `DiffView.tsx` rewrite)
- ❌ Task 4: Visual tree editor writes (shared `draftTree` state between `Editor` and `TreeEditor`)

### Plans Not Started ⏳

**Plan 08 — Docs Consolidation:**
- Close doc-only gaps: GAP-007 (test strategy), GAP-008 (JSON-in-SQLite), GAP-013 (pagination), GAP-015 (WASM contract), GAP-016 (dev workflow), GAP-018 (async history), OBS-002 (busy_timeout), OBS-003 (null+default)
- Update all docs for Plans 01–07 changes
- Consolidate redundant docs: `frontend-overview.md` + `frontend-architecture.md` → `frontend.md`; `beginner-guide.md` + `backend-code-guide.md` → `code-walkthrough.md`
- Refresh README, CHANGELOG, LEARNING_PATH.md

**Plan 09 — Final Guardrail & UI↔Backend Linkage:**
- Run full `go vet ./...`, `go build ./...`, `go test ./... -race`, `make wasm`, SDK build, FE test + build, `make build`
- Smoke-test running binary (health, login, refresh, evaluate, config endpoints)
- Write `docs/ui-backend-linkage.md` mapping every dashboard component → handler → store method

---

## Gap → Plan coverage matrix

| Gap | Plan | Status | Gap | Plan | Status |
|-----|------|--------|-----|------|--------|
| GAP-001 | 01 | ✅ | GAP-015 | 08 | ⏳ |
| GAP-002 | 01 | ✅ | GAP-016 | 08 | ⏳ |
| GAP-003 | 04 | ✅ | GAP-017 | 07 | ✅ |
| GAP-004 | 05 | ✅ | GAP-018 | 08 | ⏳ |
| GAP-005 | 04 | ✅ | GAP-019 | 02 | ✅ |
| GAP-006 | 02 | ✅ | GAP-020 | 06 | ✅ |
| GAP-007 | 08 | ⏳ | GAP-021 | 06 | ❌ |
| GAP-008 | 08 | ⏳ | GAP-022 | 06 | ❌ |
| GAP-009 | 03 | ✅ | GAP-023 | 01 | ✅ |
| GAP-010 | 04+05 | ✅ | GAP-024 | 03 | ✅ |
| GAP-011 | 01 | ✅ | GAP-025 | 03 | ✅ |
| GAP-012 | 05 | ✅ | GAP-026 | 03 | ✅ |
| GAP-013 | 08 | ⏳ | GAP-027 | 04 | ✅ |
| GAP-014 | 01 | ✅ | OBS-001 | 01 | ✅ |
| OBS-002 | 08 | ⏳ | OBS-003 | 08 | ⏳ |

**Summary:** 18 of 27 GAPs + 1 of 3 OBS = 19/30 items closed. 8 gaps + 2 observations remain in Plans 08–09.

---

## Verification commands (run before claiming completion)

```bash
# Full build + test gate (Plan 09 style)
go vet ./...
go build ./...
go test ./... -race -count=1
cd web && npm run test && npm run build && cd ..
make wasm
cd sdk/arbiter && go build ./... && cd ../..
make build

# Expected: every command exits 0 with no FAIL / no compile errors.
```
