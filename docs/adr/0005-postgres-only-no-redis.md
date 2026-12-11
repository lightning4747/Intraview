# ADR 0005: Postgres-Only State (No Redis)

## Status
Accepted

## Context
Intraview runs on free-tier infrastructure (Render Free + Neon Free). Adding Redis for rate limiting, job queues, or LLM response caching introduces another managed service, connection pool, failure mode, and cold-start dependency.

## Decision
Use PostgreSQL (Neon) as the sole durable store and run rate limiting in-memory (`InMemoryRateLimiter`) inside the single Go API instance:
- **Job queue & cron**: River on PostgreSQL.
- **LLM response cache**: `llm_cache` table keyed by `SHA-256(normalized_resume | action | spice_level)` with 24h TTL.
- **Daily caps**: `daily_usage` table with atomic `UPDATE ... WHERE count < cap` / `INSERT ... ON CONFLICT DO UPDATE`.
- **Rate limiting**: In-memory sliding window per IP and per email on the single API instance.

## Alternatives Considered
- **Upstash Redis / Render Key Value**: Adds external network hops, daily command quotas, and another secret/client to configure.

## Consequences
- **Positive**: Zero extra infrastructure to provision or monitor. Strong transactional consistency across credits, caps, idempotency, and jobs.
- **Negative**: In-memory rate limits reset on container restart and do not share state across multiple API replicas. At scale, rate limiting moves to Redis (see README "What changes at scale").
