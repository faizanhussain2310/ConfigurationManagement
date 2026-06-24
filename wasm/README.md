# Arbiter WASM Engine

The WASM build (`cmd/wasm/main.go`) compiles the pure evaluation engine to WebAssembly, exposing two JS-callable functions: `evaluate` and `validateRule`.

## What it DOES
- Evaluate a decision tree against a context object (`evaluate`).
- Validate a rule's tree structure (`validateRule`).
- Supports all operators, combinators, `pct` rollout, and the `config` override tree.

## What it does NOT do (API-layer concerns)
- **Schedule enforcement** — does NOT check `active_from` / `active_until`. The caller must check the activation window before calling `evaluate()`.
- **Version history / eval history** — no persistence.
- **Authentication / RBAC / API keys** — none.
- **Composite resolution** — does NOT fetch child rules from a DB; composite rules must be resolved by the caller.

## Build
`make wasm` produces `wasm/arbiter.wasm` + `wasm/wasm_exec.js`. See `wasm/example.html`.
