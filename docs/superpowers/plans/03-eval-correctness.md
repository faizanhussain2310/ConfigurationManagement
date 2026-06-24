# Plan 03 — Evaluation Correctness & API Contract Implementation Plan

> **For agentic workers:** Implement task-by-task with TDD. Tick `- [ ]` boxes.
> Commit after each task. Run the Plan Exit Gate before moving on.

**Goal:** Fix engine correctness bugs and standardize the evaluation result envelope:
non-numeric comparisons must fail safe instead of reading as "equal" (GAP-024);
the regex cache must not race-compile (GAP-025); and `EvalResult` must carry a
machine-readable `reason` / `reason_message` instead of stuffing operational strings
into the `path` array (GAP-009 + GAP-026).

**Architecture:** `evalNumericCompare` returns an `(int, bool)` ok-flag; numeric
operators return `false` when either side isn't numeric and the engine records a
`TYPE_MISMATCH` reason. `getCompiledRegex` gains double-checked locking. `EvalResult`
(and `CompositeResult`) gain `Reason` + `ReasonMessage` fields (additive, `omitempty`);
all the places that previously wrote human strings into `path` now set structured
reason codes and leave `path` for tree-traversal steps only. The TypeScript and Go SDK
result types mirror the new fields.

**Tech Stack:** Go 1.22, `regexp`, `sync.RWMutex`, `encoding/json`.

**Module path:** `github.com/faizanhussain/arbiter`

**Reason code vocabulary (canonical — use these exact strings):**

| Constant | Value | Meaning |
|----------|-------|---------|
| `ReasonOutsideSchedule` | `OUTSIDE_SCHEDULE` | Rule outside its `active_from`/`active_until` window |
| `ReasonChildNotFound` | `CHILD_NOT_FOUND` | Composite child rule id does not exist |
| `ReasonNestedComposite` | `NESTED_COMPOSITE_UNSUPPORTED` | Composite referenced another composite |
| `ReasonTreeIncomplete` | `TREE_INCOMPLETE` | Evaluation hit a missing branch/condition |
| `ReasonTypeMismatch` | `TYPE_MISMATCH` | A numeric comparison received a non-numeric operand |
| `ReasonDefaultValue` | `DEFAULT_VALUE` | Returned the rule's configured `default_value` |

---

## Pre-flight (read once)

Files you will touch:
- Modify: `pkg/engine/types.go` (EvalResult fields + reason constants)
- Modify: `pkg/engine/operators.go` (numeric compare, regex lock)
- Modify: `pkg/engine/evaluate.go` (set TREE_INCOMPLETE / DEFAULT_VALUE / TYPE_MISMATCH)
- Modify: `pkg/engine/compose.go` (CompositeResult fields)
- Modify: `pkg/api/handlers.go` (schedule + composite reason codes)
- Modify: `pkg/engine/evaluate_test.go`, `pkg/engine/operators_test.go` (new)
- Modify: `web/src/api/client.ts` (EvalResult type)
- Modify: `sdk/arbiter/types.go` (EvalResult type)

Confirm green baseline: `go test ./... -count=1`.

> **Ordering:** Do Task 1 (constants) first; Tasks 2-4 depend on the constants existing.

---

## Task 1: Add reason constants + EvalResult fields (GAP-009 / GAP-026)

**Files:**
- Modify: `pkg/engine/types.go`

- [ ] **Step 1: Add the fields and constants**

In `pkg/engine/types.go`, replace the `EvalResult` struct (lines 181-188) with:

```go
// Reason codes for EvalResult. These are machine-readable; reserve Path for the
// tree-traversal trail only (do not embed operational strings in Path).
const (
	ReasonOutsideSchedule = "OUTSIDE_SCHEDULE"
	ReasonChildNotFound   = "CHILD_NOT_FOUND"
	ReasonNestedComposite = "NESTED_COMPOSITE_UNSUPPORTED"
	ReasonTreeIncomplete  = "TREE_INCOMPLETE"
	ReasonTypeMismatch    = "TYPE_MISMATCH"
	ReasonDefaultValue    = "DEFAULT_VALUE"
)

// EvalResult is the output of evaluating a rule against a context.
type EvalResult struct {
	Value         any      `json:"value"`
	Path          []string `json:"path"`
	Default       bool     `json:"default"`
	Error         string   `json:"error,omitempty"`
	Elapsed       string   `json:"elapsed"`
	Reason        string   `json:"reason,omitempty"`         // machine-readable code (see Reason* consts)
	ReasonMessage string   `json:"reason_message,omitempty"` // human-readable explanation
}
```

- [ ] **Step 2: Verify it compiles**

Run: `go build ./pkg/engine/`
Expected: success (existing code still compiles; fields are additive).

- [ ] **Step 3: Commit**

```bash
git add pkg/engine/types.go
git commit -m "feat(engine): add reason/reason_message + reason constants to EvalResult (GAP-009/026)"
```

---

## Task 2: Numeric type-mismatch fail-safe (GAP-024)

**Why:** `evalNumericCompare` returns `0` ("equal") when an operand isn't numeric, so
`gte`/`lte` silently pass on bad data (e.g. `age:"unknown" gte 18` → true).

**Files:**
- Modify: `pkg/engine/operators.go:69-94` (`EvalOperator`), `:128-142` (`evalNumericCompare`)
- Create: `pkg/engine/operators_test.go`

- [ ] **Step 1: Write failing tests**

Create `pkg/engine/operators_test.go`:

```go
package engine

import "testing"

func TestNumericCompareTypeMismatchFailsSafe(t *testing.T) {
	cases := []struct {
		op    string
		field any
		cond  any
		want  bool
	}{
		{"gte", "unknown", 18, false}, // string field vs numeric cond → must NOT pass
		{"gt", "unknown", 18, false},
		{"lte", "unknown", 18, false},
		{"lt", "unknown", 18, false},
		{"gte", 20, 18, true},  // valid numeric still works
		{"lte", 10, 18, true},
		{"gt", 20.0, 18.0, true},
	}
	for _, c := range cases {
		got := EvalOperator(c.op, c.field, c.cond, "rule1")
		if got != c.want {
			t.Errorf("EvalOperator(%s, %v, %v) = %v, want %v", c.op, c.field, c.cond, got, c.want)
		}
	}
}

func TestNumericCompareReturnsOk(t *testing.T) {
	if _, ok := evalNumericCompare("x", 1); ok {
		t.Error("non-numeric field must return ok=false")
	}
	cmp, ok := evalNumericCompare(5, 3)
	if !ok || cmp != 1 {
		t.Errorf("evalNumericCompare(5,3) = (%d,%v), want (1,true)", cmp, ok)
	}
}
```

- [ ] **Step 2: Run, confirm fail to compile (signature change expected)**

Run: `go test ./pkg/engine/ -run TestNumericCompare -count=1`
Expected: FAIL — `evalNumericCompare` currently returns a single value, so the
`cmp, ok :=` line won't compile.

- [ ] **Step 3: Change `evalNumericCompare` to return an ok flag**

In `pkg/engine/operators.go`, replace `evalNumericCompare` (lines 128-142):

```go
// evalNumericCompare returns (-1|0|1, true) for a<b, a==b, a>b. The bool is false
// when either operand is not numeric — callers MUST fail the comparison in that case
// rather than treating it as "equal".
func evalNumericCompare(a, b any) (int, bool) {
	fa, aOk := toFloat64(a)
	fb, bOk := toFloat64(b)
	if !aOk || !bOk {
		return 0, false
	}
	if fa < fb {
		return -1, true
	}
	if fa > fb {
		return 1, true
	}
	return 0, true
}
```

- [ ] **Step 4: Update the operators in `EvalOperator`**

Replace the `gt/gte/lt/lte` cases (lines 75-82):

```go
	case "gt":
		cmp, ok := evalNumericCompare(fieldValue, condValue)
		return ok && cmp > 0
	case "gte":
		cmp, ok := evalNumericCompare(fieldValue, condValue)
		return ok && cmp >= 0
	case "lt":
		cmp, ok := evalNumericCompare(fieldValue, condValue)
		return ok && cmp < 0
	case "lte":
		cmp, ok := evalNumericCompare(fieldValue, condValue)
		return ok && cmp <= 0
```

- [ ] **Step 5: Run tests, confirm PASS**

Run: `go test ./pkg/engine/ -count=1`
Expected: PASS (new tests + all existing engine tests).

> If any pre-existing test in `evaluate_test.go` relied on the old "type mismatch ==
> equal" behavior, it should be corrected to expect `false`. Read the failure and fix
> the expectation, not the new logic.

- [ ] **Step 6: Commit**

```bash
git add pkg/engine/operators.go pkg/engine/operators_test.go
git commit -m "fix(engine): numeric type mismatch fails safe instead of equal (GAP-024)"
```

---

## Task 3: Regex cache double-checked locking (GAP-025)

**Files:**
- Modify: `pkg/engine/operators.go:25-44` (`getCompiledRegex`)
- Modify: `pkg/engine/operators_test.go`

- [ ] **Step 1: Add a concurrency test**

Append to `pkg/engine/operators_test.go`:

```go
import "sync" // add to the import block at top of file

func TestGetCompiledRegexConcurrent(t *testing.T) {
	ClearRegexCache()
	const pattern = "^[a-z]+[0-9]{3}$"
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			re, err := getCompiledRegex(pattern)
			if err != nil || re == nil {
				t.Errorf("compile failed: %v", err)
			}
		}()
	}
	wg.Wait()
	// Run with -race to catch the data race this guards against.
}
```

- [ ] **Step 2: Run with the race detector (will currently flag a race window)**

Run: `go test ./pkg/engine/ -run TestGetCompiledRegexConcurrent -race -count=1`
Expected: passes functionally today, but the goal is to eliminate the redundant-compile
window. Proceed to harden it.

- [ ] **Step 3: Implement double-checked locking**

Replace `getCompiledRegex` (lines 25-44):

```go
// getCompiledRegex returns a compiled regex from cache, compiling once under a
// double-checked lock so concurrent first-callers don't each compile and overwrite.
func getCompiledRegex(pattern string) (*regexp.Regexp, error) {
	regexMu.RLock()
	if re, ok := regexCache[pattern]; ok {
		regexMu.RUnlock()
		return re, nil
	}
	regexMu.RUnlock()

	regexMu.Lock()
	defer regexMu.Unlock()
	// Second check: another goroutine may have compiled while we waited for the lock.
	if re, ok := regexCache[pattern]; ok {
		return re, nil
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, err
	}
	regexCache[pattern] = re
	return re, nil
}
```

- [ ] **Step 4: Run tests with race detector**

Run: `go test ./pkg/engine/ -race -count=1`
Expected: PASS, no race warnings.

- [ ] **Step 5: Commit**

```bash
git add pkg/engine/operators.go pkg/engine/operators_test.go
git commit -m "fix(engine): double-checked locking in regex cache (GAP-025)"
```

---

## Task 4: Set reason codes in the engine (GAP-009 / GAP-026 / GAP-024 surface)

**Why:** Populate the new fields where the engine currently returns `default: true`
with no machine-readable reason.

**Files:**
- Modify: `pkg/engine/evaluate.go`
- Modify: `pkg/engine/evaluate_test.go`

- [ ] **Step 1: Write failing tests**

Append to `pkg/engine/evaluate_test.go`:

```go
func TestEvaluateIncompleteTreeSetsReason(t *testing.T) {
	// Branch node missing "then" → TREE_INCOMPLETE.
	tree := []byte(`{"condition":{"field":"x","op":"eq","value":1}}`)
	res := Evaluate(tree, map[string]any{"x": 1}, "r1", nil)
	if res.Reason != ReasonTreeIncomplete {
		t.Fatalf("expected reason %q, got %q", ReasonTreeIncomplete, res.Reason)
	}
	if !res.Default {
		t.Fatal("expected default true")
	}
}

func TestEvaluateDefaultValueSetsReason(t *testing.T) {
	tree := []byte(`{"condition":{"field":"x","op":"eq","value":1}}`)
	res := Evaluate(tree, map[string]any{"x": 1}, "r1", []byte(`"fallback"`))
	if res.Reason != ReasonDefaultValue {
		t.Fatalf("expected reason %q, got %q", ReasonDefaultValue, res.Reason)
	}
	if res.Value != "fallback" {
		t.Fatalf("expected fallback value, got %v", res.Value)
	}
}
```

- [ ] **Step 2: Run, confirm fail**

Run: `go test ./pkg/engine/ -run "TestEvaluateIncompleteTree|TestEvaluateDefaultValue" -count=1`
Expected: FAIL — `Reason` is empty.

- [ ] **Step 3: Set reasons in `Evaluate`**

In `pkg/engine/evaluate.go`, in `Evaluate` (lines 11-44), update the default-value and
final return blocks:

Replace the `if isDefault && defaultValue != nil { ... }` block (lines 26-36):

```go
	if isDefault && defaultValue != nil {
		var defVal any
		if err := json.Unmarshal(defaultValue, &defVal); err == nil {
			return EvalResult{
				Value:         defVal,
				Path:          path,
				Default:       true,
				Reason:        ReasonDefaultValue,
				ReasonMessage: "returned configured default_value",
				Elapsed:       time.Since(start).String(),
			}
		}
	}

	result := EvalResult{
		Value:   value,
		Path:    path,
		Default: isDefault,
		Elapsed: time.Since(start).String(),
	}
	if isDefault {
		result.Reason = ReasonTreeIncomplete
		result.ReasonMessage = "evaluation reached an incomplete branch"
	}
	return result
```

Delete the old final `return EvalResult{...}` (the one that was at lines 38-43) since the
block above now returns.

- [ ] **Step 4: Run tests, confirm PASS**

Run: `go test ./pkg/engine/ -count=1`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add pkg/engine/evaluate.go pkg/engine/evaluate_test.go
git commit -m "feat(engine): set TREE_INCOMPLETE/DEFAULT_VALUE reasons (GAP-009)"
```

---

## Task 5: Reason codes at the API layer (GAP-026)

**Why:** The handlers currently put `"rule outside scheduled activation window"` and
`"child rule not found: X"` into `path`. Move them to `reason`/`reason_message`.

**Files:**
- Modify: `pkg/api/handlers.go` (EvaluateRule schedule block, BatchEvaluate schedule
  block, evaluateComposite child errors)
- Modify: `pkg/engine/compose.go` (CompositeResult gains Reason fields; CompositeChild
  error path uses reasons)

- [ ] **Step 1: Add reason fields to `CompositeResult`**

In `pkg/engine/compose.go`, update `CompositeResult` (lines 16-21):

```go
type CompositeResult struct {
	Value         any              `json:"value"`
	Results       []CompositeChild `json:"results"`
	Default       bool             `json:"default"`
	Elapsed       string           `json:"elapsed"`
	Reason        string           `json:"reason,omitempty"`
	ReasonMessage string           `json:"reason_message,omitempty"`
}
```

- [ ] **Step 2: Update the schedule block in `EvaluateRule`**

In `pkg/api/handlers.go`, replace the schedule block (lines 214-230) so the message goes
to `Reason`/`ReasonMessage`, not `path`:

```go
	// Check schedule
	if !rule.IsScheduleActive() {
		result := engine.EvalResult{
			Value:         nil,
			Path:          []string{},
			Default:       true,
			Reason:        engine.ReasonOutsideSchedule,
			ReasonMessage: "rule is outside its scheduled activation window",
			Elapsed:       "0s",
		}
		if rule.DefaultValue != nil {
			var defVal any
			if err := json.Unmarshal(rule.DefaultValue, &defVal); err == nil {
				result.Value = defVal
			}
		}
		writeJSON(w, http.StatusOK, result)
		return
	}
```

- [ ] **Step 3: Update the schedule block in `BatchEvaluate`**

Replace the `if !rule.IsScheduleActive()` block (lines 302-312):

```go
			if !rule.IsScheduleActive() {
				ch <- indexedResult{idx, batchResult{
					RuleID: ruleID,
					Result: engine.EvalResult{
						Path:          []string{},
						Default:       true,
						Reason:        engine.ReasonOutsideSchedule,
						ReasonMessage: "rule is outside its scheduled activation window",
						Elapsed:       "0s",
					},
				}}
				return
			}
```

- [ ] **Step 4: Update composite child error paths in `evaluateComposite`**

Replace the three child-error blocks (lines 338-367):

```go
		child, err := h.Store.GetRule(r.Context(), childID)
		if err != nil {
			children = append(children, engine.CompositeChild{
				RuleID: childID,
				Result: engine.EvalResult{
					Path:          []string{},
					Reason:        engine.ReasonChildNotFound,
					ReasonMessage: "child rule not found: " + childID,
				},
			})
			continue
		}

		if child.Type == "composite" {
			children = append(children, engine.CompositeChild{
				RuleID: childID,
				Result: engine.EvalResult{
					Path:          []string{},
					Reason:        engine.ReasonNestedComposite,
					ReasonMessage: "nested composite rules are not supported",
				},
			})
			continue
		}

		if !child.IsScheduleActive() {
			children = append(children, engine.CompositeChild{
				RuleID: childID,
				Result: engine.EvalResult{
					Path:          []string{},
					Default:       true,
					Reason:        engine.ReasonOutsideSchedule,
					ReasonMessage: "child rule is outside its scheduled activation window",
					Elapsed:       "0s",
				},
			})
			continue
		}
```

> Note: previously these used `Error:` for "child rule not found" and "nested composite".
> We move them to `Reason`/`ReasonMessage`. Leave `Error` for genuine invalid-tree parse
> failures. Check `CombineResults` `first_match` (compose.go:104-116): it skips children
> where `c.Result.Error == "" && !c.Result.Default`. Since not-found now has empty Error
> and Default=false, it could be wrongly selected. Fix: also skip children with a Reason.

In `pkg/engine/compose.go`, in `CombineResults` `first_match` case (lines 104-116):

```go
	case "first_match":
		matched := false
		for _, c := range children {
			if c.Result.Error == "" && c.Result.Reason == "" && !c.Result.Default {
				value = c.Result.Value
				matched = true
				break
			}
		}
		if !matched {
			isDefault = true
		}
```

- [ ] **Step 5: Build + test**

Run: `go build ./... && go test ./... -count=1`
Expected: success; tests PASS.

> If any existing test asserted `path[0] == "rule outside scheduled activation window"`,
> update it to assert `result.Reason == engine.ReasonOutsideSchedule`.

- [ ] **Step 6: Commit**

```bash
git add pkg/api/handlers.go pkg/engine/compose.go
git commit -m "feat(api): move operational messages from path to reason codes (GAP-026)"
```

---

## Task 6: Mirror reason fields in TS + Go SDK types

**Files:**
- Modify: `web/src/api/client.ts:34-40` (`EvalResult`)
- Modify: `sdk/arbiter/types.go` (read first to find EvalResult)

- [ ] **Step 1: Update the TypeScript type**

In `web/src/api/client.ts`, replace the `EvalResult` interface (lines 34-40):

```typescript
export interface EvalResult {
  value: any
  path: string[]
  default: boolean
  error?: string
  elapsed: string
  reason?: string          // machine-readable: OUTSIDE_SCHEDULE | TREE_INCOMPLETE | ...
  reason_message?: string  // human-readable explanation
}
```

- [ ] **Step 2: Update the Go SDK type**

Read `sdk/arbiter/types.go`, find its `EvalResult` struct, and add the same two fields:

```go
	Reason        string `json:"reason,omitempty"`
	ReasonMessage string `json:"reason_message,omitempty"`
```

- [ ] **Step 3: Build both**

Run: `cd web && npm run build && cd .. && cd sdk/arbiter && go build ./... && cd ../..`
Expected: both succeed.

- [ ] **Step 4: Commit**

```bash
git add web/src/api/client.ts sdk/arbiter/types.go
git commit -m "feat(sdk,web): mirror reason/reason_message in result types (GAP-026)"
```

---

## Plan 03 Exit Gate

```bash
go build ./...
go test ./... -race -count=1
cd web && npm run build && cd ..
cd sdk/arbiter && go build ./... && cd ../..
```

All must pass with no `FAIL` and no race warnings.

---

## Gaps closed by this plan

- **GAP-009** — schedule reason is now a structured `OUTSIDE_SCHEDULE` code ✅
- **GAP-024** — numeric type mismatch fails safe ✅
- **GAP-025** — regex cache double-checked locking ✅
- **GAP-026** — consistent `reason`/`reason_message` envelope; `path` reserved for traversal ✅

## Docs to update later (Plan 08)
`api-reference.md` (evaluate response fields, reason code table), `how-it-works.md`
(decision-path vs reason), `operators.md` (type-mismatch semantics for numeric ops).
