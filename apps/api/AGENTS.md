# apps/api — Go API Agent Instructions

- **Architecture**: `domain` (stdlib only) <- `application` <- `{infrastructure, interfaces}` (`cmd/server` wires them). Verified mechanically by `internal/arch_test.go`.
- **LLM isolation**: Non-voice endpoints (`/roast`, `/improve`) MUST NOT invoke Groq (`allowGroq=false`); `spiceLevel` is removed.
- **SQL & Migrations**: Edit SQL under `internal/infrastructure/postgres/migrations/` and `queries/`, then run `sqlc vet && sqlc generate` (`make check-generated`). Never edit `internal/infrastructure/postgres/gen/` by hand.
- **Transactions**: All credit debits, daily caps (`IncrementDailyUsageIfUnderCap`), `idempotency_keys`, and River job enqueues must execute in one `WithinTx`. All refunds must go through `application.RefundTx`.
- **Testing**: Use `internal/testkit` for deterministic clocks, IDs, fake HTTP providers, and reusable Testcontainers Postgres (`postgres:16-alpine`). Run `make test-api` and `make test-integration`.
