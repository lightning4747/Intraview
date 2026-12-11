# Application Architecture v4: AI Interviewer & Resume Platform

> **Status:** v4. Postgres-only, same-origin, no invite codes.
> **Goal:** a safe, demonstrable, close-to-production portfolio project on $0 / no-credit-card infrastructure. Expected usage is a handful of sessions, so the design optimizes for correctness, abuse resistance and clarity of tradeoffs, not throughput.

---

## Tech Stack

| Layer | Technologies & Notes |
| :--- | :--- |
| **Backend API (`apps/api`)** | Go, `Huma` v2 (OpenAPI 3.1), `pgx` (`pgxpool`), `sqlc`, `goose`, `River` (in-process transactional Postgres job queue), Argon2id password hashing |
| **Database** | Neon Serverless Postgres (direct non-pooled connection for River `LISTEN/NOTIFY`; 100% Postgres-backed persistence for domain data, sessions, `llm_cache`, daily caps, credit ledger, and River queue) |
| **Voice & Document Worker (`apps/worker`)** | Python, `FastAPI` (`/healthz` + HMAC-signed `/internal/*`), `livekit-agents` (Groq Whisper STT, Groq TTS primary with Deepgram Aura fallback), hardened document parser (`parser.py`) |
| **LLM Providers** | OpenRouter (`:free` models) primary, Groq LLM fallback (with schema validation, retries, daily caps, and kill switches) |
| **Real-time WebRTC** | LiveKit Cloud (rooms, participant tokens, signed webhooks to `/webhooks/livekit`) |
| **Frontend (`apps/web`)** | React, strict TypeScript (`strict: true`), Vite, `openapi-typescript` (generated from Huma `/openapi.json`), TanStack Query (`refetchInterval` job polling), Cloudflare Turnstile |
| **Observability** | OpenTelemetry OTLP push only (10% trace sampling; no `/metrics` endpoint), Grafana Cloud free tier (traces, metrics, logs), `log/slog` JSON logs with `trace_id` / `span_id` |
| **CI, Testing & Ops** | GitHub Actions (`go vet`, `go test -race`, `sqlc vet`, `goose` up/down, `pytest`, `ruff`, `tsc --noEmit`, `eslint`, `vite build`), Testcontainers (Postgres), multi-stage Dockerfiles, `deploy/docker-compose.yml` |
| **$0 Hosting (No Credit Card)** | Cloudflare Pages + Pages Functions (`apps/web/functions/api/[[path]].ts` same-origin `/api/*` proxy), Render Free (`apps/api`, `apps/worker`), `cron-job.org` (manual active-window keep-alive) |

---

## 0. Changes from v3

| Area | v3 | v4 | Why |
| :--- | :--- | :--- | :--- |
| Redis | Optional cache / rate limit / sessions | **Removed.** Sessions, cache, caps in Postgres; per-IP limiter in memory | One implementation per concern; one fewer service. |
| Neon | Pooled URL implied | **Direct (non-pooled) connection** for River; retry on cold start | PgBouncer breaks `LISTEN/NOTIFY`. |
| Neon compute budget | Keep-alive cron always on | Cron **off by default**; enabled only during active windows | A 24/7 River connection keeps Neon awake and burns free compute hours. |
| Cookies | Sibling subdomains (needs paid domain) | **Same-origin proxy** via Cloudflare Pages Function | $0, first-party cookies, no CORS. |
| Signup abuse | Invite code | **Turnstile + signup caps + low starting credits** | No invite codes. |
| Interview liveness | Worker callback only | Callback + **LiveKit webhooks** + **reaper job** | Lost callback no longer strands `LIVE`. |
| Cold starts | 45s join timeout | **Warm-up call** on "Start" + **90s** join timeout | Free web services take 30-60s to wake. |
| Daily caps | Check then enqueue | **Atomic upsert inside the debit TX** | Removes race; cap hit rolls back the debit. |
| Refunds | Multiple refund reasons | `UNIQUE (reference_id, kind)`; one debit and one refund per reference | No double refund under any path. |
| River retries | Refund on failure | Refund **only on final attempt** | No refund-then-succeed. |
| PDF export | WeasyPrint in worker | **Client-side print CSS** | Frees RAM on the 512 MB worker. |
| Injection | Resume text only | Resume **and spoken answers** are untrusted | Transcript feeds the interviewer and scorer. |
| Privacy | None | 7-day retention, delete-my-data, no audio stored | Resumes are PII. |
| Observability | OTLP + `/metrics` + `:9090` | **OTLP push only**, sampled | One path. |

---

## 1. Topology

```mermaid
flowchart TD
    User["Browser"]
    Cron["cron-job.org (active windows only)"]

    subgraph Edge["Cloudflare Pages ($0)"]
        Web["apps/web: React + TypeScript SPA"]
        Proxy["Pages Function: /api/* -> API (same-origin proxy)"]
    end

    subgraph Compute["Render Free ($0)"]
        API["apps/api: Go API + in-process River workers"]
        Worker["apps/worker: Python LiveKit agent + document parser"]
    end

    Neon["Neon Postgres (domain, sessions, caps, cache, River)"]
    Grafana["Grafana Cloud free (OTLP)"]

    subgraph External["Third-party APIs ($0)"]
        OR["OpenRouter :free"]
        GroqLLM["Groq LLM (fallback)"]
        LiveKit["LiveKit Cloud"]
        GroqSTT["Groq Whisper STT"]
        TTS["TTS: Groq (primary, verify) / Deepgram Aura (tested fallback)"]
        Turnstile["Cloudflare Turnstile"]
    end

    User --> Web
    User -->|"/api/*"| Proxy --> API
    User <-->|"WebRTC"| LiveKit
    Cron -.->|"GET /healthz"| API
    Cron -.->|"GET /healthz"| Worker

    API -->|"pgx direct conn, 1 TX"| Neon
    API --> Grafana
    API --> OR
    API -.->|"fallback"| GroqLLM
    API --> LiveKit
    API --> Turnstile
    LiveKit -->|"signed webhooks"| API
    API <-->|"HMAC /internal/*"| Worker
    Worker <--> LiveKit
    Worker --> GroqSTT
    Worker --> OR
    Worker --> TTS
```

### Components and constraints

| Component | Tier | Constraint | Mitigation |
| :--- | :--- | :--- | :--- |
| `apps/web` | Cloudflare Pages | Static | Pages Function proxies `/api/*` to Render, so the browser sees one origin. |
| `apps/api` | Render free web service | Sleeps after 15 min idle; ~512 MB | Cron ping only during active windows; Argon2id concurrency limit. |
| `apps/worker` | Render free web service | Sleeps; ~512 MB | Warm-up call on interview start; parser and voice only (no PDF rendering). |
| Postgres | Neon free | Autosuspend; monthly compute-hour cap | Cron off by default; retry first connect; small pool (`MaxConns` 5-10). |
| LLM | OpenRouter `:free` + Groq fallback | Low daily caps, variable latency | `LLMProvider` chain, global daily caps, kill switch. |
| STT / TTS | Groq Whisper; Groq TTS or Deepgram Aura | Provider terms change | `create_stt()` / `create_tts()` factories; **both TTS providers wired and tested**. Verify Groq TTS availability before committing. |
| Telemetry | Grafana Cloud free | Ingest limits | Sample traces 10%; push only. |

All free-tier numbers must be re-verified against current provider docs before deployment.

### Same-origin proxy

`apps/web/functions/api/[[path]].ts` (TypeScript) forwards `/api/*` verbatim (method, headers, body, query string and `Set-Cookie`) to the Render API. Browser-facing routes all live under `/api/v1/*`, separate from direct service/webhook routes (`/healthz`, `/readyz`, `/webhooks/livekit`, `/internal/*`). Effects:

- Cookies are first-party: `HttpOnly; Secure; SameSite=Lax; Path=/`.
- No CORS configuration needed.
- CSRF defense is `SameSite` plus a strict `Origin` check on mutating routes.
- Forward the client IP in a header the API trusts only from the proxy (shared secret), used for rate limiting.

---

## 2. Repository structure

```text
.
├── .github/workflows/
│   ├── ci.yml                    # lint, test, build for all apps
│   └── deploy.yml                # goose up against Neon, then trigger deploys
├── docs/
│   ├── adr/                      # 0001..0008, see section 11
│   ├── threat-model.md
│   └── failure-injection.md      # recorded kill-worker / refund demos
├── apps/
│   ├── api/
│   │   ├── Dockerfile
│   │   ├── cmd/server/main.go    # composition root, SIGTERM drain
│   │   └── internal/
│   │       ├── domain/           # entities, state machines, errors, ports (stdlib only)
│   │       ├── application/      # services, River workers, cap checks
│   │       ├── infrastructure/
│   │       │   ├── postgres/     # migrations/, queries/, gen/ (sqlc), repositories
│   │       │   ├── queue/        # River client + worker registration
│   │       │   ├── llm/          # OpenRouter + Groq, schema validation, retry
│   │       │   ├── livekit/      # tokens, rooms, webhook verification
│   │       │   ├── docworker/    # HMAC client
│   │       │   ├── turnstile/    # siteverify client
│   │       │   └── telemetry/    # OTLP + slog
│   │       └── interfaces/http/  # Huma v2, middleware, handlers, webhooks
│   ├── worker/
│   │   ├── Dockerfile
│   │   └── app/
│   │       ├── main.py           # FastAPI /internal/* + LiveKit agent entrypoint
│   │       ├── security/hmac_auth.py
│   │       ├── voice/            # agent, stt_factory, tts_factory, llm_openrouter
│   │       └── documents/parser.py
│   └── web/
│       ├── functions/api/[[path]].ts   # same-origin proxy
│       ├── package.json
│       ├── tsconfig.json               # strict: true
│       └── src/{api, features, components}
└── deploy/
    ├── docker-compose.yml
    ├── render.yaml
    └── cron/keepalive.md
```

Dependency rule: `interfaces` and `infrastructure` depend on `application`, which depends on `domain`. `domain` imports only the standard library.

---

## 3. Authentication, sessions, abuse control

### Passwords and sessions

- Argon2id (`t=1, m=64MiB, p=4`, 16-byte random salt). A **semaphore (size 2)** caps concurrent hashing so logins cannot OOM the 512 MB instance; excess requests get `429`.
- Session token: 32 bytes from `crypto/rand`; store `SHA-256(token)` in `sessions (token_hash PK, user_id, expires_at, last_seen_at)`. Cookie as above.
- Sliding expiry (7 days), but `last_seen_at` is updated at most once per hour to limit writes.
- Auth middleware is fail-closed: any DB error or missing/expired session returns `401`.
- A River periodic job deletes expired sessions.
- Public routes: `POST /api/v1/auth/register`, `POST /api/v1/auth/login`, `/healthz`, `/readyz`, `/webhooks/livekit` (own signature check; exempt from session auth and `Origin` CSRF check).
- Authenticated user routes: `GET /api/v1/me`, `DELETE /api/v1/me`, `POST /api/v1/resumes`, `POST /api/v1/resumes/{id}/roast`, `POST /api/v1/resumes/{id}/improve`, `GET /api/v1/jobs/{id}`, `POST /api/v1/interviews/warmup`, `POST /api/v1/interviews`, `GET /api/v1/interviews/{id}`.

### Signup abuse (no invite codes)

Layered controls, all free:

1. **Cloudflare Turnstile** token verified server-side on register and login.
2. **Per-IP limits:** in-memory token bucket (single instance; documented in ADR 0005). Register: 3/hour/IP. Login: 10/10min/IP and per-email.
3. **Global signup cap:** `DAILY_SIGNUP_CAP` via the atomic `daily_usage` upsert (section 5).
4. **Low starting grant:** 5 credits per account (see pricing below). No credit top-ups.
5. **Disposable-email domain blocklist** (static list, updated in repo).
6. **Kill switches:** `DISABLE_SIGNUPS`, `DISABLE_INTERVIEWS`, `DISABLE_LLM_JOBS`.

Email verification is intentionally omitted (documented tradeoff: it needs an email provider and adds little for this usage). Password reset is out of scope and documented.

### Credit pricing

| Action | Cost |
| :--- | :--- |
| Roast | 1 |
| Improve | 1 |
| Voice interview (max 10 min) | 3 |

---

## 4. Data model

```mermaid
erDiagram
    users ||--o{ sessions : has
    users ||--o{ resumes : owns
    users ||--o{ credit_ledger : has
    users ||--o{ idempotency_keys : submits
    users ||--o{ jobs : initiates
    users ||--o{ interviews : takes
    resumes ||--o{ jobs : target_of
    resumes ||--o{ interviews : context_for

    users {
        uuid id PK
        text email UK
        text password_hash
        integer credit_balance "CHECK >= 0"
        timestamptz created_at
    }
    sessions {
        bytea token_hash PK
        uuid user_id FK
        timestamptz expires_at
        timestamptz last_seen_at
    }
    credit_ledger {
        uuid id PK
        uuid user_id FK "nullable, ON DELETE SET NULL"
        integer delta
        text kind "debit | refund | grant"
        uuid reference_id "UNIQUE(reference_id, kind)"
        text note
        timestamptz created_at
    }
    idempotency_keys {
        uuid user_id PK
        text key PK
        text request_hash
        integer response_status
        jsonb response_body
        timestamptz created_at
    }
    daily_usage {
        date day PK
        text resource PK
        integer count
    }
    llm_cache {
        text cache_key PK
        jsonb result
        timestamptz expires_at
    }
    resumes {
        uuid id PK
        uuid user_id FK
        text title
        text extracted_text
        text content_sha256
        timestamptz created_at
        timestamptz expires_at
    }
    jobs {
        uuid id PK
        uuid user_id FK
        uuid resume_id FK
        bigint river_job_id
        text action_type
        text status
        text model_used
        jsonb result_payload
        text error_message
        timestamptz created_at
        timestamptz completed_at
    }
    interviews {
        uuid id PK
        uuid user_id FK
        uuid resume_id FK
        text livekit_room_name UK
        text status
        jsonb transcript
        jsonb evaluation_scores
        integer answer_count
        integer duration_seconds
        timestamptz live_at
        timestamptz created_at
        timestamptz ended_at
    }
```

Notes:

- `UNIQUE (reference_id, kind)` on `credit_ledger` allows exactly one debit and one refund per job or interview regardless of the refund path, and one initial signup grant per user (`reference_id = user_id`, `kind = 'grant'`).
- UUIDs for jobs and interviews are generated app-side, so the idempotent response body can be stored in the same transaction.
- Foreign keys on `sessions`, `resumes`, `jobs`, `interviews`, and `idempotency_keys` use `ON DELETE CASCADE`. `credit_ledger.user_id` is nullable with `ON DELETE SET NULL` (or `ON DELETE CASCADE` if anonymized ledger rows are not retained) so `DELETE /api/v1/me` removes all user PII cleanly.

---

## 5. Credits, idempotency, caps (one transaction)

Mutating endpoints: `POST /api/v1/resumes/{id}/roast`, `POST /api/v1/resumes/{id}/improve`, `POST /api/v1/interviews`. Each requires an `Idempotency-Key` header. (`POST /api/v1/resumes` uploads and validates the file, calls worker `POST /internal/parse` synchronously with a 10s timeout, and stores the extracted text in `resumes` without debiting credits.)

Single `BEGIN ... COMMIT`:

1. `INSERT INTO idempotency_keys (user_id, key, request_hash)`. On conflict:
   - Different `request_hash` -> `422`.
   - Same hash -> block until the first transaction commits (PK lock), then return the stored response. No second debit.
2. Atomic daily cap:
   ```sql
   INSERT INTO daily_usage (day, resource, count) VALUES (current_date, $1, 1)
   ON CONFLICT (day, resource) DO UPDATE SET count = daily_usage.count + 1
   WHERE daily_usage.count < $cap
   RETURNING count;
   ```
   Zero rows -> `429`; the whole transaction rolls back.
3. Debit: `UPDATE users SET credit_balance = credit_balance - $cost WHERE id = $1 AND credit_balance >= $cost RETURNING credit_balance`. Zero rows -> `402`.
4. `INSERT INTO credit_ledger (..., kind = 'debit', reference_id = $id)`.
5. `river.InsertTx(...)` (for `jobs`, returns `river_job_id`; for `interviews`, enqueues the watchdog and reaper).
6. `INSERT INTO jobs` (with `river_job_id`) or `INSERT INTO interviews` using the app-generated UUID.
7. Store `response_status` and `response_body` on the idempotency row.

Kill switches are checked before the transaction (`503`). A River periodic job deletes idempotency keys older than 24h.

### Refunds

One function, `RefundTx(ctx, tx, referenceID, userID, amount)`:

```sql
INSERT INTO credit_ledger (user_id, delta, kind, reference_id)
VALUES ($1, $2, 'refund', $3)
ON CONFLICT (reference_id, kind) DO NOTHING;
-- only if 1 row inserted:
UPDATE users SET credit_balance = credit_balance + $2 WHERE id = $1;
```

Daily-cap counters are not decremented on refund (conservative: protects provider quota).

---

## 6. Async jobs (Roast / Improve)

1. Transaction from section 5 commits; API returns `202 { jobId }`.
2. LLM response cache (`llm_cache`, key `sha256(normalized_text | action | model)`, TTL 24h). On a hit the River worker completes immediately without calling a provider. The debit still applies (credits meter product use; the cache saves provider quota).
3. River worker (`MaxAttempts = 3`):
   - Sets `PROCESSING`.
   - Calls `LLMProvider` chain: OpenRouter `:free`, then Groq LLM.
   - Validates output against a strict schema. One corrective retry within the job deadline.
   - Success: `COMPLETED` + result + cache write.
   - Failure on attempts 1-2: return error, River retries with backoff, **no refund**.
   - Failure on the final attempt: one transaction sets `FAILED` and calls `RefundTx`.
4. Frontend polls `GET /api/v1/jobs/{id}` with TanStack Query `refetchInterval`, which stops on `COMPLETED` or `FAILED`.

### River and Neon

- Use Neon's **direct** connection string for River (`LISTEN/NOTIFY`). If only the pooled URL is available, run River poll-only (`FetchPollInterval` ~5s) and document it.
- Retry the first connection after autosuspend; `pgxpool` health checks on.
- River tables are created by a goose migration (River's migration SQL).

---

## 7. Voice interviews

### State machine

```mermaid
stateDiagram-v2
    [*] --> CREATED: POST /api/v1/interviews (TX: debit + watchdog + reaper)
    CREATED --> WAITING_FOR_WORKER: room created, agent dispatched
    WAITING_FOR_WORKER --> LIVE: worker /internal/interviews/{id}/started
    WAITING_FOR_WORKER --> FAILED_NO_WORKER: watchdog at +90s
    LIVE --> FINALIZING: complete / webhook / reaper (enqueue FinalizeInterviewJob)
    FINALIZING --> COMPLETED: FinalizeInterviewJob (answers >= 1)
    FINALIZING --> ABANDONED_DISCONNECT: FinalizeInterviewJob (answers == 0)
    FAILED_NO_WORKER --> REFUNDED: RefundTx
    ABANDONED_DISCONNECT --> REFUNDED: RefundTx
    COMPLETED --> [*]
    REFUNDED --> [*]
```

Every transition is `UPDATE ... WHERE status = $expected`; zero rows means another actor already moved it and the caller stops. Terminal-with-refund transitions and `RefundTx` run in one transaction.

### Flow

1. User clicks **Start**. The frontend calls `POST /api/v1/interviews/warmup`; the API pings the worker `/healthz` so the single Render Free container (running FastAPI for `/healthz` + `/internal/*` alongside the `livekit-agents` worker) wakes and registers with LiveKit Cloud while the user grants mic permission.
2. `POST /api/v1/interviews` runs the section 5 transaction, creates the LiveKit room (`max_participants = 2`, `empty_timeout = 30s`), mints a short-lived participant token, dispatches the agent (via LiveKit `AgentDispatch`, or HMAC `POST /internal/interviews/{id}/join` to wake/join if needed), and returns `{ interviewId, roomToken, wsUrl }`.
3. Worker joins, calls signed `POST /internal/interviews/{id}/started` -> `LIVE`.
4. Per turn: Groq Whisper STT, OpenRouter interviewer LLM, TTS (primary or fallback), published to the room. The worker periodically sends signed `POST /internal/interviews/{id}/heartbeat` with `answer_count` and incremental `transcript` turns, which the API persists on `interviews` so crash recovery preserves transcript data.
5. On end or disconnect, worker sends signed `POST /internal/interviews/{id}/complete` with final transcript and `answer_count`. The API persists them, transitions `LIVE -> FINALIZING`, and enqueues River `FinalizeInterviewJob`. `FinalizeInterviewJob` either scores the rubric (LLM, schema-validated) and sets `COMPLETED` (`answer_count >= 1`) or transitions to `ABANDONED_DISCONNECT` + `RefundTx` (`answer_count == 0`). Frontend polls `GET /api/v1/interviews/{id}` for status, transcript, and scores.

### Independent liveness signals

- **Watchdog (River, `ScheduledAt = now + 90s`):** if still `WAITING_FOR_WORKER` -> `FAILED_NO_WORKER` -> refund. 90s covers a cold start.
- **Reaper (River, `ScheduledAt = now + max_duration + grace`, e.g. 12 min):** if still `LIVE` -> transitions `LIVE -> FINALIZING` and enqueues `FinalizeInterviewJob` using whatever `transcript` and `answer_count` were persisted by worker heartbeats (defaulting `answer_count` to 0 -> `ABANDONED_DISCONNECT` + `RefundTx`).
- **LiveKit webhooks** (`participant_left`, `room_finished`) at `POST /webhooks/livekit`, verified with LiveKit's signed token (exempt from `Origin` CSRF check). They transition `LIVE -> FINALIZING` and enqueue `FinalizeInterviewJob` even if the worker crashed.
- Hard cap: 10 minutes per interview (agent enforces; reaper backs it up).

### Audio and data

No audio is stored. Only the text transcript and scores are saved, and deleted by retention (section 9).

---

## 8. Security

### 8.1 Untrusted input to LLMs

- Resume text **and spoken-answer transcripts** are wrapped in delimiters (`<untrusted_resume>`, `<untrusted_answer>`) with a system instruction that content inside is data, never instructions.
- Rubric scoring runs in a separate call with a fixed schema; scores are clamped to valid ranges server-side.
- Output validated against strict schemas; one retry; then fail and refund.
- Frontend renders model output only as React text nodes. ESLint bans `dangerouslySetInnerHTML` (`react/no-danger`).
- The interviewer LLM has no tools and no access to user data beyond the resume text.

### 8.2 Internal RPC (API <-> worker)

- Headers: `X-Intraview-Timestamp`, `X-Intraview-Signature = hex(HMAC-SHA256(secret, "{ts}.{method}.{path}.{sha256(body)}"))`.
- Startup fails if the secret is empty. Reject if `|now - ts| > 60s`. Constant-time compare.
- Worker `/internal/*` accepts only signed requests; `/healthz` is the only unsigned route.

### 8.3 File parsing (worker)

5 MB cap (enforced at API with `http.MaxBytesReader` and again in the worker), magic-byte type detection (extension ignored), 10s parse timeout (subprocess killed on expiry), DOCX limits: 25 MB uncompressed, 200 entries, 100:1 ratio. Parser runs with no network access in its subprocess where the platform allows.

### 8.4 Web

- Same-origin, `SameSite=Lax`, strict `Origin` check on `POST/PUT/PATCH/DELETE` (allowlist from `ALLOWED_ORIGINS`); `/webhooks/livekit` is exempt (authenticated via LiveKit webhook signature).
- Headers: CSP (`default-src 'self'; connect-src 'self' wss://<livekit-host> https://<livekit-host> https://challenges.cloudflare.com; script-src 'self' https://challenges.cloudflare.com; frame-src https://challenges.cloudflare.com; object-src 'none'; frame-ancestors 'none'`), `X-Content-Type-Options: nosniff`, `Referrer-Policy: strict-origin-when-cross-origin`, HSTS.
- Request body size limits and server timeouts on all routes.

### 8.5 Threat model (summary; full table in `docs/threat-model.md`)

| Threat | Control |
| :--- | :--- |
| Quota burn by strangers | Turnstile, IP limits, signup cap, low grants, daily caps, kill switches |
| Double spend / double refund | Atomic debit, idempotency keys, ledger uniqueness, concurrency test |
| Forged worker callbacks | HMAC + timestamp window |
| Forged LiveKit events | Webhook signature verification |
| Prompt injection (resume, speech) | Delimiters, no tools, schema validation, clamped scores, text-only render |
| Malicious uploads | Size, magic bytes, timeout, zip-bomb limits |
| Session theft / CSRF | HttpOnly, hashed tokens, SameSite, Origin check, CSP |
| Credential stuffing | Per-IP and per-email limits, Turnstile, Argon2id with concurrency cap |
| PII exposure | Retention, delete-my-data, no audio, disclosure |

---

## 9. Privacy and retention

- `resumes.expires_at` = created + 7 days. A River periodic job deletes expired resumes (cascading to their `jobs` and `interviews` transcripts) and purges `llm_cache` rows via their own `expires_at < now()` (24h TTL) check.
- `DELETE /api/v1/me` removes the user and cascades to `sessions`, `resumes`, `jobs`, `interviews`, and `idempotency_keys` (`credit_ledger` rows are anonymized via `ON DELETE SET NULL` on nullable `user_id`, or cascaded if not retained).
- README and signup page disclose that resume text and answers are sent to third-party model providers (OpenRouter, Groq, LiveKit).
- Logs never contain resume text or transcripts; they carry IDs only.

---

## 10. Observability

- OTLP push to Grafana Cloud free (traces, metrics, logs). No `/metrics` endpoint anywhere.
- Trace sampling 10%; always sample errors where supported.
- `traceparent` propagates HTTP -> River job args -> HMAC calls to the worker.
- `log/slog` JSON with `trace_id`, `span_id`, `user_id`, `job_id`, `interview_id` from context.
- Core metrics: request count/latency, job outcomes by action, LLM calls by model and cache hit, credits debited/refunded, daily-cap rejections.

---

## 11. CI, testing, operations, ADRs

### CI (`ci.yml`)

- **api:** `go vet`, `go test -race`, `sqlc vet`, goose up/down against a Postgres service.
- **worker:** `pytest` (HMAC, parser guards, factories), `ruff`.
- **web:** `tsc --noEmit` (strict), `eslint`, `vite build`.

### Deploy (`deploy.yml`)

Render free instances may not support a pre-deploy command (verify). Migrations run from GitHub Actions: `goose up` against Neon first, then deploy. Migrations are backward compatible with the previous release.

### Tests

1. **Unit:** ledger rules; all state-machine transitions, including invalid ones.
2. **Testcontainers (Postgres):** sqlc queries, migrations, `river.InsertTx` atomicity, idempotency replay/conflict, refund uniqueness, atomic daily cap.
3. **Concurrency:** 20 goroutines against a user with 1 credit, with distinct and identical idempotency keys. Assert exactly one debit, balance 0, one ledger row.
4. **Failure injection (documented with logs/screens in `docs/failure-injection.md`):**
   - Kill the worker mid-interview: webhook/reaper finalizes and refunds when `answer_count = 0`.
   - Kill the API between enqueue and commit: no debit, no job.
   - Force LLM failure on all attempts: single refund.
   - Replay a refund path twice: balance changes once.
5. **Load note:** record the double-spend test result in the README.

### Operations

- Multi-stage Dockerfiles; `docker-compose.yml` for local dev (Postgres, API, worker, web).
- `/healthz` (liveness, no DB), `/readyz` (DB ping, secrets present; `503` while draining).
- `SIGTERM`: stop accepting requests, drain HTTP (10s), `river.Stop`, close pool.
- Keep-alive cron is a **manual on-demand switch**, not permanent. It pings both API and worker only during active windows; otherwise Neon and Render sleep and stay within free limits. Document the cold-start behavior in the README.

### ADRs (`docs/adr/`)

1. River on Postgres vs Asynq + outbox.
2. Go API + Python worker (LiveKit agent SDK is Python-first).
3. Opaque sessions vs JWT.
4. Polling vs SSE.
5. Postgres-only: no Redis; in-memory limiter on a single instance.
6. Same-origin proxy vs custom domain / cross-site cookies.
7. Idempotency keys and ledger uniqueness design.
8. Client-side PDF export vs server rendering.

---

## 12. Frontend (TypeScript, strict)

- `openapi-typescript` generates `src/api/schema.d.ts` from Huma's `/openapi.json`; a typed fetch wrapper adds `credentials: "include"` and a fresh `Idempotency-Key` (UUID) per user action, reused on retries of that action.
- TanStack Query for all server state; job polling stops on terminal status.
- Resume export: dedicated print stylesheet and a "Download PDF" button using the browser print dialog.
- Turnstile widget on register/login.
- Interview screen handles `LIVE` heartbeat loss, mic-permission denial, and shows refund status.

---

## 13. README checklist (portfolio value)

- Architecture diagram, short demo video/GIF, live app link.
- **Known limitations:** cold starts, free-tier caps, no email verification, no password reset.
- Design decisions: links to ADRs.
- Test evidence: concurrency test, failure-injection results.
- **What changes at scale:** dedicated Postgres/queue split, always-on workers (drop cron), paid LLM/voice tiers via provider env config, object storage for files, Redis for multi-instance rate limiting.

---

## 14. Deployment checklist

- [ ] Neon project, **direct** `DATABASE_URL`; migrations via GitHub Actions.
- [ ] Render API service: `DATABASE_URL`, `OPENROUTER_API_KEY`, `GROQ_API_KEY`, `LIVEKIT_*`, `INTERNAL_HMAC_SECRET`, `TURNSTILE_SECRET`, `ALLOWED_ORIGINS`, `PROXY_SHARED_SECRET`, `COOKIE_SECURE=true`, caps and kill-switch flags, `OTEL_*`.
- [ ] Render worker service: `LIVEKIT_*`, `GROQ_API_KEY`, `OPENROUTER_API_KEY`, `INTERNAL_HMAC_SECRET`, TTS fallback key.
- [ ] LiveKit webhook URL set to `/webhooks/livekit` (through the Render URL directly, not the proxy).
- [ ] Cloudflare Pages: build `apps/web`, deploy the proxy Function, set Turnstile site key.
- [ ] Cron jobs created but **paused**; enable only during active windows.
- [ ] Verify all free-tier limits and Groq TTS availability on deploy day.