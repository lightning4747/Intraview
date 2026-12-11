# ADR 0001: River on Postgres vs Asynq + Outbox

## Status
Accepted

## Context
Intraview debits user credits, records a ledger entry, creates a job or interview row, and enqueues background work (`roast_improve`, `interview_watchdog`, `interview_reaper`, `finalize_interview`). If the API crashes between committing the credit debit and enqueuing the job, the user loses credits with no job executed. Conversely, if a job is enqueued before commit and the transaction rolls back, a phantom job runs.

## Decision
Use [River](https://riverqueue.com/) backed by PostgreSQL (`riverpgxv5`) inside the same `pgx.Tx` transaction as the credit debit, ledger insert, and domain row creation. Run River workers in-process inside the Go API binary.

## Alternatives Considered
- **Asynq (Redis) + Transactional Outbox**: Requires running a Redis instance, maintaining an outbox table, and building a polling relay loop. Adds operational surface and violates the Postgres-only free-tier budget.
- **Fire-and-forget goroutines**: Loses in-flight jobs on Render container restarts and provides no delayed scheduling for the 90s interview watchdog or 12m reaper.

## Consequences
- **Positive**: `river.InsertTx` guarantees atomic debit-and-enqueue in one PostgreSQL commit. Delayed jobs (`ScheduledAt`) handle interview watchdogs and reapers natively. Periodic jobs clean up expired sessions, idempotency keys, resumes, and LLM cache.
- **Negative**: If `DATABASE_URL` uses a PgBouncer transaction pooler (`DATABASE_DIRECT=false`), `LISTEN/NOTIFY` is unavailable and River falls back to 5-second polling (`FetchPollInterval`).
