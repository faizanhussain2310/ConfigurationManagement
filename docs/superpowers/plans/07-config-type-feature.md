# Plan 07 — Native `config` Rule Type Implementation Plan

> **For agentic workers:** TDD, tick `- [ ]`, commit per task, run the Exit Gate.
> **Depends on:** Plan 03 (reason codes), Plan 04 (validation/locking). This is the
> largest plan; budget accordingly. It touches schema, engine, API, frontend, SDK, WASM.

**Goal:** Add a first-class `config` rule type so a plain key/value config (e.g.
`checkout_button_color = "#FF5733"`) is modeled natively as a typed default value with
an *optional* override tree, instead of forcing every value into a decision tree
(GAP-017). Aligns Arbiter with "configuration management" (LaunchDarkly/Flipt model).

**Architecture:** `config` joins the existing rule types. A config rule stores its
typed default in the existing `default_value` column and an *optional* override tree in
`tree` (a leaf `{"value": ...}` sentinel when there's no override). Two new endpoints:
`GET /api/config/{key}` returns the raw default (no evaluation); `GET /api/config/{key}/evaluate`
evaluates the override tree if present (with context from query params/body) else returns
the default. The dashboard gets a simplified "Config" editor mode. SDK + WASM learn the
type.

**Tech Stack:** Go 1.22, SQLite, React/TS, WASM.

**Module path:** `github.com/faizanhussain/arbiter`

---

## Pre-flight (read once)

Files you will touch:
- Modify: `pkg/store/migrations.go` (extend `type` CHECK constraint)
- Modify: `pkg/engine/validate.go` (validate `config`), `pkg/engine/types.go` (helpers)
- Create: `pkg/api/handlers_config.go`, `pkg/api/routes.go`
- Modify: `pkg/store/seeds.go` (a config example)
- Frontend: `web/src/api/client.ts`, `web/src/components/RuleList.tsx`,
  `web/src/components/Editor.tsx`, new `web/src/components/ConfigEditor.tsx`
- SDK: `sdk/arbiter/client.go`, `sdk/arbiter/types.go`
- WASM: `cmd/wasm/main.go`
- Tests throughout.

Confirm green baseline: `go test ./... -count=1`.

> **CHECK constraint caveat:** SQLite enforces the `type IN (...)` CHECK at write time.
> Because the schema uses `CREATE TABLE IF NOT EXISTS`, an existing DB keeps its OLD
> constraint. For a fresh DB (the common dev case) the new constraint applies. Document
> that upgrading an existing DB requires a manual table rebuild (covered in Task 1 note).

---

## Task 1: Allow `config` in the schema + validation (GAP-017 core)

**Files:**
- Modify: `pkg/store/migrations.go`
- Modify: `pkg/engine/validate.go`
- Modify: `pkg/engine/validate_test.go`

- [ ] **Step 1: Extend the type CHECK constraint**

In `pkg/store/migrations.go`, update both the `rules` table `type` CHECK (line 8) and the
`rule_versions` table has no CHECK (line 26, leave). Change line 8:

```sql
    type TEXT NOT NULL CHECK (type IN ('feature_flag', 'decision_tree', 'kill_switch', 'composite', 'config')),
```

Add a comment block above the schema constant documenting the upgrade path:

```go
// NOTE: SQLite applies CHECK constraints only when a table is first created. An
// existing arbiter.db created before the 'config' type was added will still reject
// type='config'. To upgrade an existing DB, rebuild the rules table:
//   1. ALTER TABLE rules RENAME TO rules_old;
//   2. re-run this schema (creates new rules with the updated CHECK);
//   3. INSERT INTO rules SELECT * FROM rules_old;
//   4. DROP TABLE rules_old;
// Fresh databases get the new constraint automatically.
const schema = `
...
```

- [ ] **Step 2: Write failing validation tests**

Append to `pkg/engine/validate_test.go`:

```go
func TestConfigRuleValidatesWithDefault(t *testing.T) {
	r := &Rule{
		ID: "checkout_color", Name: "Checkout Color", Type: "config", Status: "active",
		Tree:         mustTree(`{"value": "#FF5733"}`), // sentinel leaf, no override
		DefaultValue: mustTree(`"#FF5733"`),
	}
	if err := ValidateRule(r); err != nil {
		t.Fatalf("config rule with default should be valid: %v", err)
	}
}

func TestConfigRuleRequiresDefault(t *testing.T) {
	r := &Rule{
		ID: "no_default", Name: "No Default", Type: "config", Status: "active",
		Tree: mustTree(`{"value": "x"}`),
		// DefaultValue omitted
	}
	if err := ValidateRule(r); err == nil {
		t.Fatal("config rule without default_value should be rejected")
	}
}

func TestConfigRuleWithOverrideTree(t *testing.T) {
	r := &Rule{
		ID: "feature_color", Name: "Feature Color", Type: "config", Status: "active",
		Tree:         mustTree(`{"condition":{"field":"plan","op":"eq","value":"pro"},"then":{"value":"#000"},"else":{"value":"#FFF"}}`),
		DefaultValue: mustTree(`"#FFF"`),
	}
	if err := ValidateRule(r); err != nil {
		t.Fatalf("config rule with override tree should be valid: %v", err)
	}
}
```

- [ ] **Step 3: Run, confirm fail**

Run: `go test ./pkg/engine/ -run TestConfigRule -count=1`
Expected: FAIL — `config` not in `validRuleTypes`, no default requirement.

- [ ] **Step 4: Implement config validation**

In `pkg/engine/validate.go`, add `config` to `validRuleTypes` (line 24-29):

```go
var validRuleTypes = map[string]bool{
	"feature_flag":  true,
	"decision_tree": true,
	"kill_switch":   true,
	"composite":     true,
	"config":        true,
}
```

In `ValidateRule`, add a config-specific rule: it requires a `default_value`, and its
tree is validated like a normal decision tree (a leaf or a branch). Insert after the
composite early-return (after line 58):

```go
	// Config rules require a typed default value; their tree is an optional override
	// (a leaf sentinel when there's no override). Validate the tree as a normal node.
	if r.Type == "config" {
		if len(r.DefaultValue) == 0 || string(r.DefaultValue) == "null" {
			return fmt.Errorf("config rule requires a default_value")
		}
		// fall through to normal node validation below
	}
```

The existing `validateNode` path (lines 60-65) then validates the tree. Completeness
gating from Plan 04 still applies for active config rules with a branch override.

- [ ] **Step 5: Run tests, confirm PASS**

Run: `go test ./pkg/engine/ -count=1`
Expected: PASS.

- [ ] **Step 6: Build + commit**

Run: `go build ./...`
```bash
git add pkg/store/migrations.go pkg/engine/validate.go pkg/engine/validate_test.go
git commit -m "feat(engine): native config rule type with required default (GAP-017)"
```

---

## Task 2: Config API endpoints (GAP-017)

**Files:**
- Create: `pkg/api/handlers_config.go`
- Modify: `pkg/api/routes.go`
- Create: `pkg/api/handlers_config_test.go` (optional integration via httptest)

- [ ] **Step 1: Implement the handlers**

Create `pkg/api/handlers_config.go`:

```go
package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/faizanhussain/arbiter/pkg/engine"
	"github.com/go-chi/chi/v5"
)

// GetConfig handles GET /api/config/{key}. Returns the raw default value of a config
// rule WITHOUT evaluating any override tree. 404 if the key isn't a config rule.
func (h *Handler) GetConfig(w http.ResponseWriter, r *http.Request) {
	key := chi.URLParam(r, "key")
	rule, err := h.Store.GetRule(r.Context(), key)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "config key not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if rule.Type != "config" {
		writeError(w, http.StatusNotFound, "key is not a config (type="+rule.Type+")")
		return
	}
	var value any
	if rule.DefaultValue != nil {
		_ = json.Unmarshal(rule.DefaultValue, &value)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"key":   key,
		"value": value,
	})
}

// EvaluateConfig handles GET/POST /api/config/{key}/evaluate. Evaluates the override
// tree against the provided context (JSON body for POST, none for GET) and returns the
// resolved value, falling back to the default.
func (h *Handler) EvaluateConfig(w http.ResponseWriter, r *http.Request) {
	key := chi.URLParam(r, "key")
	rule, err := h.Store.GetRule(r.Context(), key)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "config key not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if rule.Type != "config" {
		writeError(w, http.StatusNotFound, "key is not a config")
		return
	}

	ctx := map[string]any{}
	if r.Body != nil && r.ContentLength != 0 {
		var body struct {
			Context map[string]any `json:"context"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err == nil && body.Context != nil {
			ctx = body.Context
		}
	}

	if !rule.IsScheduleActive() {
		var def any
		if rule.DefaultValue != nil {
			_ = json.Unmarshal(rule.DefaultValue, &def)
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"key": key, "value": def, "default": true,
			"reason": engine.ReasonOutsideSchedule,
		})
		return
	}

	result := engine.Evaluate(rule.Tree, ctx, rule.ID, rule.DefaultValue)
	writeJSON(w, http.StatusOK, map[string]any{
		"key":     key,
		"value":   result.Value,
		"default": result.Default,
		"reason":  result.Reason,
	})
}
```

- [ ] **Step 2: Register routes**

In `pkg/api/routes.go`, after the rules routes block (after the `r.Route("/api/rules/{id}", ...)`
closes, around line 83), add a public config group (read-only; gate with API key like
evaluate if desired):

```go
	// Config convenience endpoints (read). Same opt-in API-key gate as evaluate.
	r.Route("/api/config/{key}", func(r chi.Router) {
		r.Group(func(r chi.Router) {
			r.Use(APIKeyOrPublic(s, authCfg)) // from Plan 01
			r.Get("/", h.GetConfig)
			r.Get("/evaluate", h.EvaluateConfig)
			r.Post("/evaluate", h.EvaluateConfig)
		})
	})
```

> If running Plan 07 before Plan 01, drop the `APIKeyOrPublic` wrapper and register the
> routes directly. The recommended order runs 01 first.

- [ ] **Step 3: Add a config seed example**

In `pkg/store/seeds.go`, add to the `seedRules()` slice (before the closing `}`):

```go
		{
			ID:          "checkout_button_color",
			Name:        "Checkout Button Color",
			Description: "Hex color for the checkout button; overridable per plan",
			Type:        "config",
			Tree: toJSON(map[string]any{
				"condition": map[string]any{"field": "plan", "op": "eq", "value": "enterprise"},
				"then":      map[string]any{"value": "#0A0A0A"},
				"else":      map[string]any{"value": "#FF5733"},
			}),
			DefaultValue: toJSON("#FF5733"),
			Status:       "active",
		},
```

- [ ] **Step 4: Build + smoke test**

Run: `go build ./...`
```bash
rm -f arbiter.db; go run ./cmd/arbiter & sleep 2
curl -s localhost:8080/api/config/checkout_button_color | python3 -m json.tool
curl -s 'localhost:8080/api/config/checkout_button_color/evaluate' -XPOST -d '{"context":{"plan":"enterprise"}}' | python3 -m json.tool
kill %1
```
Expected: first returns `value: "#FF5733"`; second returns `value: "#0A0A0A"`.

- [ ] **Step 5: Commit**

```bash
git add pkg/api/handlers_config.go pkg/api/routes.go pkg/store/seeds.go
git commit -m "feat(api): GET /api/config/{key} + /evaluate endpoints (GAP-017)"
```

---

## Task 3: Frontend support for the config type

**Files:**
- Modify: `web/src/api/client.ts` (type union + config calls)
- Modify: `web/src/components/RuleList.tsx`, `web/src/components/Editor.tsx`
- Create: `web/src/components/ConfigEditor.tsx`

- [ ] **Step 1: Extend the TS types**

In `web/src/api/client.ts`, add `'config'` to the `Rule.type` union (line 22):

```typescript
  type: 'feature_flag' | 'decision_tree' | 'kill_switch' | 'composite' | 'config'
```

Add config API calls near the rules section:

```typescript
  getConfig: (key: string) => request<{ key: string; value: any }>(`/config/${key}`),
  evaluateConfig: (key: string, context: Record<string, any> = {}) =>
    request<{ key: string; value: any; default: boolean }>(`/config/${key}/evaluate`, {
      method: 'POST', body: JSON.stringify({ context }),
    }),
```

- [ ] **Step 2: Add `config` to the type selectors**

In `web/src/components/RuleList.tsx` (the create form `<select>`, lines 66-70) and
`web/src/components/Editor.tsx` (lines 125-130), add:

```tsx
              <option value="config">Config</option>
```

In `RuleList.tsx` `handleCreate` default tree (line 28), give config a sensible default
leaf:

```tsx
        tree: newType === 'config'
          ? { value: '' }
          : { value: newType === 'feature_flag' || newType === 'kill_switch' ? false : '' },
        default_value: newType === 'config' ? '' : undefined,
```

- [ ] **Step 3: Simplified config editor (optional view)**

Create `web/src/components/ConfigEditor.tsx` — a lightweight editor that shows the typed
default prominently and lets the user optionally "Add override rule" (revealing the
existing tree JSON editor). For v1, keep it minimal:

```tsx
import { Rule } from '../api/client'

interface Props {
  rule: Rule
  defaultJson: string
  onDefaultChange: (val: string) => void
}

// ConfigEditor renders the typed default value of a config rule prominently. The
// override tree is still edited via the main JSON editor in Editor.tsx.
export default function ConfigEditor({ rule, defaultJson, onDefaultChange }: Props) {
  return (
    <div className="card">
      <label style={{ fontSize: 12, fontWeight: 500, display: 'block', marginBottom: 4 }}>
        Config Default Value ({rule.id})
      </label>
      <input
        value={defaultJson}
        onChange={e => onDefaultChange(e.target.value)}
        placeholder='e.g. "#FF5733", 42, true'
        style={{ width: '100%' }}
      />
      <p style={{ fontSize: 11, color: 'var(--text-muted)', marginTop: 4 }}>
        This value is returned by <code>GET /api/config/{rule.id}</code> with no evaluation.
        Add an override tree below to vary it by context.
      </p>
    </div>
  )
}
```

In `Editor.tsx`, when `type === 'config'`, render `<ConfigEditor>` above the tree editor
(wire `defaultJson`/`setDefaultJson` which already exist at lines 22-24). This is additive.

- [ ] **Step 4: Build**

Run: `cd web && npm run build && cd ..`
Expected: success.

- [ ] **Step 5: Commit**

```bash
git add web/src/api/client.ts web/src/components/RuleList.tsx web/src/components/Editor.tsx web/src/components/ConfigEditor.tsx
git commit -m "feat(web): config rule type — selectors + config editor (GAP-017)"
```

---

## Task 4: SDK + WASM support for config

**Files:**
- Modify: `sdk/arbiter/client.go`, `sdk/arbiter/types.go`
- Modify: `cmd/wasm/main.go`

- [ ] **Step 1: Read `sdk/arbiter/client.go` + `types.go`** to learn the client shape
  and how rule types are referenced.

- [ ] **Step 2: Add `GetConfig`/`EvaluateConfig` to the SDK**

Add methods mirroring the HTTP endpoints (follow the existing method style in
`client.go` — same base URL, same error handling). Example:

```go
// GetConfig returns the raw default value of a config rule.
func (c *Client) GetConfig(ctx context.Context, key string) (any, error) {
	var out struct {
		Key   string `json:"key"`
		Value any    `json:"value"`
	}
	if err := c.get(ctx, "/api/config/"+key, &out); err != nil {
		return nil, err
	}
	return out.Value, nil
}
```

(Adapt `c.get` to whatever helper the SDK already uses — read the file first.)

- [ ] **Step 3: WASM — confirm `config` rules validate/evaluate**

`cmd/wasm/main.go` exposes `evaluate` and `validateRule`. Since `config` rules use the
same `engine.Evaluate` + `engine.ValidateRule`, no signature change is needed — but
verify the WASM build still compiles after the engine changes:

Run: `make wasm`
Expected: `Built wasm/arbiter.wasm (...)` with no errors.

- [ ] **Step 4: Build SDK + test**

Run: `cd sdk/arbiter && go build ./... && go test ./... -count=1 && cd ../..`
Expected: success.

- [ ] **Step 5: Commit**

```bash
git add sdk/arbiter/ wasm/
git commit -m "feat(sdk,wasm): config type support + rebuild (GAP-017)"
```

---

## Plan 07 Exit Gate

```bash
go build ./...
go test ./... -count=1
make wasm
cd web && npm run build && npm run test && cd ..
cd sdk/arbiter && go build ./... && cd ../..
```

All green.

---

## Gaps closed by this plan

- **GAP-017** — native `config` rule type with raw-value + optional override endpoints ✅

## Docs to update later (Plan 08)
`README.md` (types list + thesis), `api-reference.md` (`config` type + `/api/config/*`),
`data-model.md` (`type` enum, seed example, upgrade note for CHECK), `how-it-works.md`
(config vs decision tree mental model), `competitive-landscape.md` (config-management
positioning now real).
