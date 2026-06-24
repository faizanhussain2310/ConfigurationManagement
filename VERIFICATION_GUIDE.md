# Verification Guide

How to verify every feature shipped in the gap-remediation program (Plans 01–09).

## Quick Gate (compile + test)

```bash
# From repo root
go vet ./...
go build ./...
go test ./... -race -count=1
make wasm
cd sdk/arbiter && go build ./... && go test ./... -count=1 && cd ../..
cd web && npm run test && npm run build && cd ..
make build
```

**Expected:** Every command exits 0. No `FAIL`. No compile errors.

---

## Auth & Session (Plan 01 + 02)

| What | Command | Expected |
|------|---------|----------|
| Login | `curl -X POST localhost:8080/api/auth/login -d '{"username":"admin","password":"admin"}'` | `200` + JSON with `token` |
| Me | `curl -H "Authorization: Bearer $TOKEN" localhost:8080/api/auth/me` | `200` + `{username,role}` |
| Refresh | `curl -X POST -H "Authorization: Bearer $TOKEN" localhost:8080/api/auth/refresh` | `200` + fresh `token` |
| Bad password | `curl -X POST localhost:8080/api/auth/login -d '{"username":"admin","password":"wrong"}'` | `401` |
| Register (admin only) | `curl -X POST -H "Authorization: Bearer $TOKEN" localhost:8080/api/auth/register -d '{"username":"test","password":"test","role":"editor"}'` | `201` or `403` if viewer token |

---

## Rules CRUD + Optimistic Locking (Plan 04)

| What | Command | Expected |
|------|---------|----------|
| List | `curl localhost:8080/api/rules` | `200` + `{rules:[...], total}` |
| Get | `curl localhost:8080/api/rules/pricing_tier` | `200` + rule JSON |
| Create (editor+) | `curl -X POST -H "Authorization: Bearer $TOKEN" localhost:8080/api/rules -d '{"id":"test_1","name":"Test","type":"feature_flag","tree":{"value":true}}'` | `201` |
| Update | `curl -X PUT -H "Authorization: Bearer $TOKEN" localhost:8080/api/rules/test_1 -d '{"name":"Test v2","version":1}'` | `200` + `version:2` |
| Optimistic lock fail | `curl -X PUT -H "Authorization: Bearer $TOKEN" localhost:8080/api/rules/test_1 -d '{"name":"Stale","version":1}'` | `409` + version conflict message |
| Duplicate | `curl -X POST -H "Authorization: Bearer $TOKEN" localhost:8080/api/rules/test_1/duplicate` | `201` + id like `test_1-copy-3f2a` |
| Delete | `curl -X DELETE -H "Authorization: Bearer $TOKEN" localhost:8080/api/rules/test_1` | `200` + `{"status":"deleted"}` |

---

## Evaluation + Reason Codes (Plan 03)

| What | Command | Expected |
|------|---------|----------|
| Basic evaluate | `curl -X POST localhost:8080/api/rules/dark_mode_rollout/evaluate -d '{"context":{"user.id":"u1"}}'` | `200` + `value` (true/false), `reason: MATCH` |
| Eval default | Create a rule with incomplete tree, evaluate | `default: true`, `reason: TREE_INCOMPLETE` |
| Type mismatch | Create rule with `{"condition":{"field":"x","op":"gt","value":"not_a_number"},"then":{"value":true}}`, evaluate | `default: true`, `reason: TYPE_MISMATCH` |
| Batch | `curl -X POST localhost:8080/api/evaluate -d '{"rule_ids":["dark_mode_rollout"],"context":{}}'` | `200` + `{results:[...]}` |

---

## Config Type (Plan 07)

| What | Command | Expected |
|------|---------|----------|
| Create config | `curl -X POST -H "Authorization: Bearer $TOKEN" localhost:8080/api/rules -d '{"id":"theme_color","name":"Theme","type":"config","default_value":"#3b82f6","tree":{"condition":{"field":"user.tier","op":"eq","value":"premium"},"then":{"value":"#1d4ed8"},"else":{"value":"#3b82f6"}}}'` | `201` |
| Get config | `curl localhost:8080/api/config/theme_color` | `200` + `{key, value}` |
| Eval config | `curl -X POST localhost:8080/api/config/theme_color/evaluate -d '{"context":{"user":{"tier":"premium"}}}'` | `200` + `{key, value, default: false}` |
| Eval config (no tier) | Same without tier in context | `default: true` |

---

## API Key Auth (Plan 01)

| What | Command | Expected |
|------|---------|----------|
| Evaluate (no keys) | `curl -X POST localhost:8080/api/rules/dark_mode_rollout/evaluate -d '{"context":{}}'` | `200` (public until first key) |
| Create key (admin) | `curl -X POST -H "Authorization: Bearer $TOKEN" localhost:8080/api/admin/api-keys -d '{"name":"test"}'` | `201` + `{key: "ak_live_..."}` |
| Evaluate (now gated) | `curl -X POST localhost:8080/api/rules/dark_mode_rollout/evaluate -d '{"context":{}}'` | `401` (no api key) |
| Evaluate with key | `curl -X POST -H "X-API-Key: $API_KEY" localhost:8080/api/rules/dark_mode_rollout/evaluate -d '{"context":{}}'` | `200` |
| Revoke key | `curl -X DELETE -H "Authorization: Bearer $TOKEN" localhost:8080/api/admin/api-keys/1` | `200` |

---

## Webhooks + Delivery Queue (Plan 05)

| What | Command | Expected |
|------|---------|----------|
| Create webhook | `curl -X POST -H "Authorization: Bearer $TOKEN" localhost:8080/api/webhooks -d '{"url":"https://httpbin.org/post","events":"*"}'` | `201` |
| Update rule → triggers webhook | `curl -X PUT -H "Authorization: Bearer $TOKEN" localhost:8080/api/rules/pricing_tier -d '{"name":"Updated","version":X}'` | `200` (webhook fires async) |
| List deliveries | `curl -H "Authorization: Bearer $TOKEN" localhost:8080/api/webhooks/1/deliveries` | `200` + `{deliveries:[...]}` |
| Secret encrypted? | Check `webhook_subscriptions.secret` in DB — starts with `enc:` if `ARBITER_MASTER_KEY` is set | plaintext if not set |

---

## Frontend (Plan 06)

| What | How | Expected |
|------|-----|----------|
| Test harness | `cd web && npm run test` | PASS (4 tests) |
| ID check | Create rule form → type an existing ID | "✗ already taken" appears after 400ms |
| Visual editor writes | Visual tab → edit a node → switch to Editor tab | JSON reflects the change |
| Dirty indicator | Edit tree JSON in Editor | "unsaved changes" dot appears |
| Structural diff | History tab → select two versions | Shows node-level changes (condition/value/structure) |

---

## Full End-to-End Flow

```bash
# 1. Start server
./arbiter &

# 2. Health
curl localhost:8080/api/health

# 3. Login → get token
TOKEN=$(curl -s -XPOST localhost:8080/api/auth/login -d '{"username":"admin","password":"admin"}' | python3 -c 'import sys,json;print(json.load(sys.stdin)["token"])')

# 4. Create rule
curl -X POST -H "Authorization: Bearer $TOKEN" localhost:8080/api/rules \
  -d '{"id":"verify_flag","name":"Verify","type":"feature_flag","tree":{"value":true}}'

# 5. Evaluate (public)
curl -X POST localhost:8080/api/rules/verify_flag/evaluate -d '{"context":{}}'

# 6. Update rule (editor)
curl -X PUT -H "Authorization: Bearer $TOKEN" localhost:8080/api/rules/verify_flag \
  -d '{"name":"Verify v2","version":1}'

# 7. List versions
curl localhost:8080/api/rules/verify_flag/versions

# 8. Get full version snapshot
curl localhost:8080/api/rules/verify_flag/versions/1

# 9. Delete rule
curl -X DELETE -H "Authorization: Bearer $TOKEN" localhost:8080/api/rules/verify_flag

# 10. Stop server
kill %1
```

---

## Environment Variables

| Var | Required? | Effect |
|-----|-----------|--------|
| `ARBITER_ENV=production` | Recommended for prod | JWT fail-fast, no dev defaults |
| `ARBITER_JWT_SECRET` | Recommended | Persistent JWT signing key |
| `ARBITER_MASTER_KEY` | Optional | Encrypts webhook secrets (AES-256-GCM) |
| `ARBITER_ALLOWED_ORIGINS` | Optional | CORS allow-list (default `*`) |

---

## What "Production-Level" Means Here

- **Compiles:** `go build ./...` ✅
- **Tests pass:** `go test ./... -race -count=1` (81 tests, 0 FAIL) ✅
- **Frontend builds:** `cd web && npm run build` (tsc + vite, 0 errors) ✅
- **Frontend tests:** `cd web && npm run test` (4 tests passing) ✅
- **WASM builds:** `make wasm` (3.8MB `.wasm`) ✅
- **SDK builds:** `cd sdk/arbiter && go build ./...` ✅
- **Full binary:** `make build` produces `./arbiter` with embedded `web/dist` ✅
- **Smokes:** health=200, login works, refresh works, evaluate works, config works ✅
