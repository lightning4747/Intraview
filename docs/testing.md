# Intraview Testing & Verification Guide

This document describes the repository-wide testing infrastructure, tooling, fixture conventions, database isolation strategy, static security checks, architecture fitness rules, and release checklists for Intraview. See [`docs/testing-plan.md`](testing-plan.md) for the full test matrix, discovered architectural gaps, and prioritized roadmap.

## 1. Testing Philosophy

Intraview runs on free-tier infrastructure where transactional correctness (credit balances, daily LLM quotas, idempotency, state machines, and HMAC-authenticated worker boundaries) matters more than synthetic coverage numbers.

- **Real PostgreSQL for transactional invariants**: DB constraints, `FOR UPDATE` locking, idempotency conflicts, River job enqueues, and triggers are verified against PostgreSQL 16 (`postgres:16-alpine` via Testcontainers-Go or CI service containers), never mocked DB layers.
- **Deterministic external doubles**: OpenRouter, Groq, Deepgram, LiveKit, Turnstile, and Cloudflare Pages upstream targets are replaced with `httptest` / MSW / Python test doubles (`apps/api/internal/testkit/providers.go`, `tests/e2e/fake_providers.py`, `apps/web/tests/mocks/handlers.ts`). Automated suites never hit production credentials or quotas.
- **Probabilistic vs. deterministic AI testing**: Application parsing, schema validation, score clamping, fallback ordering, and XSS-safe rendering are tested deterministically with `tests/fixtures/ai_golden_cases.json`. Live-model quality evaluation is never part of required CI.
- **Free-tier & no browser E2E**: No Playwright, Cypress, or cloud test SaaS is used. Frontend behavior is verified in Vitest + jsdom + React Testing Library + MSW, supplemented by a manual pre-release browser checklist (Section 15).

## 2. Test Categories & Directory Layout

| Layer | Location | Runner | Purpose |
| --- | --- | --- | --- |
| Go Domain, HTTP, Adapters, Arch | `apps/api/internal/.../*_test.go`, `apps/api/internal/arch_test.go` | `go test` | Domain invariants, cookie/CSRF/HMAC security, LLM validation, Clean Architecture dependency check |
| Go Shared Testkit | `apps/api/internal/testkit/` | Go library | `FixedClock`, `SeqID`, `PostgresHarness` (Testcontainers), `FakeLLMServer` |
| Go Postgres & Concurrency | `apps/api/internal/infrastructure/postgres/*_test.go` | `go test` + Docker | Migrations, SQL constraints, 20-goroutine races, failure injection |
| Python Worker | `apps/worker/tests/` | `pytest`, `hypothesis`, `import-linter` | Magic-byte / ZIP-bomb parser guards, HMAC-SHA256 vectors, voice/orchestrator logic |
| Frontend & Pages Proxy | `apps/web/tests/` | `node --test` + `vitest` | Credit gating, history restore, Signal validation, Cloudflare Pages `functions/api/[[path]].ts`, polling, XSS resistance |
| Shared Cross-Language Fixtures | `tests/fixtures/` | Go, Python, TS | Canonical HMAC-SHA256 vectors (`hmac_vectors.json`) and synthetic AI golden cases (`ai_golden_cases.json`) |
| Semgrep SAST & Rule Tests | `tests/semgrep/` | `semgrep --test` / `--config` | Custom rules (`rules.yml`) and positive/negative fixtures (`rules.go`, `rules.py`, `rules.tsx`) |
| Local Load & Isolated E2E | `tests/load/`, `tests/e2e/`, `deploy/docker-compose.test.yml` | `k6`, `docker compose` | Local-only smoke, credit contention, and auth stress scenarios against fake providers |

## 3. Prerequisites & Local Setup

Required local tools:

- Go `1.26+`, `sqlc` `v1.27.0`, `goose` `v3.24.0`
- Python `3.11+` (`apps/worker/.venv`)
- Node `22+` (`apps/web/node_modules`)
- Docker (required only for Testcontainers Postgres suites and `deploy/docker-compose.test.yml`)
- Optional for local load tests: `k6`

Bootstrap local dev tooling:

```bash
make setup
```

Install custom SAST runner (`semgrep==1.106.0` is kept in an isolated `.semgrep-venv` because its `opentelemetry-api` pin conflicts with `livekit-agents`):

```bash
python3.11 -m venv .semgrep-venv
.semgrep-venv/bin/pip install semgrep==1.106.0
```

## 4. Makefile Verification Levels

| Command | Docker Needed | What It Runs | When To Use |
| --- | --- | --- | --- |
| `make verify-fast` | No | `lint`, `typecheck`, `test-unit` (Go unit/security/LLM + Python pytest + Web node:test/Vitest), `check-architecture`, `security` (Semgrep) | During coding / after every focused edit |
| `make verify` | Yes | `verify-fast` + `test-integration` + `test-contract` + `test-migrations` + `check-generated` + `build` | Required pre-merge / PR verification |
| `make verify-full` | Yes | `verify` + `test-fuzz` + `test-failure` + `5x` `TestConcurrency` race repeats | Weekly / risky ledger, state-machine, or migration changes |

Additional standalone targets:

- `make help` — list all Makefile targets
- `make check-architecture` — run Go `TestArchitectureBoundaries`, Python `lint-imports`, and Web `depcruise`
- `make security-rules-test` — verify every rule in `tests/semgrep/rules.yml` matches its expected positive/negative markers
- `make gen-openapi` / `make check-generated` — regenerate `apps/api/openapi.json` and `apps/web/src/api/schema.d.ts` and assert zero drift alongside `sqlc vet && sqlc generate`
- `make test-coverage` — run Go unit coverage and Python `--cov=app`
- `make clean` — remove `coverage.out`, `apps/api/bin/server`, and `/tmp/intraview-openapi.json`

## 5. Fixture & Mock Provider Architecture

### Shared Fixtures (`tests/fixtures/`)

- `hmac_vectors.json`: Canonical inputs and lowercase hex `sha256` signatures shared by `apps/api/internal/infrastructure/security/hmac_vectors_test.go` and `apps/worker/tests/test_hmac_vectors.py`. Any change to canonical string formatting (`METHOD\nPATH\nTIMESTAMP\nBODY_SHA256`) will fail both suites immediately.
- `ai_golden_cases.json`: Synthetic resumes (valid, incomplete, prompt injection), malformed JSON payloads, and out-of-range burn scores consumed by Go LLM validator tests (`apps/api/internal/infrastructure/llm/golden_test.go`) and worker/frontend tests. Never commit real user resumes or credentials here.

### Deterministic Test Doubles (`apps/api/internal/testkit/`)

- `FixedClock` & `SeqID`: Deterministic `time.Time` advancement and repeatable ULID/token sequences for expiry, replay, and cleanup tests.
- `FakeLLMServer`: Programmable `httptest.Server` queuing OpenAI-compatible JSON responses, HTTP `429`/`500`/`502` failures, malformed JSON, or hangs.
- Worker HTTP mocking uses `httpx.MockTransport` or fixture doubles without importing network clients directly into business logic tests.
- Frontend tests register default handlers in `apps/web/tests/mocks/handlers.ts` via MSW (`setupServer`) with `onUnhandledRequest: 'error'`, preventing accidental network calls.

## 6. Database Isolation Strategy

- Integration tests call `testkit.StartPostgres(t)` (`apps/api/internal/testkit/pg.go`), which launches an isolated `postgres:16-alpine` container via Testcontainers-Go, runs all Goose migrations in `apps/api/internal/infrastructure/postgres/migrations`, and installs River's schema.
- When running inside CI where a Postgres service container is provisioned via `TEST_DATABASE_URL`, `StartPostgres` can target an isolated connection string without requiring Docker-in-Docker.
- Between tests on a shared container, call `testkit.ResetDB(ctx, pool)` to `TRUNCATE` user/domain/River tables and reset state deterministically without relying on execution order.

## 7. Writing Regression Tests

Every bug fix must add a minimal failing-then-passing regression test at the lowest layer capable of proving the invariant:

1. **Domain / Auth / Serialization bugs**: Add a Go table-driven test, fuzz corpus seed, or Python `pytest`/`hypothesis` property test.
2. **Credit ledger, idempotency, state-machine, or SQL query bugs**: Add a Testcontainers integration or concurrency test in `apps/api/internal/infrastructure/postgres/` asserting final DB rows (`credit_balance`, `credit_ledger`, `river_job`, `interviews`, `daily_usage`).
3. **Frontend polling, error mapping, proxy forwarding, or XSS bugs**: Add a Vitest + MSW test under `apps/web/tests/` (and use `vi.useFakeTimers()` cleanly—avoid arbitrary `sleep()`).

Always restore or verify with distinctive synthetic strings (e.g. `SYNTHETIC_RESUME_SECRET_CANARY_9912`) when writing privacy/log-redaction tests so captured logs can assert zero leakage.

## 8. Debugging Failing Tests

- **Go Testcontainers hangs or fails to connect to Docker**: Ensure the Docker daemon is running and `DOCKER_HOST` is accessible (or set `TEST_DATABASE_URL` to a disposable local test DB). Use `-v` on a single test (`go test -race -v -run TestPostgresHarnessSmoke ./internal/infrastructure/postgres/...`).
- **Vitest `jsdom` + `AbortSignal` / WebGL errors**: Check `apps/web/tests/setup.ts`. Canvas `getContext('2d')` is mocked while `'webgl'`/`'webgl2'` return `null` so `DotGrid` exits cleanly, and cross-realm `jsdom` `AbortSignal` objects incompatible with Node's `fetch` are normalized around MSW.
- **Semgrep cache/permission errors in read-only environments**: Invoke via `make security` / `make security-rules-test`, which sets `HOME=/tmp`, `SEMGREP_SETTINGS_FILE=/tmp/semgrep-settings.yml`, `SEMGREP_VERSION_CACHE_PATH=/tmp/semgrep-version`, and `--disable-version-check --metrics=off`.

## 9. Concurrency & Failure Injection Tests

Run concurrency races and rollback probes locally (requires Docker):

```bash
make test-concurrency
make test-failure
```

To stress-test timing-sensitive scheduling locally:

```bash
cd apps/api && go test -race -count=5 -v -run 'TestConcurrency' ./internal/infrastructure/postgres/...
```

See [`docs/failure-injection.md`](failure-injection.md) for every scenario, invariant, and evidence collection workflow.

## 10. Running k6 Safely

`tests/load/lib/guard.js` enforces two safety gates before any virtual user runs:
1. `ALLOW_LOAD_TEST=1` must be set.
2. `BASE_URL` must match `localhost` or `127.0.0.1` (`http://127.0.0.1:18080` by default). Remote or production URLs fail immediately.

Start the completely isolated stack (PostgreSQL + `fake-providers` + `api` + `worker` configured with synthetic test secrets and `LLM_MOCK_MODE=false` pointing at `fake-providers`):

```bash
make test-env-up
make load-smoke
make load-test
make test-env-down
```

Local mock-provider k6 latency measures Go API locking, connection pool behavior, and queue throughput under memory limits—not real upstream OpenRouter/Groq/Deepgram inference speed.

## 11. Creating and Testing Semgrep Rules

Custom rules live in `tests/semgrep/rules.yml` alongside language-specific positive (`ruleid: ...`) and negative (`ok: ...`) test fixtures:

- `tests/semgrep/rules.go`
- `tests/semgrep/rules.py`
- `tests/semgrep/rules.tsx`

Wait: Semgrep `--test` skips dot-directories (like `.semgrep/`), so keep rules in `tests/semgrep/`. After adding or editing a rule:

```bash
make security-rules-test
make security
```

Both commands must exit `0` (`--error` fails CI on any finding). Static rules catch hazardous anti-patterns (`dangerouslySetInnerHTML`, `InsecureSkipVerify`, unbounded `http.Client{}`, `shell=True`, direct provider HTTP calls outside adapters) but do not replace security review or runtime tests.

## 12. Extending Architecture Constraints

Each service enforces import/layer boundaries via `make check-architecture`:

- **Go (`apps/api/internal/arch_test.go`)**: Uses `go/packages` to verify `domain` only imports stdlib/domain and forbids `application`/`interfaces`/`infrastructure` circular or backward imports (explicitly tracking legacy debt in `knownLegacyViolations` until resolved; shrinking debt requires updating that map, adding new debt fails).
- **Python (`apps/worker/pyproject.toml` `[tool.importlinter]`)**: Enforces layered contracts (`main -> voice -> providers`, leaf independence of `security`/`answer_checks`/`documents`, and `voice` isolated from `documents`/`main`).
- **TypeScript (`apps/web/.dependency-cruiser.cjs`)**: Blocks circular imports, `src/` <-> `functions/` crossover, `src/api/` importing UI components, and unresolvable imports.

## 13. CI Execution Strategy

- **Pull Requests & `main` pushes (`.github/workflows/ci.yml`)**: Invokes `Makefile` targets (`lint`, `typecheck`, `test-unit`, `test-web`, `check-architecture`, `security-rules-test`, `security`, `test-migrations`, `test-integration`, `check-generated`, `build`) using pinned tool versions and a Postgres 16 service container. Deployment workflow `.github/workflows/deploy.yml` is untouched and isolated from test workflows.
- **Extended Scheduled / Manual CI (`.github/workflows/verify-extended.yml`)**: Runs `workflow_dispatch` and a weekly schedule for `test-fuzz`, `test-failure`, and repeated concurrency checks (`verify-full` pieces) to conserve free GitHub Actions minutes.

## 14. Known Limitations

- `internal/infrastructure/postgres/concurrency_failure_test.go` and full Stage C gap-regression tests require Docker locally (`BypassSandbox` / host Docker socket) and run in CI or Docker-enabled local shells.
- LiveKit WebRTC media tracks, microphone permissions, real browser `HttpOnly` SameSite cookie handling across redirects, and browser `@media print` resume PDF pagination cannot be deterministically verified in jsdom/Vitest.
- Live LLM rubric quality and prompt-injection resistance against frontier models remain probabilistic and out of CI scope.

## 15. Manual Browser Release Checklist

Run this quick manual checklist in a real Chromium/Firefox browser before production releases whenever WebRTC, auth cookies, CSP headers, or PDF styles change:

- [ ] **Auth Cookies & CSRF**: Register/login, reload page, verify `intraview_session` persists across reload without CSP console violations, and verify logout clears session.
- [ ] **Credits & Upfront Gating**: Upload a resume with `0` credits and confirm the out-of-credits modal triggers before dispatching a roast/improve job.
- [ ] **Microphone Permissions**: Start an interview, deny mic permission once -> verify actionable error guidance; grant mic permission -> verify audio waveform/UI transitions from `WAITING_FOR_WORKER` to `LIVE`.
- [ ] **LiveKit WebRTC Audio**: Complete at least one spoken Q&A turn in local/staging Docker or dev mode and verify transcript persistence + post-interview evaluation screen.
- [ ] **Print / Save PDF Resume Layout**: On the Improve screen, click **Download PDF**, inspect print preview in both Chromium and Firefox, verify resume content fills pages cleanly with no navigation chrome or offscreen text cutoffs.
