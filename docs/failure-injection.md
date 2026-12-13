# Failure Injection & Concurrency Verification

This document describes the automated Testcontainers concurrency and failure-injection suite in [`apps/api/internal/infrastructure/postgres/concurrency_failure_test.go`](../apps/api/internal/infrastructure/postgres/concurrency_failure_test.go), how to reproduce each scenario locally via `Makefile` targets, and how to collect verification evidence.

## Running the Suite

Requires Docker (for Testcontainers `postgres:16-alpine`) and Go 1.26+:

```bash
# Run failure-injection scenarios
make test-failure

# Run 20-goroutine concurrency & race scenarios
make test-concurrency

# Run the entire PostgreSQL integration + migration + failure-injection suite
make test-integration

# Stress test with 5x concurrency repeats, fuzzing, and failure injection
make verify-full
```

Or run directly in `apps/api`:

```bash
cd apps/api
go test -race -count=1 -v ./internal/infrastructure/postgres/...
```

## Scenarios & Verified Invariants

### 1. Concurrent Double-Spend (20 Goroutines, Distinct `Idempotency-Key`s)
- **Test**: `TestConcurrency_DistinctIdempotencyKeys_SingleCredit`
- **Setup**: User seeded with `1` credit; 20 goroutines synchronized on a start barrier call `JobService.Enqueue` (`roast`, cost `1`) with 20 distinct `Idempotency-Key` values.
- **Invariant**: Exactly `1` goroutine succeeds (`202` / non-empty `JobID`), `19` fail with `domain.ErrInsufficientCredits`, final `users.credit_balance == 0`, and `credit_ledger` contains exactly `1` `debit` row.

### 2. Concurrent Idempotency Replay (20 Goroutines, Identical `Idempotency-Key`)
- **Test**: `TestConcurrency_IdenticalIdempotencyKeys_SingleCredit`
- **Setup**: User seeded with `1` credit; 20 goroutines synchronized on a start barrier call `JobService.Enqueue` with the exact same `Idempotency-Key` and request parameters.
- **Invariant**: Postgres unique index lock on `idempotency_keys(user_id, key)` serializes the contenders: `1` executes (`replayed == false`), `19` replay (`replayed == true`), all `20` receive the identical `JobID`, final `users.credit_balance == 0`, and `credit_ledger` contains exactly `1` `debit` row.

### 3. LLM Failure Across Retries -> Single Refund on Final Attempt
- **Test**: `TestFailureInjection_LLMRetriesAndFinalRefund`
- **Setup**: User seeded with `2` credits (`1` remaining after enqueueing a `roast` job). `RoastImproveWorker` runs with a failing `LLMProvider`.
- **Invariant**:
  - Attempts `1` and `2` (`Attempt < MaxAttempts`): return the upstream error, leave `jobs.status = 'PROCESSING'`, leave `credit_balance == 1`, and issue `0` refunds (preventing an early refund followed by a retry success).
  - Attempt `3` (`Attempt == MaxAttempts`): marks `jobs.status = 'FAILED'` and calls `RefundTx`, restoring `credit_balance == 2` with `1` `refund` row in `credit_ledger`.

### 4. Watchdog Fires While `WAITING_FOR_WORKER`
- **Test**: `TestFailureInjection_WatchdogRefundsWaitingForWorker`
- **Setup**: `InterviewService.Start` debits `3` credits and moves the interview to `WAITING_FOR_WORKER`. The voice worker never joins.
- **Invariant**: `InterviewWatchdogWorker.Work` transitions `WAITING_FOR_WORKER -> FAILED_NO_WORKER -> REFUNDED` in one transaction and calls `RefundTx`, restoring `credit_balance == 3` with `1` `refund` row.

### 5. Reaper / LiveKit Webhook Fires While `LIVE` with `answer_count = 0`
- **Test**: `TestFailureInjection_ReaperAndWebhookRefundZeroAnswerLive`
- **Setup**: Interview reaches `LIVE` (`MarkStarted`) with `answer_count = 0` (e.g., worker killed mid-interview).
- **Invariant**: `InterviewReaperWorker.Work` transitions `LIVE -> FINALIZING` and enqueues `FinalizeInterviewArgs`; a subsequent duplicate `HandleLiveKitWebhook` is a safe no-op; `FinalizeInterviewWorker.Work` sees `answer_count == 0` -> `ABANDONED_DISCONNECT -> REFUNDED`, restoring `credit_balance == 3` with `1` `refund` row.

### 6. Duplicate `RefundTx` Replay
- **Test**: `TestFailureInjection_ReplayRefundTxIdempotent`
- **Setup**: Call `application.RefundTx` twice in separate transactions for the same `(referenceID, kind='refund')`.
- **Invariant**: First call returns `inserted = true` and credits the user; second call hits `ON CONFLICT (reference_id, kind) DO NOTHING`, returns `inserted = false`, and leaves `credit_balance` unchanged.

### 7. Crash / Rollback Between Enqueue and Commit
- **Test**: `TestFailureInjection_RollbackBetweenEnqueueAndCommit`
- **Setup**: Inside `store.WithinTx`, debit user credits, insert `debit` ledger row, call `tx.EnqueueRoastOrImprove` (inserting into `river_job`), create `jobs` row, then return an error before `Commit`.
- **Invariant**: PostgreSQL rolls back the entire transaction: `credit_balance` is unchanged, `credit_ledger` has `0` rows, `jobs` has `0` rows, and `river_job` has `0` rows.

## Evidence Collection (Local & CI Debugging)

When reproducing or diagnosing a concurrency, transaction, or retry failure:

1. **Capture race & verbose Postgres test logs**:
   ```bash
   cd apps/api
   go test -race -count=1 -v -run 'TestConcurrency|TestFailureInjection' ./internal/infrastructure/postgres/... | tee /tmp/pg-failure-evidence.log
   ```
2. **Capture isolated Docker Compose load & failure-injection logs** (using `fake-providers` on `:18081` and API on `:18080`):
   ```bash
   make test-env-up
   make load-smoke
   docker compose -f deploy/docker-compose.test.yml logs api-test worker-test > /tmp/compose-failure-evidence.log
   ```
3. **Inspect PostgreSQL ledger & queue invariants** in the isolated test stack (never against production):
   ```bash
   docker compose -f deploy/docker-compose.test.yml exec -T postgres-test \
     psql -U intraview -d intraview_test -c "
       SELECT id, credit_balance, deleted_at FROM users;
       SELECT user_id, kind, delta, reference_id FROM credit_ledger ORDER BY created_at;
       SELECT state, kind, attempt, count(*) FROM river_job GROUP BY 1,2,3;
     "
   make test-env-down
   ```
