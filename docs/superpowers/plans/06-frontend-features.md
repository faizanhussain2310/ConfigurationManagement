# Plan 06 — Frontend Features & Test Harness Implementation Plan

> **For agentic workers:** TDD where the harness allows. Tick `- [ ]`, commit per task.
> **Depends on:** Plan 03 (reason fields), Plan 04 (409 handling + version endpoint use).
> This plan ADDS the frontend test runner, so Task 0 must come first.

**Goal:** Add a Vitest + React Testing Library harness (the repo currently has zero
frontend tests), then close the UI gaps: debounced rule-ID availability check (GAP-020),
wire the visual tree editor for writes (GAP-021), and give the version diff node-level
detail (GAP-022, which also needs a new single-version backend endpoint).

**Architecture:** Vitest runs in jsdom. The new ID-check effect calls `api.getRule` with
a 400ms debounce and renders an inline status. The `treeJson` editing state is lifted
into `Dashboard` so the JSON `Editor` and the visual `TreeEditor` share one canonical
source; both write back through a single `onTreeChange`. `DiffView` fetches full version
snapshots from a new `GET /api/rules/{id}/versions/{version}` endpoint and walks both
trees to highlight changed nodes.

**Tech Stack:** React 18, TypeScript, Vite 6, Vitest, @testing-library/react, jsdom.

**Module path:** `github.com/faizanhussain/arbiter` (Go); web app under `web/`.

---

## Pre-flight (read once)

Files you will touch:
- Modify: `web/package.json`, create `web/vitest.config.ts`, `web/src/test/setup.ts`
- Modify: `web/src/components/RuleList.tsx`
- Modify: `web/src/App.tsx`, `web/src/components/Editor.tsx`, `web/src/components/TreeEditor.tsx`
- Modify: `web/src/components/DiffView.tsx`
- Create: `pkg/api/handlers_version.go` (add single-version handler)
- Modify: `pkg/api/routes.go`, `web/src/api/client.ts`
- Create FE tests: `web/src/components/*.test.tsx`

Confirm green baseline: `cd web && npm run build` and `cd .. && go test ./... -count=1`.

---

## Task 0: Add the Vitest test harness

**Files:**
- Modify: `web/package.json`
- Create: `web/vitest.config.ts`
- Create: `web/src/test/setup.ts`

- [ ] **Step 1: Add dev dependencies + script**

In `web/package.json`, add to `devDependencies` and `scripts`:

```json
  "scripts": {
    "dev": "vite",
    "build": "tsc && vite build",
    "preview": "vite preview",
    "test": "vitest run",
    "test:watch": "vitest"
  },
```

Add to `devDependencies` (keep existing entries):

```json
    "vitest": "^2.1.8",
    "@testing-library/react": "^16.1.0",
    "@testing-library/jest-dom": "^6.6.3",
    "@testing-library/user-event": "^14.5.2",
    "jsdom": "^25.0.1"
```

- [ ] **Step 2: Create `web/vitest.config.ts`**

```typescript
import { defineConfig } from 'vitest/config'
import react from '@vitejs/plugin-react'

export default defineConfig({
  plugins: [react()],
  test: {
    environment: 'jsdom',
    globals: true,
    setupFiles: ['./src/test/setup.ts'],
  },
})
```

- [ ] **Step 3: Create `web/src/test/setup.ts`**

```typescript
import '@testing-library/jest-dom'
import { afterEach, vi } from 'vitest'
import { cleanup } from '@testing-library/react'

afterEach(() => {
  cleanup()
  vi.clearAllMocks()
})

// jsdom lacks matchMedia / ResizeObserver used by some UI libs (ReactFlow).
if (!window.matchMedia) {
  window.matchMedia = () =>
    ({ matches: false, addListener: () => {}, removeListener: () => {} }) as any
}
class ResizeObserverStub {
  observe() {}
  unobserve() {}
  disconnect() {}
}
;(globalThis as any).ResizeObserver = (globalThis as any).ResizeObserver || ResizeObserverStub
```

- [ ] **Step 4: Install + sanity test**

Run: `cd web && npm install`
Then create a trivial sanity test `web/src/test/sanity.test.ts`:

```typescript
import { describe, it, expect } from 'vitest'
describe('harness', () => {
  it('runs', () => { expect(1 + 1).toBe(2) })
})
```

Run: `npm run test`
Expected: 1 passing test. Then `cd ..`.

- [ ] **Step 5: Commit**

```bash
git add web/package.json web/package-lock.json web/vitest.config.ts web/src/test/
git commit -m "test(web): add Vitest + React Testing Library harness"
```

---

## Task 1: Debounced rule-ID availability check (GAP-020)

**Files:**
- Modify: `web/src/components/RuleList.tsx`
- Create: `web/src/components/RuleList.test.tsx`

- [ ] **Step 1: Write a failing component test**

Create `web/src/components/RuleList.test.tsx`:

```tsx
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, fireEvent, waitFor } from '@testing-library/react'
import RuleList from './RuleList'
import { api } from '../api/client'

vi.mock('../api/client', () => ({
  api: {
    getRule: vi.fn(),
    createRule: vi.fn(),
  },
}))

describe('RuleList ID availability check (GAP-020)', () => {
  beforeEach(() => vi.clearAllMocks())

  it('shows "taken" when getRule resolves (id exists)', async () => {
    ;(api.getRule as any).mockResolvedValue({ id: 'exists' })
    render(
      <RuleList rules={[]} loading={false} selectedId={null}
        onSelect={() => {}} onRefresh={() => {}} showToast={() => {}} />
    )
    fireEvent.click(screen.getByText('+ New Rule'))
    fireEvent.change(screen.getByPlaceholderText('my_feature_flag'), { target: { value: 'exists' } })
    await waitFor(() => expect(screen.getByText(/taken/i)).toBeInTheDocument(), { timeout: 1500 })
  })

  it('shows "available" when getRule rejects (404)', async () => {
    ;(api.getRule as any).mockRejectedValue(new Error('not found'))
    render(
      <RuleList rules={[]} loading={false} selectedId={null}
        onSelect={() => {}} onRefresh={() => {}} showToast={() => {}} />
    )
    fireEvent.click(screen.getByText('+ New Rule'))
    fireEvent.change(screen.getByPlaceholderText('my_feature_flag'), { target: { value: 'fresh_id' } })
    await waitFor(() => expect(screen.getByText(/available/i)).toBeInTheDocument(), { timeout: 1500 })
  })
})
```

- [ ] **Step 2: Run, confirm fail**

Run: `cd web && npm run test -- RuleList && cd ..`
Expected: FAIL — no availability indicator rendered yet.

- [ ] **Step 3: Implement the debounced check**

In `web/src/components/RuleList.tsx`, add state + effect (add `useEffect` to the import
on line 1):

```tsx
import { useState, useEffect } from 'react'
```

Inside the component, after the existing `useState` declarations (after line 18):

```tsx
  const [idStatus, setIdStatus] = useState<'empty' | 'checking' | 'available' | 'taken'>('empty')

  useEffect(() => {
    if (!newId.trim()) { setIdStatus('empty'); return }
    setIdStatus('checking')
    const timer = setTimeout(async () => {
      try {
        await api.getRule(newId.trim())
        setIdStatus('taken')     // 200 → rule exists
      } catch {
        setIdStatus('available') // 404 → free
      }
    }, 400)
    return () => clearTimeout(timer)
  }, [newId])
```

Render the indicator next to the ID input (replace the ID `form-group`, lines 56-59):

```tsx
          <div className="form-group">
            <label>ID</label>
            <input value={newId} onChange={e => setNewId(e.target.value)} placeholder="my_feature_flag" style={{ width: '100%' }} />
            {idStatus === 'checking' && <span className="id-status checking">checking…</span>}
            {idStatus === 'available' && <span className="id-status available">✓ available</span>}
            {idStatus === 'taken' && <span className="id-status taken">✗ already taken</span>}
          </div>
```

Disable Create while taken/checking — update the Create button (line 80):

```tsx
          <button className="primary" onClick={handleCreate} style={{ width: '100%' }}
            disabled={idStatus === 'taken' || idStatus === 'checking'}>Create</button>
```

Add minimal styles to `web/src/styles/global.css`:

```css
.id-status { font-size: 11px; margin-top: 2px; display: block; }
.id-status.available { color: var(--success, #3fb950); }
.id-status.taken { color: var(--danger, #f85149); }
.id-status.checking { color: var(--text-muted, #888); }
```

- [ ] **Step 4: Run tests, confirm PASS**

Run: `cd web && npm run test -- RuleList && cd ..`
Expected: PASS (both cases).

- [ ] **Step 5: Build + commit**

Run: `cd web && npm run build && cd ..`
```bash
git add web/src/components/RuleList.tsx web/src/components/RuleList.test.tsx web/src/styles/global.css
git commit -m "feat(web): debounced rule-ID availability check (GAP-020)"
```

---

## Task 2: Single-version backend endpoint (supports GAP-022)

**Why:** `DiffView` needs full version snapshots (with `tree`), but only summaries are
exposed today. `store.GetVersion` already exists (`pkg/store/sqlite.go:279`) — expose it.

**Files:**
- Modify: `pkg/api/handlers_version.go`
- Modify: `pkg/api/routes.go`
- Modify: `web/src/api/client.ts`

- [ ] **Step 1: Add the handler**

In `pkg/api/handlers_version.go`, add:

```go
// GetVersion handles GET /api/rules/:id/versions/:version (public read).
func (h *Handler) GetVersion(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	version, err := strconv.Atoi(chi.URLParam(r, "version"))
	if err != nil || version < 1 {
		writeError(w, http.StatusBadRequest, "invalid version number")
		return
	}
	v, err := h.Store.GetVersion(r.Context(), id, version)
	if err != nil {
		writeError(w, http.StatusNotFound, "version not found")
		return
	}
	writeJSON(w, http.StatusOK, v)
}
```

- [ ] **Step 2: Register the route**

In `pkg/api/routes.go`, in the `r.Route("/api/rules/{id}", ...)` read endpoints group
(after line 71 `r.Get("/versions", h.ListVersions)`), add:

```go
		r.Get("/versions/{version}", h.GetVersion)
```

- [ ] **Step 3: Add the client call**

In `web/src/api/client.ts`, add near `getVersions` (line 142):

```typescript
  getVersion: (id: string, version: number) =>
    request<Rule>(`/rules/${id}/versions/${version}`),
```

- [ ] **Step 4: Build + test**

Run: `go build ./... && go test ./pkg/api/ -count=1 && cd web && npm run build && cd ..`
Expected: success.

- [ ] **Step 5: Commit**

```bash
git add pkg/api/handlers_version.go pkg/api/routes.go web/src/api/client.ts
git commit -m "feat(api): GET /api/rules/{id}/versions/{version} full snapshot (supports GAP-022)"
```

---

## Task 3: Structural version diff (GAP-022)

**Files:**
- Create: `web/src/components/treeDiff.ts` (pure diff logic — easy to unit test)
- Create: `web/src/components/treeDiff.test.ts`
- Modify: `web/src/components/DiffView.tsx`

- [ ] **Step 1: Write failing tests for the pure diff function**

Create `web/src/components/treeDiff.test.ts`:

```typescript
import { describe, it, expect } from 'vitest'
import { diffTrees } from './treeDiff'

describe('diffTrees (GAP-022)', () => {
  it('reports no changes for identical trees', () => {
    const t = { condition: { field: 'x', op: 'eq', value: 1 }, then: { value: true }, else: { value: false } }
    expect(diffTrees(t, JSON.parse(JSON.stringify(t)))).toHaveLength(0)
  })

  it('detects a changed leaf value', () => {
    const a = { condition: { field: 'x', op: 'eq', value: 1 }, then: { value: true }, else: { value: false } }
    const b = { condition: { field: 'x', op: 'eq', value: 1 }, then: { value: 'CHANGED' }, else: { value: false } }
    const changes = diffTrees(a, b)
    expect(changes.some(c => c.path === 'then')).toBe(true)
  })

  it('detects a changed condition operand', () => {
    const a = { condition: { field: 'age', op: 'gte', value: 18 }, then: { value: true }, else: { value: false } }
    const b = { condition: { field: 'age', op: 'gte', value: 21 }, then: { value: true }, else: { value: false } }
    const changes = diffTrees(a, b)
    expect(changes.some(c => c.path === 'condition')).toBe(true)
  })
})
```

- [ ] **Step 2: Run, confirm fail to compile**

Run: `cd web && npm run test -- treeDiff && cd ..`
Expected: FAIL — `treeDiff.ts` does not exist.

- [ ] **Step 3: Implement `web/src/components/treeDiff.ts`**

```typescript
// A single structural difference between two decision-tree nodes.
export interface TreeChange {
  path: string   // dot path to the differing node, e.g. "then.else.condition"
  kind: 'condition' | 'value' | 'structure'
  before: unknown
  after: unknown
}

// diffTrees walks two parsed decision trees in parallel and returns the list of
// nodes that differ. Empty array == identical (GAP-022).
export function diffTrees(a: any, b: any, path = ''): TreeChange[] {
  const changes: TreeChange[] = []

  const aNull = a == null
  const bNull = b == null
  if (aNull || bNull) {
    if (aNull !== bNull) {
      changes.push({ path: path || '(root)', kind: 'structure', before: a, after: b })
    }
    return changes
  }

  // Leaf value comparison.
  const aHasValue = Object.prototype.hasOwnProperty.call(a, 'value') && !a.condition
  const bHasValue = Object.prototype.hasOwnProperty.call(b, 'value') && !b.condition
  if (aHasValue || bHasValue) {
    if (JSON.stringify(a.value) !== JSON.stringify(b.value)) {
      changes.push({ path: path || '(root)', kind: 'value', before: a.value, after: b.value })
    }
  }

  // Condition comparison.
  if (a.condition || b.condition) {
    if (JSON.stringify(a.condition) !== JSON.stringify(b.condition)) {
      changes.push({ path: join(path, 'condition'), kind: 'condition', before: a.condition, after: b.condition })
    }
  }

  // Recurse into branches.
  if (a.then || b.then) changes.push(...diffTrees(a.then, b.then, join(path, 'then')))
  if (a.else || b.else) changes.push(...diffTrees(a.else, b.else, join(path, 'else')))

  return changes
}

function join(base: string, seg: string): string {
  return base ? `${base}.${seg}` : seg
}
```

- [ ] **Step 4: Run tests, confirm PASS**

Run: `cd web && npm run test -- treeDiff && cd ..`
Expected: PASS.

- [ ] **Step 5: Use it in `DiffView.tsx`**

Rewrite `web/src/components/DiffView.tsx` to fetch full snapshots and render structural
changes (falling back to a notice if a version can't be fetched):

```tsx
import { useState, useEffect } from 'react'
import { api } from '../api/client'
import { diffTrees, TreeChange } from './treeDiff'

interface Props {
  ruleId: string
  fromVersion: number
  toVersion: number
}

export default function DiffView({ ruleId, fromVersion, toVersion }: Props) {
  const [changes, setChanges] = useState<TreeChange[] | null>(null)
  const [meta, setMeta] = useState<{ from: any; to: any } | null>(null)
  const [loading, setLoading] = useState(true)

  useEffect(() => {
    let cancelled = false
    setLoading(true)
    Promise.all([
      api.getVersion(ruleId, fromVersion),
      api.getVersion(ruleId, toVersion),
    ])
      .then(([from, to]) => {
        if (cancelled) return
        setMeta({ from, to })
        const a = typeof from.tree === 'string' ? JSON.parse(from.tree) : from.tree
        const b = typeof to.tree === 'string' ? JSON.parse(to.tree) : to.tree
        setChanges(diffTrees(a, b))
      })
      .catch(() => { if (!cancelled) setChanges(null) })
      .finally(() => { if (!cancelled) setLoading(false) })
    return () => { cancelled = true }
  }, [ruleId, fromVersion, toVersion])

  if (loading) return <div style={{ color: 'var(--text-secondary)', padding: 8 }}>Loading diff…</div>
  if (!meta) return <div style={{ padding: 8 }}>Could not load versions.</div>

  return (
    <div className="card" style={{ marginTop: 8 }}>
      <div style={{ fontSize: 12, fontWeight: 500, marginBottom: 8, color: 'var(--text-secondary)' }}>
        Changes: v{fromVersion} → v{toVersion}
      </div>
      {meta.from.name !== meta.to.name && (
        <div className="diff-row">Name: {meta.from.name} → <span className="diff-added">{meta.to.name}</span></div>
      )}
      {meta.from.status !== meta.to.status && (
        <div className="diff-row">Status: {meta.from.status} → <span className="diff-added">{meta.to.status}</span></div>
      )}
      {changes && changes.length === 0 && <div className="diff-row">Tree unchanged.</div>}
      {changes && changes.length > 0 && (
        <div>
          <div style={{ fontSize: 11, color: 'var(--text-muted)', margin: '6px 0 2px' }}>Tree changes:</div>
          {changes.map((c, i) => (
            <div key={i} className="diff-row" style={{ fontFamily: 'monospace', fontSize: 11 }}>
              <span className="diff-path">{c.path}</span> [{c.kind}]:{' '}
              <span className="diff-removed">{JSON.stringify(c.before)}</span>{' → '}
              <span className="diff-added">{JSON.stringify(c.after)}</span>
            </div>
          ))}
        </div>
      )}
    </div>
  )
}
```

Add styles to `web/src/styles/global.css` if not present:

```css
.diff-row { font-size: 12px; margin: 2px 0; }
.diff-added { color: var(--success, #3fb950); }
.diff-removed { color: var(--danger, #f85149); text-decoration: line-through; }
.diff-path { color: var(--accent, #58a6ff); }
```

- [ ] **Step 6: Build + commit**

Run: `cd web && npm run build && npm run test && cd ..`
Expected: success; tests pass.
```bash
git add web/src/components/treeDiff.ts web/src/components/treeDiff.test.ts web/src/components/DiffView.tsx web/src/styles/global.css
git commit -m "feat(web): node-level structural version diff (GAP-022)"
```

---

## Task 4: Wire the visual tree editor for writes (GAP-021)

**Why:** `TreeEditor`'s `onChange` exists but `App.tsx:83` renders `<TreeEditor tree={selectedRule.tree} />`
with no `onChange`, so visual edits are discarded. Lift the edited tree into a shared
state owned by `Dashboard` and let both the JSON `Editor` and `TreeEditor` read/write it.

**Architecture decision:** Make `Dashboard` own a `draftTree` state (parsed object) plus
a `dirty` flag. `Editor` becomes a controlled consumer: it receives `draftTree`/`onTreeChange`
and renders the JSON via CodeMirror, while `TreeEditor` receives the same and writes back
through `onTreeChange`. A single canonical parsed object drives both views; each view
derives its representation from it. Save sends `draftTree` to the backend.

**Files:**
- Modify: `web/src/App.tsx`
- Modify: `web/src/components/Editor.tsx`
- Modify: `web/src/components/TreeEditor.tsx` (already supports `onChange`)
- Create: `web/src/components/TreeEditor.test.tsx`

- [ ] **Step 1: Lift shared tree state into `Dashboard`**

In `web/src/App.tsx`, inside `Dashboard`, add state and reset it when the selected rule
changes:

```tsx
  const [draftTree, setDraftTree] = useState<any>(null)
  const [treeDirty, setTreeDirty] = useState(false)

  // Reset the working tree whenever a different rule (or version) is selected.
  useEffect(() => {
    if (selectedRule) {
      setDraftTree(selectedRule.tree)
      setTreeDirty(false)
    }
  }, [selectedRule?.id, selectedRule?.version])

  const handleTreeChange = useCallback((next: any) => {
    setDraftTree(next)
    setTreeDirty(true)
  }, [])
```

Add `useEffect` to the React import on line 1.

Pass the shared state to both tabs (replace lines 74-83):

```tsx
            {tab === 'editor' && (
              <Editor
                rule={selectedRule}
                draftTree={draftTree}
                onTreeChange={handleTreeChange}
                treeDirty={treeDirty}
                onSave={(updated) => { setSelectedRule(updated); setTreeDirty(false); handleRuleChange(); showToast('Rule saved') }}
                onDelete={() => { setSelectedRule(null); handleRuleChange(); showToast('Rule deleted') }}
                showToast={showToast}
              />
            )}
            {tab === 'test' && <TestPanel rule={selectedRule} />}
            {tab === 'visual' && (
              <TreeEditor tree={draftTree ?? selectedRule.tree} onChange={handleTreeChange} />
            )}
```

- [ ] **Step 2: Make `Editor` consume the shared tree**

In `web/src/components/Editor.tsx`, extend `Props` and use `draftTree` as the source for
the JSON editor instead of its own local-only state.

Update the `Props` interface (lines 6-11):

```tsx
interface Props {
  rule: Rule
  draftTree: any
  onTreeChange: (tree: any) => void
  treeDirty: boolean
  onSave: (rule: Rule) => void
  onDelete: () => void
  showToast: (msg: string, type?: 'success' | 'error') => void
}
```

Replace the `treeJson` state init (line 21) and keep it in sync with `draftTree`:

```tsx
  const [treeJson, setTreeJson] = useState(JSON.stringify(draftTree ?? rule.tree, null, 2))
```

Add an effect to re-serialize when `draftTree` changes from the visual editor:

```tsx
  useEffect(() => {
    // When the visual editor mutates the shared tree, reflect it in the JSON view.
    setTreeJson(JSON.stringify(draftTree ?? rule.tree, null, 2))
  }, [draftTree])
```

In the CodeMirror `onChange` (line 186), also propagate parsed JSON upward so the visual
view stays in sync. Replace `onChange={setTreeJson}`:

```tsx
          onChange={(val) => {
            setTreeJson(val)
            try { onTreeChange(JSON.parse(val)) } catch { /* keep last valid tree */ }
          }}
```

In `handleSave` (lines 41-49), parse from `treeJson` as before (unchanged), then send.
Add a dirty indicator near the Save button (line 208-212):

```tsx
      <div className="actions">
        {treeDirty && <span className="unsaved-indicator">● unsaved changes</span>}
        <button className="primary" onClick={handleSave} disabled={saving}>
          {saving ? 'Saving...' : 'Save'}
        </button>
      </div>
```

Add the style to `global.css`:

```css
.unsaved-indicator { color: var(--warning, #d29922); font-size: 12px; margin-right: 8px; }
```

- [ ] **Step 3: Write a test proving visual edits reach the shared handler**

Create `web/src/components/TreeEditor.test.tsx`:

```tsx
import { describe, it, expect, vi } from 'vitest'
import { render, screen, fireEvent } from '@testing-library/react'
import TreeEditor from './TreeEditor'

describe('TreeEditor write-back (GAP-021)', () => {
  it('calls onChange when a value node is edited', () => {
    const onChange = vi.fn()
    const tree = { value: true }
    render(<TreeEditor tree={tree} onChange={onChange} />)
    const input = screen.getByPlaceholderText(/value/i)
    fireEvent.change(input, { target: { value: 'false' } })
    expect(onChange).toHaveBeenCalled()
  })
})
```

> Note: ReactFlow needs the `ResizeObserver`/`matchMedia` stubs added in Task 0 setup.

- [ ] **Step 4: Run tests + build**

Run: `cd web && npm run test && npm run build && cd ..`
Expected: PASS + build success.

> If `npm run build` (tsc) complains about the changed `Editor` props, update the
> `<Editor .../>` usage in `App.tsx` to pass all new props (done in Step 1).

- [ ] **Step 5: Commit**

```bash
git add web/src/App.tsx web/src/components/Editor.tsx web/src/components/TreeEditor.test.tsx web/src/styles/global.css
git commit -m "feat(web): wire visual tree editor writes via shared draft state (GAP-021)"
```

---

## Plan 06 Exit Gate

```bash
cd web && npm install && npm run test && npm run build && cd ..
go build ./...
go test ./... -count=1
```

All green: Vitest tests pass, `tsc`+`vite build` succeed, Go still builds & tests.

---

## Gaps closed by this plan

- **GAP-020** — debounced rule-ID availability check ✅
- **GAP-021** — visual tree editor is wired for writes (shared draft state) ✅
- **GAP-022** — node-level structural version diff (+ new single-version endpoint) ✅
- Bonus: frontend test harness (Vitest) now exists for all future FE work ✅

## Docs to update later (Plan 08)
`frontend.md` (merged frontend doc: shared draft-tree state, visual editor now writes),
`api-reference.md` (new `GET /rules/{id}/versions/{version}`), `development-guide.md`
(frontend test command `npm run test`).
