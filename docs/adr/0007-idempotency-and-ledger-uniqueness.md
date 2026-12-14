# ADR 0007: Idempotency Keys and Ledger Uniqueness Design

## Status
Accepted

## Context
Every credit-consuming action (`roast` = 1, `improve` = 1, `interview` = 3) can be retried by clients on network timeouts, and multiple liveness signals (worker completion callback, LiveKit room-finished webhook, 90s watchdog, 12m reaper) can race to finalize or refund an interview. Neither double-spending nor double-refunding is acceptable.

## Decision
Enforce both invariants in PostgreSQL:
1. **Idempotency (`idempotency_keys`)**: Primary key `(user_id, key)` with `request_hash`. Concurrent identical keys block on the unique index until the first transaction commits `response_status` and `response_body`, then replay the stored response (or return `409 Conflict` via `ErrIdempotencyPending` if an identical key is still in flight). Reusing a key with a different `request_hash` returns `422 Unprocessable Entity` (`ErrIdempotencyConflict`).
2. **Atomic debit + enqueue (`runIdempotentDebitTx`)**: Within one `pgx.Tx`: insert idempotency key -> increment `daily_usage` if under cap -> `UPDATE users SET credit_balance = credit_balance - cost WHERE credit_balance >= cost` -> insert `debit` row in `credit_ledger` -> `river.InsertTx` -> create `jobs`/`interviews` row -> store idempotency response.
3. **Single-refund guarantee (`RefundTx`)**: `credit_ledger` has `UNIQUE(reference_id, kind)`. `RefundTx` runs `INSERT INTO credit_ledger ... ON CONFLICT (reference_id, kind) DO NOTHING` and credits `users.credit_balance` only if the insert returned a row.

## Alternatives Considered
- **Application-level mutexes**: Do not survive process crashes or concurrent DB sessions.
- **Checking balance with `SELECT` before `UPDATE`**: Vulnerable to TOCTOU races under concurrent requests.

## Consequences
- **Positive**: Impossible to double-debit or double-refund even under 20+ concurrent requests or simultaneous watchdog + webhook triggers.
- **Negative**: Requires clients to send `Idempotency-Key` on credit-consuming `POST` endpoints and requires periodic cleanup of `idempotency_keys` older than 24h.
