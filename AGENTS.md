## Context
- Read `docs/Architecture.md`, relevant ADRs, `docs/testing.md`, and scoped `AGENTS.md` before modifying a service.
- Services: Go API (`apps/api`), Python worker (`apps/worker`), React/TypeScript (`apps/web`).
- Preserve dependency boundaries: interfaces/infrastructure → application → domain. Go domain uses stdlib only.

## Workflow
- Inspect existing code and tests; define acceptance criteria before implementation.
- Keep changes minimal, reuse existing abstractions, and avoid unnecessary dependencies.
- Every bug fix requires a regression test; new business logic requires appropriate coverage.
- Use Testcontainers for database invariants and deterministic mocks for external providers.
- Keep tests isolated, reproducible, and order-independent; avoid arbitrary sleeps.
- Run targeted tests during development, `make verify-fast` during iteration, and `make verify` before completion.

## Guardrails
- Never weaken assertions, skip failing tests, disable checks, or fabricate verification results.
- Never test against production infrastructure or live providers; never expose secrets or user data.
- Obtain approval before changing auth, credits, migrations, production dependencies, privacy, or verification policies.
- Before completion, review `git diff`, update relevant docs, and report actual test results, skipped checks, and remaining risks.