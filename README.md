# Nexroute

Nexroute is a self-hosted, single-binary AI API gateway written in Go with an embedded React dashboard. It provides multi-provider LLM routing, wire-format translation across OpenAI, Anthropic Claude, Google Gemini, OpenAI Responses, and Ollama APIs, multi-account failover, token-saving optimizations, virtual API keys with RBAC and quotas, and live observability backed by pure-Go SQLite.

## Architecture

Nexroute compiles into a single `CGO_ENABLED=0` binary (~14 MB) with zero external runtime dependencies.

- `cmd/nexroute/`: CLI entrypoint, flags (`-port`, `-host`, `-data-dir`), graceful shutdown, and GC tuning.
- `internal/config/`: Environment and `.env` loader with auto-generated `0600` secret persistence (`jwt-secret`, `api-key-secret`, `machine-id`).
- `internal/storage/`: Pure-Go SQLite (`modernc.org/sqlite`) in WAL mode, Schema v16, typed repositories, settings history snapshots with rollback, and `VACUUM INTO` backups.
- `internal/catalog/`: Built-in provider registry (OpenAI, Anthropic, Gemini, OpenRouter, Groq, DeepSeek, Mistral, xAI, Ollama, and more), model alias/override/studio resolver, and modality capability detector.
- `internal/auth/`: HS256 JWT sessions with revocation, bcrypt password management, HMAC-CRC virtual API keys, 8-flag RBAC, 60s sliding-window RPM/TPM rate limiting, IP jail/bans, probe blocking, and Bansos math PoW voucher claims.
- `internal/translator/`: Bidirectional wire translation and real-time SSE streaming across `openai`, `claude`, `gemini`, `openai-responses`, and `ollama`, including tool call normalization and repair.
- `internal/tokensaver/`: Fail-open RTK tool-result compression, context message pruning, dual-stage semantic cache (exact hash + Jaccard fuzzy), prompt injectors, and inbound/outbound regex/PII guardrails.
- `internal/router/`: Multi-account selection (`fill-first`, `round-robin`, `least-loaded`), circuit breakers, model-scoped cooldowns, conversation affinity stickiness, auto-pruning of dead connections, and multi-model combos (`fallback`, `round-robin`, `expiry-first`, `fusion`).
- `internal/telemetry/`: Live SSE usage hub, USD cost calculator, and circular gateway console log buffer.
- `internal/httpapi/`: Chi HTTP router, security headers, CORS, wire endpoints, management APIs, and SPA fallback.
- `internal/web/` & `web/`: Embedded React 19 + Vite + TypeScript + Tailwind v4 dashboard compiled into `internal/web/dist`.

## Quickstart

### Build from source

Requires Go 1.25+ and Node.js 20+.

```bash
# Build frontend, sync static assets, and compile CGO_ENABLED=0 binary
make build

# Run the gateway (Windows)
./nexroute.exe

# Run the gateway (Linux/macOS)
./nexroute
```

Or run directly with flags:

```bash
./nexroute.exe -port 20128 -host 127.0.0.1 -data-dir ~/.nexroute
```

By default, the dashboard and API listen on `http://127.0.0.1:20128`.

### Development

```bash
# Run Go test suite (pure Go, no CGO)
make test

# Run Go backend directly
make dev
```

## Environment Variables

Nexroute reads OS environment variables first, then `.env.local`, then `.env`.

| Variable | Default | Description |
| --- | --- | --- |
| `PORT` | `20128` | HTTP listen port |
| `HOST` | `0.0.0.0` | HTTP bind address |
| `DATA_DIR` | `~/.nexroute` | Directory for SQLite database and generated secrets |
| `INITIAL_PASSWORD` | `nexroute123` | Initial admin password before first password reset |
| `ALLOW_REMOTE_DEFAULT_LOGIN` | `false` | Allow default password login from non-loopback IPs |
| `JWT_SECRET` | auto-generated | HS256 signing key for dashboard sessions |
| `API_KEY_SECRET` | auto-generated | HMAC secret for virtual API key checksums |
| `REQUIRE_API_KEY` | `false` | Require a valid virtual API key on `/v1/*` endpoints |
| `OUTBOUND_PROXY` | empty | Default HTTP/HTTPS/SOCKS5 outbound proxy URL |
| `NO_PROXY` | empty | Comma-separated hosts bypassing outbound proxy |
| `ENABLE_REQUEST_LOGS` | `false` | Enable verbose request logging |

## API Endpoints

### LLM Wire Endpoints

- `POST /v1/chat/completions` (aliases: `/api/v1/chat/completions`, `/v1/v1/chat/completions`)
- `POST /v1/messages` (alias: `/api/v1/messages`)
- `POST /v1/messages/count_tokens` (alias: `/api/v1/messages/count_tokens`)
- `POST /v1/responses` (aliases: `/api/v1/responses`, `/responses`)
- `POST /v1/embeddings` (alias: `/api/v1/embeddings`)
- `POST /v1/api/chat` (alias: `/api/v1/api/chat`, Ollama format)
- `GET /v1/models` (aliases: `/api/v1/models`, `/models`)
- `GET /v1beta/models` (alias: `/api/v1beta/models`)
- `POST /v1beta/models/{model}:generateContent` and `:streamGenerateContent`

Pass `X-Nexroute-Token-Saver: off` on any chat request to bypass RTK, context pruning, semantic cache, and prompt injectors for that request.

### Management & Public Routes

- Health & Auth: `GET /api/health`, `GET /api/auth/status`, `POST /api/auth/login`, `POST /api/auth/logout`, `POST /api/auth/reset-password`
- Providers & Models: `/api/providers`, `/api/providers/{id}/test`, `/api/providers/prune-dead`, `/api/provider-nodes`, `/api/models`, `/api/models/alias`, `/api/models/disabled`, `/api/model-editor`, `/api/combos`
- Keys, Teams & Vouchers: `/api/keys`, `/api/keys/{id}/rotate`, `/api/keys/{id}/acl`, `/api/keys/{id}/share`, `/api/teams`, `/api/vouchers`, public `GET|POST /api/vouchers/claim`, public `GET /api/share/{token}`
- Usage & Observability: `/api/usage/stats`, SSE `/api/usage/stream`, `/api/usage/request-details`, `/api/pricing`, `/api/translator/console-logs`, SSE `/api/translator/console-logs/stream`, `POST /api/translator/translate`
- Optimization & Security: `/api/token-saver/cache-stats`, `/api/guardrails`, `/api/prompt-injection`, `/api/settings`, `/api/settings/history`, `/api/settings/rollback`, `GET /api/settings/database`, `/api/security/bans`, `/api/security/jail`, `/api/security/events`, `/api/proxy-pools`
