# Intraview — Testing Infrastructure & Verification Plan

> **Stage A Deliverable** — Comprehensive repository audit, gap verification, deterministic testing harness architecture, and prioritized P0/P1/P2 implementation plan.
> All file paths, line references, symbols, and baseline test results below were observed directly in the repository.

---

## 1. Current Codebase Assessment

Intraview is a three-service monorepo targeting $0 / free-tier infrastructure (Cloudflare Pages + Pages Functions, Render Free web services, Neon Serverless Postgres, LiveKit Cloud, OpenRouter `:free`, Groq voice/LLM, Deepgram Aura, Grafana Cloud OTLP):

- **`apps/api` (Go 1.26.10, `Huma` v2, `pgx/v5`, `sqlc`, `goose`, `River`)**:
  - `internal/domain/` (`credits.go`, `disposable_emails.go`, `email.go`, `errors.go`, `interview.go`, `job.go`, `ports.go`): stdlib-only domain entities, state machines, credit pricing (`roast=1`, `improve=1`, `interview=3`, `StartingCredits=5`), and repository/provider port interfaces.
  - `internal/application/` (`auth_service.go`, `config.go`, `idempotency.go`, `interview_service.go`, `job_service.go`, `refund.go`, `resume_service.go`): transactional business workflows, `runIdempotentDebitTx`, `RefundTx`, email canonicalization, and 30-day soft-delete restoration.
  - `internal/infrastructure/`: `postgres/` (4 `goose` migrations, `sqlc` `gen/`, `store.go`), `queue/` (River client + 8 workers), `llm/` (`prompts.go`, `client.go`), `livekit/` (`client.go`), `docworker/` (`client.go`), `turnstile/` (`client.go`), `security/` (`argon2.go`, `hmac.go`, `ratelimit.go`), `telemetry/` (`telemetry.go`).
  - `internal/interfaces/http/`: `router.go`, `middleware.go`, `errors.go`, `handlers_{auth,resume,job,interview,internal,system}.go`.
  - `cmd/server/main.go`: composition root, startup fail-fast checks, graceful `SIGTERM` drain.
- **`apps/worker` (Python 3.11, FastAPI, `livekit-agents` 1.8.13, `pypdf`, `python-docx`)**:
  - `app/config.py`: `pydantic-settings` config (`INTERNAL_HMAC_SECRET` fail-fast).
  - `app/security/hmac_auth.py`: HMAC-SHA256 signing and FastAPI `verify_hmac` dependency.
  - `app/documents/parser.py`: magic-byte PDF/DOCX extraction, DOCX zip-bomb guards, 10s subprocess kill.
  - `app/voice/`: `agent.py`, `answer_checks.py`, `stt_factory.py`, `tts_factory.py`, `llm_openrouter.py`.
  - `app/main.py` + `start.sh`: serves `/healthz`, `/internal/parse`, `/internal/interviews/{id}/join` alongside the LiveKit `AgentServer` process.
- **`apps/web` (React 18, TypeScript strict, Vite 6, TanStack Query, `livekit-client`, Cloudflare Pages Function)**:
  - `functions/api/[[path]].ts`: same-origin `/api/*` proxy injecting `X-Proxy-Secret` and `CF-Connecting-IP`.
  - `src/api/` (`client.ts`, `queries.ts`, `types.ts`, `proxyTarget.ts`), `src/shared/` (`credits.ts`, `historyRestore.ts`, `resumeDocument.ts`, `resumeTemplates.ts`), `src/components/` (`OutOfCreditsModal.tsx`, `TurnstileWidget.tsx`, `DotGrid.tsx`, `NeoMarquee.tsx`), `src/screens/` (10 screen/preview files), `src/App.tsx`.

### Discrepancies Between `docs/Architecture.md` / ADRs and Implementation

| Area | Documented (`Architecture.md` / ADRs) | Actual Implementation |
| :--- | :--- | :--- |
| **Non-voice LLM fallback** | `Architecture.md` (lines 15, 67, 102, 349): Groq fallback for all LLM jobs | `cmd/server/main.go:83-92`, `llm/client.go:53-61,147,162`: Groq removed from `Roast`/`Improve` (`allowGroq=false`); kept only for voice questions/scoring (`allowGroq=true`). |
| **Account deletion** | `Architecture.md:216-222,298,451`, `docs/threat-model.md:17`: hard delete `users` immediately | `00004_users_soft_delete.sql`, `store.go:497-523`, `auth_service.go:120-140`, `workers.go:498-517`: 30-day soft delete (`deleted_at = now()`, `credit_balance = 0`), zero-credit re-signup restore, daily `CleanupDeletedUsersWorker`. |
| **Email normalization** | Undocumented in `Architecture.md` | `domain/email.go`: lowercases, strips `+` aliases, strips Gmail/Googlemail dots on register/login. |
| **Resume history hydration** | Undocumented on `GET /api/v1/resumes` | `00003_jobs_latest_index.sql`, `handlers_resume.go:23-24`: hydrates `latestRoast` and `latestImprove` on `ResumeDTO`. |
| **OpenAPI codegen** | `Architecture.md:17,513`: `openapi-typescript` generates `src/api/schema.d.ts` | `src/api/schema.d.ts` does not exist; `client.ts` uses handwritten `types.ts`. `types.ts:111` limits `style` to `'friendly' \| 'realistic' \| 'tough'`, whereas Go `handlers_interview.go:63` accepts any string and defaults to `"balanced"`. |
| **Frontend layout & test stack** | `Architecture.md:157`: `src/{api,features,components}` | Actual layout is `src/{api,components,screens,shared,styles,assets}`. Tests use `node --test` + custom `tsxLoader.mjs`, not Vitest/RTL/MSW. |
| **LLM cache key** | `Architecture.md:346`: `sha256(normalized_text \| action \| model)` | `workers.go:36-43`: hashes `normalized \| action` only (omits `model`, prompt version, and schema version). |
| **Register rate limit** | `Architecture.md:185`: `3/hour/IP` | `auth_service.go:65,72`: enforces both `3/hour/IP` and `3/hour/email`. |
| **Idempotency conflict HTTP code** | `docs/adr/0007`: `409 Conflict` | `Architecture.md:309` & `errors.go:36-37`: `422 Unprocessable Entity` (`409` is returned for `ErrIdempotencyPending`). |
| **Interview duration & polling** | `Architecture.md:199,398`: 10-min cap; `ADR 0004`: stop polling on terminal states | `InterviewSetupScreen.tsx:27-31` shows `15/30/45 min` labels; `queries.ts:83-85` polls through `FAILED_NO_WORKER` / `ABANDONED_DISCONNECT`. |
| **LiveKit default agent name** | Same agent name expected across API and worker | `worker/app/voice/agent.py:496,507` uses `intraview-interviewer`; `livekit/client.go:21` defaults to `intraview-agent` if `LIVEKIT_AGENT_NAME` is unset. |
| **Worker OTel & subprocess isolation** | `Architecture.md:18,424,459-462`: OTLP push, `traceparent` propagation, no-network parser subprocess | `apps/worker/app/` has zero OTel/`traceparent` code; `parser.py:188` passes full `os.environ.copy()` (secrets included) with no `rlimit` or network isolation. |
| **API telemetry metrics** | `Architecture.md:462-463`: core metrics and `WithLogIDs` | `telemetry.go` defines `WithLogIDs` and OTLP setup, but zero custom metrics or `WithLogIDs` calls exist in `apps/api/`. |
| **CI coverage** | `ci.yml` runs all app checks | `ci.yml` does not run `apps/web` `npm test`, `sqlc generate` drift check, `openapi.json` drift check, architecture checks, or Semgrep. |

---

## 2. Existing Testing Capabilities & Baseline

Measured baseline executed in this session (Docker socket unavailable inside default sandbox; Testcontainers Postgres suite status noted separately):

- **Go API (`apps/api`)**:
  - `sqlc vet` & `go vet ./...`: **PASS**.
  - Unit/adapter/HTTP packages (`domain`, `application`, `docworker`, `livekit`, `llm`, `queue`, `security`, `turnstile`, `interfaces/http`): **PASS** (`go test -count=1`). Includes `TestDomainStdlibOnly` (`domain/domain_test.go:15-37`).
  - `internal/infrastructure/postgres` (Testcontainers Postgres 16: `migrations_test.go`, `concurrency_failure_test.go`, `resume_history_pg_test.go`, `auth_soft_delete_e2e_test.go`): requires Docker socket (`BypassSandbox: true` locally or Postgres service in CI); not runnable inside default sandbox.
  - Zero fuzz tests, zero `cmd/server` tests, zero `telemetry` tests, zero `POST /api/v1/resumes` HTTP upload tests, zero HTTP interview/job endpoint tests.
- **Python Worker (`apps/worker`)**:
  - `.venv/bin/ruff check .`: **PASS** (0 errors).
  - `.venv/bin/pytest -q`: **27 passed** (`test_answer_checks.py`, `test_api_callbacks.py`, `test_hmac_auth.py`, `test_parser.py`, `test_voice_factories.py`).
  - No `pytest-cov`, no `hypothesis`, no `import-linter`, almost zero coverage of `agent.py` (660 lines) and `main.py` multipart/base64 extraction branches.
- **Frontend (`apps/web`)**:
  - `npm run typecheck` (`tsc --noEmit`): **PASS** (0 errors).
  - `npm run lint` (`eslint src functions`): **PASS** (0 errors, `react/no-danger: error`).
  - `npm test` (`node --test tests/*.test.mjs`): **13 passed** (`creditGate.test.mjs`, `historyRestore.test.mjs`, `viteProxy.test.mjs`) using `tsxLoader.mjs` + `renderToStaticMarkup` + hand-rolled DOM shim.
  - Zero tests for `functions/api/[[path]].ts`, `AuthScreen`, `TurnstileWidget`, `InterviewScreen`, `FeedbackScreen`, `ResumePreview`, `resumeDocument.ts`, `api/queries.ts`, or most `api/client.ts` methods.
- **Repo-wide**:
  - `make` and `k6` are installed on the host (`/usr/bin/make`, `/usr/bin/k6`); no `Makefile`, no `AGENTS.md`, no `.semgrep/`, no `dependency-cruiser`, no `k6` scripts exist yet.

---

## 3. Identified Testing and Architectural Gaps (Including Section 19 Investigation)

### Section 19 Investigation Results

| # | Target | Status | Supporting Code & Evidence | Consequence | Proposed Fix & Regression Test |
| :-: | :--- | :--- | :--- | :--- | :--- |
| 1 | **Cache keys missing prompt or schema versions** | **CONFIRMED** | `apps/api/internal/infrastructure/queue/workers.go:36-43,89` (`computeLLMCacheKey` hashes only `normalized \| action`; omits `model`, prompt version, schema version). | Editing prompts (`llm/prompts.go`), schemas (`domain/job.go`), or `OPENROUTER_MODEL` serves stale cached JSON for up to 24h. | Include `model`, `promptVersion`, and `schemaVersion` in `computeLLMCacheKey`. Add unit test in `workers_test.go` proving version/model change busts cache key. |
| 2 | **Cached user data surviving account deletion** | **CONFIRMED** | `migrations/00001_init_schema.sql:50-55` (`llm_cache` has no `user_id`); `store.go:497-523` (`DeleteUser`) and `users.sql:33-35` (`HardDeleteUser`) never purge `llm_cache`. | Verbatim resume quotes/rewrites (PII) remain in `llm_cache` up to 24h post-deletion and can hit another user's identical text. | Scope `llm_cache` by `user_id` (`ON DELETE CASCADE`) or purge user cache keys in `DeleteUser` (note: also prevents cross-user cache leakage). Test in `migrations_test.go` / `auth_soft_delete_e2e_test.go`. |
| 3 | **Interviews stranded in `CREATED` after dispatch failure** | **PARTIALLY MITIGATED** | `workers.go:229-248` (`InterviewWatchdogWorker` accepts both `CREATED` and `WAITING_FOR_WORKER`), **but** `interview_service.go:152-156` discards `CreateRoom`/`DispatchAgent`/`JoinInterview`/transition errors and returns `201`. Watchdog exhaustion (`MaxAttempts: 3`) strands permanently. | User gets `201` for a dead room and waits 90s for refund; if Watchdog hits 3 transient DB errors, interview strands forever. | Fail/refund immediately if `CreateRoom` fails (see #9); add Reaper/sweep fallback for stale `CREATED`/`WAITING_FOR_WORKER` > 10m. Test Watchdog on `CREATED` + exhausted Watchdog edge case. |
| 4 | **Interviews stranded in `FINALIZING` after exhausted retries** | **CONFIRMED (Split-TX)** | `workers.go:358-365` handles `ScoreInterview` exhaustion (`abandonAndRefund`), **but** `interview_service.go:178-184`, `195-201` and `workers.go:289-298` commit `LIVE -> FINALIZING` in one query, then call `WithinTx(EnqueueFinalizeInterview)` separately. Also DB error in final attempt leaves `FINALIZING`. | Crash or error between `MoveLiveToFinalizing` and `EnqueueFinalizeInterview` permanently strands the interview in `FINALIZING` (Reaper ignores non-`LIVE`). | Perform `CompleteInterviewToFinalizing`/`MoveLiveToFinalizing` and `tx.EnqueueFinalizeInterview` in a **single** `WithinTx` transaction. Add failure-injection test in `concurrency_failure_test.go`. |
| 5 | **HMAC replay within accepted timestamp window** | **CONFIRMED** | `security/hmac.go:19,51-90` (`VerifyRequest`) and `apps/worker/app/security/hmac_auth.py:45-88` validate `\|now - ts\| <= 60` (`121s` window) with zero nonce/signature replay tracking. | Captured `/internal/*` requests (`/parse`, `/join`, `/heartbeat`, `/complete`) can be replayed repeatedly within 121s. | Add `X-Intraview-Nonce` signed in the HMAC canonical string with a bounded 120s TTL replay cache in both API and worker. Add replay tests in Go and Python. |
| 6 | **Daily caps allowing initial request when configured to `0`** | **CONFIRMED** | `queries/daily_usage.sql:1-7` (`INSERT ... ON CONFLICT DO UPDATE ... WHERE count < $2` skips `WHERE` on initial `INSERT`, returning `count=1` when `$2=0`); `cmd/server/main.go:230-240` (`envInt` treats `n <= 0` as invalid and falls back to defaults `50`/`100`/`30`). | Setting any `DAILY_*_CAP=0` fails to block requests (env var ignored, and SQL allows 1st row even when `cap=0` is passed directly). | Guard `INSERT ... SELECT current_date, $1, 1 WHERE $2 > 0` in `daily_usage.sql` + short-circuit `cap <= 0` in `store.go` + `envNonNegInt` in `main.go`. Test `cap=0` in `migrations_test.go` (real Postgres). |
| 7 | **Queued jobs retaining deleted user information** | **CONFIRMED** | `queue/args.go:6-54` stores `UserID`, `JobID`, `ResumeID`, `InterviewID` in `river_job.args`; `store.go:497-523` (`DeleteUser`) never deletes/cancels `river_job` rows; `workers.go:133-146` calls `UpsertLLMCache` even if `CompleteJob` updated 0 rows. | `river_job.args` retains deleted IDs until River retention cleanup; in-flight `RoastImproveWorker` can still populate `llm_cache` after `DeleteUser`. | Cancel/delete non-finalized `river_job` rows for `user_id` in `DeleteUser`; check `rowsAffected > 0` on `CompleteJob` before `UpsertLLMCache`. Test in `concurrency_failure_test.go`. |
| 8 | **Duplicate or out-of-order heartbeat processing** | **CONFIRMED** | `handlers_internal.go:17-24,55-76` has no monotonic sequence/timestamp; `queries/interviews.sql:33-36` (`UpdateInterviewHeartbeat`) unconditionally overwrites `transcript`, `answer_count`, `duration_seconds` `WHERE id=$1 AND status='LIVE'`; `store.go:391-403` discards `rowsAffected`. | Delayed or replayed `answer_count=0` heartbeat overwrites `answer_count>=1`, causing Reaper/Webhook finalization to refund a completed interview. | Require monotonic `sequence` (or `answer_count >= interviews.answer_count AND duration_seconds >= interviews.duration_seconds`) in `UpdateInterviewHeartbeat`. Test out-of-order heartbeats against real Postgres. |
| 9 | **External room creation failure after credit debit** | **CONFIRMED** | `interview_service.go:96-159`: commits 3-credit debit + `201` idempotency record (`96-132`), then ignores errors from `lk.CreateRoom`, `lk.DispatchAgent`, `worker.JoinInterview`, and `TransitionInterviewStatus` (`152-156`). | Dead room returns `201 Created`, caches dead `roomToken` in `idempotency_keys`, and locks 3 credits for 90s until Watchdog fires. | Create LiveKit room (or fail/refund synchronously without caching `201` if `CreateRoom` fails) before returning `201`. Add unit test in `application_test.go`. |
| 10 | **Duplicate job execution causing inconsistent side effects** | **CONFIRMED (Non-refund side effects & Watchdog race)** | `workers.go:133-146` ignores `CompleteJob` `rowsAffected` before writing `llm_cache`; `workers.go:221,240` (`InterviewWatchdogWorker`) reads `iv.Status` outside TX before transitioning `from=status`, racing with `Start`'s `CREATED -> WAITING_FOR_WORKER` (`interview_service.go:156`) and silently skipping refund! | Watchdog race can strand an interview in `WAITING_FOR_WORKER` with no refund; duplicate `RoastImproveWorker` runs waste LLM quota and overwrite cache post-failure. | Transition `WHERE status IN ('CREATED', 'WAITING_FOR_WORKER')` inside Watchdog's single TX; gate `SetJobProcessing` and `CompleteJob` `rowsAffected > 0`; unify `MoveLiveToFinalizing` + enqueue in 1 TX. Test race in `concurrency_failure_test.go`. |
| 11 | **Unbounded resume upload or parser resource consumption** | **CONFIRMED IN WORKER (MITIGATED IN GO API)** | **Go API**: bounded via `MaxResumeBodyMiddleware` + Huma `MaxBodyBytes` (`5 MiB + 64 KiB`), though `handlers_resume.go` leaks `/tmp` multipart files (`RemoveAll()` not called) and `/webhooks/livekit` uses silent `LimitReader`. **Worker**: `hmac_auth.py:93` (`await request.body()`) and `main.py:37,44,46` buffer the entire body in RAM *before* checking `max_upload_bytes`. `parser.py` lacks PDF page/stream decompression caps, trusts ZIP header `file_size`, duplicates ZIP parsing in parent, buffers unbounded `stdout`, has no `rlimit`, no network isolation, and leaks parent secrets via `os.environ.copy()`. | Worker OOM on large/malformed uploads or PDF decompression bombs; secret exposure to parser subprocess. | Enforce `Content-Length` + streaming cap before `request.body()` in `main.py`/`hmac_auth.py`; scrub `env` and add `RLIMIT_AS`/`RLIMIT_CPU` + `unshare -n` (where supported) + PDF page/text limits in `parser.py`; add `defer input.RawBody.RemoveAll()` in Go. |

### Additional Architectural Violations & Coupling
1. **Clean Architecture violation (`infrastructure/livekit` -> `interfaces/http`)**: `apps/api/internal/infrastructure/livekit/client.go:17,35,219-258` imports `interfaces/http` for `LiveKitWebhookVerifier`/`LiveKitWebhookEvent`, violating `docs/Architecture.md:164`.
2. **Cross-infrastructure & worker->application coupling**: `postgres/store.go:18` imports `queue` args; `queue/workers.go:20,22` imports `application` and `postgres/gen` directly (forcing brittle `stubDBTX` in `workers_test.go:37-39`).
3. **Frontend cross-screen coupling**: `InterviewScreen.tsx:11` imports `ActiveInterviewSession` from `InterviewSetupScreen.tsx`; `LandingMode` is duplicated in `shared/credits.ts:3` and `screens/LandingScreen.tsx:20`.
4. **Hardcoded `time.Now()` & `uuid.NewString()`**: `auth_service.go`, `resume_service.go`, `job_service.go`, `interview_service.go`, `idempotency.go`, `refund.go`, `store.go`, `workers.go`, and `worker/app/voice/agent.py` call wall clocks and random UUIDs directly.

---

## 4. Proposed Tools with Justification

Every tool below is free/open-source and chosen against existing repo equivalents:

| Layer | Tool | Justification & Existing Equivalent Check |
| :--- | :--- | :--- |
| **Go API** | `testing`, `httptest`, `-race`, `go vet`, `testing.F` (stdlib) | Built into Go 1.26; zero extra deps; already used across 9 packages. Fuzzing (`testing.F`) needs no external library. |
| **Go API** | `testcontainers-go/modules/postgres` + `goose/v3` + `sqlc` | Already in `go.mod` / `GOPATH/bin`. Real Postgres 16 semantics cannot be verified with mocks. Add `sqlc generate` + `git diff --exit-code` consistency check. |
| **Go API** | `github.com/riverqueue/river/rivertest` | Ships inside existing `github.com/riverqueue/river v0.51.2` dependency; tests transactional enqueues and worker execution cleanly. |
| **Go API** | `go/ast` + `go/parser` (or `golang.org/x/tools/go/packages`) | Extends existing `domain/domain_test.go` (`go/parser`) across all Go layers (`domain`, `application`, `infrastructure`, `interfaces`) with stdlib/already-vendored tools. |
| **Python Worker** | `pytest`, `pytest-asyncio`, `ruff`, `httpx` | Already pinned in `apps/worker/requirements.txt`. |
| **Python Worker** | `pytest-cov`, `hypothesis`, `import-linter` (pinned in `requirements-dev.txt` or `requirements.txt`) | Minimal additions: `pytest-cov` for branch/coverage visibility on `agent.py`/`parser.py`, `hypothesis` for property-based parser/answer-check fuzzing, `import-linter` for enforcing Python module boundaries without custom AST scripts. |
| **Frontend** | `tsc --noEmit`, `eslint` (`react/no-danger`), `openapi-typescript` | Already in `apps/web/package.json`. Add CI/Makefile check verifying `apps/api` OpenAPI export stays in sync with `src/api/schema.d.ts` (replacing drift-prone handwritten DTOs). |
| **Frontend** | `vitest`, `@testing-library/react`, `@testing-library/jest-dom`, `jsdom`, `msw` | Replaces the fragile hand-rolled `createMinimalDomEnv` (215 lines in `creditGate.test.mjs`) and `tsxLoader.mjs` (Node deprecation warning `DEP0205`), enabling real DOM interactions, fake timers for polling/timeouts, and deterministic HTTP mocking without Playwright/browsers. Keep `node --test` support for Cloudflare Pages Function / pure Node checks or migrate cleanly into Vitest. |
| **Frontend** | `dependency-cruiser` | Zero equivalent in repo; enforces circular-dep and layer rules across `src/{api,shared,components,screens}` and `functions/`. |
| **Repo-wide** | `Semgrep` (CE, pinned rules in `.semgrep/`) | Zero SAST equivalent in repo (`eslint` only covers `apps/web`). Enforces cross-language rules (raw SQL, PII logging, `dangerouslySetInnerHTML`, insecure TLS, subprocess shell, direct LLM SDK calls outside adapters) with positive/negative test fixtures (`semgrep --test`). |
| **Repo-wide** | `k6` (already installed at `/usr/bin/k6`) | Already installed on host; tests local Docker Compose latency, credit contention, idempotency, and rate limits with production-URL safeguards. |
| **Repo-wide** | `Makefile`, `AGENTS.md`, `GitHub Actions` | Unifies local developer, agent, and CI commands (`verify-fast`, `verify`, `verify-full`). |

---

## 5. Required Testability Refactoring (for Approval Before Stage C)

1. **Inject clocks & IDs in Go (`domain`/`application`/`queue`/`store`)**: Add `Now func() time.Time` (default `time.Now`) and `NewID func() string` (default `uuid.NewString`) options to `AuthService`, `ResumeService`, `JobService`, `InterviewService`, `postgres.Store`, and `queue` workers so 30-day soft-delete boundaries, session touch/expiry, and cache TTLs require zero sleeps or DB timestamp hacks.
2. **Move `LiveKitWebhookEvent` / `LiveKitWebhookVerifier` from `interfaces/http` to `domain` (or `application`)**: Eliminates the Clean Architecture inversion where `infrastructure/livekit` imports `interfaces/http`.
3. **Define service interfaces in `interfaces/http/router.go`**: Replace concrete `*application.*Service` fields in `http.Dependencies` so HTTP handler tests can run without spinning up full services when testing HTTP edge cases.
4. **Route River worker persistence through `domain.Store` / `domain.Tx` (or dedicated repository port)**: Eliminates `stubDBTX` returning `nil` in `workers_test.go` and enables clean `rivertest` unit + Testcontainers integration coverage.
5. **Consolidate duplicated test store fakes**: Extract one shared `testkit.MemStore` for Go unit tests (replacing 4 drifting copies) whose `IncrementDailyUsageIfUnderCap` matches Postgres semantics (`cap <= 0` rejected).
6. **Generate & wire `apps/web/src/api/schema.d.ts`**: Add a Go CLI flag/tool (`go run ./cmd/openapi` or `router.GenerateOpenAPI`) exporting `openapi.json` without needing a running server, then generate `src/api/schema.d.ts` via `openapi-typescript`.
7. **Extract `apps/worker` voice dependencies cleanly**: Inject `Settings`, clock (`monotonic`), and optional `LiveKitAPI` / `ApiCallbackClient` factories into `entrypoint` and `Interviewer` for deterministic unit testing of `agent.py` without `livekit-agents` runtime sockets.

---

## 6. Complete Test Matrix

### Go API (`apps/api`)
- **Domain (`internal/domain`)**: credit cost & ledger delta rules; every `(from, to)` pair in `InterviewStatus` and `JobStatus` state machines; terminal state immutability; `ClampScore`; `ValidateRoastResult` / `ValidateImproveResult` / `ValidateInterviewEvaluation`; `NormalizeEmail` (whitespace, casing, `+` aliases, Gmail/Googlemail dots vs non-Gmail dots); `IsDisposableEmail`; `TestArchitectureBoundaries` (via `go/ast`/`packages`).
- **Security (`internal/infrastructure/security`)**: Argon2id hash/verify roundtrip, semaphore cap=2 -> `ErrTooManyRequests` (`429`), context cancellation; token bucket per-IP/per-email refill & pruning; HMAC canonical signing, expired/future skew (`60s` vs `61s`), tampered body/method/path, nonce replay rejection (post-fix), **shared cross-language HMAC test vectors**.
- **Application (`internal/application`)**: `AuthService` (register, login, disposable email, normalized duplicate email, 30-day soft-delete restore with `0` credits vs `>30`-day fresh `5` credits, sliding session touch threshold, fail-closed session, logout, `DeleteMe`, kill switches, caps); `ResumeService` (empty/oversized rejection, short extracted text, SHA-256, 7-day expiry); `JobService` (idempotency replay/conflict/pending, `402` debit, daily cap, kill switch); `InterviewService` (`Warmup`, `Start` room/dispatch failure handling, `MarkStarted`, `Heartbeat`, `CompleteFromWorker`, `HandleLiveKitWebhook`); `RefundTx` idempotency.
- **HTTP (`internal/interfaces/http`)**: every route (`/healthz`, `/readyz` draining 503, `/webhooks/livekit`, `/internal/interviews/{id}/{started,heartbeat,complete}`, `/api/v1/auth/*`, `/api/v1/me`, `/api/v1/resumes{,/{id}}`, `/api/v1/resumes/{id}/{roast,improve}`, `/api/v1/jobs/{id}`, `/api/v1/interviews{,/warmup,/{id}}`), error mapping (`MapDomainError`), CSRF `Origin` checks, CSP/security headers, `TrustedClientIP` (`X-Proxy-Secret` + `CF-Connecting-IP`), `MaxResumeBodyMiddleware` (`413`), `/openapi.json` determinism.
- **Postgres & River (`internal/infrastructure/postgres`, `queue`)**: Goose `up -> down-to 0 -> up` for migrations `00001..0004`; `sqlc` query correctness; constraints (`credit_balance >= 0`, `UNIQUE(reference_id, kind)`); `daily_usage` `cap=0` & cap exhaustion; soft-delete cascade + `DeleteUser` cleanup (`llm_cache`, `river_job`); `RoastImproveWorker` (cache hit/miss/TTL, OpenRouter failure -> retry 1..2 no refund -> attempt 3 `FAILED` + single `RefundTx`, recovery on attempt 2); `InterviewWatchdogWorker` (`CREATED` & `WAITING_FOR_WORKER` -> `FAILED_NO_WORKER` -> `REFUNDED`, race with `Start`); `InterviewReaperWorker` + `FinalizeInterviewWorker` (`answer_count >= 1` -> `COMPLETED`, `0` -> `ABANDONED_DISCONNECT` -> `REFUNDED`, scoring exhaustion fallback); periodic cleanup workers (sessions, 24h idempotency keys, 7d resumes, expired `llm_cache`, >30d `deleted_at` users).
- **Concurrency & Failure Injection (`postgres/concurrency_failure_test.go`)**: 20 goroutines competing for 1 credit (distinct keys, identical keys); concurrent identical key with different payload (`422`); 20 concurrent refunds for same reference; concurrent daily cap contention; concurrent `Start` vs Watchdog; concurrent LiveKit webhook + Reaper + `/complete`; concurrent `DeleteUser` + in-flight `RoastImproveWorker`; DB/enqueue rollback after every step of `runIdempotentDebitTx` and `CompleteFromWorker`.
- **Fuzzing (`testing.F`)**: `VerifyRequest` (HMAC), `NormalizeEmail`, `ParseSessionCookie`/bearer extraction, `Idempotency-Key` validation, `llm.stripCodeFences` + JSON schema validators (`Roast`/`Improve`/`Questions`/`Score`), `livekit.VerifyWebhook`.
- **External Adapters (`llm`, `livekit`, `docworker`, `turnstile`)**: `httptest` simulations for 200, malformed JSON, schema mismatch + corrective retry, 401/403, 429, 500/503, timeout (`context.DeadlineExceeded`), partial/truncated body, OpenRouter failure with Groq **blocked** on non-voice (`Roast`/`Improve`) vs Groq fallback **enabled** on voice (`GenerateInterviewQuestions`/`ScoreInterview`).

### Python Worker (`apps/worker`)
- **HMAC Auth**: shared cross-language test vectors (`tests/fixtures/hmac_vectors.json`), empty secret fail-fast, missing/malformed/expired/future timestamps, tampered body/method/path, replay rejection (post-fix).
- **Document Parser**: valid PDF/DOCX (including `<w:hyperlink>` and tables), empty/corrupted/unsupported/extension-spoofed files, dynamic >5 MiB boundary, DOCX entry count >200, uncompressed >25 MiB, ratio >100:1, Hypothesis property-based fuzzing on arbitrary bytes & malformed ZIP headers, subprocess timeout + process kill, subprocess crash exit code -> 500, streaming body size limit before RAM buffering.
- **Voice Agent & Factories**: `create_stt()`, `create_tts()` (`groq` primary & `deepgram` fallback, invalid keys/providers), `create_llm()` / `create_groq_fallback_llm()`, `answer_checks`, `Interviewer` state/draft truncation (7000B), `assess_answer` prompt delimiters + fallback model + `answer_check_fallback`, `finish_answer`/`repeat_question` RPCs (2403/2409/2400/2410 & idempotency), `_heartbeat_loop` recovery, `HARD_CAP_SECONDS`, `entrypoint` join timeout & `finally` callbacks.

### Frontend & Pages Proxy (`apps/web`)
- **Proxy (`functions/api/[[path]].ts`)**: method/body/query/status preservation, multiple `Set-Cookie` headers, `X-Proxy-Secret` injection & client spoof stripping, `CF-Connecting-IP` forwarding & `X-Forwarded-For` stripping, missing `API_ORIGIN` / network error -> `502 application/problem+json`.
- **API Client & Polling (`src/api/`)**: `credentials: 'include'`, `Idempotency-Key` generation & retry reuse, `signal` validation, `401` unauthorized hook & `suppressUnauthorizedHook`, `402`/`429` (`Retry-After`)/`503` handling, `204` response, `useMeQuery`, `useJobQuery` / `useInterviewQuery` polling termination using fake timers (`vi.useFakeTimers()`).
- **Components & Screens**: `AuthScreen` (login/register, password toggle, disclosure), `TurnstileWidget` (local dev bypass + script load/error/reset), `LandingScreen` (upload gating, file validation, History/Account popovers), `OutOfCreditsModal`, `PricingScreen`, `ResumePendingScreen`, `RoastScreen`, `ImproveScreen` + `ResumePreview` (`composeResume`, XSS-escaped text node checks, template switch), `InterviewSetupScreen` (mic error, warmup, key rotation), `InterviewScreen` (LiveKit mock room events, mic denial, disconnect, `REFUNDED`/`FAILED_NO_WORKER`/`ABANDONED_DISCONNECT`), `FeedbackScreen`.

---

## 7. Critical Business and Security Invariants

1. **Non-negative balance & single ledger movement**: `users.credit_balance >= 0` always; at most one `debit` and one `refund` per `(reference_id, kind)` in `credit_ledger`.
2. **Idempotency atomicity**: A failed or rolled-back debit transaction leaves zero debits, zero ledger rows, zero jobs/interviews, zero `river_job` rows, and zero daily-cap increments.
3. **Final-attempt-only refunds**: Intermediate River retries (`attempt < MaxAttempts`) never refund; final failure (`attempt == MaxAttempts`) refunds once atomically with terminal `FAILED` status.
4. **No stranded interviews**: Every interview transitions monotonically to either `COMPLETED` (`answer_count >= 1`) or `REFUNDED` (`FAILED_NO_WORKER` / `ABANDONED_DISCONNECT` with `answer_count == 0`).
5. **Groq isolation**: Non-voice endpoints (`/roast`, `/improve`) never invoke Groq.
6. **Zero-credit soft-delete abuse resistance**: Account deletion sets `deleted_at = NOW()` and `credit_balance = 0`; re-signup via any normalized email alias (`+`, case, Gmail dots) within 30 days restores with `0` credits.
7. **Auth & boundary fail-closed**: Empty `INTERNAL_HMAC_SECRET` aborts startup; missing/invalid session returns `401`; cross-origin mutations return `403`; untrusted LLM inputs stay wrapped in `<untrusted_*>` with no tools and text-only React rendering; logs contain zero resume/transcript PII.

---

## 8. Proposed Test Directory Structure

```text
.
├── Makefile
├── AGENTS.md
├── .semgrep/
│   ├── rules.yml                     # Custom Semgrep security & architecture rules
│   └── tests/                        # Positive & negative fixture files per rule
├── tests/
│   ├── fixtures/
│   │   ├── hmac_vectors.json         # Shared Go <-> Python HMAC test vectors
│   │   └── ai_golden_cases.json      # Synthetic golden resumes, injections, malformed LLM JSON
│   ├── load/
│   │   ├── lib/guard.js              # Production URL blocker & shared helpers
│   │   ├── smoke.js
│   │   ├── contention.js             # Credit & idempotency contention + DB invariant check
│   │   └── auth_stress.js
│   └── e2e/
│       └── fake_providers.py         # Deterministic fake OpenRouter/Groq/LiveKit/Turnstile for Compose load/failure tests
├── apps/api/
│   ├── AGENTS.md
│   └── internal/
│       ├── arch_test.go              # Go package dependency fitness functions
│       ├── testkit/                  # Shared deterministic clock, IDs, fake store, HTTP/LLM doubles
│       └── .../*_test.go & *_fuzz_test.go
├── apps/worker/
│   ├── AGENTS.md
│   ├── pyproject.toml                # pytest-cov, hypothesis, importlinter contracts
│   └── tests/
│       ├── conftest.py
│       ├── test_architecture.py      # Import Linter runner / boundary verification
│       └── test_*.py
└── apps/web/
    ├── .dependency-cruiser.cjs
    ├── vitest.config.ts
    └── tests/
        ├── setup.ts                  # jsdom + MSW server + @testing-library/jest-dom
        ├── mocks/handlers.ts         # MSW handlers
        ├── proxy.test.ts             # Cloudflare Pages Function tests
        └── .../*.test.tsx
```

---

## 9. Shared Fixtures and Mock Provider Design

- **Cross-language HMAC fixture (`tests/fixtures/hmac_vectors.json`)**: Canonical `{secret, timestamp, method, path, body, expected_sha256, expected_signature}` vectors consumed by both Go (`security_test.go`) and Python (`test_hmac_auth.py`) to guarantee byte-for-byte parity.
- **Deterministic AI golden fixtures (`tests/fixtures/ai_golden_cases.json`)**: Synthetic resumes (clean, minimal, prompt-injection payload, duplicate substring edge case), synthetic transcript turns (relevant, irrelevant, injection, empty), malformed JSON outputs, and out-of-range scores (`-5`, `99`).
- **Deterministic fake provider suite (`apps/api/internal/testkit` + `tests/e2e/fake_providers.py`)**: Controllable `httptest` / HTTP server supporting scripted failure modes: `OK`, `InvalidSchema`, `RateLimit429`, `Auth401`, `Unavailable503`, `NetworkReset`, `Timeout`, `PartialJSON`, and `FailPrimaryThenFallback`.
- **In-memory/disabled telemetry**: Tests use `telemetry.Setup(ctx, "test", "")` (or SDK `tracetest.NewInMemoryExporter()`) and `slog.NewJSONHandler(&buf, nil)` so zero telemetry ever leaves the host and log assertions can scan `buf` for leaked synthetic PII strings.

---

## 10. Testcontainers Configuration Strategy

- Extract a single reusable `apps/api/internal/testkit/pgtest.go` (`StartPostgres(t)` / `NewIsolatedSchema` or shared container per package via `TestMain`):
  - Uses pinned `postgres:16-alpine` (matching production Postgres 16 / Neon target).
  - Applies all Goose migrations (`00001..00004`) via `goose.Up`.
  - Runs `TRUNCATE ... RESTART IDENTITY CASCADE` (or per-test schema/DB) between tests instead of booting a fresh container for every test function (reduces suite time from ~32s for 8 containers to ~4s for 1 container + clean isolation).
  - Exposes `Pool`, `GenQueries`, `Store`, and deterministic seed helpers (`SeedUser`, `SeedResume`, `SeedInterview`).

---

## 11. Architecture Verification Rules

- **Go (`apps/api/internal/arch_test.go`)**:
  - `internal/domain`: stdlib only; cannot import `application`, `infrastructure`, `interfaces`, `cmd`, or any third-party module.
  - `internal/application`: may import `domain` (plus approved utility packages like `google/uuid`); cannot import `infrastructure/*`, `interfaces/*`, `cmd/*`, `pgx`, `river`, `huma`, or `net/http` (once HTTP status constants are decoupled).
  - `internal/infrastructure/*`: cannot import `interfaces/*` or `cmd/*`; external SDKs (`huma` in `interfaces/http` only, `pgx`/`sqlc` in `postgres`/`queue` only, `river` in `queue`/`postgres` only, OpenRouter/Groq HTTP in `llm` only).
  - `internal/interfaces/http`: cannot import `infrastructure/postgres` or `sqlc` `gen` directly; routes through `application` / `domain` ports.
- **TypeScript (`apps/web/.dependency-cruiser.cjs`)**:
  - Zero circular dependencies; `functions/` isolated from `src/`; `src/shared/` independent of `components/`/`screens/`/`api/client`; `src/components/` independent of `screens/`/`api/client`; no cross-screen imports (after moving `ActiveInterviewSession` and `ResumePreview`).
- **Python (`apps/worker/pyproject.toml` `[tool.importlinter]`)**:
  - Layers: `app.main` -> `app.voice` -> `{app.documents, app.security, app.config}`.
  - Independence: `app.voice` forbidden from importing `app.documents` or `app.main`; `app.config`, `app.security`, `app.documents` independent of each other; `app.voice.answer_checks` pure stdlib.

---

## 12. Semgrep Rule Strategy

Stored locally in `.semgrep/rules.yml` (never pulled from mutable remote packs) with positive and negative fixtures verified via `semgrep --test .semgrep/`:
1. `intraview-no-dangerously-set-inner-html` (`ERROR`, TS/TSX): bans `dangerouslySetInnerHTML`.
2. `intraview-no-insecure-tls` (`ERROR`, Go/Py/TS): bans `InsecureSkipVerify: true`, `verify=False`, `NODE_TLS_REJECT_UNAUTHORIZED=0`.
3. `intraview-no-hardcoded-secrets` (`ERROR`, Go/Py/TS): flags literal secret tokens (`sk-or-`, `gsk_`, non-test HMAC secrets outside `*_test.*`).
4. `intraview-no-shell-subprocess` (`ERROR`, Py/Go): bans `subprocess.*(..., shell=True)` and `os.system` in Python, and `exec.Command("sh", "-c", ...)` in Go `apps/`.
5. `intraview-no-raw-sql-concat` (`ERROR`, Go): bans `fmt.Sprintf`/`+` inside `pgx` `Query`/`Exec` outside tests.
6. `intraview-no-direct-llm-outside-adapter` (`ERROR`, Go/Py): restricts `openrouter.ai` / `api.groq.com` endpoints to `apps/api/internal/infrastructure/llm/` and `apps/worker/app/voice/` (excluding tests).
7. `intraview-no-pii-in-logs` (`WARNING`/`ERROR`, Go/Py): flags `slog.*` or `logger.*` keys/args referencing `extracted_text`, `ExtractedText`, `transcript`, `password`, or `password_hash`.
8. `intraview-http-client-must-have-timeout` (`WARNING`, Go/Py): flags `http.DefaultClient` / bare `&http.Client{}` without `Timeout` and bare `httpx.AsyncClient()` without `timeout=`.

---

## 13. k6 Testing Scenarios

Implemented under `tests/load/` using a Docker Compose test override (`deploy/docker-compose.test.yml`) wired to `tests/e2e/fake_providers.py` (never real external quotas or production URLs).
- **Production safeguard (`tests/load/lib/guard.js`)**: Aborts immediately (`exec.test.abort`) unless `BASE_URL` starts with `http://localhost` or `http://127.0.0.1` and `ALLOW_LOAD_TEST=1` is set.
- **Scenarios**:
  1. `smoke.js`: `/healthz`, `/readyz`, `/api/v1/me` (1 VU, 30s).
  2. `normal_flow.js`: register -> upload synthetic DOCX -> roast -> poll -> improve -> poll -> delete (5 VUs).
  3. `contention.js`: 20 concurrent VUs firing `/roast` against a 1-credit user (distinct & shared `Idempotency-Key`s) + post-run `psql` invariant verification (`credit_balance == 0`, 1 `debit` row).
  4. `auth_stress.js`: registration/login burst verifying Argon2id semaphore `429` protection and rate-limit `429` responses (distinguishing expected `402`/`429` from unexpected `5xx`).
- **Metrics**: `http_req_duration` P50/P95/P99, unexpected non-{2xx,401,402,429} error rate, container memory/CPU (`docker stats`), Postgres connection count (`pg_stat_activity`), and River queue drain time. Baselines measured first before setting regression thresholds.

---

## 14. Makefile Target Definitions

Root `Makefile` exposes standardized, non-interactive commands shared by humans, agents, and CI:
- **Setup & hygiene**: `help`, `setup`, `format`, `format-check`, `lint`, `typecheck`, `clean`
- **Targeted tests**: `test-unit`, `test-api`, `test-worker`, `test-web`, `test-integration`, `test-contract`, `test-concurrency`, `test-race`, `test-fuzz`, `test-coverage`, `test-migrations`, `test-failure`
- **Checks & build**: `check-generated` (`sqlc` + `openapi.json`/`schema.d.ts` freshness), `check-architecture` (Go `arch_test` + `import-linter` + `dependency-cruiser`), `security` (`semgrep` + `govulncheck`), `security-rules-test`, `build`
- **Verification tiers**:
  - `verify-fast`: `lint`, `typecheck`, `test-unit`, `check-architecture`, `security` (runs in seconds, zero Docker required)
  - `verify`: `verify-fast` + `test-integration` + `test-contract` + `test-migrations` + `check-generated` + `build`
  - `verify-full`: `verify` + repeated `test-concurrency` (`-count=5`) + bounded `test-fuzz` + `test-failure`
- **Load & env**: `test-env-up`, `test-env-down`, `load-smoke`, `load-test`

---

## 15. AGENTS.md Policies

Root `AGENTS.md` + scoped `apps/api/AGENTS.md`, `apps/worker/AGENTS.md`, `apps/web/AGENTS.md` covering:
- Repository context, service boundaries, pointers to `docs/Architecture.md`, `docs/adr/`, `docs/testing.md`, and `docs/threat-model.md`.
- Pre/during/post-implementation agent workflow using `make verify-fast` and `make verify`.
- Strict testing & honesty policies (every bug fix requires a regression test; DB invariants require real Postgres; external APIs mocked; zero arbitrary `sleep`; never report unexecuted commands as passing).
- Prohibited actions (no deleting/weakening tests, no disabling lint/Semgrep/arch rules, no running against production/Neon/real providers).
- Human approval gates for auth, credit ledger/refunds, migrations, prod dependencies, retention/privacy, CI gates, and Semgrep/architecture rules.

---

## 16. GitHub Actions Strategy

- **`.github/workflows/ci.yml`** (on PR & push to `main`, `concurrency` cancel-in-progress, minimal `permissions: contents: read`, explicit timeouts, path-safe job matrix so contract checks never skip cross-service changes):
  - Calls `make verify` (or split parallel jobs calling `Makefile` targets: `make lint typecheck check-architecture security-rules-test security`, `make test-api test-migrations check-generated`, `make test-worker`, `make test-web build`).
  - Uses `go-version-file: apps/api/go.mod`, pinned action SHAs/majors, dependency caching, and uploads coverage/failure artifacts.
- **`.github/workflows/verify-extended.yml`** (manual `workflow_dispatch` + weekly `schedule` to conserve free CI minutes):
  - Runs `make verify-full` (repeated `-count=5` concurrency tests, bounded `go test -fuzz`, failure injection).
- **`.github/workflows/deploy.yml`**: Left untouched without explicit approval; recommend GitHub branch protection requiring `ci.yml` checks before merge to `main`.

---

## 17. Implementation Dependencies

```mermaid
flowchart LR
    B1["Stage B: Foundation (Makefile, AGENTS.md, harnesses, arch checks, Semgrep, k6, CI, docs)"] --> P0_1["P0: Transactional & Interview Lifecycle Fixes"]
    B1 --> P0_2["P0: Security & Boundary Fixes"]
    P0_1 --> P1_1["P1: Go/River Integration, Concurrency & Fuzz Suites"]
    P0_2 --> P1_2["P1: Worker Parser/Voice & Pages Proxy/Vitest Suites"]
    P1_1 --> P2_1["P2: k6 Baselines, AI Golden Evals & Docs Sync"]
    P1_2 --> P2_1
```

---

## 18. Prioritized Implementation Phases & Tasks

> **Note**: Stage B (configured immediately after this plan) delivers the testing foundation without substantial production refactoring. The P0/P1/P2 tasks below execute in **Stage C** after human approval of this plan and the refactoring decisions in Section 20.

### Phase 1 — P0: Correctness, Transactional Integrity & Security Fixes

#### Task P0-1: Fix Split-Transaction Interview Finalization & Watchdog/Start Race
- **Priority**: P0
- **Affected files**: `apps/api/internal/application/interview_service.go`, `apps/api/internal/infrastructure/queue/workers.go`, `apps/api/internal/infrastructure/postgres/store.go`, `apps/api/internal/infrastructure/postgres/queries/interviews.sql`, `apps/api/internal/infrastructure/postgres/concurrency_failure_test.go`
- **Required changes**: Combine `LIVE -> FINALIZING` + `EnqueueFinalizeInterview` into one `WithinTx` transaction; move `CreateRoom` validation before or roll back/refund immediately on failure; make `InterviewWatchdogWorker` transition `WHERE status IN ('CREATED', 'WAITING_FOR_WORKER')` atomically inside its TX; add `12m` Reaper fallback for stale `CREATED`/`WAITING_FOR_WORKER` if Watchdog exhausts retries.
- **Dependencies**: Stage B Testcontainers harness.
- **Test cases**: Failure injection after `MoveLiveToFinalizing` before commit; concurrent `Start` (`CREATED -> WAITING_FOR_WORKER`) vs `Watchdog`; `CreateRoom` failure after mock/before debit; Watchdog exhaustion recovery.
- **Expected behavior**: Zero interviews can ever strand in `CREATED`, `WAITING_FOR_WORKER`, or `FINALIZING`.
- **Verification commands**: `make test-concurrency test-failure`
- **Acceptance criteria**: All failure-injection and concurrency invariants pass 5x consecutively with `-race`.

#### Task P0-2: Fix Daily Cap `cap=0`, Out-of-Order Heartbeats & Cache/Job Leakage on Deletion
- **Priority**: P0
- **Affected files**: `apps/api/internal/infrastructure/postgres/queries/{daily_usage.sql,interviews.sql,llm_cache.sql,jobs.sql}`, `apps/api/internal/infrastructure/postgres/{store.go,migrations/00005_*.sql}`, `apps/api/internal/infrastructure/queue/workers.go`, `apps/api/cmd/server/main.go`
- **Required changes**: Guard `INSERT` in `daily_usage.sql` with `WHERE $2 > 0` + fix `envInt` for `0`; add monotonic heartbeat sequence (`heartbeat_seq`) on `interviews`; include `model`, `promptVersion`, `schemaVersion`, and `user_id` in `llm_cache` + cascade/purge in `DeleteUser`; check `CompleteJob` `rowsAffected > 0` before `UpsertLLMCache`; cancel/purge pending `river_job` rows for deleted `user_id`.
- **Dependencies**: Stage B Testcontainers harness & clock injection approval.
- **Test cases**: `cap=0` blocks first request via SQL and HTTP; delayed `answer_count=0` heartbeat ignored after `answer_count=1`; `DeleteUser` removes `llm_cache` + `river_job` args; prompt/model version change misses cache.
- **Expected behavior**: Zero caps block all traffic; heartbeats never regress; `DeleteUser` leaves zero cached/queued PII.
- **Verification commands**: `make check-generated test-migrations test-integration`
- **Acceptance criteria**: Real Postgres tests verify all 4 invariants and `goose up/down`.

#### Task P0-3: Harden Worker Body Size Limit, Subprocess Isolation & HMAC Replay Window
- **Priority**: P0
- **Affected files**: `apps/worker/app/{main.py,security/hmac_auth.py,documents/parser.py}`, `apps/api/internal/infrastructure/security/hmac.go`, `apps/api/internal/interfaces/http/{handlers_resume.go,middleware.go}`
- **Required changes**: Add `X-Intraview-Nonce` (included in HMAC signature) + bounded replay cache in Go and Python; enforce streaming/Content-Length byte cap before `request.body()` in `apps/worker`; scrub env (`env={...}`) and set `RLIMIT_AS`/`RLIMIT_CPU` + PDF page/text limits + decompression byte limits in `parser.py`; add `defer input.RawBody.RemoveAll()` in `handlers_resume.go`.
- **Dependencies**: Shared `tests/fixtures/hmac_vectors.json`.
- **Test cases**: Oversized multipart/raw request rejected without buffering >5 MiB; replayed HMAC request within 60s returns `401`; parser subprocess has empty `os.environ` secrets and respects PDF page/output caps.
- **Expected behavior**: Bounded RAM usage, no secret exposure to parser child, replay blocked.
- **Verification commands**: `make test-contract test-worker test-api`
- **Acceptance criteria**: All Go and Python security tests pass.

### Phase 2 — P1: Architectural Hygiene & Full Deterministic Test Matrix

#### Task P1-1: Testability Refactoring (Clock/ID Injection & Boundary Decoupling)
- **Priority**: P1
- **Affected files**: `apps/api/internal/domain/ports.go`, `apps/api/internal/application/*.go`, `apps/api/internal/infrastructure/{livekit,postgres,queue}/*`, `apps/api/internal/interfaces/http/router.go`, `apps/api/internal/testkit/*`
- **Required changes**: Inject `Now`/`NewID`; move `LiveKitWebhookVerifier` out of `interfaces/http` into `domain`; add service interfaces in `http.Dependencies`; route `queue` workers through `domain.Store` / port; consolidate 4 duplicate in-memory fake stores into `internal/testkit`.
- **Dependencies**: Approval of Section 20 refactoring decisions.
- **Test cases**: Go `arch_test.go` passes strictly without exceptions; deterministic 30-day soft-delete boundary test without DB timestamp mutation.
- **Expected behavior**: Zero Clean Architecture violations; zero duplicated test fakes.
- **Verification commands**: `make check-architecture test-api`
- **Acceptance criteria**: `go test -race ./...` and architecture fitness tests pass.

#### Task P1-2: Complete Go Handler, River, Fuzz & Adapter Fault Matrix
- **Priority**: P1
- **Affected files**: `apps/api/internal/interfaces/http/*_test.go`, `apps/api/internal/infrastructure/{llm,queue,telemetry}/*_test.go`, `apps/api/internal/infrastructure/postgres/*_test.go`
- **Required changes**: Cover all HTTP handlers (`POST /resumes`, `/jobs`, `/interviews`, `/webhooks/livekit`, `/internal/*`), `telemetry.WithLogIDs` + zero PII log verification, `rivertest` worker tests, fault matrix (`401/429/503/timeout/partial/schema-retry`), and `testing.F` fuzz targets with seed corpora.
- **Dependencies**: Task P1-1.
- **Test cases**: All scenarios in Sections 5, 6, 7, 10, and 14.
- **Expected behavior**: Full Go execution paths verified deterministically.
- **Verification commands**: `make verify-full`
- **Acceptance criteria**: Zero skipped tests; fuzz targets run 30s cleanly; zero PII strings found in captured logs.

#### Task P1-3: Python Worker Voice Agent & Property-Based Test Suite
- **Priority**: P1
- **Affected files**: `apps/worker/app/voice/agent.py`, `apps/worker/tests/{test_agent.py,test_parser_properties.py,test_main_uploads.py}`
- **Required changes**: Inject `Settings`, clock, and `LiveKitAPI` factory into `agent.py`; test `Interviewer` turn orchestration, RPCs, heartbeats, `HARD_CAP_SECONDS`, `entrypoint` cleanup, `main.py` multipart/base64 routes, and Hypothesis property tests on `parser.py` and `answer_checks.py`.
- **Dependencies**: Stage B `pytest-cov` / `hypothesis` / `import-linter` setup.
- **Test cases**: All scenarios in Section 8.
- **Expected behavior**: `agent.py` and `main.py` achieve high behavioral coverage without live LiveKit/STT/TTS calls.
- **Verification commands**: `make test-worker test-coverage`
- **Acceptance criteria**: All pytest & Hypothesis cases pass with `ruff` and `import-linter` clean.

#### Task P1-4: Frontend Vitest + RTL + MSW + OpenAPI Codegen + Pages Proxy Suite
- **Priority**: P1
- **Affected files**: `apps/api/cmd/openapi/main.go`, `apps/web/src/api/schema.d.ts`, `apps/web/src/api/types.ts`, `apps/web/src/api/queries.ts`, `apps/web/src/screens/InterviewSetupScreen.tsx`, `apps/web/tests/*`
- **Required changes**: Generate `schema.d.ts` from Go Huma OpenAPI spec; align `StartInterviewRequest.style` and `useInterviewQuery` terminal-state polling (`FAILED_NO_WORKER`, `ABANDONED_DISCONNECT`); move `ActiveInterviewSession` / `ResumePreview` to break cross-screen imports; build comprehensive RTL + MSW tests for all screens, polling timers, XSS text escaping, and `functions/api/[[path]].ts` (plus strip `X-Forwarded-For` in proxy).
- **Dependencies**: Stage B Vitest/MSW/dependency-cruiser setup.
- **Test cases**: All scenarios in Section 9.
- **Expected behavior**: Strict contract parity between Go Huma and React client; zero `dependency-cruiser` violations.
- **Verification commands**: `make check-generated check-architecture test-web build`
- **Acceptance criteria**: All Vitest, proxy, and build checks pass.

### Phase 3 — P2: Performance Baselines, Optional AI Evals & Documentation Sync

#### Task P2-1: k6 Local Baselines, Fake Provider E2E, Optional AI Eval & Doc Sync
- **Priority**: P2
- **Affected files**: `tests/load/*`, `tests/e2e/*`, `deploy/docker-compose.test.yml`, `docs/{Architecture.md,threat-model.md,adr/0007-idempotency-and-ledger-uniqueness.md,testing.md,failure-injection.md}`
- **Required changes**: Run k6 scenarios against `docker-compose.test.yml` + `fake_providers.py`, record initial baselines and Postgres invariant checks; document optional manual AI quality/injection evaluation harness (disabled by default); reconcile `Architecture.md` / `threat-model.md` / ADR 0007 with implemented code (`422`, soft-delete, non-voice Groq removal, normalized emails, `latestRoast`/`latestImprove`).
- **Dependencies**: Phases 1 & 2.
- **Test cases**: `make load-smoke` and `make load-test` pass with zero unexpected `5xx` and verified DB invariants.
- **Expected behavior**: Reproducible local load benchmarks and accurate architecture docs.
- **Verification commands**: `make verify-full && make test-env-up && make load-smoke && make load-test && make test-env-down`
- **Acceptance criteria**: All docs match actual code and baselines are recorded.

---

## 19. Acceptance Criteria for Each Phase

- **Stage B (Testing Foundation — executed now)**:
  - `make verify-fast` passes cleanly in a fresh environment with zero production credentials.
  - Architecture fitness checks (Go, Python, TS), Semgrep rules (`semgrep --test`), k6 syntax/guardrail check, and CI workflow definitions exist and validate.
  - Representative tests demonstrate each harness (Testcontainers Postgres, shared HMAC vectors, RTL/MSW/Pages proxy test, fake LLM provider).
- **Phase 1 (P0)**: Zero confirmed Section 19 gaps remain; `make verify-full` passes with all new P0 regression tests.
- **Phase 2 (P1)**: Clean Architecture boundary checks pass with zero exemptions; OpenAPI & `sqlc` drift checks pass; all Go, Worker, and Web suites pass.
- **Phase 3 (P2)**: k6 local load suite passes with verified DB invariants; `Architecture.md` and `threat-model.md` accurately reflect reality.

---

## 20. Known Limitations and Unresolved Decisions (Requiring Human Approval)

1. **Testability Refactoring Approval**: Approving clock/ID injection, moving `LiveKitWebhookVerifier` out of `interfaces/http`, adding HTTP service interfaces, and decoupling `queue` workers from `*gen.Queries` (Task P1-1).
2. **Database Migration Approval (Tasks P0-2)**:
   - Adding `user_id` (or scoping) to `llm_cache` (`00005_*.sql`) — this changes cache behavior from global cross-user sharing to per-user (eliminating post-deletion PII leakage).
   - Adding `heartbeat_seq` to `interviews` (or monotonic `answer_count`/`duration_seconds` guard in SQL without a new column).
3. **Authentication & Replay Approval (Task P0-3)**: Adding `X-Intraview-Nonce` to the HMAC-SHA256 canonical payload requires coordinated deployment of `apps/api` and `apps/worker` (or a brief dual-accept window during rollout).
4. **Product Behavior Clarifications**:
   - **Interview setup duration labels**: `InterviewSetupScreen.tsx` displays `15 / 30 / 45 min` while `Architecture.md` and `agent.py` enforce a hard `10 min` cap — should UI labels be aligned to `<= 10 min`?
   - **Idempotency conflict code**: Confirm keeping `422 Unprocessable Entity` (`Architecture.md` + `errors.go`) and updating `ADR 0007` (currently `409`), rather than changing the API status code.
   - **External provider & Neon testing**: By constraint, real OpenRouter, Groq, Deepgram, LiveKit Cloud, Turnstile, and Neon are never invoked in CI; WebRTC mic permissions, live browser cookies, and print PDF layout remain on the manual release checklist in `docs/testing.md`.
   - **Branch protection & `deploy.yml`**: Extending CI requires human review before modifying `.github/workflows/deploy.yml` or enabling GitHub branch protection rules.
