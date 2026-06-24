# Plan 05 — Webhook Durability & Event Matching Implementation Plan

> **For agentic workers:** TDD, tick `- [ ]`, commit per task, run the Exit Gate.
> **Depends on:** Plan 01 (webhook secret encryption/decryption in the store).

**Goal:** Make webhook delivery durable and observable — persist outgoing events,
retry with exponential backoff, expose delivery status (GAP-004 + GAP-010 webhook
half) — and replace the fragile `LIKE` event match with a normalized, indexed
`webhook_events` table (GAP-012).

**Architecture:** A new `webhook_deliveries` table records every outgoing payload with
status (`pending`/`delivered`/`failed`), attempt count, and `next_attempt_at`. `Fire`
enqueues a row per matching subscription instead of firing-and-forgetting. A background
worker goroutine (started in `main.go`) claims due `pending` rows, POSTs them, and on
failure reschedules with backoff `1s → 5s → 30s → 5min` until `maxAttempts`, then marks
`failed`. A normalized `webhook_events(webhook_id, event)` table replaces the
comma-string `LIKE` match. `GET /api/webhooks/{id}/deliveries` lets operators inspect.

**Tech Stack:** Go 1.22, SQLite, `net/http`, `crypto/hmac`, goroutine worker.

**Module path:** `github.com/faizanhussain/arbiter`

---

## Pre-flight (read once)

Files you will touch:
- Modify: `pkg/store/migrations.go` (`webhook_deliveries`, `webhook_events` tables)
- Create: `pkg/store/deliveries.go`, `pkg/store/deliveries_test.go`
- Modify: `pkg/store/webhooks.go` (write `webhook_events` rows; exact-match query)
- Modify: `pkg/webhooks/fire.go` (enqueue instead of direct deliver)
- Create: `pkg/webhooks/worker.go`, `pkg/webhooks/worker_test.go`
- Modify: `pkg/api/handlers_webhook.go` (deliveries endpoint; events on create)
- Modify: `pkg/api/routes.go` (new route)
- Modify: `cmd/arbiter/main.go` (start worker)

Confirm green baseline: `go test ./... -count=1`.

---

## Task 1: Schema for deliveries + events (GAP-004 / GAP-012)

**Files:**
- Modify: `pkg/store/migrations.go`

- [ ] **Step 1: Append tables to the `schema` string**

In `pkg/store/migrations.go`, before the closing backtick add:

```sql

CREATE TABLE IF NOT EXISTS webhook_deliveries (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    webhook_id INTEGER NOT NULL REFERENCES webhook_subscriptions(id) ON DELETE CASCADE,
    event TEXT NOT NULL,
    payload TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','delivered','failed')),
    attempts INTEGER NOT NULL DEFAULT 0,
    next_attempt_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    last_error TEXT DEFAULT '',
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_webhook_deliveries_due
    ON webhook_deliveries(status, next_attempt_at);
CREATE INDEX IF NOT EXISTS idx_webhook_deliveries_hook
    ON webhook_deliveries(webhook_id, created_at DESC);

CREATE TABLE IF NOT EXISTS webhook_events (
    webhook_id INTEGER NOT NULL REFERENCES webhook_subscriptions(id) ON DELETE CASCADE,
    event TEXT NOT NULL,
    PRIMARY KEY (webhook_id, event)
);

CREATE INDEX IF NOT EXISTS idx_webhook_events_event ON webhook_events(event);
```

- [ ] **Step 2: Verify schema applies**

Run: `go test ./pkg/store/ -run TestWebhook -count=1` (uses `newTestStore`, which runs
migrations). Expected: existing webhook tests still PASS (no behavior change yet).

- [ ] **Step 3: Commit**

```bash
git add pkg/store/migrations.go
git commit -m "feat(store): webhook_deliveries + webhook_events tables (GAP-004/012)"
```

---

## Task 2: Deliveries store layer (GAP-004)

**Files:**
- Create: `pkg/store/deliveries.go`
- Create: `pkg/store/deliveries_test.go`

- [ ] **Step 1: Write failing tests**

Create `pkg/store/deliveries_test.go`:

```go
package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/faizanhussain/arbiter/pkg/store"
)

func TestDeliveryEnqueueAndClaim(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	// Need a webhook row to satisfy the FK.
	hook, _ := s.CreateWebhook(ctx, "https://example.com/h", "rule.created", "")

	id, err := s.EnqueueDelivery(ctx, hook.ID, "rule.created", []byte(`{"event":"rule.created"}`))
	if err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	if id == 0 {
		t.Fatal("expected non-zero delivery id")
	}

	// Claim due deliveries (next_attempt_at <= now).
	due, err := s.ClaimDueDeliveries(ctx, 10)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if len(due) != 1 || due[0].ID != id {
		t.Fatalf("expected 1 due delivery, got %+v", due)
	}
	if due[0].WebhookID != hook.ID {
		t.Fatalf("webhook id mismatch: %+v", due[0])
	}
}

func TestDeliveryMarkDelivered(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	hook, _ := s.CreateWebhook(ctx, "https://example.com/h", "*", "")
	id, _ := s.EnqueueDelivery(ctx, hook.ID, "rule.created", []byte(`{}`))

	if err := s.MarkDelivered(ctx, id); err != nil {
		t.Fatalf("mark delivered: %v", err)
	}
	due, _ := s.ClaimDueDeliveries(ctx, 10)
	if len(due) != 0 {
		t.Fatalf("delivered rows must not be claimed again, got %d", len(due))
	}
}

func TestDeliveryRescheduleThenFail(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	hook, _ := s.CreateWebhook(ctx, "https://example.com/h", "*", "")
	id, _ := s.EnqueueDelivery(ctx, hook.ID, "rule.created", []byte(`{}`))

	// Reschedule into the future with backoff.
	if err := s.RescheduleDelivery(ctx, id, "boom", time.Now().Add(time.Hour)); err != nil {
		t.Fatalf("reschedule: %v", err)
	}
	due, _ := s.ClaimDueDeliveries(ctx, 10)
	if len(due) != 0 {
		t.Fatalf("future-scheduled delivery must not be due yet, got %d", len(due))
	}

	// Mark permanently failed.
	if err := s.MarkFailed(ctx, id, "gave up"); err != nil {
		t.Fatalf("mark failed: %v", err)
	}
	list, err := s.ListDeliveries(ctx, hook.ID, 50, 0)
	if err != nil || len(list) != 1 || list[0].Status != "failed" {
		t.Fatalf("expected 1 failed delivery, got %+v err=%v", list, err)
	}
}
```

- [ ] **Step 2: Run, confirm fail**

Run: `go test ./pkg/store/ -run TestDelivery -count=1`
Expected: FAIL — undefined methods.

- [ ] **Step 3: Implement `pkg/store/deliveries.go`**

```go
package store

import (
	"context"
	"time"
)

// Delivery is a queued/attempted webhook delivery.
type Delivery struct {
	ID        int       `json:"id"`
	WebhookID int       `json:"webhook_id"`
	Event     string    `json:"event"`
	Payload   string    `json:"payload"`
	Status    string    `json:"status"`
	Attempts  int       `json:"attempts"`
	LastError string    `json:"last_error,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// EnqueueDelivery inserts a pending delivery due immediately.
func (s *Store) EnqueueDelivery(ctx context.Context, webhookID int, event string, payload []byte) (int, error) {
	now := time.Now().UTC()
	var id int64
	err := withWriteRetry(func() error {
		res, e := s.writeDB.ExecContext(ctx,
			`INSERT INTO webhook_deliveries (webhook_id, event, payload, status, attempts, next_attempt_at, created_at, updated_at)
			 VALUES (?, ?, ?, 'pending', 0, ?, ?, ?)`,
			webhookID, event, string(payload), now, now, now)
		if e != nil {
			return e
		}
		id, e = res.LastInsertId()
		return e
	})
	return int(id), err
}

// ClaimDueDeliveries returns up to `limit` pending deliveries whose next_attempt_at
// has passed, ordered oldest first.
func (s *Store) ClaimDueDeliveries(ctx context.Context, limit int) ([]Delivery, error) {
	rows, err := s.readDB.QueryContext(ctx,
		`SELECT id, webhook_id, event, payload, status, attempts, last_error, created_at, updated_at
		 FROM webhook_deliveries
		 WHERE status = 'pending' AND next_attempt_at <= ?
		 ORDER BY next_attempt_at ASC LIMIT ?`,
		time.Now().UTC(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Delivery
	for rows.Next() {
		var d Delivery
		if err := rows.Scan(&d.ID, &d.WebhookID, &d.Event, &d.Payload, &d.Status,
			&d.Attempts, &d.LastError, &d.CreatedAt, &d.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// MarkDelivered flags a delivery as successfully delivered.
func (s *Store) MarkDelivered(ctx context.Context, id int) error {
	return withWriteRetry(func() error {
		_, e := s.writeDB.ExecContext(ctx,
			`UPDATE webhook_deliveries SET status='delivered', attempts=attempts+1, updated_at=? WHERE id=?`,
			time.Now().UTC(), id)
		return e
	})
}

// RescheduleDelivery bumps attempt count, records the error, and sets the next try.
func (s *Store) RescheduleDelivery(ctx context.Context, id int, errMsg string, nextAttempt time.Time) error {
	return withWriteRetry(func() error {
		_, e := s.writeDB.ExecContext(ctx,
			`UPDATE webhook_deliveries SET attempts=attempts+1, last_error=?, next_attempt_at=?, updated_at=? WHERE id=?`,
			errMsg, nextAttempt.UTC(), time.Now().UTC(), id)
		return e
	})
}

// MarkFailed flags a delivery as permanently failed.
func (s *Store) MarkFailed(ctx context.Context, id int, errMsg string) error {
	return withWriteRetry(func() error {
		_, e := s.writeDB.ExecContext(ctx,
			`UPDATE webhook_deliveries SET status='failed', attempts=attempts+1, last_error=?, updated_at=? WHERE id=?`,
			errMsg, time.Now().UTC(), id)
		return e
	})
}

// ListDeliveries returns recent deliveries for a webhook (newest first).
func (s *Store) ListDeliveries(ctx context.Context, webhookID, limit, offset int) ([]Delivery, error) {
	rows, err := s.readDB.QueryContext(ctx,
		`SELECT id, webhook_id, event, payload, status, attempts, last_error, created_at, updated_at
		 FROM webhook_deliveries WHERE webhook_id = ?
		 ORDER BY created_at DESC LIMIT ? OFFSET ?`,
		webhookID, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Delivery
	for rows.Next() {
		var d Delivery
		if err := rows.Scan(&d.ID, &d.WebhookID, &d.Event, &d.Payload, &d.Status,
			&d.Attempts, &d.LastError, &d.CreatedAt, &d.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	if out == nil {
		out = []Delivery{}
	}
	return out, rows.Err()
}
```

> `withWriteRetry` comes from Plan 04 Task 3. **If Plan 04 hasn't run yet**, temporarily
> replace `withWriteRetry(func() error { ... })` calls with the direct body, or copy the
> helper. The recommended execution order runs 04 before 05.

- [ ] **Step 4: Run tests, confirm PASS**

Run: `go test ./pkg/store/ -run TestDelivery -count=1`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add pkg/store/deliveries.go pkg/store/deliveries_test.go
git commit -m "feat(store): webhook delivery queue CRUD (GAP-004)"
```

---

## Task 3: Normalized event matching (GAP-012)

**Files:**
- Modify: `pkg/store/webhooks.go`
- Modify: `pkg/store/webhooks_test.go`

- [ ] **Step 1: Write failing test**

Append to `pkg/store/webhooks_test.go`:

```go
func TestGetActiveWebhooksExactMatch(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	_, _ = s.CreateWebhook(ctx, "https://a.example", "rule.created,rule.updated", "")
	_, _ = s.CreateWebhook(ctx, "https://b.example", "rule.deleted", "")
	_, _ = s.CreateWebhook(ctx, "https://c.example", "*", "")

	got, err := s.GetActiveWebhooks(ctx, "rule.created")
	if err != nil {
		t.Fatalf("get active: %v", err)
	}
	// a (explicit) + c (wildcard) should match; b should not.
	urls := map[string]bool{}
	for _, h := range got {
		urls[h.URL] = true
	}
	if !urls["https://a.example"] || !urls["https://c.example"] {
		t.Fatalf("expected a + c to match, got %+v", urls)
	}
	if urls["https://b.example"] {
		t.Fatalf("b should not match rule.created")
	}
}

func TestEventPrefixNoFalsePositive(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	_, _ = s.CreateWebhook(ctx, "https://x.example", "rule.create", "")
	got, _ := s.GetActiveWebhooks(ctx, "rule.created")
	for _, h := range got {
		if h.URL == "https://x.example" {
			t.Fatal("rule.create must NOT match rule.created (no LIKE substring false positive)")
		}
	}
}
```

- [ ] **Step 2: Run, confirm fail**

Run: `go test ./pkg/store/ -run "TestGetActiveWebhooksExactMatch|TestEventPrefixNoFalsePositive" -count=1`
Expected: `TestEventPrefixNoFalsePositive` FAILS today (LIKE substring matches).

- [ ] **Step 3: Write `webhook_events` rows on create; query by join**

In `pkg/store/webhooks.go`, update `CreateWebhook` to also populate `webhook_events`
(split the comma string), and rewrite `GetActiveWebhooks` to use a join.

Update `CreateWebhook` (after the INSERT that returns `id`, before building the return
struct) — wrap the events insert. Replace the `CreateWebhook` body's tail:

```go
	id, _ := result.LastInsertId()
	// Populate normalized events (skip "*", which is handled by the wildcard column).
	if events != "*" {
		for _, ev := range strings.Split(events, ",") {
			ev = strings.TrimSpace(ev)
			if ev == "" {
				continue
			}
			_, _ = s.writeDB.ExecContext(ctx,
				`INSERT OR IGNORE INTO webhook_events (webhook_id, event) VALUES (?, ?)`,
				int(id), ev)
		}
	}
	return &Webhook{
		ID:        int(id),
		URL:       url,
		Events:    events,
		Secret:    secret,
		Active:    true,
		CreatedAt: now,
	}, nil
```

Add `"strings"` to the imports in `webhooks.go`.

Rewrite `GetActiveWebhooks` (lines 66-86):

```go
// GetActiveWebhooks returns active webhooks subscribed to the given event, matching
// either the wildcard (events='*') or an exact row in webhook_events (GAP-012).
func (s *Store) GetActiveWebhooks(ctx context.Context, event string) ([]Webhook, error) {
	rows, err := s.readDB.QueryContext(ctx,
		`SELECT DISTINCT w.id, w.url, w.events, w.secret, w.active, w.created_at
		 FROM webhook_subscriptions w
		 LEFT JOIN webhook_events e ON e.webhook_id = w.id
		 WHERE w.active = 1 AND (w.events = '*' OR e.event = ?)`, event)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var hooks []Webhook
	for rows.Next() {
		var h Webhook
		var active int
		if err := rows.Scan(&h.ID, &h.URL, &h.Events, &h.Secret, &active, &h.CreatedAt); err != nil {
			return nil, err
		}
		h.Active = active == 1
		h.Secret = s.decryptSecret(h.Secret) // from Plan 01 Task 3
		hooks = append(hooks, h)
	}
	return hooks, rows.Err()
}
```

> `decryptSecret` is added in Plan 01 Task 3. **If running 05 before 01**, replace
> `s.decryptSecret(h.Secret)` with just leaving `h.Secret` as-is.

- [ ] **Step 4: Run tests, confirm PASS**

Run: `go test ./pkg/store/ -count=1`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add pkg/store/webhooks.go pkg/store/webhooks_test.go
git commit -m "feat(store): normalized webhook_events exact match, no LIKE false positives (GAP-012)"
```

---

## Task 4: Enqueue on fire + background retry worker (GAP-004 / GAP-010 webhook half)

**Files:**
- Modify: `pkg/webhooks/fire.go`
- Create: `pkg/webhooks/worker.go`
- Create: `pkg/webhooks/worker_test.go`

- [ ] **Step 1: Change `Fire` to enqueue durable deliveries**

In `pkg/webhooks/fire.go`, replace `fireAsync` (lines 54-83) so it enqueues a delivery
row per matching hook instead of spawning direct `deliver` goroutines:

```go
func (d *Dispatcher) fireAsync(event, ruleID string, data any) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	hooks, err := d.Store.GetActiveWebhooks(ctx, event)
	if err != nil {
		log.Printf("webhook: failed to get subscribers: %v", err)
		return
	}
	if len(hooks) == 0 {
		return
	}

	payload := Payload{
		Event:     event,
		RuleID:    ruleID,
		Timestamp: time.Now().UTC().Format(time.RFC3339),
		Data:      data,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		log.Printf("webhook: failed to marshal payload: %v", err)
		return
	}

	for _, hook := range hooks {
		if _, err := d.Store.EnqueueDelivery(ctx, hook.ID, event, body); err != nil {
			log.Printf("webhook: enqueue failed for hook %d: %v", hook.ID, err)
		}
	}
}
```

Keep `deliver` (lines 85-113) — the worker reuses the HMAC signing logic, but it now
needs the hook to sign. Refactor `deliver` to take URL + secret + body and return an
error instead of just logging:

```go
// deliver performs a single signed POST and returns an error on failure (used by the
// retry worker).
func (d *Dispatcher) deliver(url, secret string, body []byte) error {
	req, err := http.NewRequest("POST", url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Arbiter-Webhook/1.0")
	if secret != "" {
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write(body)
		req.Header.Set("X-Arbiter-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	}
	resp, err := d.Client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return fmt.Errorf("endpoint returned %d", resp.StatusCode)
	}
	return nil
}
```

Add `"fmt"` to the imports in `fire.go`.

- [ ] **Step 2: Write the worker**

Create `pkg/webhooks/worker.go`:

```go
package webhooks

import (
	"context"
	"log"
	"time"

	"github.com/faizanhussain/arbiter/pkg/store"
)

// backoffSchedule maps the attempt number (0-based, the attempt that just failed) to
// the delay before the next attempt. After the last entry the delivery is failed.
var backoffSchedule = []time.Duration{
	1 * time.Second,
	5 * time.Second,
	30 * time.Second,
	5 * time.Minute,
}

const maxAttempts = 5 // initial try + 4 retries

// StartWorker launches a background loop that drains due deliveries until ctx is done.
// Call once at startup: go dispatcher.StartWorker(ctx).
func (d *Dispatcher) StartWorker(ctx context.Context) {
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			d.drainOnce(ctx)
		}
	}
}

// drainOnce processes one batch of due deliveries.
func (d *Dispatcher) drainOnce(ctx context.Context) {
	due, err := d.Store.ClaimDueDeliveries(ctx, 50)
	if err != nil {
		log.Printf("webhook worker: claim failed: %v", err)
		return
	}
	for _, del := range due {
		d.process(ctx, del)
	}
}

func (d *Dispatcher) process(ctx context.Context, del store.Delivery) {
	// Look up the hook for URL + secret (decrypted by the store).
	hook, err := d.Store.GetWebhookByID(ctx, del.WebhookID)
	if err != nil {
		_ = d.Store.MarkFailed(ctx, del.ID, "webhook no longer exists")
		return
	}

	err = d.deliver(hook.URL, hook.Secret, []byte(del.Payload))
	if err == nil {
		_ = d.Store.MarkDelivered(ctx, del.ID)
		return
	}

	// del.Attempts is the count BEFORE this attempt; the attempt we just made is
	// number del.Attempts. Decide whether to retry.
	nextAttemptIdx := del.Attempts // 0 on first failure
	if nextAttemptIdx >= len(backoffSchedule) || del.Attempts+1 >= maxAttempts {
		_ = d.Store.MarkFailed(ctx, del.ID, err.Error())
		log.Printf("webhook: delivery %d to %s permanently failed: %v", del.ID, hook.URL, err)
		return
	}
	delay := backoffSchedule[nextAttemptIdx]
	_ = d.Store.RescheduleDelivery(ctx, del.ID, err.Error(), time.Now().Add(delay))
}
```

- [ ] **Step 3: Add `GetWebhookByID` to the store**

In `pkg/store/webhooks.go`, add:

```go
// GetWebhookByID returns a single webhook with its decrypted secret (for delivery).
func (s *Store) GetWebhookByID(ctx context.Context, id int) (*Webhook, error) {
	var h Webhook
	var active int
	err := s.readDB.QueryRowContext(ctx,
		`SELECT id, url, events, secret, active, created_at FROM webhook_subscriptions WHERE id = ?`, id).
		Scan(&h.ID, &h.URL, &h.Events, &h.Secret, &active, &h.CreatedAt)
	if err != nil {
		return nil, err
	}
	h.Active = active == 1
	h.Secret = s.decryptSecret(h.Secret)
	return &h, nil
}
```

- [ ] **Step 4: Write a worker test using httptest**

Create `pkg/webhooks/worker_test.go`:

```go
package webhooks

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/faizanhussain/arbiter/pkg/store"
)

func newStore(t *testing.T) *store.Store {
	t.Helper()
	s, err := store.New(t.TempDir() + "/wh.db")
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestWorkerDeliversSuccessfully(t *testing.T) {
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		w.WriteHeader(200)
	}))
	defer srv.Close()

	s := newStore(t)
	ctx := context.Background()
	hook, _ := s.CreateWebhook(ctx, srv.URL, "*", "")
	_, _ = s.EnqueueDelivery(ctx, hook.ID, "rule.created", []byte(`{}`))

	d := NewDispatcher(s)
	d.drainOnce(ctx)

	if atomic.LoadInt32(&hits) != 1 {
		t.Fatalf("expected 1 delivery hit, got %d", hits)
	}
	list, _ := s.ListDeliveries(ctx, hook.ID, 10, 0)
	if len(list) != 1 || list[0].Status != "delivered" {
		t.Fatalf("expected delivered status, got %+v", list)
	}
}

func TestWorkerReschedulesOnFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(500)
	}))
	defer srv.Close()

	s := newStore(t)
	ctx := context.Background()
	hook, _ := s.CreateWebhook(ctx, srv.URL, "*", "")
	_, _ = s.EnqueueDelivery(ctx, hook.ID, "rule.created", []byte(`{}`))

	d := NewDispatcher(s)
	d.drainOnce(ctx)

	list, _ := s.ListDeliveries(ctx, hook.ID, 10, 0)
	if len(list) != 1 || list[0].Status != "pending" || list[0].Attempts != 1 {
		t.Fatalf("expected pending w/ 1 attempt after failure, got %+v", list)
	}
	_ = time.Now()
}
```

- [ ] **Step 5: Run tests, confirm PASS**

Run: `go test ./pkg/webhooks/ ./pkg/store/ -count=1`
Expected: PASS.

- [ ] **Step 6: Start the worker in `main.go`**

In `cmd/arbiter/main.go`, after the router is created (line 55) and before building the
server, start the worker. You need the dispatcher; `NewRouter` currently constructs one
internally. Refactor: construct the dispatcher in `main` and pass it, OR add a started
worker using a fresh dispatcher sharing the same store. Simplest: start a worker with a
new dispatcher in `main`:

```go
	// Start the webhook delivery worker.
	workerCtx, cancelWorker := context.WithCancel(context.Background())
	defer cancelWorker()
	go webhooks.NewDispatcher(s).StartWorker(workerCtx)
```

Add `"github.com/faizanhussain/arbiter/pkg/webhooks"` to imports in `main.go`.

- [ ] **Step 7: Build + full test**

Run: `go build ./... && go test ./... -count=1`
Expected: success.

- [ ] **Step 8: Commit**

```bash
git add pkg/webhooks/ pkg/store/webhooks.go cmd/arbiter/main.go
git commit -m "feat(webhooks): durable delivery queue with exponential-backoff retry worker (GAP-004/010)"
```

---

## Task 5: Deliveries inspection endpoint (GAP-004 observability)

**Files:**
- Modify: `pkg/api/handlers_webhook.go`
- Modify: `pkg/api/routes.go`

- [ ] **Step 1: Add the handler**

In `pkg/api/handlers_webhook.go`:

```go
// ListWebhookDeliveries handles GET /api/webhooks/{id}/deliveries (admin only).
func (h *Handler) ListWebhookDeliveries(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid webhook ID")
		return
	}
	limit, offset := parsePagination(r, 50, 100)
	deliveries, err := h.Store.ListDeliveries(r.Context(), id, limit, offset)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deliveries": deliveries})
}
```

- [ ] **Step 2: Register the route**

In `pkg/api/routes.go`, inside the admin webhook group (lines 86-92), add:

```go
		r.Get("/api/webhooks/{id}/deliveries", h.ListWebhookDeliveries)
```

- [ ] **Step 3: Build**

Run: `go build ./...`
Expected: success.

- [ ] **Step 4: Commit**

```bash
git add pkg/api/handlers_webhook.go pkg/api/routes.go
git commit -m "feat(api): GET /api/webhooks/{id}/deliveries inspection endpoint (GAP-004)"
```

---

## Plan 05 Exit Gate

```bash
go build ./...
go test ./... -count=1
cd web && npm run build && cd ..
```

All green.

---

## Gaps closed by this plan

- **GAP-004** — persistent webhook delivery queue + retry + inspection endpoint ✅
- **GAP-010 (webhook half)** — exponential-backoff retry on delivery failure ✅
- **GAP-012** — normalized, indexed `webhook_events` exact match (no LIKE) ✅

## Docs to update later (Plan 08)
`api-reference.md` (new deliveries endpoint, webhook event semantics), `architecture.md`
(webhook delivery flow now async-durable), `data-model.md` (two new tables).
