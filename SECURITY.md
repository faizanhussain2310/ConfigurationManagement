# Security Policy

## Default credentials
Arbiter seeds a default `admin` / `admin` account on first run. **Change it immediately:**
1. Log in as `admin`.
2. Open the Users panel → create a new admin user with a strong password.
3. Delete the default `admin` account.

## Required production settings
| Variable | Purpose | Production requirement |
|----------|---------|------------------------|
| `ARBITER_ENV=production` | Enables strict mode | Recommended |
| `ARBITER_JWT_SECRET` | Stable JWT signing key | **Required** (server refuses to start without it in production) |
| `ARBITER_MASTER_KEY` | base64 32-byte key for encrypting webhook secrets at rest | Strongly recommended |
| `ARBITER_ALLOWED_ORIGINS` | Comma-separated CORS allow-list | Recommended behind a known frontend origin |

Generate a master key: `head -c 32 /dev/urandom | base64`

## API keys
Read-only API keys gate the evaluate endpoints once at least one key exists
(opt-in). Manage them under the Admin → API Keys panel (`/api/admin/api-keys`).
Keys are shown once at creation and stored only as SHA-256 hashes.

## Reporting a vulnerability
Email <security@your-domain.example> with details. Do not open public issues for
security reports.
