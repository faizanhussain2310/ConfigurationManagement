# Arbiter — Resume Project Summary

This document is intended to be passed to an AI agent to help write this project on a resume.
It covers what the project is, what was built, the technical decisions made, and quantifiable details.

---

## Project Name

**Arbiter** — Unified Rule Engine and Feature Flag System

---

## One-Line Summary

Built a production-ready rule engine and feature flag system in Go that ships as a single binary with an embedded React dashboard — no Postgres, no Redis, zero external infrastructure required.

---

## The Problem It Solves

In large applications, teams use multiple separate tools: a feature flag tool (like LaunchDarkly or Unleash) for boolean toggles, a separate decision engine for pricing/routing logic, and hardcoded configuration for kill switches. These tools have different APIs, different dashboards, and different mental models.

Arbiter's thesis: **feature flags, decision trees, percentage rollouts, and kill switches are all the same problem — context in, value out.** One engine handles all of them.

---

## What Was Built

### Core Rule Engine (`pkg/engine`)
- Recursive tree evaluator: walks a JSON-encoded decision tree, evaluates conditions at each branch node, returns a value from the matching leaf node.
- Supports branch nodes (condition + then + else) and leaf nodes (value).
- 10 operators: `eq`, `neq`, `gt`, `gte`, `lt`, `lte`, `in`, `nin`, `regex`, `pct`.
- The `pct` operator implements deterministic percentage rollouts using FNV-1a hashing of `ruleID + ":" + fieldValue` mod 100 — salted by ruleID so different rules naturally decorrelate user buckets.
- Supports AND/OR condition combinators with short-circuit evaluation.
- Dot-notation field extraction from nested context maps (e.g. `user.subscription.plan`).
- Composite rules: combines multiple rules with strategies — `all_true`, `any_true`, `first_match`, `merge_results`. Includes DFS topological sort for cycle detection.
- Validation layer: tree depth ≤ 20, combinator depth ≤ 3, max 10 conditions per group, regex pre-compilation check.
- Thread-safe regex cache using `sync.RWMutex` to avoid recompilation per evaluation call.
- **Zero external dependencies, zero I/O** — designed to be testable in isolation and compilable to WebAssembly.

### SQLite Persistence Layer (`pkg/store`)
- **Two connection pool design**: `writeDB` (max 1 connection — SQLite single-writer constraint) and `readDB` (max 4 connections — concurrent reads in WAL mode).
- SQLite pragmas: WAL mode, 5-second busy timeout, NORMAL synchronous mode, foreign keys ON.
- 6 tables: `rules`, `rule_versions` (immutable snapshots), `eval_history` (auto-pruned to 1,000 per rule), `users`, `webhook_subscriptions`, `_meta`.
- **Atomic versioning**: every rule create/update is a single transaction that writes to both `rules` and `rule_versions` — never partial.
- **Non-destructive rollback**: rolling back to version N creates version N+1 with the old content. History is always append-only.
- Eval history auto-prunes every 100th insert to cap storage at 1,000 entries per rule.
- Audit log: every version snapshot records `modified_by` (which user made the change).

### REST API (`pkg/api`)
- 20+ endpoints built with Chi router (`github.com/go-chi/chi/v5`).
- Middleware stack: structured logger, CORS, 1MB body size limit, JWT extraction.
- Three auth tiers: public (no auth), editor (JWT required, role ≥ editor), admin (role = admin only).
- Batch evaluate endpoint: evaluates up to 10 rules concurrently using goroutines with a semaphore, returns results in order.
- SPA fallback: all non-API routes serve `index.html` from the embedded frontend.

### Authentication and RBAC (`pkg/auth`)
- JWT HS256 tokens with 24-hour expiry. Secret from env var or auto-generated 32 random bytes.
- Three roles: `viewer` (read-only), `editor` (CRUD on rules), `admin` (users + webhooks + all editor actions).
- Numeric role hierarchy for `RoleAtLeast()` checks.
- bcrypt password hashing at `DefaultCost`.

### Webhook System (`pkg/webhooks`)
- Fully asynchronous: `Fire()` spawns goroutines and returns immediately — HTTP handler never blocks.
- HMAC-SHA256 request signing via `X-Arbiter-Signature: sha256=<hash>` header.
- Events: `rule.created`, `rule.updated`, `rule.deleted`, `rule.rollback`.
- 10-second HTTP client timeout per delivery.

### WebAssembly Module (`cmd/wasm`)
- The same `pkg/engine` package compiled to WebAssembly via `GOOS=js GOARCH=wasm`.
- Exposes `window.arbiter.evaluate()` and `window.arbiter.validateRule()` to JavaScript.
- Client-side rule evaluation at ~0.23µs vs ~1.2ms for HTTP — approximately 5,000x faster.
- Zero code duplication: the same Go source compiles to both the server binary and the WASM module.

### React Dashboard (`web/`)
- React 18 + TypeScript, built with Vite.
- Entire frontend (~775KB, ~250KB gzipped) embedded into the Go binary via `//go:embed web/dist`.
- CodeMirror 6 as the JSON editor (chosen over Monaco: ~100KB vs ~4MB bundle size).
- ReactFlow for interactive drag-and-drop visual tree editing.
- Components: rule list, JSON editor, live test panel (evaluate with custom context), visual tree editor, version history with rollback, side-by-side diff viewer, user management (admin), webhook management (admin).
- Auth state stored in `localStorage`, auto-cleared on 401.

### Go SDK (`sdk/arbiter`)
- Typed Go client library for all API endpoints.
- Context-aware, supports `WithAuth(token)` for authenticated calls.
- 14 methods: Evaluate, BatchEvaluate, CRUD operations, Rollback, Duplicate, Import, Export, Login.

---

## Technical Achievements Worth Highlighting

- **Single binary deployment** — server + embedded web dashboard + all static assets = one file. Deployable with `scp binary server:` and nothing else.
- **Zero infrastructure** — SQLite replaces Postgres. No Redis, no message queue, no external services. ACID-compliant, concurrent-read capable via WAL mode.
- **Same engine, three runtimes** — the `pkg/engine` package runs as a Go server, compiles to WebAssembly for browser-side evaluation, and is consumed by the Go SDK. No code duplication.
- **Deterministic percentage rollouts** — FNV-1a hash with ruleID salt ensures different rules decorrelate user assignment buckets.
- **Non-destructive version history** — rollback always appends, never overwrites. Full audit trail with `modified_by` on every change.
- **Cycle detection** — composite rules use DFS topological sort to detect and reject circular rule dependencies before evaluation.

---

## Numbers and Scale

| Metric | Value |
|--------|-------|
| REST API endpoints | 20+ |
| Operators supported | 10 |
| Rule types | 4 (feature_flag, decision_tree, kill_switch, composite) |
| Composite strategies | 4 (all_true, any_true, first_match, merge_results) |
| DB tables | 6 |
| Max tree depth | 20 levels |
| Max conditions per group | 10 |
| Eval history retention | 1,000 entries per rule (auto-pruned) |
| Batch evaluate concurrency | Up to 10 rules in parallel |
| Frontend bundle size | ~775KB (gzipped ~250KB) |
| WASM eval latency | ~0.23µs |
| HTTP eval latency | ~1.2ms |
| Versions shipped | 3 (v1 → v2 → v3) |

---

## Technology Stack

| Layer | Technology | Version |
|-------|-----------|---------|
| Backend | Go | 1.25 |
| HTTP router | Chi | v5 |
| Database | SQLite (pure Go, no CGo) | modernc.org/sqlite |
| Auth | JWT HS256 + bcrypt | golang-jwt/jwt/v5 + x/crypto |
| Frontend | React + TypeScript | 18 |
| Build tool | Vite | — |
| JSON editor | CodeMirror | 6 |
| Visual editor | ReactFlow | @xyflow/react |
| WASM | Go compiled to WebAssembly | GOOS=js GOARCH=wasm |
| Containerization | Docker (3-stage build) | — |

---

## How to Describe This on a Resume

### Role framing
This is a personal/side project. Frame it as: designed, architected, and built end-to-end.

### Suggested bullet points (pick what's relevant to the role you're applying for)

**For a backend-focused role:**
- Designed and built a rule engine in Go with a recursive tree evaluator, 10 operators, and composite rule support with cycle detection using DFS topological sort
- Implemented deterministic percentage rollouts using FNV-1a hashing, ensuring consistent user bucket assignment across rule evaluations
- Designed an atomic versioning system using SQLite transactions — every rule change creates an immutable snapshot enabling non-destructive rollback
- Built a two-pool SQLite architecture (single writer, 4 concurrent readers) with WAL mode, eliminating the need for Postgres or Redis while maintaining ACID guarantees

**For a full-stack role:**
- Built a full-stack feature flag and rule engine system: Go REST API + React 18 dashboard, distributed as a single binary via Go's `//go:embed`
- Implemented JWT-based authentication with 3-level RBAC (admin/editor/viewer) and async HMAC-SHA256 signed webhooks
- Chose CodeMirror 6 over Monaco for the embedded JSON editor, reducing frontend bundle size by ~97% (100KB vs 4MB)

**For a systems/performance role:**
- Compiled the same Go rule engine to WebAssembly for client-side evaluation at ~0.23µs vs ~1.2ms over HTTP (~5,000x latency reduction)
- Zero-infrastructure architecture: single binary + SQLite file handles rule storage, eval history, auth, and webhooks — no external services required

**For any role (general):**
- Built Arbiter, a unified rule engine for feature flags, decision trees, and percentage rollouts, shipping as a single Go binary with embedded React dashboard, JWT auth/RBAC, webhooks, WebAssembly evaluation, and a Go SDK

---

## What This Demonstrates

- **System design**: clean layered architecture, zero-infrastructure design, single binary deployment
- **Go**: idiomatic Go, goroutines for concurrency, CGo-free SQLite, `//go:embed`, build tags, WASM compilation
- **Database design**: schema design, atomic transactions, WAL mode, auto-pruning, audit logs
- **Security**: JWT, bcrypt, HMAC-SHA256 webhook signing, RBAC, 24h token expiry
- **Frontend**: React 18, TypeScript, Vite, CodeMirror 6, ReactFlow
- **API design**: RESTful, consistent error shapes, three auth tiers, batch endpoints
- **Software engineering**: non-destructive history, cycle detection, thread-safe caching, validation with clear error messages
