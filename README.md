# Intraview

AI-powered resume critique, rewrite suggestions, and real-time voice mock interviews built with a Go API, River transactional job queue, Python FastAPI + LiveKit voice worker, PostgreSQL, and React/TypeScript.

![Intraview Home Screen](./home_screen.png)

## Architecture

```mermaid
flowchart LR
  Browser["Browser (React + LiveKit Client)"] -->|Same-origin /api/*| Pages["Cloudflare Pages Proxy"]
  Pages -->|X-Proxy-Secret| API["Go API (apps/api) + River"]
  Browser <-->|WebRTC Audio| LiveKit["LiveKit Cloud"]
  LiveKit -->|Signed Webhooks| API
  API <-->|ACID Tx + River Queue| PG["PostgreSQL (Neon)"]
  API <-->|HMAC-SHA256 /internal/*| Worker["Python Worker (apps/worker)"]
  Worker <-->|WebRTC Agent| LiveKit
  API -->|LLM Critique & Scoring| LLM["OpenRouter / Groq"]
  Worker -->|STT / LLM / TTS| VoiceAI["Groq / Deepgram / OpenRouter"]
```

- **Go API (`apps/api`)**: Huma v2 OpenAPI router, opaque `HttpOnly` cookie sessions (`SHA-256` hashed), atomic credit ledger, idempotency keys, River transactional workers (`roast_improve`, `interview_watchdog`, `interview_reaper`, `finalize_interview`, periodic cleanup), and OpenTelemetry OTLP export.
- **Python Worker (`apps/worker`)**: FastAPI internal service with HMAC-SHA256 authentication for sandboxed PDF/DOCX parsing (`/internal/parse`) and LiveKit voice interview agent dispatch (`/internal/interviews/{id}/join`).
- **Web (`apps/web`)**: Strict TypeScript + React + TanStack Query + `openapi-typescript` generated client + Cloudflare Pages Function same-origin proxy (`functions/api/[[path]].ts`).

## Local Development

### Using Docker Compose

```bash
docker compose -f deploy/docker-compose.yml up --build
```

Services:
- Web UI: `http://localhost:5173`
- Go API: `http://localhost:8080` (OpenAPI at `/openapi.json`, health at `/healthz` and `/readyz`)
- Python Worker: `http://localhost:8000`
- PostgreSQL 16: `localhost:5432`

### Running Tests Locally

```bash
# Go API (unit + Testcontainers integration, concurrency, and failure-injection tests)
cd apps/api && go vet ./... && go test -race -v ./...

# Python Worker (HMAC, parser guards, factories)
cd apps/worker && ruff check . && pytest -v

# Web (strict typecheck, ESLint, production build)
cd apps/web && npm run typecheck && npm run lint && npm run build
```

## Design Decisions (ADRs)

- [ADR 0001: River on Postgres vs Asynq + Outbox](docs/adr/0001-river-on-postgres.md)
- [ADR 0002: Go API + Python Worker Split](docs/adr/0002-go-api-python-worker.md)
- [ADR 0003: Opaque Server-Side Sessions vs JWT](docs/adr/0003-opaque-sessions-vs-jwt.md)
- [ADR 0004: Short Polling vs Server-Sent Events](docs/adr/0004-polling-vs-sse.md)
- [ADR 0005: Postgres-Only State (No Redis)](docs/adr/0005-postgres-only-no-redis.md)
- [ADR 0006: Same-Origin Proxy via Cloudflare Pages Functions](docs/adr/0006-same-origin-proxy.md)
- [ADR 0007: Idempotency Keys and Ledger Uniqueness Design](docs/adr/0007-idempotency-and-ledger-uniqueness.md)
- [ADR 0008: Client-Side PDF Export vs Server Rendering](docs/adr/0008-client-side-pdf-export.md)

Security and reliability documentation:
- [Threat Model](docs/threat-model.md)
- [Failure Injection & Concurrency Suite](docs/failure-injection.md)
- [Keep-Alive Cron Runbook](deploy/cron/keepalive.md)

## Test Evidence

- **Concurrency & Double-Spend Prevention**: Verified in [`concurrency_failure_test.go`](apps/api/internal/infrastructure/postgres/concurrency_failure_test.go) against real `postgres:16-alpine` via Testcontainers:
  - 20 concurrent goroutines with 1 credit and distinct `Idempotency-Key`s -> 1 debit succeeds, 19 receive `ErrInsufficientCredits`, balance `0`, 1 `debit` ledger row.
  - 20 concurrent goroutines with 1 credit and identical `Idempotency-Key` -> 1 executes, 19 replay the stored `202` response with the same `JobID`, balance `0`, 1 `debit` ledger row.
- **Failure Injection**: Verified against real Postgres + River workers:
  - LLM failures on attempts 1–2 do not refund; attempt 3 marks `FAILED` and issues one `RefundTx`.
  - Interview watchdog refunds `WAITING_FOR_WORKER` interviews that never go `LIVE`.
  - Interview reaper and LiveKit webhook move `LIVE` interviews with `answer_count = 0` to `FINALIZING` -> `ABANDONED_DISCONNECT` -> `REFUNDED`.
  - Duplicate `RefundTx` calls are idempotent (`UNIQUE(reference_id, kind)`).
  - Transaction rollback between `river.InsertTx` and `Commit` leaves zero debits, zero jobs, and zero `river_job` rows.

## Known Limitations

- **Cold starts**: Deployed on Render Free and Neon Free. Idle services sleep after 15 minutes (Render) and 5 minutes (Neon), causing 20–40s cold starts on first request. Use the manual keep-alive switch in [`deploy/cron/keepalive.md`](deploy/cron/keepalive.md) during active demo windows.
- **Free-tier caps**: Daily global caps (`DAILY_SIGNUP_CAP`, `DAILY_ROAST_CAP`, `DAILY_IMPROVE_CAP`, `DAILY_INTERVIEW_CAP`) and rate limits protect upstream OpenRouter/Groq/LiveKit quotas.
- **Auth scope**: No email verification or password reset flow in this version.

## Privacy & Third-Party Disclosure

- Uploaded resumes (`.pdf`, `.docx`) are parsed for text only, stored with a **7-day TTL**, and automatically purged by a River periodic job.
- No interview audio is recorded or stored; only text transcripts and rubric scores are persisted.
- Resume text and spoken-answer transcripts are sent to third-party AI and voice providers (**OpenRouter**, **Groq**, **LiveKit**, and **Deepgram** when enabled) to generate critiques, conduct interviews, and score responses.
- `DELETE /api/v1/me` immediately deletes the user account and cascades sessions, resumes, jobs, interviews, and idempotency keys (ledger entries are anonymized with `user_id = NULL`).

## What Changes at Scale

- **Database & Queue Split**: Move River to dedicated worker replicas with a direct PostgreSQL connection (or dedicated queue DB) instead of in-process workers on the API.
- **Always-On Compute**: Upgrade Render/Neon off free tiers and remove the manual keep-alive cron.
- **Multi-Instance Rate Limiting**: Replace `InMemoryRateLimiter` with Redis-backed sliding-window rate limiting.
- **Object Storage**: Store raw uploaded resume files in S3/R2 instead of keeping only extracted text in Postgres.
- **Paid AI/Voice Tiers**: Swap free-tier OpenRouter/Groq models via `OPENROUTER_MODEL` / `GROQ_MODEL` / `TTS_PROVIDER` environment variables with no code changes.
