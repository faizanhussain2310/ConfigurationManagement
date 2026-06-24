# Plan 04 — Data Integrity & Concurrency Implementation Plan

> **For agentic workers:** TDD, tick `- [ ]`, commit per task, run the Exit Gate.
> **Depends on:** Plan 03 (uses `engine.ReasonTreeIncomplete`). Run Plan 03 first.

**Goal:** Prevent lost updates with optimistic locking (GAP-003); retry transient
`SQLITE_BUSY` writes (GAP-010 DB half); make rule duplication O(1) and unbounded
(GAP-027); and block activation of incomplete decision trees (GAP-005).

**Architecture:** `rules` already has a `version` integer. `UpdateRule` adds a
`WHERE id=? AND version=?` guard; a mismatch returns a sentinel `ErrVersionConflict`
surfaced as HTTP 409. A small `withWriteRetry` helper wraps write execs and retries
only on busy errors. `DuplicateRule`'s probe loop is replaced by a random hex suffix.
`ValidateRule` gains a completeness walk that runs only when `status == "active"`.

**Tech Stack:** Go 1.22, `modernc.org/sqlite`, `crypto/rand`, `errors`.

**Module path:** `github.com/faizanhussain/arbiter`

---

## Pre-flight (read once)

Files you will touch:
- Modify: `pkg/store/sqlite.go` (UpdateRule locking, withWriteRetry)
- Create: `pkg/store/errors.go` (ErrVersionConflict)
- Modify: `pkg/api/handlers.go` (UpdateRule → 409 on conflict)
- Modify: `pkg/api/handlers_duplicate.go` (O(1) suffix)
- Modify: `pkg/engine/validate.go` (validateCompleteness)
- Modify: `pkg/store/sqlite_test.go`, `pkg/engine/validate_test.go` (create if absent)
- Modify: `web/src/components/Editor.tsx`, `web/src/api/client.ts` (send version, handle 409)

Confirm green baseline: `go test ./... -count=1`.

---

## Task 1: Optimistic locking on rule updates (GAP-003)

**Files:**
- Create: `pkg/store/errors.go`
- Modify: `pkg/store/sqlite.go` (`UpdateRule`, lines 186-235)
- Modify: `pkg/store/sqlite_test.go`

- [ ] **Step 1: Define the sentinel error**

Create `pkg/store/errors.go`:

```go
package store

import "errors"

// ErrVersionConflict is returned by UpdateRule when the caller's expected version
// does not match the current row version (optimistic locking — GAP-003).
var ErrVersionConflict = errors.New("version conflict: rule was modified by someone else")
```

- [ ] **Step 2: Write failing test**

Append to `pkg/store/sqlite_test.go` (it uses `newTestStore` from Plan 01 Task 3; if you
are running this plan without Plan 01, add the helper — see note at end of this task):

```go
func TestUpdateRuleOptimisticLock(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	r := &engine.Rule{
		ID: "lock_test", Name: "Lock Test", Type: "feature_flag",
		Tree: json.RawMessage(`{"value": true}`), Status: "active",
	}
	if err := s.CreateRule(ctx, r, "tester"); err != nil {
		t.Fatalf("create: %v", err)
	}
	// r.Version == 1 now.

	// Simulate two readers both holding version 1.
	first := &engine.Rule{ID: "lock_test", Name: "First Edit", Type: "feature_flag",
		Tree: json.RawMessage(`{"value": false}`), Status: "active", Version: 1}
	if err := s.UpdateRule(ctx, first, "editorA"); err != nil {
		t.Fatalf("first update should succeed: %v", err)
	}

	// Second editor still thinks it's version 1 → must conflict.
	second := &engine.Rule{ID: "lock_test", Name: "Second Edit", Type: "feature_flag",
		Tree: json.RawMessage(`{"value": true}`), Status: "active", Version: 1}
	err := s.UpdateRule(ctx, second, "editorB")
	if err != store.ErrVersionConflict {
		t.Fatalf("expected ErrVersionConflict, got %v", err)
	}
}

func TestUpdateRuleVersionZeroSkipsCheck(t *testing.T) {
	// Version 0 (not supplied by client) preserves legacy last-write-wins so older
	// callers and imports keep working.
	s := newTestStore(t)
	ctx := context.Background()
	r := &engine.Rule{ID: "v0", Name: "V0", Type: "feature_flag",
		Tree: json.RawMessage(`{"value": true}`), Status: "active"}
	_ = s.CreateRule(ctx, r, "t")
	upd := &engine.Rule{ID: "v0", Name: "Updated", Type: "feature_flag",
		Tree: json.RawMessage(`{"value": false}`), Status: "active", Version: 0}
	if err := s.UpdateRule(ctx, upd, "t"); err != nil {
		t.Fatalf("version 0 should skip the check: %v", err)
	}
}
```

Ensure the test file imports `encoding/json` and the `store`/`engine` packages.

- [ ] **Step 3: Run, confirm fail**

Run: `go test ./pkg/store/ -run TestUpdateRule -count=1`
Expected: FAIL — no version check yet (`second` update succeeds).

- [ ] **Step 4: Add the version guard to `UpdateRule`**

In `pkg/store/sqlite.go`, in `UpdateRule` (lines 186-235), after reading `currentVersion`
(line 196) add the conflict check, and make the UPDATE conditional on version.

Replace the block from line 194 (`// Get current version`) through the UPDATE exec
(line 218) with:

```go
	// Get current version
	var currentVersion int
	err = tx.QueryRowContext(ctx, `SELECT version FROM rules WHERE id = ?`, r.ID).Scan(&currentVersion)
	if err != nil {
		return fmt.Errorf("rule not found: %w", err)
	}

	// Optimistic locking (GAP-003): if the caller supplied a version (>0) and it
	// doesn't match the current row, someone else updated in between.
	if r.Version > 0 && r.Version != currentVersion {
		return ErrVersionConflict
	}

	newVersion := currentVersion + 1
	now := time.Now().UTC()

	if r.Environment == "" {
		r.Environment = "production"
	}

	res, err := tx.ExecContext(ctx,
		`UPDATE rules SET name=?, description=?, type=?, version=?, tree=?, default_value=?, status=?, environment=?, active_from=?, active_until=?, updated_at=?
		 WHERE id=? AND version=?`,
		r.Name, r.Description, r.Type, newVersion,
		string(r.Tree), nullableString(r.DefaultValue),
		r.Status, r.Environment, nullableTime(r.ActiveFrom), nullableTime(r.ActiveUntil),
		now, r.ID, currentVersion,
	)
	if err != nil {
		return fmt.Errorf("update rule: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		// Row changed between SELECT and UPDATE (race) → treat as conflict.
		return ErrVersionConflict
	}
```

Keep the rest of the function (version-snapshot INSERT, `r.Version = newVersion`, commit)
unchanged.

- [ ] **Step 5: Run tests, confirm PASS**

Run: `go test ./pkg/store/ -run TestUpdateRule -count=1`
Expected: PASS.

- [ ] **Step 6: Surface 409 in the handler**

In `pkg/api/handlers.go`, in `UpdateRule` (lines 156-163), handle the conflict:

```go
	if err := h.Store.UpdateRule(r.Context(), &rule, getUsername(r)); err != nil {
		if errors.Is(err, store.ErrVersionConflict) {
			writeError(w, http.StatusConflict, "rule was modified by another user; reload and retry")
			return
		}
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "rule not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
```

`store` is already imported in `handlers.go` (line 12).

- [ ] **Step 7: Build + test**

Run: `go build ./... && go test ./pkg/store/ ./pkg/api/ -count=1`
Expected: success.

- [ ] **Step 8: Commit**

```bash
git add pkg/store/errors.go pkg/store/sqlite.go pkg/api/handlers.go pkg/store/sqlite_test.go
git commit -m "feat(store): optimistic locking on rule updates → 409 (GAP-003)"
```

> **If running this plan standalone (without Plan 01):** add this helper to
> `pkg/store/sqlite_test.go` if it doesn't already exist:
> ```go
> func newTestStore(t *testing.T) *store.Store {
> 	t.Helper()
> 	s, err := store.New(t.TempDir() + "/test.db")
> 	if err != nil { t.Fatalf("open store: %v", err) }
> 	t.Cleanup(func() { s.Close() })
> 	return s
> }
> ```

---

## Task 2: Send & handle the version in the frontend (GAP-003 client half)

**Files:**
- Modify: `web/src/api/client.ts` (`updateRule` already sends the whole rule; ensure version included)
- Modify: `web/src/components/Editor.tsx`

- [ ] **Step 1: Include `version` in the update payload**

In `web/src/components/Editor.tsx`, in `handleSave` (lines 63-73), add `version: rule.version`:

```typescript
      const updated = await api.updateRule(rule.id, {
        name,
        description,
        type: type as any,
        status: status as any,
        environment,
        tree,
        default_value: defaultValue,
        active_from: activeFrom || null,
        active_until: activeUntil || null,
        version: rule.version, // optimistic lock (GAP-003)
      })
```

- [ ] **Step 2: Handle the 409 with a clear message**

In the same `catch (err: any)` block (line 75-76), the error message from the server is
already surfaced via `showToast(err.message, 'error')`. Improve it: detect 409 text and
prompt a reload. Replace the catch:

```typescript
    } catch (err: any) {
      if (String(err.message).includes('modified by another user')) {
        showToast('This rule changed on the server. Reload to get the latest version before saving.', 'error')
      } else {
        showToast(err.message, 'error')
      }
    } finally {
```

- [ ] **Step 3: Build**

Run: `cd web && npm run build && cd ..`
Expected: success.

- [ ] **Step 4: Commit**

```bash
git add web/src/components/Editor.tsx
git commit -m "feat(web): send rule version and handle 409 conflict (GAP-003)"
```

---

## Task 3: Retry transient SQLITE_BUSY writes (GAP-010 DB half)

**Why:** Cross-process contention (a migration tool / second instance) can surface
`SQLITE_BUSY`. Retry a few times with backoff; fail other errors immediately.

**Files:**
- Modify: `pkg/store/sqlite.go` (add `withWriteRetry`, wrap key write execs)
- Modify: `pkg/store/sqlite_test.go`

- [ ] **Step 1: Add the retry helper**

In `pkg/store/sqlite.go`, add near the bottom (Helpers section). Add `"strings"` and
`"time"` imports if needed (`time` already imported):

```go
// isBusyErr reports whether an error is a transient SQLite busy/locked error worth
// retrying. modernc.org/sqlite surfaces these in the error message.
func isBusyErr(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "sqlite_busy") ||
		strings.Contains(msg, "database is locked") ||
		strings.Contains(msg, "database table is locked")
}

// withWriteRetry runs fn, retrying up to 3 times with linear backoff (50/100/150ms)
// ONLY on transient busy errors. All other errors return immediately.
func withWriteRetry(fn func() error) error {
	var err error
	for attempt := 0; attempt < 4; attempt++ {
		err = fn()
		if err == nil || !isBusyErr(err) {
			return err
		}
		time.Sleep(time.Duration(50*(attempt+1)) * time.Millisecond)
	}
	return err
}
```

Add `"strings"` to the import block in `sqlite.go`.

- [ ] **Step 2: Wrap the transaction-based writers**

Wrap the body of `CreateRule`, `UpdateRule`, `RollbackToVersion`, and `DuplicateRule`
transaction logic in `withWriteRetry`. The minimal-risk approach: extract each existing
body into a closure. Example for `CreateRule` (lines 90-134) — wrap the existing logic:

```go
func (s *Store) CreateRule(ctx context.Context, r *engine.Rule, modifiedBy string) error {
	return withWriteRetry(func() error {
		tx, err := s.writeDB.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		// ... existing body unchanged ...
		return tx.Commit()
	})
}
```

Apply the same wrapping pattern to `UpdateRule`, `RollbackToVersion`, `DuplicateRule`,
and the single-statement writers `DeleteRule`, `InsertEvalHistory`, `DeleteWebhook`,
`CreateWebhook`. For single-statement writers wrap just the `ExecContext` call, e.g.:

```go
func (s *Store) DeleteRule(ctx context.Context, id string) error {
	var result sql.Result
	err := withWriteRetry(func() error {
		var e error
		result, e = s.writeDB.ExecContext(ctx, `DELETE FROM rules WHERE id = ?`, id)
		return e
	})
	if err != nil {
		return err
	}
	n, _ := result.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	s.pruneCounters.Delete(id)
	return nil
}
```

> Keep changes mechanical and behavior-preserving. The retry only triggers on busy errors;
> normal operation is unchanged.

- [ ] **Step 3: Add a unit test for the helper**

Append to `pkg/store/sqlite_test.go`:

```go
func TestWithWriteRetryNonBusyFailsFast(t *testing.T) {
	calls := 0
	err := store.WithWriteRetryForTest(func() error {
		calls++
		return errors.New("constraint violation")
	})
	if err == nil {
		t.Fatal("expected error")
	}
	if calls != 1 {
		t.Fatalf("non-busy error must not retry; got %d calls", calls)
	}
}

func TestWithWriteRetryBusyRetries(t *testing.T) {
	calls := 0
	err := store.WithWriteRetryForTest(func() error {
		calls++
		if calls < 3 {
			return errors.New("SQLITE_BUSY: database is locked")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("expected eventual success, got %v", err)
	}
	if calls != 3 {
		t.Fatalf("expected 3 attempts, got %d", calls)
	}
}
```

Add an exported test shim in `pkg/store/sqlite.go`:

```go
// WithWriteRetryForTest exposes withWriteRetry for tests.
func WithWriteRetryForTest(fn func() error) error { return withWriteRetry(fn) }
```

Add `"errors"` import to the test file.

- [ ] **Step 4: Build + test**

Run: `go build ./... && go test ./pkg/store/ -count=1`
Expected: success.

- [ ] **Step 5: Commit**

```bash
git add pkg/store/sqlite.go pkg/store/sqlite_test.go
git commit -m "feat(store): bounded retry on transient SQLITE_BUSY writes (GAP-010)"
```

---

## Task 4: O(1) duplicate rule ID (GAP-027)

**Why:** The probe loop does up to 10 DB round-trips, caps at 10 copies, and
`string(rune('0'+i))` breaks for i≥10.

**Files:**
- Modify: `pkg/api/handlers_duplicate.go`

- [ ] **Step 1: Replace the probe loop with a random suffix**

Replace the entire body of `DuplicateRule` in `pkg/api/handlers_duplicate.go`:

```go
package api

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"

	"github.com/go-chi/chi/v5"
)

// DuplicateRule handles POST /api/rules/:id/duplicate. Generates a collision-resistant
// copy ID in O(1) with no probing loop (GAP-027).
func (h *Handler) DuplicateRule(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")

	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to generate copy id")
		return
	}
	newID := id + "-copy-" + hex.EncodeToString(b) // e.g. pricing_tier-copy-a3f9b2c1

	rule, err := h.Store.DuplicateRule(r.Context(), id, newID, getUsername(r))
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}

	writeJSON(w, http.StatusCreated, rule)
}
```

- [ ] **Step 2: Build + smoke test**

Run: `go build ./...`
Expected: success.

Optional runtime check:
```bash
go run ./cmd/arbiter & sleep 2
TOKEN=$(curl -s -XPOST localhost:8080/api/auth/login -d '{"username":"admin","password":"admin"}' | python3 -c 'import sys,json;print(json.load(sys.stdin)["token"])')
curl -s -XPOST localhost:8080/api/rules/pricing_tier/duplicate -H "Authorization: Bearer $TOKEN" | python3 -c 'import sys,json;print(json.load(sys.stdin)["id"])'
kill %1
```
Expected: prints something like `pricing_tier-copy-<8 hex chars>`.

- [ ] **Step 3: Commit**

```bash
git add pkg/api/handlers_duplicate.go
git commit -m "feat(api): O(1) random-suffix duplicate IDs, remove 10-copy cap (GAP-027)"
```

---

## Task 5: Activation completeness guardrail (GAP-005)

**Why:** A branch node missing `Condition`/`Then`/`Else` can be saved as `active` and
silently returns `null + default` at eval time. Block activation of incomplete trees,
while keeping `draft` saves permissive.

**Files:**
- Modify: `pkg/engine/validate.go`
- Create/Modify: `pkg/engine/validate_test.go`

- [ ] **Step 1: Write failing tests**

Create `pkg/engine/validate_test.go` (or append):

```go
package engine

import (
	"encoding/json"
	"testing"
)

func mustTree(s string) json.RawMessage { return json.RawMessage(s) }

func TestActiveRuleRejectsIncompleteTree(t *testing.T) {
	// Branch node with a condition but no then/else.
	r := &Rule{
		ID: "r", Name: "R", Type: "decision_tree", Status: "active",
		Tree: mustTree(`{"condition":{"field":"x","op":"eq","value":1}}`),
	}
	if err := ValidateRule(r); err == nil {
		t.Fatal("expected active rule with incomplete tree to be rejected")
	}
}

func TestDraftRuleAllowsIncompleteTree(t *testing.T) {
	r := &Rule{
		ID: "r", Name: "R", Type: "decision_tree", Status: "draft",
		Tree: mustTree(`{"condition":{"field":"x","op":"eq","value":1}}`),
	}
	if err := ValidateRule(r); err != nil {
		t.Fatalf("draft incomplete tree should be allowed: %v", err)
	}
}

func TestActiveRuleAllowsCompleteTree(t *testing.T) {
	r := &Rule{
		ID: "r", Name: "R", Type: "decision_tree", Status: "active",
		Tree: mustTree(`{"condition":{"field":"x","op":"eq","value":1},"then":{"value":true},"else":{"value":false}}`),
	}
	if err := ValidateRule(r); err != nil {
		t.Fatalf("complete active tree should pass: %v", err)
	}
}
```

- [ ] **Step 2: Run, confirm fail**

Run: `go test ./pkg/engine/ -run "TestActiveRule|TestDraftRule" -count=1`
Expected: FAIL — `TestActiveRuleRejectsIncompleteTree` fails (currently permissive).

- [ ] **Step 3: Implement `validateCompleteness` + gate it**

In `pkg/engine/validate.go`, in `ValidateRule`, after the `validateNode` call (line 65),
gate completeness on active status. Replace lines 60-66:

```go
	var root Node
	if err := json.Unmarshal(r.Tree, &root); err != nil {
		return fmt.Errorf("invalid tree JSON: %w", err)
	}

	if err := validateNode(&root, 0); err != nil {
		return err
	}

	// Completeness is enforced only when activating. Drafts may be incomplete so
	// users can save work-in-progress trees (GAP-005).
	if r.Status == "active" {
		if err := validateCompleteness(&root, 0); err != nil {
			return fmt.Errorf("rule cannot be activated with an incomplete tree: %w", err)
		}
	}
	return nil
}

// validateCompleteness walks the tree and errors if any branch node is missing a
// condition, then, or else. Leaf nodes (with a value) are always complete.
func validateCompleteness(n *Node, depth int) error {
	if depth > MaxTreeDepth {
		return fmt.Errorf("tree exceeds maximum depth of %d", MaxTreeDepth)
	}
	if n.IsLeaf() {
		return nil
	}
	if n.Condition == nil {
		return fmt.Errorf("branch node is missing a condition")
	}
	if n.Then == nil {
		return fmt.Errorf("branch node is missing a 'then' child")
	}
	if n.Else == nil {
		return fmt.Errorf("branch node is missing an 'else' child")
	}
	if err := validateCompleteness(n.Then, depth+1); err != nil {
		return err
	}
	return validateCompleteness(n.Else, depth+1)
}
```

> Composite rules return early at line 56-58 (`ValidateCompositeTree`) and never reach
> this code, which is correct — composites don't have then/else trees.

- [ ] **Step 4: Run tests, confirm PASS**

Run: `go test ./pkg/engine/ -count=1`
Expected: PASS.

> **Watch out:** the seed rules in `pkg/store/seeds.go` and the example JSON files are
> complete, so seeding still works. If any existing test creates an `active` rule with an
> incomplete tree, update that test to use `status: "draft"` or complete the tree.

- [ ] **Step 5: Build + full test**

Run: `go build ./... && go test ./... -count=1`
Expected: success.

- [ ] **Step 6: Commit**

```bash
git add pkg/engine/validate.go pkg/engine/validate_test.go
git commit -m "feat(engine): block activation of incomplete trees, drafts stay permissive (GAP-005)"
```

---

## Plan 04 Exit Gate

```bash
go build ./...
go test ./... -count=1
cd web && npm run build && cd ..
```

All green, no `FAIL`.

---

## Gaps closed by this plan

- **GAP-003** — optimistic locking on rule updates (server 409 + client handling) ✅
- **GAP-005** — incomplete trees cannot be activated (drafts still saveable) ✅
- **GAP-010 (DB half)** — bounded retry on transient `SQLITE_BUSY` ✅
- **GAP-027** — O(1) random-suffix duplicate IDs, cap removed, rune bug fixed ✅

## Docs to update later (Plan 08)
`api-reference.md` (`PUT /rules/:id` version-in-body + 409; duplicate ID format),
`data-model.md` (version used for locking), `architecture.md` (rule-mutation flow now
checks `WHERE version=?`; activation guardrail).
