# Changelog

All notable changes to Arbiter are documented in this file.

## [Unreleased]

### Security (GAP-001/014/023)
- JWT fail-fast in production (`ARBITER_ENV=production` disables dev defaults)
- AES-256-GCM encryption for webhook secrets (`pkg/crypto`)
- Opt-in API-key auth on evaluate endpoints (public until first key created)
- CORS allow-list (`ARBITER_ALLOWED_ORIGINS`)
- Default-credential warning banner in dashboard

### Evaluation Correctness (GAP-009/024/025/026)
- Numeric operators (`gt/gte/lt/lte`) return `false` on type mismatch (fails safe)
- Double-checked locking in regex cache
- `EvalResult.Reason/ReasonMessage` with 6 canonical codes: `MATCH`, `TREE_INCOMPLETE`, `DEFAULT_VALUE`, `OUTSIDE_SCHEDULE`, `TYPE_MISMATCH`, `ERROR`

### Data Integrity (GAP-005/017/027)
- Optimistic locking on `UpdateRule` (`WHERE id=? AND version=?` → 409 on conflict)
- Bounded retry for `SQLITE_BUSY` (`withWriteRetry`)
- O(1) random-suffix duplicate (`-copy-<hex>`)
- Activation guardrail: incomplete trees blocked when activating a draft

### Session Management (GAP-006/019)
- `POST /api/auth/refresh` with 5-min grace window
- Silent client retry on 401 + proactive focus-driven refresh when < 1h to expiry

### Webhook Durability (GAP-004/010/012)
- `webhook_deliveries` + `webhook_events` tables
- Delivery queue with exponential backoff (1s→5s→30s→5min, max 5 attempts)
- Normalized exact-match event query
- `GET /api/webhooks/:id/deliveries`

### Config Type (GAP-017)
- Native `config` rule type with `default_value` + optional override tree
- `GET /api/config/:key` + `POST|GET /api/config/:key/evaluate`

### Frontend (GAP-020/021/022)
- Vitest + React Testing Library test harness
- Debounced rule-ID availability check (400ms)
- Shared `draftTree` state between JSON Editor and Visual TreeEditor
- Node-level structural version diff (`treeDiff.ts`, `DiffView.tsx` rewrite)
- Single-version endpoint: `GET /api/rules/:id/versions/:version`

## [3.0.0] - 2026-03-31

### Added
- **Environment/Namespace Support**: Rules now have an `environment` field (production/staging/development). Filter rules by environment in the sidebar dropdown and via `?environment=` query param on the API
- **Scheduled Activation**: Rules support `active_from` and `active_until` datetime fields. Rules outside their schedule window return their default value automatically. Datetime pickers in the editor UI
- **Audit Log**: Every rule version now tracks `modified_by` (the username of who made the change). Displayed in the version history with "by username" labels
- **User Management UI**: Admin-only user management panel. Create new users with username/password/role, view all users in a table with role badges and creation dates
- Environment selector in TopBar filters the rule list across the whole dashboard
- Environment badge shown on each rule in the sidebar
- RuleList create form now includes environment picker
- "Users" button in TopBar for admin users

### Changed
- Store method signatures updated: CreateRule, UpdateRule, RollbackToVersion, DuplicateRule, ImportRule now accept `modifiedBy` parameter
- ListRules accepts optional `environment` filter
- Evaluation handler checks `IsScheduleActive()` before running evaluation, returns default value with schedule-aware error path
- BatchEvaluate and composite evaluation also check per-rule schedules
- `useRules` hook accepts optional environment parameter
- TopBar accepts environment filter props
- Rule versions table includes modified_by, environment, active_from, active_until columns

## [2.0.0] - 2026-03-31

### Added
- **Auth/RBAC**: JWT authentication with bcrypt password hashing, 3-tier role hierarchy (admin > editor > viewer)
- Login page with JWT token management and auto-refresh
- AuthOptional/AuthRequired/RequireRole middleware stack
- Default admin user seeded on first run (admin/admin)
- **Webhook Notifications**: HMAC-SHA256 signed webhook delivery with async dispatch
- Webhook subscription management UI (admin only) with create/delete
- Supports event filtering: rule.created, rule.updated, rule.deleted, or wildcard (*)
- **Rule Composition**: Composite rule type combining multiple child rules
- 4 composition strategies: all_true, any_true, first_match, merge_results
- Circular reference detection via DFS topological sort
- **Visual Tree Editor**: Interactive drag-and-drop tree editor using ReactFlow (@xyflow/react)
- Custom node types: Condition (field/op/value), Value (leaf), Combinator (AND/OR)
- Inline editing of node values with live preview
- **Go SDK**: Client library at `sdk/arbiter/` with full API coverage
- Supports all 14 REST endpoints with typed responses
- JWT auth token support via `WithAuth()` method
- 17 new tests covering auth (JWT, passwords, roles), composition (all 4 strategies, cycle detection), and validation
- **WASM Compilation**: Client-side rule evaluation via WebAssembly
- `cmd/wasm/main.go` compiles the evaluation engine to a 3.8MB `.wasm` binary
- JavaScript loader (`wasm/arbiter-loader.js`) with typed API: `evaluate()` and `validateRule()`
- Example HTML page for testing WASM evaluation in browser
- **Makefile** with targets: build, run, test, web, wasm, wasm-serve, clean
- **Backend code reading guide** (`docs/backend-code-guide.md`) — file-by-file reading order with explanations
- **Frontend overview** (`docs/frontend-overview.md`) — architecture, state flow, component breakdown, tradeoffs

### Changed
- Rule type now includes 'composite' option in both backend and frontend
- Routes restructured with auth-protected groups (read=public, write=editor+, admin=admin)
- TopBar shows logged-in user with role badge and logout button
- Replaced react-d3-tree with ReactFlow for interactive visual editing

## [1.0.0] - 2026-03-31

### Added
- Decision tree evaluation engine with 10 operators (eq, neq, gt, gte, lt, lte, in, nin, regex, pct)
- AND/OR combinator logic in conditions with short-circuit evaluation
- Decision path tracing on every evaluation (shows exactly why a result was returned)
- Deterministic percentage rollouts via FNV-1a hashing with per-rule decorrelation
- Rule versioning with immutable snapshots and non-destructive rollback
- Version diff view in dashboard (side-by-side comparison)
- Import/Export rules as JSON with conflict detection and force-overwrite
- Rule duplication with automatic naming
- Evaluation history with pagination and per-rule retention (1,000 entries max)
- React dashboard embedded in Go binary via `//go:embed`
- CodeMirror 6 JSON editor with syntax highlighting and error markers
- Visual tree rendering with react-d3-tree
- Test panel for live rule evaluation with context
- 4 seeded example rules on first run (feature flag, decision tree, kill switch, percentage rollout)
- SQLite storage with WAL mode, two connection pools (read/write separation)
- 14 REST API endpoints with pagination, validation, and error handling
- Multi-stage Dockerfile for single-container deployment
- GitHub Actions CI pipeline
- 18 engine unit tests covering evaluation, operators, validation, and edge cases
