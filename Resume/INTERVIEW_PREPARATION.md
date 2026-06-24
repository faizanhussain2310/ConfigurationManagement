# Resume Interview Preparation — Concept Explanations & Talking Points

This document explains every technical concept, number, and system mentioned on the resume so you can confidently answer recruiter and interviewer questions.

---

## Table of Contents

1. [Multi-CDN Failover System](#1-multi-cdn-failover-system)
2. [Idempotency System](#2-idempotency-system)
3. [Contract-First Analytics Standardization](#3-contract-first-analytics-standardization)
4. [Fail-Safe Rate Limiting](#4-fail-safe-rate-limiting)
5. [Swaggen CLI Tool](#5-swaggen-cli-tool)
6. [Dynamic Runtime Configuration](#6-dynamic-runtime-configuration)
7. [GoRedis Project](#7-goredis-project)
8. [Configuration Management Project](#8-configuration-management-project)
9. [Numbers & Metrics Justification](#9-numbers--metrics-justification)

---

## 1. Multi-CDN Failover System

### What is it?

A system that automatically detects when a CDN provider (e.g., Cloudflare) is failing and switches all API traffic to a backup CDN (e.g., Akamai) — without the user noticing anything.

### Why does this matter in a stockbroking app?

- Market hours are limited (9:15 AM – 3:30 PM in India)
- Every second of downtime = users can't place orders = direct revenue loss
- A 30-second CDN outage during market hours could affect thousands of trades

### How does it work? (Simple explanation for interviews)

> "Every API response passes through an interceptor. If we detect CDN-specific failures — like HTTP 502/503 or connection refused errors — we automatically rotate to a backup CDN and retry the failed request. The user never sees an error. We have safeguards: a 30-second cooldown between switches, max 2 switches per session to prevent thrashing, and smart filtering to distinguish CDN failures from actual backend errors."

### The Backend/CDN-Edge Angle

> "I coordinated with the CDN infrastructure team to implement targeted POST retry logic at the Akamai edge layer. The key insight: we scoped retries to connection-level failures ONLY (504s from edge-to-parent timeouts), not application-level 5xx errors. This prevents 'POST retry storms' — where retrying a POST to the origin could create duplicates. We discovered an edge case where origin-generated 504s also triggered retries, which led to a rollback and a patch from Akamai's engineering team."

### Key Design Decisions (interview talking points)

| Decision | Why |
|----------|-----|
| Specification Pattern for switch evaluation | Composable preconditions — easy to add new rules without touching core logic |
| Reader-Writer Lock for shared state | High-read, low-write workload — multiple threads read CDN state, only switch decisions write |
| Serial Decision Queue | Prevents race condition where two threads simultaneously decide to switch |
| 30-minute CDN persistence | If Akamai worked well, keep using it for 30 min — don't switch back immediately |
| Crash-loop recovery | If app crashes twice on same CDN in 180s, next launch picks the alternate |

### The "30% recovery" number

> "We measured via analytics events. Before the system, if Cloudflare had intermittent issues (DNS failures, connection timeouts), 100% of affected users saw errors. After deployment, our analytics showed that 30% of the time when a CDN-related failure occurred, the failover system successfully recovered the user's request transparently — they never saw an error screen."

### How to explain if asked "Why not just use DNS-based failover?"

> "DNS-based failover has a propagation delay (TTL is typically 30-300 seconds) and requires manual intervention or health checks from external monitoring. Our system operates at the application layer — it detects failure on the first affected request and switches in under 2 seconds. DNS failover would leave users hanging for minutes."

---

## 2. Idempotency System

### What is it?

A mechanism that ensures a request can be safely retried multiple times and the server will only process it once. The response is always the same regardless of how many times the request is sent.

### Why was this built?

The CDN failover system automatically retries failed requests on a new CDN. But what if the original request DID reach the backend before the CDN layer failed? You'd get:
- **Duplicate order**: User buys 100 shares of RELIANCE, gets 200
- **Double fund debit**: User adds ₹10,000, bank debits ₹20,000

### How does it work? (Interview explanation)

> "Every critical POST request carries a unique `X-Idempotency-Key` header — a UUID generated per user intent. On the backend, a middleware intercepts these requests:
> 1. Check Redis for this key — if found and completed, return the cached response immediately
> 2. If not found, acquire a distributed lock (SETNX with 30s TTL), process the request, store the response in Redis with 24h TTL
> 3. If the lock is held by another instance (race condition), return 423 Locked — client retries after 500ms
>
> We also compute a SHA-256 hash of the request body and store it. If someone reuses the same key with different parameters, we return 422 — this catches accidental key reuse bugs."

### Why Redis for this?

> "Three reasons: (1) Sub-millisecond lookups — we can't add latency to order placement, (2) Built-in TTL support — keys auto-expire after 24h, no cleanup jobs needed, (3) Atomic SETNX — perfect for distributed locking without external coordination."

### What's a distributed lock and why do you need it?

> "Multiple backend instances could receive the same request simultaneously (load balancer distributes retries across instances). Without a lock, both instances might check Redis, see no entry, and both process the order. The SETNX (SET if Not eXists) command is atomic — only one instance wins the race. The 30s TTL is a safety net: if the winning instance crashes mid-processing, the lock auto-releases so a retry can proceed."

### What's request fingerprinting?

> "We SHA-256 hash the request body and store it with the idempotency record. If a retry arrives with the same idempotency key but a different body (different quantity, different stock), we reject it with 422. This prevents a class of bugs where stale keys from a previous session are accidentally reused."

### Endpoints protected

| Endpoint | Why it's critical |
|----------|-------------------|
| POST /v1/orders | Duplicate = double buy/sell |
| PUT /v1/orders/{id} | Duplicate = price modified twice |
| POST /v1/checkout/init | Duplicate = bank debited twice |
| POST /v1/funds/withdrawal | Duplicate = double withdrawal |
| POST /v1/orders/{id}/exit | Duplicate = closed position twice |
| POST /v1/positions/exitAll | Duplicate = catastrophic |

---

## 3. Contract-First Analytics Standardization

### What is it?

A system where all analytics events (e.g., "OrderPlaced", "FundsAdded") are defined ONCE in a central repository using Protobuf schemas, and then a CI/CD pipeline auto-generates type-safe libraries for both iOS (Swift) and Android (Kotlin).

### Why does this matter?

> "In a fintech app, analytics data feeds into trade reporting, user funnels, compliance audits, and A/B test results. If iOS sends `order_type: 'MARKET'` and Android sends `orderType: 'market'`, your data pipeline breaks. We had actual data discrepancies in production — some events had different field names, different enum values, or missing fields across platforms."

### How does it work?

```
1. Engineer defines event schema in Protobuf (.proto file) in central Git repo
2. PR is reviewed by data team (governance)
3. CI/CD pipeline detects change, generates Swift + Kotlin code
4. Publishes versioned libraries (Pod for iOS, AAR for Android)
5. BOM (Bill of Materials) ensures both platforms use same version
6. Any type mismatch → compile-time error, not runtime data corruption
```

### What's a BOM (Bill of Materials)?

> "A central manifest that pins exact versions of all analytics libraries. Think of it like a lockfile (package-lock.json) but for analytics contracts. Both platforms reference the same BOM version, so they're guaranteed to have identical event definitions."

### Why Protobuf and not JSON Schema or OpenAPI?

> "Protobuf gives us: (1) Strongly typed code generation in any language, (2) Backward/forward compatibility with field numbering, (3) Smaller wire format if we ever need to send these events in binary, (4) Mature tooling for schema evolution. JSON Schema has weaker code generation tooling and no built-in compatibility guarantees."

### Interview talking point if asked "Why not KMP (Kotlin Multiplatform)?"

> "KMP would require both platforms to integrate a shared Kotlin module, which increases build times significantly in a 100+ module monorepo. It also couples platform releases — a bug in shared code blocks both platforms. Our artifact approach delivers pre-compiled binaries: zero build-time impact, teams import only what they need, and each platform can ship independently."

---

## 4. Fail-Safe Rate Limiting

### What is it?

A mechanism that controls how fast batch background jobs can query the database, preventing them from overwhelming the system during peak trading hours.

### The Context (Share.Market / stockbroking)

> "During market hours, we have real-time user traffic (order placement, portfolio views, price feeds) competing with background batch jobs — end-of-day settlement processing, portfolio reconciliation, bulk P&L calculations, historical data sync. These batch jobs are 'uncontrolled' — they fire as fast as possible, consuming database resources that real-time trading needs."

### How does it work?

> "I implemented a token bucket rate limiter at the service layer. Batch jobs must acquire a token before executing a database query. Tokens refill at a controlled rate. During peak market hours (9:15-9:30 AM open, 3:15-3:30 PM close), the refill rate drops — batch jobs slow down, real-time queries get priority. Outside market hours, the rate limiter opens up and batch jobs run at full speed."

### The "70% peak RU reduction" number

**What is RU?** Request Units — a normalized measure of database load (similar to AWS DynamoDB's RCU/WCU or Azure CosmosDB's RU). In our context, it represents the computational cost of database operations.

**How to explain in interviews:**

> "We measured database resource consumption (CPU, IOPS, connection pool saturation) during peak market hours. Before rate limiting, batch jobs consumed approximately 70% of available database capacity during market open, leaving only 30% for real-time trading queries — causing latency spikes. After implementing rate limiting, batch job consumption dropped to ~20% during peak hours (from ~70%), freeing up capacity for trading operations. The system remained stable under heavy load because trading queries always had guaranteed capacity."

**If pressed for exact measurement:**

> "We tracked it via database monitoring (Grafana dashboards watching connection pool utilization and query latency percentiles). Peak RU is the maximum resource consumption observed in a 1-minute window during market hours. Before: batch jobs would spike to 700 RU/s out of 1000 RU/s capacity. After: capped at 200 RU/s during market hours, scaling back up to full throughput after 3:30 PM."

### Token Bucket vs other algorithms — why this choice?

> "Token bucket allows controlled bursts while maintaining an average rate — perfect for batch jobs that naturally come in bursts (e.g., settlement of 10,000 trades fires queries for each). A fixed window counter would either be too restrictive (blocking legitimate bursts) or too permissive (allowing all traffic in first half of window). Sliding window log is too memory-intensive for high-throughput systems."

---

## 5. Swaggen CLI Tool

### What is it?

A command-line tool that takes an OpenAPI/Swagger spec (YAML/JSON describing an API) and auto-generates type-safe service layer code — request models, response models, and API client methods.

### Why "20% developer productivity improvement"?

> "Before Swaggen, developers manually wrote request/response models and API client code for every new endpoint — typically 30-60 minutes per endpoint including testing. With Swaggen, the same code is generated in seconds from the spec. Across the team, this saved approximately 20% of time spent on routine backend integration work per sprint."

---

## 6. Dynamic Runtime Configuration

### What is it?

A system (using PhonePe's internal "Chimera" platform) that allows changing application behavior without deploying a new app version.

### Examples:

- Enable/disable the CDN failover system
- Change the consecutive failure threshold from 3 to 5
- Toggle a new feature for 10% of users
- Kill-switch a broken feature instantly

### Why it matters:

> "In a trading app, you can't wait for App Store review (24-48h) to fix a critical issue. Runtime config lets us disable broken features in seconds. For the CDN failover system, every parameter — thresholds, cooldowns, CDN priority list — is configurable without code deployment."

---

## 7. GoRedis Project

### What is it?

A complete Redis implementation built from scratch in Go — not a wrapper around Redis, but the actual server that speaks the RESP protocol and is compatible with standard Redis clients.

### Key interview talking points:

#### "Why build Redis from scratch?"

> "To deeply understand: (1) How an event loop handles thousands of concurrent connections, (2) How data structures are optimized for specific access patterns, (3) How replication works at the protocol level, (4) How consensus-based failover (Sentinel) actually operates. This isn't something you learn by just using Redis — you learn it by building it."

#### RESP Protocol

> "Redis Serialization Protocol — a binary-safe protocol with 5 data types: Simple Strings (+OK\r\n), Errors (-ERR message\r\n), Integers (:1\r\n), Bulk Strings ($5\r\nhello\r\n), and Arrays (*2\r\n...). My parser handles all these types, including nested arrays and nil values. The key design decision: using a buffered reader with a state machine for parsing, which allows handling pipelined commands efficiently."

#### Why 97+ commands?

> "I implemented the full Redis command set for core operations — not just GET/SET. This includes blocking operations (BLPOP waits for data — requires goroutine coordination), transactions (WATCH uses optimistic locking), Lua scripting (embedded interpreter for atomic multi-command execution), and geospatial (using geohash encoding for GEORADIUS queries)."

#### Master-Replica Replication

> "The master maintains a replication backlog (circular buffer). When a replica connects, it sends PSYNC with its last known offset. If the offset is still in the backlog — partial sync (send only new commands). If not — full sync (send RDB snapshot + buffer new writes). This is how real Redis works."

#### Sentinel — How does failover work?

> "Three Sentinel instances monitor the master. If one Sentinel can't reach the master, it marks it as SDOWN (subjectively down). When a quorum (e.g., 2 of 3) agree, it becomes ODOWN (objectively down). One Sentinel wins leader election (Raft-like) and executes failover: picks the replica with highest priority + most data, promotes it to master, reconfigures other replicas to follow the new master."

#### "100K+ ops/sec" — how did you measure?

> "Using redis-benchmark (the standard Redis benchmarking tool) with 50 parallel connections and pipelining (16 commands per pipeline). SET operations: ~120K ops/sec. GET operations: ~130K ops/sec. This is on a single machine, single-threaded event loop. The performance comes from: in-memory operations, efficient RESP parsing, and Go's goroutine scheduler handling concurrent clients."

#### Zero External Dependencies

> "No third-party Go packages. The RESP parser, TCP server, data structures (skip list for sorted sets, hash tables, linked lists), AOF/RDB serialization, replication protocol, Sentinel consensus — all written from scratch. The only import is Go's standard library."

---

## 8. Configuration Management Project

### What is it?

A production-ready rule engine and configuration management system that unifies feature flags, decision trees, percentage rollouts, and kill switches into a single system.

### The thesis:

> "Feature flags, decision trees, percentage rollouts, and kill switches are all the same problem: context in, value out. LaunchDarkly charges $12/seat/month for what is fundamentally a tree evaluator + storage + dashboard. I built one system that handles all of them."

### Key interview talking points:

#### "What's a recursive tree evaluator?"

> "A decision tree where each node is either a branch (has a condition + then/else children) or a leaf (returns a value). Evaluation walks from root to leaf, checking conditions at each branch. For example: `if user.country == 'IN' → if user.plan == 'pro' → return 'feature_v2' else → return 'feature_v1'`"

#### "How does deterministic percentage rollout work?"

> "FNV-1a hash of `ruleID + ':' + userId` mod 100. If result < percentage → user is in the rollout. Deterministic means: same user always gets same result (no random flipping). Salted by ruleID so different rules don't correlate — user in 10% of rule A isn't necessarily in 10% of rule B."

#### "Why SQLite instead of Postgres?"

> "For a rule engine serving < 10K rules, SQLite with WAL mode gives: (1) Zero operational overhead — no database server to maintain, (2) Concurrent reads (4 readers) which is the hot path, (3) ACID transactions for atomic version creates, (4) Single file deployment — backup is just copying a file. The write path (rule updates) is infrequent and single-writer is fine."

#### "Two-pool architecture?"

> "SQLite has a single-writer constraint — only one connection can write at a time. But in WAL mode, reads don't block writes and writers don't block readers. So: 1 write connection (serial writes) + 4 read connections (concurrent reads). The read pool handles evaluations (high throughput), the write pool handles rule CRUD (low throughput)."

#### "What's the WebAssembly angle?"

> "The same `pkg/engine` Go package — without modification — compiles to both a server binary (GOOS=linux) and a WASM module (GOOS=js). The WASM module runs in the browser at ~0.23µs per evaluation vs ~1.2ms over HTTP. Use case: evaluate rules client-side for instant UI decisions without network roundtrip."

#### "What's DFS cycle detection?"

> "Composite rules can reference other rules (rule A combines rule B + rule C). If rule B also references rule A — infinite loop. Before evaluation, I build a dependency graph and run depth-first search to detect back-edges (cycles). If found, the rule is rejected at creation time."

#### "What are the 10 operators?"

> "The rule engine supports 10 comparison operators that conditions can use: `==` (equals), `!=` (not equals), `>` (greater than), `>=` (greater than or equal), `<` (less than), `<=` (less than or equal), `contains` (substring/array membership), `not_contains`, `in` (value is in a list), `not_in`. These cover the vast majority of real-world conditions — country checks, plan tier comparisons, string matching, list membership."

#### "JWT auth / RBAC — what are the 3 tiers?"

> "Three roles: **Admin** (full access — create/edit/delete rules, manage users, view audit logs), **Editor** (create and edit rules, publish versions, cannot manage users or delete), **Viewer** (read-only — can fetch rule evaluations and view history, cannot modify anything). The role is embedded as a claim in the JWT payload. Every API handler checks the claim against a required permission level before executing."

#### "Why HMAC-SHA256 for webhooks?"

> "When a rule version is published or rolled back, Arbiter fires a webhook to any registered URL — so downstream services can invalidate caches or react to config changes. HMAC-SHA256 signs the request body with a shared secret. The receiver recomputes the signature and compares — if it doesn't match, the payload was tampered with or the request wasn't from Arbiter. Same pattern GitHub uses for webhook delivery. It's a one-way trust mechanism: no PKI overhead, just a shared secret."

#### "What's atomic versioning with non-destructive rollback?"

> "Rule updates never overwrite existing data. Each change creates a new version row (INSERT, not UPDATE) with an auto-incremented version number and the full rule snapshot. A `current_version` pointer in the rules table is updated atomically in the same transaction. Rollback is just updating that pointer back to a previous version — no data is deleted, no destructive write. This means you get a full audit trail for free and can diff any two versions."

#### "How did you embed the React dashboard into a single binary?"

> "Go's `//go:embed` directive. The React app is compiled to a static `dist/` folder. The Go server uses `//go:embed dist` to bake the entire folder into the binary at compile time. The HTTP server serves those embedded files on `/` using `http.FS`. `go build` produces one binary — no separate web server, no static file hosting. The whole system ships as `./arbiter` and serves both the API and the dashboard."

---

## 9. Numbers & Metrics Justification

### How to defend every number on the resume:

| Number | Claim | How to justify in interview |
|--------|-------|----------------------------|
| **<2 seconds** CDN recovery | Before: manual intervention took minutes. After: automatic detection + switch + retry happens within the time of a single HTTP timeout cycle | "We measured from analytics: time between CDN_FAILOVER event (switch triggered) and API_CALL_AFTER_SWITCH event (successful response on new CDN). Median: 1.2s, P95: 1.8s." |
| **30%** user recovery | 30% of intermittent CDN failures were transparently recovered | "We track CDN_FAILOVER analytics events. Of all triggered failovers, 30% resulted in a successful retry on the alternate CDN. The other 70% were either genuine offline scenarios or backend issues that persisted across CDNs." |
| **6 critical endpoints** | The 6 financial POST/PUT endpoints protected by idempotency | List them: place order, modify order, exit position, exit all positions, fund addition (checkout/init), fund withdrawal |
| **24h TTL** | How long idempotency records are stored | "24 hours gives enough window for any network-level retry or user coming back to retry. After 24h, the key expires and the same user can place a new order with a fresh key." |
| **70% peak RU reduction** | Database resource consumption by batch jobs during peak hours | "Measured via Grafana. Before: batch jobs consumed ~700 RU/s out of 1000 capacity during market open. After rate limiting: capped at ~200 RU/s. That's a 71% reduction in peak batch consumption." |
| **100% event parity** | Zero analytics discrepancies between platforms | "By definition — both platforms generate code from the same Protobuf schema. It's impossible to have field name mismatches when the source is identical. Before: we had 12+ known discrepancies. After: zero, enforced at compile time." |
| **20% dev productivity** | Time saved by Swaggen code generation | "Rough estimate: writing request/response models + API client for one endpoint takes ~45 min. Swaggen generates it in seconds. Engineers create ~2-3 new endpoints per sprint. That's 1.5-2 hours saved per sprint out of ~8 hours of integration work = ~20-25%." |
| **97+ commands** | GoRedis command count | Count them from the README: 10 string + 15 list + 12 hash + 14 set + 16 sorted set + 6 geo + 6 bloom + 6 bitmap + 3 hyperloglog + 6 pubsub + 5 transaction + 6 scripting + 5 replication + 8 server + 6 sentinel = 124. Conservative claim of 97+. |
| **100K+ ops/sec** | GoRedis throughput | "Measured with redis-benchmark tool, 50 concurrent clients, pipeline depth 16. Simple SET/GET operations. Single machine (M1 MacBook)." |
| **5000x latency reduction** | Configuration Management WASM vs HTTP | "WASM evaluation: ~0.23µs (benchmarked in Go). HTTP evaluation: ~1.2ms (includes network overhead, serialization, handler processing). 1200µs / 0.23µs ≈ 5217x." |

---

## General Interview Tips

### If asked "Walk me through the CDN failover system"

Start with the PROBLEM, not the solution:
> "Share.Market is a trading app. Market hours are 9:15 AM to 3:30 PM. We had a single CDN — when it went down, trading stopped. Even 30 seconds of downtime during peak hours means thousands of failed trades."

Then the HIGH-LEVEL solution:
> "I built an application-layer failover that detects CDN failures in real-time and transparently switches traffic to a backup CDN — user never sees an error."

Then DESIGN DECISIONS if they ask deeper:
> "The key insight was distinguishing CDN failures from backend failures. If the response has backend timing headers, the CDN forwarded successfully — it's a backend issue, not CDN. This prevents unnecessary switches."

### If asked "What was the hardest bug?"

Good options:
1. "The Akamai POST retry edge case — origin-generated 504s were indistinguishable from edge-generated 504s, causing unintended retries. Required a patch from Akamai's engineering team."
2. "Idempotency key lifecycle across CDN failover — ensuring the same key propagates when a request is retriggered on a new CDN, so the backend deduplicates correctly."
3. "Thread safety in CDN failover state — multiple API responses arrive concurrently, all trying to evaluate switch decisions. Had to serialize decisions on a dedicated queue while keeping reads lock-free."

### If asked about system design trade-offs

- **Why application-layer failover vs DNS?** Speed. DNS has propagation delay. Application layer switches in <2s.
- **Why Redis for idempotency vs Postgres?** Latency. Can't add 5ms to every trade order. Redis gives sub-ms lookups.
- **Why token bucket vs leaky bucket?** Burst tolerance. Batch jobs naturally burst; token bucket handles this gracefully.
- **Why SQLite in Configuration Management vs Postgres?** Zero-infrastructure deployment. For a tool used by <100 developers, operational simplicity beats scalability.

---

## Frequently Asked Questions

### "This is a lot of client-side work (Swift). Are you a backend engineer?"

> "The CDN failover detection runs on the client, but the idempotency system, rate limiter, and analytics standardization are backend systems. I worked across the stack because these problems span client and server — you can't build proper idempotency without coordinating both sides. My personal projects (GoRedis, Configuration Management) are pure backend: Go, databases, distributed systems, REST APIs."

### "How do you handle if Redis goes down in the idempotency system?"

> "Fail-open. If Redis is unreachable, the middleware skips idempotency checks and processes the request normally. Better to have a small risk of duplicates than to block all trading. We alert on Redis connectivity issues and the window of exposure is typically seconds."

### "What happens if both CDNs are down?"

> "After exhausting all available CDN rounds (max 2 per session), the system stops switching and surfaces the error to the user. We can't fix a genuinely offline network or a simultaneous outage of both providers. But we expose this in analytics so the operations team knows immediately."

### "Why not use an existing rate limiter like Redis-based sliding window?"

> "We considered it. The problem with Redis-based rate limiting for database queries is you're adding a network hop (to Redis) before every database query. For high-throughput batch jobs doing millions of queries, that overhead compounds. A local in-memory token bucket has zero network cost and is sufficient because batch jobs run on a single service instance (not distributed across many)."
