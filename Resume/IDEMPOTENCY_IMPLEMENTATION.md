# Idempotency Implementation — Order Management & Fund Addition

## Overview

Designed and implemented an end-to-end idempotency system across critical financial flows (order placement, order modification, fund addition, fund withdrawal) in a stockbroking application — spanning both the iOS client and backend services. This prevents duplicate order executions and double fund debits caused by network retries, user double-taps, app backgrounding, or CDN failover retriggers.

## Problem Statement

In a trading application, duplicate requests have severe financial consequences:
- **Duplicate order placement**: User intends to buy 100 shares, ends up buying 200
- **Duplicate fund addition**: User's bank account debited twice for a single add-money request
- **Duplicate order modification**: Price/quantity changes applied multiple times

Root causes identified:
1. **Network timeouts** — request reaches server, response lost; client retries → server processes twice
2. **User double-taps** — UI state update race condition between tap and `.loading` state
3. **CDN failover retrigger** — the Multi-CDN system retries failed requests on alternate CDN; if the original reached the origin, duplicate processing occurs
4. **App backgrounding** — response arrives while app is suspended, user re-triggers on foreground
5. **AMO auto-retry** — order flow automatically re-fires with toggled AMO flag; original may also succeed

## What I Built

### System Design (Client + Backend)

```
┌──────────────────────────────────────────────────────────────────┐
│                         iOS CLIENT                                │
│                                                                  │
│  ┌──────────────────────┐    ┌────────────────────────────────┐ │
│  │ IdempotencyKeyManager │    │ RequestDeduplicator            │ │
│  │ • generateKey()       │    │ • tracks in-flight requests    │ │
│  │ • UUID v4 + context   │    │ • coalesces duplicate calls    │ │
│  │ • per-action lifecycle│    │ • returns cached response      │ │
│  └──────────┬────────────┘    └──────────────┬─────────────────┘ │
│             │                                │                   │
│             ▼                                ▼                   │
│  ┌──────────────────────────────────────────────────────────┐   │
│  │              Network Layer (PPNetworking)                  │   │
│  │  • Injects `X-Idempotency-Key` header on POST/PUT        │   │
│  │  • RequestDeduplicator checks before dispatch             │   │
│  │  • On 409 Conflict → returns original response from cache │   │
│  └──────────────────────────────────────────────────────────┘   │
└──────────────────────────────────────────────────────────────────┘
                              │
                              │ HTTP (POST /v1/orders)
                              │ Header: X-Idempotency-Key: <uuid>
                              ▼
┌──────────────────────────────────────────────────────────────────┐
│                         BACKEND                                   │
│                                                                  │
│  ┌────────────────────────────────────────────────────────────┐ │
│  │              Idempotency Middleware                          │ │
│  │  1. Extract X-Idempotency-Key from request header           │ │
│  │  2. Lookup in Redis: idempotency:{key}                      │ │
│  │  3. If EXISTS → return stored response (HTTP 200 + body)    │ │
│  │  4. If NOT EXISTS → acquire distributed lock                │ │
│  │  5. Process request normally                                │ │
│  │  6. Store response in Redis with TTL (24h)                  │ │
│  │  7. Release lock, return response                           │ │
│  └────────────────────────────────────────────────────────────┘ │
│                                                                  │
│  ┌────────────────────────────────────────────────────────────┐ │
│  │              Redis Storage Schema                            │ │
│  │                                                             │ │
│  │  Key:   idempotency:{userId}:{idempotencyKey}               │ │
│  │  Value: {                                                   │ │
│  │    "status": "processing" | "completed",                    │ │
│  │    "statusCode": 200,                                       │ │
│  │    "responseBody": "{...}",                                 │ │
│  │    "createdAt": "2024-01-15T10:30:00Z"                     │ │
│  │  }                                                          │ │
│  │  TTL: 86400 seconds (24 hours)                              │ │
│  └────────────────────────────────────────────────────────────┘ │
│                                                                  │
│  ┌────────────────────────────────────────────────────────────┐ │
│  │              Distributed Lock (Redis)                        │ │
│  │                                                             │ │
│  │  Key:   lock:idempotency:{userId}:{idempotencyKey}          │ │
│  │  TTL:   30 seconds (auto-release on crash)                  │ │
│  │  Impl:  SETNX + EXPIRE (Redlock for multi-node)             │ │
│  └────────────────────────────────────────────────────────────┘ │
└──────────────────────────────────────────────────────────────────┘
```

---

### iOS Client Changes

#### 1. IdempotencyKeyManager

```swift
/// Generates and manages idempotency keys with action-scoped lifecycle
final class IdempotencyKeyManager {
    
    /// Generate a new idempotency key tied to a user action
    /// Key is UUID v4 — unique per user intent (not per network request)
    func generateKey(for action: IdempotentAction) -> String
    
    /// Invalidate key after confirmed success (enables genuine retries later)
    func invalidateKey(for action: IdempotentAction)
    
    /// Retrieve active key for an action (same key for retries of same intent)
    func activeKey(for action: IdempotentAction) -> String?
}

enum IdempotentAction {
    case placeOrder(formId: String)      // One key per order form session
    case modifyOrder(orderId: String)     // One key per modification attempt
    case addFunds(sessionId: String)      // One key per add-money session
    case withdrawFunds(requestId: String) // One key per withdrawal request
}
```

**Key lifecycle**: Generated when user taps "Place Order" / "Add Money" → persists across retries of the same intent → invalidated only on confirmed success or user-initiated new action.

#### 2. RequestDeduplicator

```swift
/// Prevents duplicate in-flight requests at the network layer
final class RequestDeduplicator {
    
    /// Tracks in-flight requests by idempotency key
    /// If a request with the same key is already in-flight, returns a publisher
    /// that mirrors the original request's response
    func deduplicate<T>(
        key: String,
        request: () -> AnyPublisher<T, Error>
    ) -> AnyPublisher<T, Error>
}
```

This prevents the CDN failover system from creating true duplicates — if the original request is still in-flight when failover retriggers, the deduplicator coalesces them.

#### 3. Network Layer Integration

Modified `PPNetworking` request pipeline:

```swift
// In RequestBuilder
func idempotencyKey(_ key: String) -> Self  // Adds X-Idempotency-Key header

// In NetworkClient response handling
// 409 Conflict → idempotency key already processed, extract cached response
// 423 Locked → request still being processed, retry after short delay
```

#### 4. Order Flow Integration

**OrderTransactionButtonViewModel** — key generated on button tap:
```swift
func primaryButtonAction() {
    let idempotencyKey = IdempotencyKeyManager.shared
        .generateKey(for: .placeOrder(formId: formSessionId))
    transactOrder(idempotencyKey: idempotencyKey)
}
```

**RegularOrderExecutor** — key attached to request:
```swift
func execute(_ order: OrderFormInput, idempotencyKey: String) {
    service.placeOrder(
        requestModel: order.toRequest(),
        idempotencyKey: idempotencyKey
    )
}
```

**OrderManagementService** — key injected as header:
```swift
func placeOrder(requestModel: OrderRequest, idempotencyKey: String) -> AnyPublisher<...> {
    requestBuilder(urlInfo: .placeOrder)
        .requestType(.post)
        .requestBody(requestModel)
        .idempotencyKey(idempotencyKey)
        .buildWithPublisher()
}
```

#### 5. Fund Addition Integration

**PaymentsViewModel** — key generated on "Add Money" tap:
```swift
func addMoneyAction() {
    let idempotencyKey = IdempotencyKeyManager.shared
        .generateKey(for: .addFunds(sessionId: paymentSessionId))
    triggerCreditInit(instrumentMode: selectedMode, idempotencyKey: idempotencyKey)
}
```

**FundsService** — key attached to credit init:
```swift
func creditInit(request: CreditInitRequest, idempotencyKey: String) -> AnyPublisher<...> {
    requestBuilder(urlInfo: .creditInit)
        .requestType(.post)
        .requestBody(request)
        .idempotencyKey(idempotencyKey)
        .buildWithPublisher()
}
```

#### 6. CDN Failover Integration

Modified `CDNFailoverResponseInterceptor` to propagate idempotency keys on retrigger:
```swift
// When retriggering a failed request on new CDN, preserve the original idempotency key
// This ensures the backend deduplicates if the original request reached the origin
func retriggerRequest(_ context: CDNRetryContext) {
    // Original idempotency key is preserved in the request headers
    // Backend will return cached response if already processed
    PPNetworking.defaultClient.processRequestIfValid(context.originalRequest)
}
```

---

### Backend Changes

#### 1. Idempotency Middleware (Applied to Critical Endpoints)

```
Endpoints protected:
  POST /v1/orders           (place order)
  PUT  /v1/orders/{id}      (modify order)
  POST /v1/orders/{id}/exit (exit position)
  POST /v1/positions/exitAll (exit all)
  POST /v1/checkout/init    (fund addition)
  POST /v1/funds/withdrawal/submit (withdrawal)
```

**Middleware flow:**

```
Request arrives with X-Idempotency-Key header
    │
    ├── No header? → Process normally (backward compatible)
    │
    ├── Header present → Redis lookup: idempotency:{userId}:{key}
    │       │
    │       ├── Key exists, status="completed"
    │       │       → Return stored response (HTTP 200 + original body)
    │       │       → Add X-Idempotent-Replayed: true header
    │       │
    │       ├── Key exists, status="processing"
    │       │       → Return HTTP 423 Locked
    │       │       → Client retries after 500ms
    │       │
    │       └── Key not found
    │               → SETNX lock:idempotency:{userId}:{key} (30s TTL)
    │               → SET idempotency:{userId}:{key} = {status: "processing"}
    │               → Process request
    │               → UPDATE idempotency:{userId}:{key} = {
    │                     status: "completed",
    │                     statusCode: <actual>,
    │                     responseBody: <actual>
    │                 }
    │               → Release lock
    │               → Return response
    │
    └── Lock acquisition failed (race condition)
            → Return HTTP 423 Locked → Client retries
```

#### 2. Redis Schema

```
# Idempotency record
SET idempotency:{userId}:{idempotencyKey} '{
  "status": "processing|completed|failed",
  "statusCode": 200,
  "responseHeaders": {"X-Order-Id": "ORD123"},
  "responseBody": "{\"orderId\":\"ORD123\",\"status\":\"confirmed\"}",
  "createdAt": 1705312200,
  "completedAt": 1705312201
}' EX 86400

# Distributed lock
SET lock:idempotency:{userId}:{idempotencyKey} {nodeId} NX EX 30
```

#### 3. Edge Cases Handled

| Scenario | Handling |
|----------|----------|
| Server crashes mid-processing | Lock TTL expires (30s) → next request acquires lock → processes normally |
| Successful response lost in transit | Client retries with same key → gets cached 200 response |
| Client retries after timeout | Same key → either 423 (still processing) or cached response |
| Different user, same key | Keys are scoped to userId — no collision |
| Key reuse after 24h | TTL expired → treated as new request |
| Partial failure (order placed but response serialization fails) | Record marked "completed" with error body → client sees the error, can generate new key for fresh attempt |

#### 4. Database Changes

```sql
-- Idempotency audit log (for compliance and debugging)
CREATE TABLE idempotency_log (
    id BIGSERIAL PRIMARY KEY,
    user_id VARCHAR(64) NOT NULL,
    idempotency_key UUID NOT NULL,
    endpoint VARCHAR(256) NOT NULL,
    request_hash VARCHAR(64),  -- SHA-256 of request body (detect mismatched replays)
    status VARCHAR(20) NOT NULL,  -- processing, completed, failed
    response_code INT,
    created_at TIMESTAMP DEFAULT NOW(),
    completed_at TIMESTAMP,
    replay_count INT DEFAULT 0,
    
    UNIQUE(user_id, idempotency_key)
);

CREATE INDEX idx_idempotency_user_key ON idempotency_log(user_id, idempotency_key);
CREATE INDEX idx_idempotency_created ON idempotency_log(created_at);
```

#### 5. Request Body Fingerprinting (Mismatch Detection)

Backend computes SHA-256 of the request body and stores it alongside the idempotency record. If a replay arrives with the same key but different body → return HTTP 422 Unprocessable Entity with error: "Idempotency key reused with different request parameters."

This prevents bugs where a stale key is accidentally reused for a different intent.

---

### Endpoints Modified

| Endpoint | Method | Idempotency Behavior |
|----------|--------|---------------------|
| `/v1/orders` | POST | Required for new orders. Key scoped to order form session. |
| `/v1/orders/{id}` | PUT | Required for modifications. Key scoped to modification attempt. |
| `/v1/orders/{id}/exit` | POST | Required. Key = position exit session. |
| `/v1/positions/exitAll` | POST | Already had `requestId`. Migrated to standard `X-Idempotency-Key` header. |
| `/v1/checkout/init` | POST | Required for fund addition. Key scoped to payment session. |
| `/v1/funds/withdrawal/submit` | POST | Already had `withdrawalRequestId`. Migrated to standard header for consistency. |

---

## Impact

| Metric | Before | After |
|--------|--------|-------|
| **Duplicate order risk** | Unprotected — double-tap or timeout retry could create duplicate orders | Zero duplicate orders — same key always returns same response |
| **Double fund debit risk** | Unprotected — network retry could debit bank twice | Zero double debits — idempotent fund init |
| **CDN failover safety** | Retrigger could cause duplicates if original reached origin | Safe — same idempotency key deduplicates at backend |
| **AMO auto-retry safety** | Could create duplicate order with toggled AMO flag | Protected — same key prevents duplicate processing |
| **User experience on retry** | Error → retry → potential duplicate → manual reversal needed | Error → retry → instant cached response → seamless |
| **Compliance posture** | No audit trail for duplicate request handling | Full audit log with replay counts and timestamps |
| **Developer experience** | Each flow managed deduplication independently (or didn't) | Unified middleware — add one header to protect any endpoint |

## Technical Highlights

- **Key lifecycle management**: Keys are scoped to user intent (not network request) — a single "Place Order" tap generates one key that persists across CDN failover retriggers, timeout retries, and manual retries
- **Client-side deduplication layer**: `RequestDeduplicator` coalesces concurrent in-flight requests before they even hit the network — prevents wasted bandwidth
- **Backward compatible**: Backend processes requests without `X-Idempotency-Key` header normally — gradual rollout possible
- **Request fingerprinting**: SHA-256 body hash detects accidental key reuse with different parameters — prevents silent data corruption
- **Distributed lock with auto-release**: Redis SETNX with TTL ensures crashed servers don't permanently block keys
- **Audit trail**: Every idempotent request logged with replay count — enables compliance reporting and anomaly detection
- **CDN failover synergy**: Seamless integration with the Multi-CDN failover system — retriggers are inherently safe

## Tech Stack

### Client (iOS)
- **Language**: Swift
- **Concurrency**: Combine (publisher coalescing in RequestDeduplicator)
- **Storage**: In-memory (active keys) + Keychain (critical keys surviving app termination)
- **Integration**: PPNetworking layer via `RequestBuilder` extension

### Backend
- **Middleware**: Spring Boot filter / Express middleware (framework-agnostic pattern)
- **Storage**: Redis (primary — fast lookups, TTL support, atomic operations)
- **Locking**: Redis distributed lock (SETNX + EXPIRE) / Redlock for multi-node
- **Audit**: PostgreSQL (append-only log for compliance)
- **Monitoring**: Prometheus metrics — idempotent hit rate, replay ratio, lock contention

## Flows Protected

### Order Placement (Highest Priority)
```
User taps "Place Order"
  → IdempotencyKeyManager.generateKey(.placeOrder(formId))
  → Request sent with X-Idempotency-Key header
  → [Network timeout / CDN switch / user retry]
  → Same key sent again
  → Backend returns cached response (order already placed)
  → User sees confirmation (not duplicate)
```

### Fund Addition
```
User taps "Add Money"
  → IdempotencyKeyManager.generateKey(.addFunds(sessionId))
  → POST /v1/checkout/init with X-Idempotency-Key
  → [UPI app switch + timeout / CDN failover]
  → Retry with same key
  → Backend returns cached init response
  → Single debit from bank account
```

### Order Modification
```
User taps "Modify" on pending order
  → IdempotencyKeyManager.generateKey(.modifyOrder(orderId))
  → PUT /v1/orders/{id} with X-Idempotency-Key
  → [Network flap]
  → Retry with same key
  → Backend returns cached modification response
  → Order modified exactly once
```
