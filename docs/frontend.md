# Frontend

React 18 SPA built with Vite. Single page (tabs, no router). Compiles to ~775KB (gzipped ~250KB) and embedded into the Go binary via `//go:embed`.

## Component Tree

```
<AuthProvider>                          ← React Context: username, role, login(), logout()
  <App>                                 ← Auth gate: loading → login → dashboard
    ├── <LoginPage />                   ← username/password form
    └── <Dashboard>
         ├── <TopBar>                   ← env filter, import, webhooks, users, logout
         ├── <RuleList>                 ← sidebar: rules list + create form
         │    └── Create form           ← ID, name, type, environment
         └── Main area (one of):
              ├── <Editor>              ← JSON editor (CodeMirror) + env + schedule
              ├── <TreeEditor>          ← visual drag-and-drop (ReactFlow)
              ├── <TestPanel>           ← evaluate with custom context
              ├── <HistoryView>         ← versions + evaluations
              │    └── <DiffView>       ← side-by-side version comparison
              ├── <WebhookManager>      ← admin-only webhook CRUD
              └── <UserManager>         ← admin-only user CRUD
```

## State Flow

No Redux/Zustand. Three state sources:

### 1. Auth Context (`hooks/useAuth.tsx`)
```
AuthProvider (wraps entire app)
  └── useAuth() → { username, role, login(), logout(), loading }
```
On mount: checks localStorage for JWT, validates via `GET /api/auth/me`. On 401, clears token.

### 2. Rule List (`hooks/useRules.ts`)
```
useRules(environment) → { rules, loading, error, refresh() }
```
Calls `GET /api/rules?environment=X`. Components call `refresh()` after mutations.

### 3. Dashboard Local State
```
Dashboard
  ├── selectedRule: Rule | null
  ├── tab: 'editor' | 'test' | 'visual' | 'history'
  ├── adminView: 'webhooks' | 'users' | null
  ├── environment: string
  ├── draftTree: TreeNode | null      ← SHARED between Editor and TreeEditor
  └── toast: { msg, type } | null
```

**Shared `draftTree`**: Both JSON Editor and TreeEditor write to the same `draftTree` state in Dashboard. Switching tabs preserves unsaved changes. Save commits `draftTree` to the API.

**Rule ID availability**: Create form debounces ID checks (400ms). States: `checking` → `available` | `taken`.

**Data flow**: Down via props, up via callbacks. No component reaches upward.

## File-by-file Breakdown

### `api/client.ts` — API client (140 lines)

All HTTP through `request<T>()`:
- Adds `Content-Type: application/json`
- Adds `Authorization: Bearer <token>` if logged in
- Throws on non-2xx (parses error from JSON body)
- On 401: clears token → forces re-login

`api` object exposes typed endpoint functions: auth, rule CRUD, evaluate, history, versions, webhooks.

Token lives in module variable (`authToken`) + localStorage (`arbiter_token`) for persistence.

### `hooks/useAuth.tsx` — Auth context (63 lines)

On mount: validates stored token via `api.me()`. `login()` stores token + sets user. `logout()` clears everything.

### `components/LoginPage.tsx` — Login form (77 lines)

Simple form with inline errors. Shows "Default: admin / admin" hint.

### `components/TopBar.tsx` — Header (~65 lines)

App name, environment dropdown (All/Production/Staging/Development), Users/Webhooks buttons (admin only), import (file picker), user badge, logout.

Import flow: reads `.json`, calls `api.importRule()`. On conflict, prompts force-overwrite.

### `components/RuleList.tsx` — Sidebar (~105 lines)

**Create form**: collapsible. Name, type, environment. Rule ID is debounced-checked (400ms) for availability.

**Rule list**: maps `rules`, shows name + type badge + status badge + environment badge. Active rule highlighted with left border accent. Clicking calls `onSelect(rule)`.

### `components/Editor.tsx` — Rule editor (~195 lines)

JSON editing tab. CodeMirror 6 with JSON syntax highlighting.

State is local: `name`, `description`, `type`, `status`, `environment`, `activeFrom`, `activeUntil`, `treeJson`, `defaultJson`. `useEffect` resets from selected rule.

Fields: environment dropdown, datetime-local pickers for `active_from`/`active_until` (empty = always active).

Save: parse JSON → validate → `api.updateRule()` (includes environment + schedule) → parent refreshes.

Also: export (download), duplicate (API call), delete (confirmation).

**Note**: Tree JSON is synced bidirectionally with `draftTree` in Dashboard. The visual editor and JSON editor share live state.

### `components/TreeEditor.tsx` — Visual editor (293 lines)

ReactFlow node graph. Three custom node types:
- `ConditionNode` — field, operator, value. "then" (green) / "else" (red) outputs
- `ValueNode` — leaf value input
- `CombinatorNode` — AND/OR dropdown, condition count

`treeToFlow()` recursively builds nodes + edges. Layout: parent at (x,y), then-child (x-150, y+150), else-child (x+150, y+150).

Mutations update `draftTree` via Dashboard's `onDraftTreeChange` callback.

### `components/TestPanel.tsx` — Rule tester (84 lines)

JSON textarea for context. "Evaluate" button calls `api.evaluate()`. Shows: value, default flag, elapsed time, decision path via `PathView`.

### `components/HistoryView.tsx` — Version history (~130 lines)

**Versions**: lists all versions with rollback buttons. Shows `by {username}` from `modified_by`. Clicking a version shows `DiffView`.

**Evaluations**: recent evaluation history with context and result JSON.

### `components/DiffView.tsx` — Version diff (~72 lines)

Side-by-side comparison. Fetches full snapshots via `api.getVersion()`, compares with `treeDiff.ts` for structural tree diffs (not just top-level field changes).

Shows changes in name, status, description, tree JSON. Added = green, removed = red.

### `components/PathView.tsx` — Decision path (26 lines)

Renders `path` array as colored steps. `→ true` (green), `→ false` (red), `→ value` (blue).

### `components/WebhookManager.tsx` — Webhook admin (126 lines)

Admin-only. Create form (URL + events). Table with truncated secrets + delete buttons.

### `components/UserManager.tsx` — User admin (~115 lines)

Admin-only. Create form (username/password/role). Table with color-coded role badges (red=admin, yellow=editor, blue=viewer) + creation dates.

### `styles/global.css` — All styles (479 lines)

Single CSS file with CSS custom properties for dark theme. No CSS modules, no Tailwind.

Key sections:
- CSS variables (`:root`) — colors, radius
- Layout grid (sidebar + topbar + main)
- Form controls, tabs, cards, toasts, ReactFlow node styling

## Key Design Decisions

| Decision | Why | Trade-off |
|----------|-----|-----------|
| No router library | Single page with tabs | Can't bookmark specific rules |
| No state library | Small state, prop drilling works | Would need Zustand for multi-panel |
| CodeMirror over Monaco | ~780KB vs ~2MB bundle | Less IntelliSense |
| ReactFlow for visual editor | Best React node graph lib | Complex bidirectional sync |
| Single CSS file | Fast, easy to find | Would need modules if team grows |
| JWT in localStorage | Simple, works across tabs | XSS risk (mitigated: token cleared on 401) |
| Shared `draftTree` | JSON and visual editors stay in sync | Both tabs must handle tree migrations |
| Structural version diff | `treeDiff.ts` shows node-level changes | Fetches full snapshots (slightly slower) |

## Building & Testing

```bash
cd web
npm install       # install dependencies
npm run build     # TypeScript + Vite → dist/
npm run test      # Vitest test harness
```

Built files land in `web/dist/`, embedded into Go binary via `//go:embed` in `web/embed.go`. No separate frontend server.

For development: `npm run dev` for hot reload (proxy API to Go backend on :8080).

## API Client

```typescript
// All calls go through this
async function request<T>(path: string, options?: RequestInit): Promise<T>

// Examples
api.listRules(50, 0, 'production')    // GET /api/rules?limit=50&offset=0&environment=production
api.evaluate('rule_id', { user: {} }) // POST /api/rules/rule_id/evaluate
api.register('user', 'pass', 'editor') // POST /api/auth/register
api.getVersion('rule_id', 3)          // GET /api/rules/rule_id/versions/3
```

Error handling: throws `new Error(data.error)` on non-2xx. On 401, clears stored token.

## CSS Architecture

```css
:root {
  --bg-primary: #0d1117;
  --bg-secondary: #161b22;
  --text-primary: #e6edf3;
  --accent: #58a6ff;
  --success: #3fb950;
  --danger: #f85149;
  --warning: #d29922;
  --border: #30363d;
}

.layout {
  display: grid;
  grid-template-columns: 280px 1fr;
  grid-template-rows: 48px 1fr;
  height: 100vh;
}
```
